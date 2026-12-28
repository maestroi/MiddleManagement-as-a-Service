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

func TestNamedGroupHandoff(t *testing.T) {
	for _, text := range []string{
		"Laat even Alex de uitrol doen.",
		"I'll ask Priya to cover it.",
		"Sander, kun jij dit oppakken?",
		"Ik zal Chloë vragen om te helpen.",
		"Zet @Spook erop.",
	} {
		if !hasNamedHandoff(text) {
			t.Errorf("missed named assignment: %q", text)
		}
	}
	for _, text := range []string{"Sorry, kun jij het overnemen?", "Kun jij het oppakken?", "Kan iemand hier helpen?"} {
		if hasNamedHandoff(text) {
			t.Errorf("blocked ordinary request: %q", text)
		}
	}
}

func TestGroupRemovesInventedAssignees(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock := inference.Mock(func(_ context.Context, messages []inference.Message) (string, error) {
		if !strings.Contains(messages[0].Content, "Never name or tag an assignee.") {
			t.Error("missing group instruction")
		}
		return "Vraag Alex om het overleg te organiseren.", nil
	})
	manager, err := New(config.Defaults(), db, mock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := manager.Handle(ctx, Input{Chat: -1, User: 3, Name: "Noor", Group: true, Command: "meeting", Text: "Kun jij iets plannen?"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Text, "Alex") || !strings.Contains(r.Text, "Kun jij") {
		t.Fatalf("did not hand work to the real sender: %q", r.Text)
	}
	r, err = manager.Scheduled(ctx, storage.Chat{ID: -1}, true, "Ask for a volunteer.", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Text, "Alex") || !strings.Contains(r.Text, "Kan iemand hier") {
		t.Fatalf("did not ask the group to volunteer: %q", r.Text)
	}
}
