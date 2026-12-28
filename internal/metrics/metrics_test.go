package metrics

import (
	"slices"
	"strings"
	"testing"
)

func TestObservedAndFictionalKPI(t *testing.T) {
	got := Observe("Can you take the lead on this? I'll follow up after CARM.")
	for _, kind := range []string{"delegated", "promised", "carm"} {
		if !slices.Contains(got, kind) {
			t.Fatalf("missing %s: %v", kind, got)
		}
	}
	if slices.Contains(got, "credited") {
		t.Fatal("recorded an unobserved action")
	}
	d := Dashboard(map[string]int{"delegated": 1, "carm": 100000}, "en")
	for _, want := range []string{"Tasks delegated: 1", "Fictional KPIs", "CARM progress: 19.9%"} {
		if !strings.Contains(d, want) {
			t.Fatalf("missing %q: %s", want, d)
		}
	}
}
