package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/zuchka/devrel-daemon/internal/config"
	"github.com/zuchka/devrel-daemon/internal/daemon"
	"github.com/zuchka/devrel-daemon/internal/notifier"
	"github.com/zuchka/devrel-daemon/internal/platform/linkedin"
	"github.com/zuchka/devrel-daemon/internal/platform/twitter"
	"github.com/zuchka/devrel-daemon/internal/platform/youtube"
	"github.com/zuchka/devrel-daemon/internal/state"
)

func main() {
	configPath := flag.String("config", "devrel-daemon.yaml", "path to config file")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	st, err := state.Load(cfg.StateFile)
	if err != nil {
		slog.Error("failed to load state", "error", err)
		os.Exit(1)
	}

	slack := notifier.NewSlack(cfg.Slack.WebhookURL)

	var monitors []daemon.MonitorConfig

	if cfg.Platforms.Twitter != nil {
		for _, account := range cfg.Platforms.Twitter.Accounts {
			m := twitter.New(account, cfg.Platforms.Twitter.BearerToken, st)
			monitors = append(monitors, daemon.MonitorConfig{
				Monitor:      m,
				PollInterval: cfg.Platforms.Twitter.PollInterval.Duration,
			})
		}
	}

	if cfg.Platforms.LinkedIn != nil {
		for _, account := range cfg.Platforms.LinkedIn.Accounts {
			m := linkedin.New(*cfg.Platforms.LinkedIn, account, st)
			monitors = append(monitors, daemon.MonitorConfig{
				Monitor:      m,
				PollInterval: cfg.Platforms.LinkedIn.PollInterval.Duration,
			})
		}
	}

	if cfg.Platforms.YouTube != nil {
		for _, account := range cfg.Platforms.YouTube.Accounts {
			m := youtube.New(account, cfg.Platforms.YouTube.APIKey, st)
			monitors = append(monitors, daemon.MonitorConfig{
				Monitor:      m,
				PollInterval: cfg.Platforms.YouTube.PollInterval.Duration,
			})
		}
	}

	if len(monitors) == 0 {
		slog.Warn("no monitors configured; nothing to do")
		os.Exit(0)
	}

	slog.Info("devrel-daemon starting", "monitors", len(monitors), "state_file", cfg.StateFile)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	daemon.Run(ctx, monitors, slack)
	slog.Info("devrel-daemon: shutdown complete")
}
