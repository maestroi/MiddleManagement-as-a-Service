package context

import (
	"encoding/json"
	"middlemanagement/internal/config"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBudgetAndUTF8(t *testing.T) {
	cfg := config.Defaults()
	huge := strings.Repeat("🚨 \"x\" \\ ", 2000)
	values := []string{huge, huge, huge}
	messages, err := Build(cfg.Budget, cfg.Inference.MaxTokens, Input{System: "essential system", Direction: "essential cue", Current: "latest " + huge, Recent: values, Memories: values, Examples: values})
	if err != nil {
		t.Fatal(err)
	}
	if Cost(messages)+cfg.Budget.Reserve+cfg.Inference.MaxTokens > 8192 {
		t.Fatal("context overflow")
	}
	lines := strings.Split(strings.TrimSpace(messages[1].Content), "\n")
	for _, line := range lines {
		if !utf8.ValidString(line) || !json.Valid([]byte(line)) {
			t.Fatalf("invalid record %q", line)
		}
	}
	if !strings.Contains(lines[len(lines)-1], "latest") {
		t.Fatal("current message was dropped")
	}
}
