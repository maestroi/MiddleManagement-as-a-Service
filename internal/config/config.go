package config

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Database    string
	Health      string
	Inference   Inference
	Budget      Budget
	Telegram    Telegram
	Response    Response
	Scheduler   Scheduler
	Personality Personality
	CARM        CARM
	Storage     Storage
}

type Storage struct {
	// MaxMemories caps low-importance dialogue rows per chat. 0 disables pruning.
	MaxMemories int `yaml:"max_memories"`
}

type Inference struct {
	Endpoint, Model      string
	APIKey               string `yaml:"api_key"`
	Thinking             string
	Temperature          float64
	MaxTokens            int `yaml:"max_tokens"`
	TimeoutSeconds       int `yaml:"timeout_seconds"`
	Retries, Concurrency int
}
type Budget struct {
	Context, System, Behavior, Examples, Memories, Recent, Current, Reserve int
}
type Telegram struct {
	Token             string
	AdminIDs          []int64 `yaml:"admin_ids"`
	ChatIDs           []int64 `yaml:"chat_ids"`
	UserIDs           []int64 `yaml:"user_ids"`
	AmbientPercent    int     `yaml:"ambient_percent"`
	WaitNoticePercent int     `yaml:"wait_notice_percent"`
	RateSeconds       int     `yaml:"rate_seconds"`
}
type Response struct {
	MinMS      int `yaml:"min_ms"`
	MaxMS      int `yaml:"max_ms"`
	CoalesceMS int `yaml:"coalesce_ms"`
}
type Scheduler struct {
	Enabled         bool
	Timezone        string
	QuietStart      int `yaml:"quiet_start"`
	QuietEnd        int `yaml:"quiet_end"`
	DailyLimit      int `yaml:"daily_limit"`
	CooldownMinutes int `yaml:"cooldown_minutes"`
}
type Personality struct {
	Laziness                             int
	TechnicalCompetence                  int `yaml:"technical_competence"`
	Delegation, Accountability           int
	CreditStealing                       int `yaml:"credit_stealing"`
	CorporateBuzzwords                   int `yaml:"corporate_buzzwords"`
	FakeBusyness                         int `yaml:"fake_busyness"`
	DecisionAvoidance                    int `yaml:"decision_avoidance"`
	Confidence, Micromanagement, Empathy int
	SelfAwareness                        int `yaml:"self_awareness"`
	MeetingAddiction                     int `yaml:"meeting_addiction"`
}
type CARM struct{ Frequency int }

func Defaults() Config {
	return Config{
		Database: "data/manager.db", Health: "127.0.0.1:8080",
		Inference:   Inference{Endpoint: "http://localhost:8081/v1", Model: "qwen3.5-9b", Thinking: "template", Temperature: .75, MaxTokens: 300, TimeoutSeconds: 35, Retries: 1, Concurrency: 1},
		Budget:      Budget{8192, 1450, 1120, 1000, 1000, 2400, 650, 512},
		Telegram:    Telegram{WaitNoticePercent: 25, RateSeconds: 2},
		Response:    Response{300, 2500, 600},
		Scheduler:   Scheduler{Timezone: "Europe/Amsterdam", QuietStart: 18, QuietEnd: 9, DailyLimit: 1, CooldownMinutes: 180},
		Personality: Personality{95, 15, 98, 5, 90, 65, 95, 90, 85, 55, 35, 5, 75},
		CARM:        CARM{18},
		Storage:     Storage{MaxMemories: 1000},
	}
}

func Load(path string) (Config, error) {
	c := Defaults()
	optional := path == ""
	if optional {
		path = "config.yml"
	}
	f, err := os.Open(path)
	if err != nil && !(optional && errors.Is(err, os.ErrNotExist)) {
		return c, err
	}
	if err == nil {
		defer f.Close()
		decoder := yaml.NewDecoder(f)
		decoder.KnownFields(true)
		if err = decoder.Decode(&c); err != nil && err != io.EOF {
			return c, err
		}
	}
	if err := overrides(reflect.ValueOf(&c).Elem(), "MM_"); err != nil {
		return c, err
	}
	if path := os.Getenv("MM_TELEGRAM_TOKEN_FILE"); path != "" {
		token, err := os.ReadFile(path)
		if err != nil {
			return c, fmt.Errorf("read Telegram token file: %w", err)
		}
		c.Telegram.Token = strings.TrimSpace(string(token))
		if c.Telegram.Token == "" {
			return c, errors.New("Telegram token file is empty")
		}
	}
	return c, c.Validate()
}

func overrides(v reflect.Value, prefix string) error {
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		key := f.Tag.Get("yaml")
		if key == "" {
			key = strings.ToLower(f.Name)
		}
		key = prefix + strings.ToUpper(key)
		field := v.Field(i)
		if field.Kind() == reflect.Struct {
			if err := overrides(field, key+"_"); err != nil {
				return err
			}
			continue
		}
		raw, ok := os.LookupEnv(key)
		if !ok {
			continue
		}
		if field.Kind() == reflect.String {
			field.SetString(raw)
			continue
		}
		if err := yaml.Unmarshal([]byte(raw), field.Addr().Interface()); err != nil {
			return fmt.Errorf("invalid %s", key)
		}
	}
	return nil
}

func (c Config) Validate() error {
	p := reflect.ValueOf(c.Personality)
	for i := 0; i < p.NumField(); i++ {
		if n := p.Field(i).Int(); n < 0 || n > 100 {
			return fmt.Errorf("%s must be between 0 and 100", p.Type().Field(i).Name)
		}
	}
	i, b, t, r, s := c.Inference, c.Budget, c.Telegram, c.Response, c.Scheduler
	u, err := url.Parse(i.Endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || i.Model == "" {
		return fmt.Errorf("inference requires an HTTP(S) base URL and model")
	}
	if i.Thinking != "template" && i.Thinking != "off" && i.Thinking != "effort" {
		return fmt.Errorf("thinking must be template, effort or off")
	}
	if i.MaxTokens < 1 || i.TimeoutSeconds < 1 || i.TimeoutSeconds > 300 || i.Retries < 0 || i.Retries > 4 || i.Concurrency < 1 || i.Concurrency > 48 || i.Temperature < 0 || i.Temperature > 2 || i.Temperature != i.Temperature {
		return fmt.Errorf("invalid inference limits")
	}
	if b.Context < 2048 || b.Context > 8192 || b.Reserve < 256 || i.MaxTokens >= b.Context-b.Reserve || b.Reserve >= b.Context || b.System < 400 || b.Behavior < 100 || b.Current < 100 || b.Examples < 0 || b.Memories < 0 || b.Recent < 0 {
		return fmt.Errorf("invalid context budget")
	}
	if c.Database == "" || c.CARM.Frequency < 0 || c.CARM.Frequency > 100 || t.AmbientPercent < 0 || t.AmbientPercent > 100 || t.RateSeconds < 0 || t.RateSeconds > 3600 || r.MinMS < 0 || r.MaxMS < r.MinMS || r.MaxMS > 120000 || r.CoalesceMS < 0 || r.CoalesceMS > 10000 {
		return fmt.Errorf("invalid database, CARM, Telegram or response settings")
	}
	if t.WaitNoticePercent < 0 || t.WaitNoticePercent > 100 {
		return fmt.Errorf("telegram.wait_notice_percent must be between 0 and 100")
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil {
		return err
	}
	if s.QuietStart < 0 || s.QuietStart > 23 || s.QuietEnd < 0 || s.QuietEnd > 23 || s.DailyLimit < 1 || s.DailyLimit > 2 || s.CooldownMinutes < 1 || s.CooldownMinutes > 1440 {
		return fmt.Errorf("invalid scheduler settings")
	}
	if c.Storage.MaxMemories < 0 || c.Storage.MaxMemories > 100000 {
		return fmt.Errorf("storage.max_memories must be between 0 and 100000")
	}
	return nil
}
