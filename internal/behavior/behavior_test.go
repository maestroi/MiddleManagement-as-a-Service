package behavior

import (
	"middlemanagement/internal/config"
	"middlemanagement/internal/personality"
	"testing"
)

func TestStrategySelection(t *testing.T) {
	cfg := config.Defaults()
	cases := []struct {
		text string
		want Strategy
	}{
		{"Productie ligt plat, kun je helpen?", Delegate},
		{"I fixed the validator", Credit},
		{"We need a decision today", Avoid},
		{"What is CARM?", CARM},
	}
	for _, c := range cases {
		if got := Select(cfg.Personality, 0, c.text, "AVAILABLE", nil, func(int) int { return 0 }); got != c.want {
			t.Errorf("%q: %s, want %s", c.text, got, c.want)
		}
	}
	mid := func(n int) int { return n / 3 }
	if a, b := Select(cfg.Personality, 0, "I fixed it", "AVAILABLE", nil, mid), Select(cfg.Personality, 0, "I fixed it", "AVAILABLE", []Strategy{Credit}, mid); a != Credit || b == Credit {
		t.Fatalf("recent strategy penalty not applied: %s %s", a, b)
	}
	original := personality.Describe(cfg.Personality)
	cfg.Personality.Laziness = 0
	if original == personality.Describe(cfg.Personality) {
		t.Fatal("personality change had no effect")
	}
}

func TestDecisionFollowUp(t *testing.T) {
	p := config.Defaults().Personality
	first := Select(p, 0, "I sent the rollout options yesterday. Can you approve one?", "AVAILABLE", nil, func(int) int { return 0 })
	next := Select(p, 0, "My recommendation was also included: run the canary tonight.", "AVAILABLE", []Strategy{first}, func(int) int { return 0 })
	if first != Avoid || next != Approve {
		t.Fatalf("options then recommendation: got %s then %s", first, next)
	}
}

func TestQuestionsSometimesGetDismissed(t *testing.T) {
	p := config.Defaults().Personality
	counts := make(map[Strategy]int)
	for percentile := range 100 {
		pick := func(n int) int { return n * percentile / 100 }
		counts[Select(p, 0, "Hoe werkt die Kubernetes-routering?", "AVAILABLE", nil, pick)]++
	}
	if counts[Busy] == 0 || counts[Ignore] == 0 || counts[Busy]+counts[Ignore] >= 25 {
		t.Fatalf("unexpected mix of replies: %v", counts)
	}
}

func TestBluntRepliesAreOccasionalAndContextual(t *testing.T) {
	p := config.Defaults().Personality
	count := func(text string, recent []Strategy) int {
		var blunt int
		for percentile := range 100 {
			pick := func(n int) int { return n * percentile / 100 }
			if Select(p, 0, text, "AVAILABLE", recent, pick) == Blunt {
				blunt++
			}
		}
		return blunt
	}
	text := "Hoe werkt die Kubernetes-routering?"
	if got := count(text, nil); got < 1 || got > 15 {
		t.Errorf("blunt rate = %d%%", got)
	}
	for _, text := range []string{"Productie ligt plat, kun je helpen?", "Kan ik meer salaris krijgen?"} {
		if got := count(text, nil); got != 0 {
			t.Errorf("blunt reply selected for %q", text)
		}
	}
	if got := count(text, []Strategy{Blunt}); got != 0 {
		t.Error("selected another blunt reply too soon")
	}
	p.Empathy = 100
	if got := count(text, nil); got != 0 {
		t.Error("selected a blunt reply at maximum empathy")
	}
}

func TestPushesBackOnDirectInsultsButNotIncidentSwearing(t *testing.T) {
	for _, text := range []string{"@ManagerBot hou je bek", "Je bent nutteloos", "Fuck off", "Doe je werk, kutbot", "You're a fucking idiot"} {
		if !ShouldPushBack(text) {
			t.Errorf("missed direct jab: %q", text)
		}
	}
	for _, text := range []string{"The fucking production cluster is down", "Productie ligt plat, doe je werk"} {
		if ShouldPushBack(text) {
			t.Errorf("treated an incident as a personal jab: %q", text)
		}
	}
}

func TestNewSituations(t *testing.T) {
	for text, want := range map[string]string{
		"Who writes the postmortem for the outage?":         "handover",
		"We need budget for another engineer this quarter.": "budget",
		"I'd like two weeks of vacation in August.":         "vacation",
		"Wie schrijft de terugblik op de storing?":          "handover",
		"Ik wil graag twee weken vakantie in augustus.":     "vacation",
		"Kan ik een extra engineer aannemen?":               "budget",
	} {
		if got := Situation(text); got != want {
			t.Errorf("Situation(%q) = %q, want %q", text, got, want)
		}
	}
}
