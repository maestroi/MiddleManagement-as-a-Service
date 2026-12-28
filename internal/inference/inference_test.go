package inference

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"middlemanagement/internal/config"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetriesAndThinking(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("wrong endpoint or authorization")
		}
		var body struct {
			MaxTokens int             `json:"max_tokens"`
			Template  map[string]bool `json:"chat_template_kwargs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if enabled, exists := body.Template["enable_thinking"]; body.MaxTokens != 300 || enabled || !exists {
			t.Errorf("unexpected request: %+v", body)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"<think>private</think>Let me come back to you."}}]}`)
	}))
	defer server.Close()
	c := config.Defaults().Inference
	c.Endpoint = server.URL + "/v1"
	c.APIKey = "test-token"
	text, err := New(c).Complete(context.Background(), []Message{{"user", "Hello"}})
	if err != nil || text != "Let me come back to you." || calls.Load() != 2 {
		t.Fatalf("reply=%q calls=%d err=%v", text, calls.Load(), err)
	}
}
func TestContextRejectionAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"code":"context_length_exceeded"}}`)
	}))
	defer server.Close()
	cfg := config.Defaults().Inference
	cfg.Endpoint = server.URL
	c := New(cfg)
	if _, err := c.Complete(context.Background(), nil); !errors.Is(err, ErrContext) {
		t.Fatalf("unexpected error: %v", err)
	}
	c.slots <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.Complete(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("slot wait did not respect context: %v", err)
	}
	<-c.slots
}
