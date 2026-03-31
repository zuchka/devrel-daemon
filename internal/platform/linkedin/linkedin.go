package linkedin

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/zuchka/devrel-daemon/internal/config"
	"github.com/zuchka/devrel-daemon/internal/monitor"
	"github.com/zuchka/devrel-daemon/internal/state"
)

// New returns a Monitor for the given LinkedIn account.
// Returns a StubMonitor when mode is "stub", RSSMonitor when mode is "rss".
// Logs a warning at construction time about LinkedIn API limitations.
func New(cfg config.LinkedInConfig, account config.LinkedInAccount, st *state.Store) monitor.Monitor {
	if cfg.Mode == "rss" {
		slog.Warn("linkedin: using RSS proxy mode; data may be delayed or unavailable",
			"handle", account.Handle,
			"note", "LinkedIn personal profile API requires Partner Program approval")
		return &RSSMonitor{account: account, state: st, client: &http.Client{Timeout: 15 * time.Second}}
	}
	return &StubMonitor{account: account}
}

// StubMonitor satisfies the Monitor interface and does nothing.
// Used when mode=stub or when LinkedIn API access is not yet available.
type StubMonitor struct {
	account config.LinkedInAccount
}

func (s *StubMonitor) Platform() string { return "linkedin" }
func (s *StubMonitor) FetchNew(_ context.Context) ([]monitor.Post, error) {
	return nil, nil
}

// RSSMonitor fetches LinkedIn activity via a third-party RSS proxy URL.
type RSSMonitor struct {
	account config.LinkedInAccount
	state   *state.Store
	client  *http.Client
}

func (r *RSSMonitor) Platform() string { return "linkedin" }

func (r *RSSMonitor) stateKey() string {
	return "linkedin:" + r.account.Handle
}

// rssFeed is a minimal RSS 2.0 struct for stdlib xml decoding.
type rssFeed struct {
	Channel struct {
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	GUID    string `xml:"guid"`
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	PubDate string `xml:"pubDate"`
}

// FetchNew fetches the RSS feed and returns items newer than the last-seen GUID.
func (r *RSSMonitor) FetchNew(ctx context.Context) ([]monitor.Post, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.account.RSSURL, nil)
	if err != nil {
		return nil, fmt.Errorf("linkedin: creating request: %w", err)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("linkedin: HTTP request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("linkedin: RSS feed returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("linkedin: reading response body: %w", err)
	}

	var feed rssFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("linkedin: parsing RSS feed: %w", err)
	}

	lastSeenGUID, _ := r.state.Get(r.stateKey())

	var posts []monitor.Post
	var newestGUID string

	// RSS feeds are typically ordered newest-first; reverse to process oldest-first.
	items := feed.Channel.Items
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}

	for _, item := range items {
		guid := item.GUID
		if guid == "" {
			guid = item.Link
		}
		if guid == "" {
			continue
		}

		if lastSeenGUID == "" {
			// First run: record state without notifying.
			newestGUID = guid
			continue
		}
		if guid == lastSeenGUID {
			newestGUID = guid
			continue
		}
		if newestGUID == "" {
			// Haven't hit the marker yet; this item is older.
			continue
		}

		published, _ := time.Parse(time.RFC1123Z, item.PubDate)
		if published.IsZero() {
			published, _ = time.Parse(time.RFC1123, item.PubDate)
		}

		posts = append(posts, monitor.Post{
			ID:        guid,
			Platform:  "linkedin",
			AccountID: r.account.Handle,
			Author:    r.account.Handle,
			Title:     item.Title,
			URL:       item.Link,
			Published: published,
		})
		newestGUID = guid
	}

	if newestGUID != "" {
		if err := r.state.Set(r.stateKey(), newestGUID); err != nil {
			fmt.Printf("linkedin: failed to persist state for %s: %v\n", r.account.Handle, err)
		}
	}

	return posts, nil
}
