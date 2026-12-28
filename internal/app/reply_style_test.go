package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
	"middlemanagement/internal/storage"
)

func TestFilterReplyEmoji(t *testing.T) {
	for _, tc := range []struct {
		text, want string
		allowThumb bool
	}{
		{"Mooi 🥐! 🤔", "Mooi!", true},
		{"Goed 👍🏽 👍", "Goed 👍", true},
		{"🥐 🤔", "", false},
		{"De croissants blijven liggen.", "De croissants blijven liggen.", false},
	} {
		if got := filterReplyEmoji(tc.text, tc.allowThumb); got != tc.want {
			t.Errorf("%q: got %q; want %q", tc.text, got, tc.want)
		}
	}
}

func TestOldEmojiDoesNotCarryIntoAnotherTopic(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.AddOutput(ctx, -1, 1, "Die croissants zagen er goed uit 🥐", "SMALL_TALK", "generated:test", "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	mock := inference.Mock(func(_ context.Context, m []inference.Message) (string, error) {
		if strings.Contains(m[1].Content, "🥐") {
			t.Error("old assistant emoji reached inference")
		}
		return "De uitrol staat voor morgen 🥐.", nil
	})
	cfg := config.Defaults()
	cfg.Personality.FakeBusyness = 0
	cfg.Personality.Empathy = 100
	cfg.Personality.Laziness = 0
	manager, err := New(cfg, db, mock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := manager.Handle(ctx, Input{Chat: -1, User: 1, Name: "Engineer", Text: "Wanneer is de uitrol?", Group: true})
	if err != nil || r.Text != "De uitrol staat voor morgen." {
		t.Fatalf("unwanted emoji in reply: %q (%v)", r.Text, err)
	}
}
