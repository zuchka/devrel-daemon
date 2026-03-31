package daemon

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/zuchka/devrel-daemon/internal/monitor"
	"github.com/zuchka/devrel-daemon/internal/notifier"
	"github.com/zuchka/devrel-daemon/internal/platform/twitter"
)

// MonitorConfig pairs a Monitor with its configured poll interval.
type MonitorConfig struct {
	Monitor      monitor.Monitor
	PollInterval time.Duration
}

// Run starts one goroutine per monitor and blocks until ctx is cancelled.
// All goroutines are given time to drain before Run returns.
func Run(ctx context.Context, monitors []MonitorConfig, slack *notifier.Slack) {
	var wg sync.WaitGroup

	for _, mc := range monitors {
		wg.Add(1)
		go func(mc MonitorConfig) {
			defer wg.Done()
			runMonitor(ctx, mc.Monitor, mc.PollInterval, slack)
		}(mc)
	}

	wg.Wait()
}

func runMonitor(ctx context.Context, m monitor.Monitor, interval time.Duration, slack *notifier.Slack) {
	platform := m.Platform()
	backoff := time.Minute
	maxBackoff := interval

	poll := func() {
		posts, err := m.FetchNew(ctx)
		if err != nil {
			// Rate-limit errors: skip this tick without incrementing backoff.
			var rle *twitter.RateLimitExhaustedError
			if errors.As(err, &rle) {
				slog.Warn("rate limit exhausted, skipping tick",
					"platform", platform,
					"resets_at", rle.ResetAt.Format(time.RFC3339),
				)
				return
			}
			slog.Error("fetch error",
				"platform", platform,
				"error", err,
				"retry_in", backoff,
			)
			backoff = min(backoff*2, maxBackoff)
			return
		}

		// Reset backoff on a successful fetch.
		backoff = time.Minute

		for _, p := range posts {
			if err := slack.Send(ctx, p); err != nil {
				slog.Error("slack send error",
					"platform", p.Platform,
					"post_id", p.ID,
					"error", err,
				)
				continue
			}
			slog.Info("notified",
				"platform", p.Platform,
				"account", p.AccountID,
				"post_id", p.ID,
				"author", p.Author,
			)
		}
	}

	// Poll immediately on start rather than waiting for the first tick.
	poll()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			poll()
		case <-ctx.Done():
			slog.Info("monitor stopping", "platform", platform)
			return
		}
	}
}

func min(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
