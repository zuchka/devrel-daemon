package monitor

import (
	"context"
	"time"
)

// Post is the platform-agnostic representation of a single piece of content.
type Post struct {
	ID        string    // Platform-native unique identifier
	Platform  string    // "twitter", "linkedin", "youtube"
	AccountID string    // The handle or channel ID being monitored
	Author    string    // Display name or handle
	Title     string    // Tweet text, video title, or LinkedIn post excerpt
	URL       string    // Canonical permalink
	Published time.Time // Publication timestamp
}

// Monitor is the interface each platform adapter must satisfy.
type Monitor interface {
	// Platform returns the canonical platform name for logging.
	Platform() string

	// FetchNew polls the platform and returns any posts published since the
	// last recorded run. The context may be cancelled on daemon shutdown.
	FetchNew(ctx context.Context) ([]Post, error)
}
