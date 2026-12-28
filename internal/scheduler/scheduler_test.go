package scheduler

import (
	"middlemanagement/internal/config"
	"testing"
	"time"
)

func TestDue(t *testing.T) {
	cfg := config.Defaults().Scheduler
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	date := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, loc) }
	if len(Due(date(28, 11), 1, cfg)) != 0 {
		t.Fatal("scheduler defaults to enabled")
	}
	cfg.Enabled = true
	if jobs := Due(date(28, 11), 1, cfg); len(jobs) != 1 || jobs[0].FactKind != "project" {
		t.Fatalf("Monday jobs: %v", jobs)
	}
	if jobs := Due(date(25, 16), 1, cfg); len(jobs) != 1 || jobs[0].FactKind != "achievement" {
		t.Fatalf("Friday jobs: %v", jobs)
	}
	if len(Due(date(26, 11), 1, cfg)) != 0 || len(Due(date(28, 4), 1, cfg)) != 0 {
		t.Fatal("scheduled at weekend or during quiet hours")
	}
	cfg.QuietStart = 10
	cfg.QuietEnd = 13
	if len(Due(date(28, 11), 1, cfg)) != 0 {
		t.Fatal("ignored daytime quiet hours")
	}
}
