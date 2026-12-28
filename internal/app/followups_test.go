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

func TestLimitFollowUps(t *testing.T) {
	for _, tc := range []struct {
		text, want        string
		question, checkIn bool
	}{
		{"Ik snap het. Kun jij checken of de agenda vrij is voor een check-in?", "Ik snap het.", false, false},
		{"Kun jij dit oppakken? Kun jij een check-in regelen?", "", false, false},
		{"Goed. Welke release gaat vanavond live? En wie neemt het over?", "Goed. Welke release gaat vanavond live?", true, false},
		{"Korte check-in.\n15.00 uur. Past dat?", "Korte check-in.\n15.00 uur. Past dat?", true, true},
		{"Rustige week.\nDe uitrol is gelukt.", "Rustige week.\nDe uitrol is gelukt.", false, false},
	} {
		if got := limitFollowUps(tc.text, tc.question, tc.checkIn); got != tc.want {
			t.Errorf("%q: got %q; want %q", tc.text, got, tc.want)
		}
	}
}

func TestShortGroupMessagesDoNotCreateWork(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock := inference.Mock(func(context.Context, []inference.Message) (string, error) {
		t.Fatal("short group acknowledgement or clarification was sent to inference")
		return "", nil
	})
	manager, err := New(config.Defaults(), db, mock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Ik ook", "Wat afhandelen?", "Ja wat gabber?"} {
		r, err := manager.Handle(ctx, Input{Chat: -1, User: int64(i + 1), Name: "Engineer", Group: true, Ambient: true, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		if r.Text == "" || strings.Contains(r.Text, "?") || checkInLanguage.MatchString(r.Text) {
			t.Errorf("group follow-up %q created another question or check-in: %q", text, r.Text)
		}
	}
}

func TestFollowUpDoesNotLoopThroughEmailExcuse(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock := inference.Mock(func(context.Context, []inference.Message) (string, error) {
		t.Fatal("repairing a vague excuse should not call inference")
		return "", nil
	})
	manager, err := New(config.Defaults(), db, mock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	const excuse = "Zou kunnen, maar ik moet eerst even mijn e-mails inhalen."
	err = db.AddOutput(ctx, -1, 1, excuse, "FAKE_BUSY", "generated:test", "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Waar heb je het over", "Met wat dan", "Met wat dan ?"} {
		in := Input{Chat: -1, User: 1, Name: "Engineer", Group: true, Ambient: true, Text: text}
		r, err := manager.Handle(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && !strings.Contains(r.Text, "inbox") {
			t.Fatalf("missed reference to the previous excuse: %q", r.Text)
		}
		if i > 0 && strings.Contains(r.Text, "inbox") || strings.Contains(r.Text, "?") {
			t.Fatalf("reopened the same loop: %q", r.Text)
		}
		if err := manager.Delivered(ctx, in, r); err != nil {
			t.Fatal(err)
		}
	}
	r, err := manager.Handle(ctx, Input{Chat: -1, User: 2, Name: "Engineer", Group: true, Text: "Met wat dan?", ReplyText: excuse})
	if err != nil || !strings.Contains(r.Text, "inbox") {
		t.Fatalf("missed the explicitly quoted bot message: %q (%v)", r.Text, err)
	}
	r, err = manager.Handle(ctx, Input{Chat: -1, User: 1, Group: true, Text: "Jaja klaar met al je check ins"})
	if err != nil || r.Text != "Prima. Dan laten we het hierbij." {
		t.Fatalf("did not drop the check-in when asked: %q (%v)", r.Text, err)
	}
}
