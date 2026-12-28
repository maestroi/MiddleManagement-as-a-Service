package eval

import (
	"context"
	"strings"
	"testing"

	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
)

func TestParseTSV(t *testing.T) {
	got, err := ParseTSV("# comment\nen\tHello?\tfoo;bar\tbaz\nnl\tHoi?\n")
	if err != nil || len(got) != 2 || got[0].Forbid[1] != "bar" || got[0].Require[0] != "baz" || len(got[1].Forbid) != 0 {
		t.Fatalf("parse = %+v, err=%v", got, err)
	}
	if _, err := ParseTSV("only-one-field"); err == nil {
		t.Fatal("accepted malformed scenario")
	}
}

func TestCheck(t *testing.T) {
	s := Scenario{Lang: "en", Input: "What is CARM?", Forbid: []string{"stands for"}, Require: []string{"close"}}
	if p := Check(s, ""); len(p) != 1 || p[0] != "empty reply" {
		t.Fatalf("empty: %v", p)
	}
	if p := Check(s, "CARM stands for close. It is a plan. We are close. Really close!"); len(p) == 0 {
		t.Fatal("missed CARM definition and length")
	}
	if p := Check(s, "We're close to the next checkpoint on CARM."); len(p) != 0 {
		t.Fatalf("good reply flagged: %v", p)
	}
	if p := Check(Scenario{Lang: "en", Input: "hi"}, "Ja, precies."); len(p) == 0 {
		t.Fatalf("missed language mismatch: %v", p)
	}
}

func TestRunWithMock(t *testing.T) {
	cfg := config.Defaults()
	provider := inference.Mock(func(_ context.Context, _ []inference.Message) (string, error) {
		return "Can you take the lead on this?", nil
	})
	results, err := Run(context.Background(), cfg, provider, []Scenario{
		{Lang: "en", Input: "The cluster is down."},
	})
	if err != nil || len(results) != 1 {
		t.Fatalf("run = %+v, err=%v", results, err)
	}
	if len(results[0].Problems) != 0 || !strings.Contains(results[0].Reply, "lead") {
		t.Fatalf("result = %+v", results[0])
	}
}
