package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"middlemanagement/internal/app"
	"middlemanagement/internal/config"
	"middlemanagement/internal/inference"
	"middlemanagement/internal/storage"
	"middlemanagement/internal/telegram"
)

func main() {
	opts := flag.NewFlagSet("manager", flag.ExitOnError)
	configPath := opts.String("config", os.Getenv("MM_CONFIG"), "YAML configuration file")
	cli := opts.Bool("interactive", false, "run the manager in this terminal")
	mock := opts.Bool("mock", false, "use a canned provider for interactive smoke tests")
	opts.Parse(os.Args[1:])
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, *configPath, *cli, *mock, log); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("manager stopped", "error", err)
		os.Exit(1)
	}
}
func run(ctx context.Context, path string, cli, mock bool, log *slog.Logger) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	if mock && !cli {
		return errors.New("--mock requires --interactive")
	}
	if !cli && cfg.Telegram.Token == "" {
		return errors.New("set MM_TELEGRAM_TOKEN or use --interactive")
	}
	db, err := storage.Open(ctx, cfg.Database, cfg.Storage.MaxMemories)
	if err != nil {
		return err
	}
	defer db.Close()
	var provider inference.Provider = inference.New(cfg.Inference)
	if mock {
		provider = inference.Mock(func(_ context.Context, messages []inference.Message) (string, error) {
			if strings.Contains(messages[0].Content, "Reply in Dutch.") {
				return "Kun jij het oppakken en me op de hoogte houden?", nil
			}
			return "Can you take the lead on this and keep me posted?", nil
		})
	}
	manager, err := app.New(cfg, db, provider, log)
	if err != nil {
		return err
	}
	if cli {
		if mock {
			fmt.Println("Mock inference is active. Replies are canned for smoke testing.")
		} else {
			fmt.Printf("Inference: %s via %s\n", cfg.Inference.Model, cfg.Inference.Endpoint)
		}
		return interactive(ctx, manager)
	}
	if cfg.Health != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
			check, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if db.Ping(check) != nil {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprintln(w, "ok")
		})
		server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second}
		listener, err := net.Listen("tcp", cfg.Health)
		if err != nil {
			return err
		}
		go func() {
			if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Error("health server stopped", "error", err)
			}
		}()
		defer func() {
			timeout, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			server.Shutdown(timeout)
		}()
	}
	return telegram.New(cfg, db, manager, log).Run(ctx)
}
func interactive(ctx context.Context, manager *app.Manager) error {
	fmt.Println("MiddleManagement · fictional AI parody. Type /help or /quit.")
	lines := make(chan string)
	scanErr := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-ctx.Done():
				return
			}
		}
		scanErr <- scanner.Err()
		close(lines)
	}()
	for {
		fmt.Print("> ")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case line, ok := <-lines:
			if !ok {
				return <-scanErr
			}
			if strings.TrimSpace(line) == "/quit" {
				return nil
			}
			command, _, args := app.ParseCommand(line)
			if command != "" {
				line = args
			}
			// Chat zero is reserved for the local transcript.
			in := app.Input{Chat: 0, User: 0, Name: "Engineer", Text: line, Command: command, Admin: true, Origin: "cli"}
			reply, err := manager.Handle(ctx, in)
			if err != nil {
				return err
			}
			if reply.Text != "" {
				fmt.Println(reply.Text)
				if err = manager.Delivered(ctx, in, reply); err != nil {
					return err
				}
			}
		}
	}
}
