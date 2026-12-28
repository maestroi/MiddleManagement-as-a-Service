package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("personality:\n  laziness: 21\ninference:\n  max_tokens: 200\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MM_PERSONALITY_LAZINESS", "88")
	t.Setenv("MM_TELEGRAM_ADMIN_IDS", "[42, 100]")
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Personality.Laziness != 88 || got.Personality.Delegation != 98 || got.Inference.MaxTokens != 200 || len(got.Telegram.AdminIDs) != 2 {
		t.Fatalf("incorrect merged config: %+v", got)
	}
	t.Setenv("MM_PERSONALITY_LAZINESS", "101")
	if _, err = Load(path); err == nil {
		t.Fatal("accepted invalid trait")
	}
}

func TestTelegramTokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telegram_token")
	if err := os.WriteFile(path, []byte(" token-from-file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MM_TELEGRAM_TOKEN", "old-env-value")
	t.Setenv("MM_TELEGRAM_TOKEN_FILE", path)
	cfg, err := Load("")
	if err != nil || cfg.Telegram.Token != "token-from-file" {
		t.Fatal("did not load the Telegram token file")
	}
}
