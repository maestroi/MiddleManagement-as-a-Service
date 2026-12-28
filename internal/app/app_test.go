package app

import (
	"context"
	"io"
	"log/slog"
	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
	"middlemanagement/internal/storage"
	"strings"
	"testing"

	"middlemanagement/internal/behavior"
)

func TestShortDutchQuestionAfterEnglish(t *testing.T) {
	if got := Language("Wat is CARM precies?", "en"); got != "nl" {
		t.Fatalf("language = %s, want nl", got)
	}
}

func TestDefaultConversationLanguage(t *testing.T) {
	tests := []struct{ text, previous, want string }{
		{"", "", "nl"},
		{"CARM?", "", "nl"},
		{"Can you check this?", "", "en"},
		{"", "en", "en"},
		{"Kun jij dit even nakijken?", "en", "nl"},
	}
	for _, tt := range tests {
		if got := Language(tt.text, tt.previous); got != tt.want {
			t.Errorf("Language(%q, %q) = %q, want %q", tt.text, tt.previous, got, tt.want)
		}
	}
}

func TestBriefReplies(t *testing.T) {
	busy := briefReply(behavior.Busy, "nl")
	if !strings.Contains(strings.ToLower(busy), "sorry") {
		t.Fatalf("busy reply = %q", busy)
	}
	ignored := briefReply(behavior.Ignore, "nl")
	if ignored != "Gezien 👍" && ignored != "Dank voor het seintje." && ignored != "👍" {
		t.Fatalf("non-answer = %q", ignored)
	}
	if got := briefReply(behavior.Pretend, "nl"); got != "" {
		t.Fatalf("unexpected short reply for another strategy: %q", got)
	}
}

func TestSoftenStakeholderTerms(t *testing.T) {
	reply := "Stakeholders can wait. A stakeholder update is due tomorrow."
	if got := softenStakeholderTerms("Did the rollout finish?", reply); got != "Teams involved can wait. A team update is due tomorrow." {
		t.Fatalf("unexpected wording: %q", got)
	}
	if got := softenStakeholderTerms("Did you tell the stakeholders?", reply); got != reply {
		t.Fatalf("changed a term the employee used: %q", got)
	}
}

func TestCommandsAuthorizationAndContextRetry(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Defaults()
	cfg.CARM.Frequency = 0
	cfg.Personality.FakeBusyness = 0
	var calls int
	provider := inference.Mock(func(_ context.Context, m []inference.Message) (string, error) {
		calls++
		if !strings.Contains(m[0].Content, "Reply in Dutch.") {
			t.Fatal("incorrect reply language")
		}
		if strings.Contains(m[1].Content, "classified-blackbird") {
			t.Fatal("cross-chat content in inference")
		}
		if calls == 1 {
			return "", inference.ErrContext
		}
		if strings.Contains(m[1].Content, "style example") {
			t.Fatal("retry kept examples")
		}
		return "Kun jij het oppakken?", nil
	})
	manager, err := New(cfg, db, provider, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	handle := func(in Input) Reply {
		t.Helper()
		r, err := manager.Handle(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if err = db.AddInput(ctx, -99, 1, "classified-blackbird", "achievement", "test", "en"); err != nil {
		t.Fatal(err)
	}
	in := Input{Chat: -1, User: 1, Name: "Noor", Origin: "test", Command: "pause"}
	if r := handle(in); !strings.Contains(r.Text, "botbeheerder") {
		t.Fatalf("unexpected authorization result: %v", r)
	}
	in.Admin = true
	in.Command = "schedule"
	in.Text = "ON"
	if r := handle(in); !strings.Contains(r.Text, "uitgeschakeld") {
		t.Fatalf("scheduler bypass: %v", r)
	}
	in.Command = ""
	in.Text = "Productie ligt plat, kun je helpen?"
	r := handle(in)
	if calls != 2 || r.Text != "Kun jij het oppakken?" {
		t.Fatalf("reply=%q calls=%d", r.Text, calls)
	}
	if err = manager.Delivered(ctx, in, r); err != nil {
		t.Fatal(err)
	}
	in.Text = ""
	in.Command = "kpi"
	if r = handle(in); !strings.Contains(r.Text, "Taken gedelegeerd: 1") {
		t.Fatalf("KPI: %v", r)
	}
	in.Command = "reset"
	r = handle(in)
	code := r.Text[strings.LastIndex(r.Text, " ")+1:]
	in.User = 2
	in.Text = code
	if r = handle(in); strings.Contains(r.Text, "instellingen gewist") {
		t.Fatal("other administrator used confirmation")
	}
	in.User = 1
	if r = handle(in); !strings.Contains(r.Text, "instellingen gewist") {
		t.Fatalf("reset did not confirm: %v", r)
	}
}

func TestLangCommandLocksLanguage(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Defaults()
	manager, err := New(cfg, db, inference.Mock(func(context.Context, []inference.Message) (string, error) {
		return "Can you take the lead?", nil
	}), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	in := Input{Chat: 5, User: 1, Name: "Noor", Origin: "test", Command: "lang", Text: "en"}
	r, err := manager.Handle(ctx, in)
	if err != nil || !strings.Contains(r.Text, "English") {
		t.Fatalf("lang reply = %+v err=%v", r, err)
	}
	if got, err := db.Chat(ctx, 5); err != nil || got.Language != "en" || !got.LanguageLocked {
		t.Fatalf("chat language = %+v err=%v", got, err)
	}
	// A Dutch message must not override the locked language.
	in.Command, in.Text = "", "Hoi, wat is er aan de hand?"
	if _, err := manager.Handle(ctx, in); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Chat(ctx, 5); got.Language != "en" {
		t.Fatalf("locked language changed to %q", got.Language)
	}
	if r, err := manager.Handle(ctx, Input{Chat: 5, User: 1, Command: "lang", Text: "fr"}); err != nil || !strings.Contains(r.Text, "/lang en") {
		t.Fatalf("invalid lang = %+v err=%v", r, err)
	}
}

func TestNewCommandsWithoutNotes(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manager, err := New(config.Defaults(), db, inference.Mock(func(context.Context, []inference.Message) (string, error) {
		return "Oké.", nil
	}), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"1on1", "praise"} {
		r, err := manager.Handle(ctx, Input{Chat: 6, User: 1, Name: "Noor", Origin: "test", Command: cmd})
		if err != nil || !strings.Contains(r.Text, "te weinig in mijn notities") {
			t.Fatalf("%s without notes = %+v err=%v", cmd, r, err)
		}
	}
	// /retro has no notes requirement and reaches the model.
	r, err := manager.Handle(ctx, Input{Chat: 6, User: 1, Name: "Noor", Origin: "test", Command: "retro"})
	if err != nil || r.Text != "Oké." {
		t.Fatalf("retro = %+v err=%v", r, err)
	}
}
