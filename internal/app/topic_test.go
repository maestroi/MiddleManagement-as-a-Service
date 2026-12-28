package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"middlemanagement/internal/behavior"
	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
	"middlemanagement/internal/storage"
)

func TestValidatorContextStaysOnItsTopic(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Defaults()
	cfg.Personality.Empathy = 100
	cfg.Personality.FakeBusyness = 0
	cfg.Personality.Laziness = 0
	cfg.CARM.Frequency = 0
	var calls int
	provider := inference.Mock(func(_ context.Context, m []inference.Message) (string, error) {
		calls++
		if behavior.ValidatorTopic(m[1].Content) != (calls > 1) {
			t.Errorf("wrong validator context on inference call %d: %s", calls, m[1].Content)
		}
		return "Kun jij de validators checken?", nil
	})
	manager, err := New(cfg, db, provider, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AddInput(ctx, 1, 1, "Noor: De validatorstatus is in het dashboard te zien.", "project", "test", "nl"); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Iemand zin in pizza?", "Kun jij de validators checken?", "Is dat al opgelost?"} {
		r, err := manager.Handle(ctx, Input{Chat: 1, User: 1, Name: "Noor", Origin: "test", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		if behavior.ValidatorTopic(r.Text) != (i > 0) {
			t.Fatalf("off-topic reply for %q: %q", text, r.Text)
		}
	}
	r, err := manager.Handle(ctx, Input{Chat: 1, User: 1, Name: "Noor", Origin: "test", Text: "Rot op, kutbot"})
	if err != nil {
		t.Fatal(err)
	}
	if r.strategy != behavior.PushBack || calls != 3 || strings.Contains(r.Text, "Sorry") {
		t.Fatalf("expected a direct comeback: %+v, calls=%d", r, calls)
	}
}
