package context

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
)

type Input struct {
	System, Direction, Current string
	Examples, Memories, Recent []string
}

// Byte-level upper estimate for Qwen and similar BPE models. Each turn also
// incurs a separate framing allowance and callers reserve template overhead.
func Cost(messages []inference.Message) int {
	total := 0
	for _, m := range messages {
		total += len(m.Content) + len(m.Role) + 16
	}
	return total
}

func Cut(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

type record struct{ Kind, Text string }

func Build(b config.Budget, maxTokens int, in Input) ([]inference.Message, error) {
	system := strings.TrimSpace(in.System)
	if len(system) > b.System {
		return nil, fmt.Errorf("system prompt exceeds configured system budget")
	}
	current := strings.TrimSpace(in.Current)
	limit := b.Context - maxTokens - b.Reserve
	messages := []inference.Message{{Role: "system", Content: system + "\n\n" + Cut(in.Direction, b.Behavior)}, {Role: "user"}}
	encode := func(kind, text string) string {
		data, _ := json.Marshal(record{kind, text})
		return string(data) + "\n"
	}
	for n := min(len(current), b.Current); n > 0; n-- {
		tail := encode("current", Cut(current, n))
		messages[1].Content = tail
		if len(tail) <= b.Current && Cost(messages) <= limit {
			break
		}
	}
	if messages[1].Content == "" || len(messages[1].Content) > b.Current || Cost(messages) > limit {
		return nil, fmt.Errorf("essential prompt exceeds context budget")
	}
	remaining := limit - Cost(messages)
	var refs strings.Builder
	recent := take(in.Recent, "recent dialogue", b.Recent, &remaining, encode)
	slices.Reverse(recent)
	for _, line := range take(in.Memories, "recalled fact", b.Memories, &remaining, encode) {
		refs.WriteString(line)
	}
	for _, line := range take(in.Examples, "style example", b.Examples, &remaining, encode) {
		refs.WriteString(line)
	}
	for _, line := range recent {
		refs.WriteString(line)
	}
	messages[1].Content = refs.String() + messages[1].Content
	return messages, nil
}

func take(values []string, kind string, budget int, remaining *int, encode func(string, string) string) []string {
	var result []string
	for _, v := range values {
		room := min(budget, *remaining)
		if room < 80 {
			break
		}
		line := encode(kind, Cut(v, room-50))
		if len(line) > room {
			continue
		}
		result = append(result, line)
		*remaining -= len(line)
		budget -= len(line)
	}
	return result
}

func Words(text string) []string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var result []string
	seen := make(map[string]bool)
	for _, word := range words {
		if len(word) < 4 || len(word) > 60 || seen[word] || strings.Contains("|with|what|have|this|that|could|would|please|your|from|about|graag|deze|even|over|waar|kunnen|moeten|voor|niet|worden|", "|"+word+"|") {
			continue
		}
		result = append(result, word)
		seen[word] = true
		if len(result) == 16 {
			break
		}
	}
	return result
}
