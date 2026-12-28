package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"middlemanagement/internal/app"
	"middlemanagement/internal/config"
	"middlemanagement/internal/scheduler"
	"middlemanagement/internal/storage"
)

type User struct {
	ID        int64
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string
	IsBot     bool `json:"is_bot"`
}
type Message struct {
	ID   int64 `json:"message_id"`
	Text string
	From *User
	Chat struct {
		ID   int64
		Type string
	}
	Reply *Message `json:"reply_to_message"`
}
type Update struct {
	ID      int64 `json:"update_id"`
	Message *Message
}
type work struct {
	input     app.Input
	messageID int64
	ambient   bool
	job       *scheduler.Job
}
type Bot struct {
	cfg     config.Config
	db      *storage.Store
	manager *app.Manager
	log     *slog.Logger
	client  *http.Client
	base    string
	user    User
	zone    *time.Location
	mu      sync.Mutex
	workers map[int64]chan work
	wg      sync.WaitGroup
}

func New(cfg config.Config, db *storage.Store, manager *app.Manager, log *slog.Logger) *Bot {
	zone, _ := time.LoadLocation(cfg.Scheduler.Timezone)
	return &Bot{cfg: cfg, db: db, manager: manager, log: log, zone: zone, client: &http.Client{
		Timeout:       40 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, base: "https://api.telegram.org/bot" + cfg.Telegram.Token + "/", workers: make(map[int64]chan work)}
}

func (b *Bot) call(ctx context.Context, method string, request, response any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+method, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid Telegram request for %s", method)
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("Telegram %s transport error", method)
	}
	defer r.Body.Close()
	var envelope struct {
		OK        bool
		Result    json.RawMessage
		ErrorCode int `json:"error_code"`
	}
	if err = json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("Telegram %s invalid response (HTTP %d)", method, r.StatusCode)
	}
	if !envelope.OK || r.StatusCode != 200 {
		return fmt.Errorf("Telegram %s rejected (HTTP %d, API %d)", method, r.StatusCode, envelope.ErrorCode)
	}
	if response == nil {
		return nil
	}
	return json.Unmarshal(envelope.Result, response)
}

func (b *Bot) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); b.wg.Wait() }()
	if err := b.call(ctx, "getMe", struct{}{}, &b.user); err != nil {
		return err
	}
	var webhook struct{ URL string }
	if err := b.call(ctx, "getWebhookInfo", struct{}{}, &webhook); err != nil {
		return err
	}
	if webhook.URL != "" {
		return fmt.Errorf("Telegram webhook is active; remove it before using long polling")
	}
	b.log.Info("telegram polling started", "username", b.user.Username)
	b.wg.Go(func() {
		scheduler.Run(ctx, b.cfg.Scheduler, b.db, b.log, func(j scheduler.Job) {
			if len(b.cfg.Telegram.ChatIDs) > 0 && !slices.Contains(b.cfg.Telegram.ChatIDs, j.Chat) {
				return
			}
			b.enqueue(ctx, work{input: app.Input{Chat: j.Chat, Origin: "schedule"}, job: &j})
		})
	})
	var offset int64
	lastUpdate := time.Now()
	for ctx.Err() == nil {
		if time.Since(lastUpdate) > 6*24*time.Hour {
			offset = 0
		}
		var updates []Update
		err := b.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"message"}}, &updates)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			b.log.Warn("telegram poll failed", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(4 * time.Second):
			}
			continue
		}
		for _, u := range updates {
			lastUpdate = time.Now()
			w, ok := b.route(u)
			if ok {
				seen, err := b.db.Seen(ctx, u.ID)
				if err != nil {
					if ctx.Err() == nil {
						b.log.Warn("could not reserve telegram update", "error", err)
					}
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
					break
				}
				if !seen {
					b.enqueue(ctx, w)
				}
			}
			offset = u.ID + 1
		}
	}
	return nil
}

func (b *Bot) route(u Update) (work, bool) {
	m := u.Message
	if m == nil || m.From == nil || m.From.IsBot || strings.TrimSpace(m.Text) == "" {
		return work{}, false
	}
	group := m.Chat.Type == "group" || m.Chat.Type == "supergroup"
	if !group && m.Chat.Type != "private" {
		return work{}, false
	}
	cfg := b.cfg.Telegram
	if len(cfg.ChatIDs) > 0 && !slices.Contains(cfg.ChatIDs, m.Chat.ID) ||
		len(cfg.UserIDs) > 0 && !slices.Contains(cfg.UserIDs, m.From.ID) {
		return work{}, false
	}
	cmd, target, args := app.ParseCommand(m.Text)
	if strings.HasPrefix(strings.TrimSpace(m.Text), "/") && (!app.Supported(cmd) || target != "" && target != strings.ToLower(b.user.Username)) {
		return work{}, false
	}
	text := m.Text
	if cmd != "" {
		text = args
	}
	replyToBot := m.Reply != nil && m.Reply.From != nil && m.Reply.From.ID == b.user.ID
	mention := false
	if group && cmd == "" && b.user.Username != "" {
		for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '@') }) {
			if strings.EqualFold(word, "@"+b.user.Username) {
				mention = true
				break
			}
		}
	}
	ambient := group && cmd == "" && !replyToBot && !mention
	if ambient && (cfg.AmbientPercent == 0 || rand.IntN(100) >= cfg.AmbientPercent) {
		return work{}, false
	}
	name := strings.TrimSpace(m.From.FirstName + " " + m.From.LastName)
	if name == "" {
		name = m.From.Username
	}
	if name == "" {
		name = "Engineer"
	}
	var replyText string
	if replyToBot {
		replyText = m.Reply.Text
	}
	return work{messageID: m.ID, ambient: ambient, input: app.Input{Chat: m.Chat.ID, User: m.From.ID, Name: name, Text: text, Command: cmd, ReplyText: replyText, Admin: slices.Contains(cfg.AdminIDs, m.From.ID), Group: group, Ambient: ambient, Origin: "telegram:" + strconv.FormatInt(u.ID, 10)}}, true
}

func (b *Bot) enqueue(ctx context.Context, w work) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	queue := b.workers[w.input.Chat]
	if queue == nil {
		if len(b.workers) >= 256 {
			b.log.Warn("telegram chat worker capacity reached")
			return
		}
		queue = make(chan work, 32)
		b.workers[w.input.Chat] = queue
		b.wg.Go(func() { b.worker(ctx, w.input.Chat, queue) })
	}
	select {
	case queue <- w:
	default:
		b.log.Warn("telegram chat queue full")
	}
}

func (b *Bot) worker(ctx context.Context, chat int64, queue chan work) {
	var pending *work
	var lastUser = make(map[int64]time.Time)
	var lastAmbient time.Time
	var lastWaitNotice time.Time
	idle := time.NewTimer(10 * time.Minute)
	defer idle.Stop()
	for ctx.Err() == nil {
		var w work
		if pending != nil {
			w = *pending
			pending = nil
		} else {
			idle.Reset(10 * time.Minute)
			select {
			case <-ctx.Done():
				return
			case <-idle.C:
				b.mu.Lock()
				if len(queue) == 0 {
					delete(b.workers, chat)
					b.mu.Unlock()
					return
				}
				b.mu.Unlock()
				continue
			case w = <-queue:
			}
		}
		if w.job != nil {
			b.runJob(ctx, *w.job)
			continue
		}
		in := w.input
		now := time.Now()
		for id, at := range lastUser {
			if now.Sub(at) > time.Hour {
				delete(lastUser, id)
			}
		}
		if w.ambient && b.cfg.Telegram.AmbientPercent < 100 && now.Sub(lastAmbient) < 10*time.Minute {
			continue
		}
		if in.Command == "" {
			state, err := b.db.Chat(ctx, in.Chat)
			if err != nil {
				b.log.Warn("telegram chat lookup failed", "error", err)
				continue
			}
			if state.Paused {
				continue
			}
			// One per-chat worker sleeps outside the inference client. Capture same-author
			// follow-ups in arrival order, without sliding the maximum waiting deadline.
			delay := max(b.manager.Delay(in.Text), time.Duration(b.cfg.Response.CoalesceMS)*time.Millisecond)
			timer := time.NewTimer(delay)
			timerFired := false
		batch:
			for count := 1; count < 5; {
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					timerFired = true
					break batch
				case next := <-queue:
					if next.job != nil || next.input.Command != "" || next.input.User != in.User || next.ambient != w.ambient || next.input.ReplyText != in.ReplyText || len(in.Text)+len(next.input.Text) > 3000 {
						pending = &next
						break batch
					}
					in.Text += "\n" + next.input.Text
					in.Origin += "," + next.input.Origin
					w.messageID = next.messageID
					count++
				}
			}
			if !timerFired {
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					return
				}
			}
		}
		if !in.Admin && in.Command != "forgetme" && now.Sub(lastUser[in.User]) < time.Duration(b.cfg.Telegram.RateSeconds)*time.Second {
			continue
		}
		lastUser[in.User] = now
		if w.ambient {
			lastAmbient = now
		}
		var stopNotice func() bool
		if in.Command == "" && !w.ambient && time.Since(lastWaitNotice) >= 5*time.Minute &&
			rand.IntN(100) < b.cfg.Telegram.WaitNoticePercent {
			stopNotice = b.startWaitNotice(ctx, in.Chat, w.messageID, 4*time.Second)
		}
		// Ambient replies stay silent; typing only signals a direct reply.
		stopTyping := func() {}
		if !w.ambient {
			stopTyping = b.startTyping(ctx, in.Chat)
		}
		reply, err := b.manager.Handle(ctx, in)
		stopTyping()
		if stopNotice != nil && stopNotice() {
			lastWaitNotice = time.Now()
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			b.log.Warn("manager request failed", "error", err)
			reply = app.Reply{Text: app.Local(app.Language(in.Text, ""), "I'm having trouble pulling up my notes. Can you try again shortly?", "Ik kan mijn notities even niet vinden. Kun je het zo nog eens proberen?")}
		}
		b.send(ctx, in, w.messageID, reply)
	}
}

var waitNotices = []string{
	"brb, koffie halen ☕",
	"Even plassen, zo terug.",
	"Momentje, m'n koffie is op.",
	"Zo terug, even naar de wc.",
	"Even een bakkie halen.",
}

func (b *Bot) startWaitNotice(ctx context.Context, chat, replyTo int64, delay time.Duration) func() bool {
	done := make(chan bool, 1)
	timer := time.AfterFunc(delay, func() {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		done <- b.sendText(sendCtx, chat, replyTo, waitNotices[rand.IntN(len(waitNotices))])
	})
	return func() bool {
		if timer.Stop() {
			return false
		}
		// If it has begun sending, let it finish before sending the real reply.
		return <-done
	}
}

// startTyping shows a typing indicator now and every four seconds until the
// returned stop function is called. Failures are ignored: it is cosmetic.
func (b *Bot) startTyping(ctx context.Context, chat int64) func() {
	send := func() {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = b.call(sendCtx, "sendChatAction", map[string]any{"chat_id": chat, "action": "typing"}, nil)
	}
	send()
	done := make(chan struct{})
	var once sync.Once
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				send()
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

func (b *Bot) runJob(ctx context.Context, job scheduler.Job) {
	now := time.Now().In(b.zone)
	if !slices.ContainsFunc(scheduler.Due(now, job.Chat, b.cfg.Scheduler), func(current scheduler.Job) bool { return current.Day == job.Day && current.Slot == job.Slot }) {
		return
	}
	chat, err := b.db.Chat(ctx, job.Chat)
	if err != nil || chat.Paused || !chat.Proactive {
		return
	}
	cfg := b.cfg.Scheduler
	claimed, err := b.db.Claim(ctx, job.Chat, job.Day, job.Slot, cfg.DailyLimit, now, time.Duration(cfg.CooldownMinutes)*time.Minute)
	if err != nil {
		b.log.Warn("schedule claim failed", "error", err)
		return
	}
	if !claimed {
		return
	}
	reply, err := b.manager.Scheduled(ctx, chat, chat.ID < 0, job.Direction, job.FactKind)
	if err != nil {
		if ctx.Err() == nil {
			b.log.Warn("scheduled reply failed", "error", err)
		}
		return
	}
	b.send(ctx, app.Input{Chat: chat.ID, Origin: "schedule"}, 0, reply)
}
func (b *Bot) send(ctx context.Context, in app.Input, replyTo int64, reply app.Reply) {
	if !b.sendText(ctx, in.Chat, replyTo, reply.Text) {
		return
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := b.manager.Delivered(save, in, reply); err != nil {
		b.log.Warn("reply persistence failed", "error", err)
	}
}

func (b *Bot) sendText(ctx context.Context, chat, replyTo int64, text string) bool {
	if text == "" || ctx.Err() != nil {
		return false
	}
	data := map[string]any{"chat_id": chat, "text": text}
	if replyTo != 0 {
		data["reply_parameters"] = map[string]any{"message_id": replyTo, "allow_sending_without_reply": chat > 0}
	}
	if err := b.call(ctx, "sendMessage", data, nil); err != nil {
		if ctx.Err() == nil {
			b.log.Warn("telegram send failed", "error", err)
		}
		return false
	}
	return true
}
