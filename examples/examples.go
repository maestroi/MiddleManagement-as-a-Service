package examples

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"

	"middlemanagement/internal/behavior"
	promptctx "middlemanagement/internal/context"
)

//go:embed dialogues.tsv
var data string

type Example struct{ Language, Situation, Employee, Manager string }

func Load() ([]Example, error) {
	var out []Example
	for i, line := range strings.Split(strings.TrimSpace(data), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			return nil, fmt.Errorf("invalid example on line %d", i+1)
		}
		out = append(out, Example{fields[0], fields[1], fields[2], fields[3]})
	}
	return out, nil
}
func Select(all []Example, text, language, situation string, allowCARM bool) []string {
	type hit struct {
		score   int
		example Example
	}
	words := promptctx.Words(text)
	onValidators := behavior.ValidatorTopic(text)
	var hits []hit
	for _, ex := range all {
		if ex.Language != language || (!allowCARM && strings.Contains(strings.ToLower(ex.Manager), "carm")) {
			continue
		}
		if !onValidators && (behavior.ValidatorTopic(ex.Employee) || behavior.ValidatorTopic(ex.Manager)) {
			continue
		}
		score := 0
		if ex.Situation == situation {
			score += 4
		}
		for _, w := range words {
			if strings.Contains(strings.ToLower(ex.Employee), w) {
				score += 2
			}
		}
		if score > 0 {
			hits = append(hits, hit{score, ex})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	var out []string
	for _, h := range hits[:min(3, len(hits))] {
		out = append(out, "Employee: "+h.example.Employee+" | Manager: "+h.example.Manager)
	}
	return out
}
