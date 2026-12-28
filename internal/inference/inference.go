package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"middlemanagement/internal/config"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Provider interface {
	Complete(context.Context, []Message) (string, error)
}
type Mock func(context.Context, []Message) (string, error)

func (m Mock) Complete(ctx context.Context, messages []Message) (string, error) {
	return m(ctx, messages)
}

var ErrContext = errors.New("inference context rejected")

type Client struct {
	cfg   config.Inference
	http  *http.Client
	slots chan struct{}
}

func New(c config.Inference) *Client {
	return &Client{c, &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, make(chan struct{}, c.Concurrency)}
}
func (c *Client) Complete(ctx context.Context, messages []Message) (string, error) {
	var err error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			t := time.NewTimer(time.Duration(250<<uint(attempt-1)) * time.Millisecond)
			select {
			case <-ctx.Done():
				t.Stop()
				return "", ctx.Err()
			case <-t.C:
			}
		}
		select {
		case c.slots <- struct{}{}:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		request, cancel := context.WithTimeout(ctx, time.Duration(c.cfg.TimeoutSeconds)*time.Second)
		result, retry, callErr := c.call(request, messages)
		cancel()
		<-c.slots
		if !retry || callErr == nil {
			return result, callErr
		}
		err = callErr
	}
	return "", err
}
func (c *Client) call(ctx context.Context, messages []Message) (string, bool, error) {
	data := map[string]any{"model": c.cfg.Model, "messages": messages, "temperature": c.cfg.Temperature, "max_tokens": c.cfg.MaxTokens, "stream": false}
	switch c.cfg.Thinking {
	case "template":
		data["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
	case "effort":
		data["reasoning_effort"] = "none"
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return "", false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.cfg.Endpoint, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", false, errors.New("invalid inference request")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", true, errors.New("inference connection or timeout")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", true, errors.New("inference response read failed")
	}
	if resp.StatusCode != http.StatusOK {
		lower := strings.ToLower(string(body))
		if (resp.StatusCode == 400 || resp.StatusCode == 413 || resp.StatusCode == 422) &&
			(resp.StatusCode == 413 || strings.Contains(lower, "context") || strings.Contains(lower, "too many tokens") || strings.Contains(lower, "prompt is too long") || strings.Contains(lower, "exceed_context_size")) {
			return "", false, ErrContext
		}
		return "", resp.StatusCode == 429 || resp.StatusCode >= 500, fmt.Errorf("inference HTTP %d", resp.StatusCode)
	}
	var result struct {
		Choices []struct {
			Message      struct{ Content string }
			FinishReason string `json:"finish_reason"`
		}
	}
	if err = json.Unmarshal(body, &result); err != nil || len(result.Choices) == 0 {
		return "", false, errors.New("invalid inference response")
	}
	choice := result.Choices[0]
	if choice.FinishReason == "tool_calls" {
		return "", false, errors.New("unexpected tool response")
	}
	reply := strings.TrimSpace(choice.Message.Content)
	if start := strings.Index(reply, "<think>"); start >= 0 {
		end := strings.Index(reply[start:], "</think>")
		if end < 0 {
			return "", false, errors.New("incomplete reasoning response")
		}
		reply = strings.TrimSpace(reply[start+end+len("</think>"):])
	}
	if reply == "" {
		return "", false, errors.New("empty inference response")
	}
	return reply, false, nil
}
