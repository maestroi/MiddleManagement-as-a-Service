package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"middlemanagement/internal/app"
	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
	"middlemanagement/internal/storage"
)

func TestWaitNotice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	type message struct {
		ChatID int64 `json:"chat_id"`
		Text   string
		Reply  struct {
			MessageID int64 `json:"message_id"`
		} `json:"reply_parameters"`
	}
	sent := make(chan message, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m message
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
		}
		sent <- m
		fmt.Fprint(w, `{"ok":true,"result":{}}`)
	}))
	defer server.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := New(config.Defaults(), nil, nil, log)
	b.base = server.URL + "/"

	if stop := b.startWaitNotice(ctx, 10, 20, time.Hour); stop() {
		t.Fatal("sent a notice after a fast reply")
	}
	stop := b.startWaitNotice(ctx, 10, 20, 0)
	select {
	case m := <-sent:
		if m.ChatID != 10 || m.Reply.MessageID != 20 || !slices.Contains(waitNotices, m.Text) {
			t.Errorf("unexpected notice: %+v", m)
		}
	case <-ctx.Done():
		t.Fatal("no notice sent for a slow reply")
	}
	if !stop() {
		t.Fatal("did not confirm the notice before the final reply")
	}
	select {
	case m := <-sent:
		t.Fatalf("unexpected second notice: %+v", m)
	default:
	}
}

func TestGroupRoutingAndAuthorization(t *testing.T) {
	cfg := config.Defaults()
	cfg.Telegram.AdminIDs = []int64{10}
	cfg.Telegram.UserIDs = []int64{9, 10}
	cfg.Telegram.ChatIDs = []int64{-5}
	b := Bot{cfg: cfg, user: User{ID: 99, Username: "ManagerBot"}}
	m := Message{From: &User{ID: 9}, Text: "General conversation"}
	m.Chat.Type = "supergroup"
	m.Chat.ID = -5
	u := Update{ID: 5, Message: &m}
	if _, ok := b.route(u); ok {
		t.Fatal("ambient participation enabled by default")
	}
	m.Text = "Hello @MANAGERBOT!"
	if _, ok := b.route(u); !ok {
		t.Fatal("missed direct mention")
	}
	m.Text = "Hello @ManagerBotOther"
	if _, ok := b.route(u); ok {
		t.Fatal("accepted a different username")
	}
	m.Text = "/pause@otherbot"
	if _, ok := b.route(u); ok {
		t.Fatal("accepted a command directed elsewhere")
	}
	m.Text = "/pause@managerbot"
	if w, ok := b.route(u); !ok || w.input.Admin {
		t.Fatal("ordinary user gained admin rights")
	}
	m.From.ID = 10
	if w, ok := b.route(u); !ok || !w.input.Admin {
		t.Fatal("admin allowlist not applied")
	}
	m.Text = "A follow-up"
	m.Reply = &Message{From: &User{ID: 99}, Text: "Ik zit in overleg."}
	if w, ok := b.route(u); !ok || w.input.ReplyText != m.Reply.Text {
		t.Fatal("missed direct reply or its context")
	}
	m.Chat.ID = -6
	if _, ok := b.route(u); ok {
		t.Fatal("ignored chat allowlist")
	}
}

func TestFullAmbientModeAnswersConsecutiveGroupMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sent := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, `{"ok":true,"result":{}}`)
		sent <- struct{}{}
	}))
	defer server.Close()
	cfg := config.Defaults()
	cfg.Telegram.AmbientPercent = 100
	cfg.Response = config.Response{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	provider := inference.Mock(func(context.Context, []inference.Message) (string, error) {
		return "Goed om te horen.", nil
	})
	manager, err := app.New(cfg, db, provider, log)
	if err != nil {
		t.Fatal(err)
	}
	b := New(cfg, db, manager, log)
	b.base = server.URL + "/"
	queue := make(chan work, 2)
	for id := int64(1); id <= 2; id++ {
		m := &Message{ID: id, From: &User{ID: id}, Text: "De migratie is gelukt."}
		m.Chat.ID, m.Chat.Type = -50, "supergroup"
		w, ok := b.route(Update{ID: id, Message: m})
		if !ok || !w.ambient {
			t.Fatalf("ordinary group message %d was not routed", id)
		}
		queue <- w
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.worker(ctx, -50, queue)
	}()
	defer func() { cancel(); <-done }()
	for i := range 2 {
		select {
		case <-sent:
		case <-ctx.Done():
			t.Fatalf("reply %d was suppressed", i+1)
		}
	}
}

func TestLongPollCoalescesAndPersistsOneReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var polled atomic.Int32
	sent := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/getMe":
			fmt.Fprint(w, `{"ok":true,"result":{"id":99,"username":"ManagerBot"}}`)
		case "/getWebhookInfo":
			fmt.Fprint(w, `{"ok":true,"result":{"url":""}}`)
		case "/getUpdates":
			_, _ = io.Copy(io.Discard, r.Body)
			if polled.Add(1) > 1 {
				select {
				case <-r.Context().Done():
				case <-time.After(time.Second):
					fmt.Fprint(w, `{"ok":true,"result":[]}`)
				}
				return
			}
			fmt.Fprint(w, `{"ok":true,"result":[
    {"update_id":100,"message":{"message_id":1,"from":{"id":50,"first_name":"Sam"},"chat":{"id":50,"type":"private"},"text":"The cluster is down"}},
    {"update_id":100,"message":{"message_id":1,"from":{"id":50,"first_name":"Sam"},"chat":{"id":50,"type":"private"},"text":"The cluster is down"}},
    {"update_id":101,"message":{"message_id":2,"from":{"id":50,"first_name":"Sam"},"chat":{"id":50,"type":"private"},"text":"The storage alerts started first"}}
   ]}`)
		case "/sendChatAction":
			_, _ = io.Copy(io.Discard, r.Body)
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		case "/sendMessage":
			var payload struct{ Text string }
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			sent <- payload.Text
			fmt.Fprint(w, `{"ok":true,"result":{}}`)
		default:
			t.Errorf("unexpected Telegram request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Defaults()
	cfg.Response = config.Response{CoalesceMS: 100}
	cfg.Personality.FakeBusyness = 0
	cfg.CARM.Frequency = 0
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager, err := app.New(cfg, db, inference.Mock(func(_ context.Context, m []inference.Message) (string, error) {
		content := m[1].Content
		if strings.Count(content, "The cluster is down") != 1 || !strings.Contains(content, "The storage alerts started first") {
			t.Errorf("coalescing failed: %s", content)
		}
		return "Can you take the lead?", nil
	}), log)
	if err != nil {
		t.Fatal(err)
	}
	b := New(cfg, db, manager, log)
	b.base = server.URL + "/"
	done := make(chan error, 1)
	go func() { done <- b.Run(ctx) }()
	select {
	case got := <-sent:
		if got != "Can you take the lead?" {
			t.Errorf("sent %q", got)
		}
	case <-ctx.Done():
		t.Error("no reply generated")
	}
	// Wait for the worker to commit the successful send before shutting down.
	for ctx.Err() == nil {
		counts, err := db.Counts(ctx, 50)
		if err != nil {
			t.Error(err)
			break
		}
		if counts["delegated"] == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err = <-done; err != nil && !strings.Contains(err.Error(), "transport") {
		t.Fatal(err)
	}
	if len(sent) != 0 {
		t.Fatal("duplicate response")
	}
}
