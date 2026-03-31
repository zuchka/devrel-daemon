package youtube

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/zuchka/devrel-daemon/internal/config"
	"github.com/zuchka/devrel-daemon/internal/monitor"
	"github.com/zuchka/devrel-daemon/internal/state"
)

const apiBase = "https://www.googleapis.com/youtube/v3"

// Monitor polls a single YouTube channel for new video uploads.
type Monitor struct {
	account config.YouTubeAccount
	apiKey  string
	state   *state.Store
	client  *http.Client
}

// New creates a Monitor for the given YouTube channel account.
func New(account config.YouTubeAccount, apiKey string, st *state.Store) *Monitor {
	return &Monitor{
		account: account,
		apiKey:  apiKey,
		state:   st,
		client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (m *Monitor) Platform() string { return "youtube" }

// uploadsPlaylistID derives the uploads playlist ID from a channel ID.
// YouTube convention: replace the "UC" prefix with "UU".
func uploadsPlaylistID(channelID string) string {
	return "UU" + strings.TrimPrefix(channelID, "UC")
}

func (m *Monitor) stateKey() string {
	return "youtube:" + m.account.ChannelID
}

// FetchNew returns videos published after the last-seen video ID.
func (m *Monitor) FetchNew(ctx context.Context) ([]monitor.Post, error) {
	playlistID := uploadsPlaylistID(m.account.ChannelID)

	url := fmt.Sprintf(
		"%s/playlistItems?part=snippet&playlistId=%s&maxResults=10&key=%s",
		apiBase, playlistID, m.apiKey,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("youtube: creating request: %w", err)
	}

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("youtube: HTTP request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube: API returned status %d", resp.StatusCode)
	}

	var result struct {
		Items []struct {
			Snippet struct {
				PublishedAt time.Time `json:"publishedAt"`
				Title       string    `json:"title"`
				ChannelTitle string   `json:"channelTitle"`
				ResourceID  struct {
					VideoID string `json:"videoId"`
				} `json:"resourceId"`
			} `json:"snippet"`
		} `json:"items"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("youtube: decoding response: %w", err)
	}

	// Sort ascending by publish time so we process oldest-first.
	sort.Slice(result.Items, func(i, j int) bool {
		return result.Items[i].Snippet.PublishedAt.Before(result.Items[j].Snippet.PublishedAt)
	})

	lastSeenID, _ := m.state.Get(m.stateKey())

	var posts []monitor.Post
	var newestID string

	for _, item := range result.Items {
		videoID := item.Snippet.ResourceID.VideoID
		if videoID == "" {
			continue
		}
		// Skip anything up to and including last-seen ID.
		if lastSeenID != "" && videoID == lastSeenID {
			newestID = videoID
			continue
		}
		// If we have a newest so far and this is not a fresh run, only include
		// items after the last-seen marker. On first run (lastSeenID == ""),
		// we record state without notifying to avoid a flood.
		if lastSeenID == "" {
			newestID = videoID
			continue
		}
		if newestID == "" && lastSeenID != "" {
			// Haven't hit the marker yet; this item is older, skip.
			continue
		}

		posts = append(posts, monitor.Post{
			ID:        videoID,
			Platform:  "youtube",
			AccountID: m.account.ChannelID,
			Author:    item.Snippet.ChannelTitle,
			Title:     item.Snippet.Title,
			URL:       "https://www.youtube.com/watch?v=" + videoID,
			Published: item.Snippet.PublishedAt,
		})
		newestID = videoID
	}

	// Persist the newest seen ID (even on first run).
	if newestID != "" {
		if err := m.state.Set(m.stateKey(), newestID); err != nil {
			// Non-fatal: log caller will handle.
			fmt.Printf("youtube: failed to persist state for %s: %v\n", m.account.Handle, err)
		}
	}

	return posts, nil
}
