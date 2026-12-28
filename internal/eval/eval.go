// Package eval runs end-to-end scenarios against a Manager and checks
// reply invariants (language, length, forbidden content) that unit tests
// of the routing logic cannot.
package eval

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"

	"middlemanagement/internal/app"
	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
	"middlemanagement/internal/storage"
)

type Scenario struct {
	Lang    string
	Input   string
	Forbid  []string
	Require []string
}

// ParseTSV reads lines of: lang \t input \t forbid1;forbid2 \t require1;require2
// Trailing tab-separated fields are optional.
func ParseTSV(data string) ([]Scenario, error) {
	var out []Scenario
	for i, line := range strings.Split(strings.TrimSpace(data), "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			return nil, fmt.Errorf("invalid scenario on line %d", i+1)
		}
		s := Scenario{Lang: fields[0], Input: fields[1]}
		if len(fields) > 2 {
			s.Forbid = splitList(fields[2])
		}
		if len(fields) > 3 {
			s.Require = splitList(fields[3])
		}
		out = append(out, s)
	}
	return out, nil
}

func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ";") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

var sentenceEnd = regexp.MustCompile(`[.!?]+`)

// Check returns invariant violations for one reply. It never calls the model.
func Check(s Scenario, reply string) []string {
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return []string{"empty reply"}
	}
	var problems []string
	if n := len(sentenceEnd.FindAllString(reply, -1)); n > 3 {
		problems = append(problems, fmt.Sprintf("%d sentences, want at most 3", n))
	}
	if s.Lang != "" {
		if clear, ok := app.LanguageClear(reply); ok && clear != s.Lang {
			problems = append(problems, fmt.Sprintf("reply language %s, want %s", clear, s.Lang))
		}
	}
	lower := strings.ToLower(reply)
	for _, f := range s.Forbid {
		if strings.Contains(lower, strings.ToLower(f)) {
			problems = append(problems, "contains forbidden text: "+f)
		}
	}
	for _, r := range s.Require {
		if !strings.Contains(lower, strings.ToLower(r)) {
			problems = append(problems, "missing required text: "+r)
		}
	}
	if strings.Contains(strings.ToLower(s.Input), "carm") &&
		regexp.MustCompile(`(?i)\bcarm\s+(?:stands for|is|means)\b`).MatchString(reply) {
		problems = append(problems, "defines CARM")
	}
	return problems
}

type Result struct {
	Scenario Scenario
	Reply    string
	Problems []string
}

// Run executes every scenario through a fresh in-memory Manager.
func Run(ctx context.Context, cfg config.Config, provider inference.Provider, scenarios []Scenario) ([]Result, error) {
	db, err := storage.Open(ctx, ":memory:", 0)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	manager, err := app.New(cfg, db, provider, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		return nil, err
	}
	var results []Result
	for i, s := range scenarios {
		// Isolated chat per scenario: no history or prior language bleeds in.
		r, err := manager.Handle(ctx, app.Input{Chat: int64(1000 + i), User: 1, Name: "Engineer", Text: s.Input, Origin: "eval"})
		if err != nil {
			return nil, fmt.Errorf("scenario %d: %w", i+1, err)
		}
		results = append(results, Result{Scenario: s, Reply: r.Text, Problems: Check(s, r.Text)})
	}
	return results, nil
}
