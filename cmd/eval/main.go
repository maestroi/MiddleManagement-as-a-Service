// Command eval runs eval/scenarios.tsv against a Manager with the configured
// inference provider (or a canned mock with --mock) and fails on invariant
// violations. It uses an in-memory database and sends nothing to Telegram.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"middlemanagement/internal/app"
	"middlemanagement/internal/config"
	"middlemanagement/internal/eval"
	"middlemanagement/internal/inference"
)

func main() {
	configPath := flag.String("config", os.Getenv("MM_CONFIG"), "YAML configuration file")
	scenariosPath := flag.String("scenarios", "eval/scenarios.tsv", "TSV scenario file")
	mock := flag.Bool("mock", false, "use a canned provider instead of inference")
	flag.Parse()
	if err := run(*configPath, *scenariosPath, *mock); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(configPath, scenariosPath string, mock bool) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(scenariosPath)
	if err != nil {
		return err
	}
	scenarios, err := eval.ParseTSV(string(data))
	if err != nil {
		return err
	}
	var provider inference.Provider = inference.New(cfg.Inference)
	if mock {
		provider = inference.Mock(func(_ context.Context, messages []inference.Message) (string, error) {
			// Detect language from the current turn only; examples and
			// memories in the prompt may be in the other language.
			current := messages[1].Content
			if i := strings.Index(current, `"Kind":"current"`); i >= 0 {
				current = current[i:]
			}
			if app.Language(current, "") == "nl" {
				return "Duidelijk. Ik houd het in de gaten.", nil
			}
			return "Understood. I'll keep an eye on that.", nil
		})
	}
	results, err := eval.Run(context.Background(), cfg, provider, scenarios)
	if err != nil {
		return err
	}
	failures := 0
	for i, r := range results {
		if len(r.Problems) == 0 {
			fmt.Printf("PASS %2d [%s] %q -> %q\n", i+1, r.Scenario.Lang, r.Scenario.Input, r.Reply)
		} else {
			failures++
			fmt.Printf("FAIL %2d [%s] %q -> %q\n", i+1, r.Scenario.Lang, r.Scenario.Input, r.Reply)
			for _, p := range r.Problems {
				fmt.Printf("       - %s\n", p)
			}
		}
	}
	if failures > 0 {
		return fmt.Errorf("%d of %d scenarios failed", failures, len(results))
	}
	fmt.Printf("all %d scenarios passed\n", len(results))
	return nil
}
