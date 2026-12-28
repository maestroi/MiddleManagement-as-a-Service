package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersistenceAndIsolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(ctx, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AddInput(ctx, -11, 42, "Ana finished validator zephyr", "achievement", "telegram:7", "en"))
	must(db.AddInput(ctx, -12, 42, "Aya owns zephyr blackbird", "project", "telegram:8", "en"))
	must(db.AddInput(ctx, -11, 40, "Another engineer owns the oracle", "project", "telegram:9", "en"))
	for i := range 15 {
		must(db.AddInput(ctx, -11, 42, fmt.Sprintf("later message %d", i), "general", "test", "en"))
	}
	must(db.AddOutput(ctx, -11, 42, "Can you take the lead?", "DELEGATE", "generated:telegram:7", "validator zephyr", []string{"delegated"}, false))
	must(db.Close())
	db, err = Open(ctx, path, 0)
	must(err)
	defer db.Close()
	hits, err := db.Retrieve(ctx, -11, []string{"zephyr"}, "", 10)
	must(err)
	if len(hits) == 0 || !strings.Contains(hits[0].Body, "zephyr") {
		t.Fatalf("unexpected hits: %+v", hits)
	}
	for _, m := range hits {
		if strings.Contains(m.Body, "blackbird") {
			t.Fatal("cross-chat recall")
		}
	}
	summary, err := db.Retrieve(ctx, -11, nil, "summary", 5)
	must(err)
	if len(summary) != 1 || !strings.Contains(summary[0].Body, "validator zephyr") {
		t.Fatalf("missing rollup: %+v", summary)
	}
	counts, err := db.Counts(ctx, -11)
	must(err)
	if counts["delegated"] != 1 {
		t.Fatalf("counts: %v", counts)
	}
	must(db.Forget(ctx, -11, 42))
	personal, err := db.Personal(ctx, -11, 42, 10)
	must(err)
	if len(personal) != 0 {
		t.Fatal("forgotten notes still exist")
	}
	hits, err = db.Retrieve(ctx, -11, []string{"zephyr"}, "", 10)
	must(err)
	for _, m := range hits {
		if strings.Contains(m.Body, "zephyr") {
			t.Fatal("forgotten notes found in search")
		}
	}
	personal, err = db.Personal(ctx, -11, 40, 10)
	must(err)
	if len(personal) == 0 {
		t.Fatal("forgot another person's notes")
	}
	hits, err = db.Retrieve(ctx, -12, []string{"zephyr"}, "", 10)
	must(err)
	if len(hits) == 0 {
		t.Fatal("forgot another chat")
	}
}
func TestScheduleClaimAndUpdateDeduplication(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	check := func(id int64, slot int, now time.Time, want bool) {
		t.Helper()
		ok, err := db.Claim(ctx, id, "2026-12-28", slot, 2, now, time.Hour)
		if err != nil || ok != want {
			t.Fatalf("claim=%v want=%v err=%v", ok, want, err)
		}
	}
	check(1, 0, now, false)
	if err = db.SetChat(ctx, Chat{ID: 1, Proactive: true}); err != nil {
		t.Fatal(err)
	}
	check(1, 0, now, true)
	check(1, 0, now.Add(2*time.Hour), false)
	check(1, 1, now, false)
	check(1, 1, now.Add(2*time.Hour), true)
	check(1, 2, now.Add(4*time.Hour), false)
	for _, want := range []bool{false, true} {
		seen, err := db.Seen(ctx, 123)
		if seen != want || err != nil {
			t.Fatalf("seen=%t want=%t err=%v", seen, want, err)
		}
	}
}

func TestRetentionPrunesLowImportanceOnly(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", 6)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := range 10 {
		if err := db.AddInput(ctx, -1, 1, fmt.Sprintf("chatter %d", i), "general", "test", "en"); err != nil {
			t.Fatal(err)
		}
	}
	// Importance 4 fact row must survive pruning.
	if err := db.AddInput(ctx, -1, 1, "Ana fixed the outage", "achievement", "test", "en"); err != nil {
		t.Fatal(err)
	}
	var total, low int
	if err := db.db.QueryRowContext(ctx, "SELECT count(*), count(*) FILTER (WHERE importance=1) FROM memories WHERE chat=-1").Scan(&total, &low); err != nil {
		t.Fatal(err)
	}
	if low > 6 {
		t.Fatalf("low-importance rows = %d, want at most 6 (total %d)", low, total)
	}
	hits, err := db.Retrieve(ctx, -1, []string{"outage"}, "", 5)
	if err != nil || len(hits) == 0 {
		t.Fatalf("important fact pruned: hits=%+v err=%v", hits, err)
	}
}

func TestLanguageLock(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SetChat(ctx, Chat{ID: 7, Language: "en", LanguageLocked: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddInput(ctx, 7, 1, "Hoi, wat is er aan de hand?", "general", "test", "nl"); err != nil {
		t.Fatal(err)
	}
	got, err := db.Chat(ctx, 7)
	if err != nil || got.Language != "en" || !got.LanguageLocked {
		t.Fatalf("language lock lost: %+v err=%v", got, err)
	}
}

func TestPromisesCarryAge(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.AddOutput(ctx, -3, 1, "I'll follow up on that.", "PROMISE_FOLLOW_UP", "generated:test", "the report", []string{"promised"}, false); err != nil {
		t.Fatal(err)
	}
	promises, err := db.Promises(ctx, -3)
	if err != nil || len(promises) != 1 || !strings.Contains(promises[0].Body, "follow up") || promises[0].At.IsZero() {
		t.Fatalf("promises = %+v, err=%v", promises, err)
	}
}
