package scheduler

import (
	"context"
	"fmt"
	"hash/fnv"
	"log/slog"
	"time"

	"middlemanagement/internal/config"
	"middlemanagement/internal/storage"
)

type Job struct {
	Chat                int64
	Day                 string
	Slot                int
	Direction, FactKind string
}

func Due(now time.Time, chat int64, cfg config.Scheduler) []Job {
	if !cfg.Enabled || now.Weekday() == time.Saturday || now.Weekday() == time.Sunday {
		return nil
	}
	hour := now.Hour()
	quiet := false
	switch {
	case cfg.QuietStart < cfg.QuietEnd:
		quiet = hour >= cfg.QuietStart && hour < cfg.QuietEnd
	case cfg.QuietStart > cfg.QuietEnd:
		quiet = hour >= cfg.QuietStart || hour < cfg.QuietEnd
	}
	if quiet {
		return nil
	}
	day := now.Format("2006-01-02")
	h := fnv.New32a()
	fmt.Fprintf(h, "%d/%s", chat, day)
	offset := int(h.Sum32() % 100)
	minute := hour*60 + now.Minute()
	job := Job{Chat: chat, Day: day}
	start, end := 9*60, 12*60
	switch now.Weekday() {
	case time.Monday:
		job.Direction = "Ask the team for their top priorities this week and any blockers. Keep it casual."
		job.FactKind = "project"
	case time.Tuesday:
		job.Direction = "Ask for a quick update about a previously delegated task if one is in the notes. Otherwise ask what is still in flight, without inventing a task."
		job.FactKind = "delegated"
	case time.Wednesday:
		job.Direction = "Announce that CARM is taking longer than expected, with an unspecified milestone approaching."
		job.FactKind = "carm"
	case time.Thursday:
		job.Direction = "Ask if things are still on track, referencing a project from notes if available. Avoid offering to help."
		job.FactKind = "project"
	case time.Friday:
		start, end = 14*60, 17*60
		job.Direction = "Write a short management update based on actual reported achievements and imply you helped set the direction. If none are available, ask for highlights."
		job.FactKind = "achievement"
	}
	var result []Job
	if minute >= start+offset && minute < end {
		result = append(result, job)
	}
	if cfg.DailyLimit > 1 && minute >= 15*60+offset && minute < 18*60 {
		job.Slot = 1
		directions := []string{
			"Ask whether somebody can cover an unspecified meeting. Avoid inventing its time or attendees.",
			"Ask someone to organize a short alignment meeting about a project in the notes, if available.",
			"Request a link to existing documentation about work in the notes. Keep the request brief.",
			"Mention that you are extremely busy and promise vaguely to follow up on a conversation from the notes.",
			"Request an update on a task from the notes, even if it is already done. If there are no notes, ask for a progress update.",
		}
		job.Direction = directions[offset%len(directions)]
		job.FactKind = []string{"", "project", "project", "promise", "delegated"}[offset%len(directions)]
		result = append(result, job)
	}
	return result
}

func Run(ctx context.Context, cfg config.Scheduler, db *storage.Store, log *slog.Logger, enqueue func(Job)) {
	if !cfg.Enabled {
		return
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		log.Error("scheduler timezone", "error", err)
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		chats, err := db.Active(ctx)
		if err != nil && ctx.Err() == nil {
			log.Warn("scheduler chat lookup failed", "error", err)
		}
		for _, chat := range chats {
			for _, job := range Due(time.Now().In(loc), chat.ID, cfg) {
				enqueue(job)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
