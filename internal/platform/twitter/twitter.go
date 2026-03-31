package twitter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/zuchka/devrel-daemon/internal/config"
	"github.com/zuchka/devrel-daemon/internal/monitor"
	"github.com/zuchka/devrel-daemon/internal/state"
)

const apiBase = "https://api.twitter.com/2"

// Monitor polls a single Twitter/X account for new tweets using the v2 API.
type Monitor struct {
	account     config.TwitterAccount
	bearerToken string
	state       *state.Store
	client      *http.Client
}

// New creates a Monitor for the given Twitter account.
func New(account config.TwitterAccount, bearerToken string, st *state.Store) *Monitor {
	return &Monitor{
		account:     account,
		bearerToken: bearerToken,
		state:       st,
		client:      &http.Client{Timeout: 15 * time.Second},
	}
}

func (m *Monitor) Platform() string { return "twitter" }

func (m *Monitor) stateKey() string {
	return "twitter:" + m.account.Handle
}

// RateLimitExhaustedError is returned when the API rate limit is exhausted.
// The daemon loop treats this differently from general errors (no backoff).
type RateLimitExhaustedError struct {
	ResetAt time.Time
}

func (e *RateLimitExhaustedError) Error() string {
	return fmt.Sprintf("twitter: rate limit exhausted, resets at %s", e.ResetAt.Format(time.RFC3339))
}

// FetchNew returns tweets published after the last-seen tweet ID.
func (m *Monitor) FetchNew(ctx context.Context) ([]monitor.Post, error) {
	params := url.Values{}
	params.Set("max_results", "10")
	params.Set("tweet.fields", "created_at,text,author_id")
	params.Set("expansions", "author_id")
	params.Set("user.fields", "username,name")

	if lastID, ok := m.state.Get(m.stateKey()); ok {
		params.Set("since_id", lastID)
	}

	endpoint := fmt.Sprintf("%s/users/%s/tweets?%s", apiBase, m.account.UserID, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("twitter: creating request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+m.bearerToken)

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("twitter: HTTP request: %w", err)
	}
	defer resp.Body.Close()

	// Check rate limit headers before inspecting the status code.
	if remaining := resp.Header.Get("x-rate-limit-remaining"); remaining == "0" {
		resetAt := time.Now().Add(15 * time.Minute)
		if resetStr := resp.Header.Get("x-rate-limit-reset"); resetStr != "" {
			if unix, err := strconv.ParseInt(resetStr, 10, 64); err == nil {
				resetAt = time.Unix(unix, 0)
			}
		}
		return nil, &RateLimitExhaustedError{ResetAt: resetAt}
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		resetAt := time.Now().Add(15 * time.Minute)
		if resetStr := resp.Header.Get("x-rate-limit-reset"); resetStr != "" {
			if unix, err := strconv.ParseInt(resetStr, 10, 64); err == nil {
				resetAt = time.Unix(unix, 0)
			}
		}
		return nil, &RateLimitExhaustedError{ResetAt: resetAt}
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("twitter: API returned status %d", resp.StatusCode)
	}

	var result struct {
		Data []struct {
			ID        string    `json:"id"`
			Text      string    `json:"text"`
			CreatedAt time.Time `json:"created_at"`
			AuthorID  string    `json:"author_id"`
		} `json:"data"`
		Includes struct {
			Users []struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				Username string `json:"username"`
			} `json:"users"`
		} `json:"includes"`
		Meta struct {
			NewestID string `json:"newest_id"`
		} `json:"meta"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("twitter: decoding response: %w", err)
	}

	// No new tweets.
	if len(result.Data) == 0 {
		return nil, nil
	}

	// Build user ID → display name map from expansions.
	userNames := make(map[string]string, len(result.Includes.Users))
	userHandles := make(map[string]string, len(result.Includes.Users))
	for _, u := range result.Includes.Users {
		userNames[u.ID] = u.Name
		userHandles[u.ID] = u.Username
	}

	// On first run (no prior state), record the newest ID without notifying.
	_, hasPriorState := m.state.Get(m.stateKey())

	var posts []monitor.Post
	for _, tweet := range result.Data {
		handle := userHandles[tweet.AuthorID]
		if handle == "" {
			handle = m.account.Handle
		}
		name := userNames[tweet.AuthorID]
		if name == "" {
			name = "@" + handle
		}

		if !hasPriorState {
			continue
		}

		posts = append(posts, monitor.Post{
			ID:        tweet.ID,
			Platform:  "twitter",
			AccountID: m.account.Handle,
			Author:    "@" + handle,
			Title:     tweet.Text,
			URL:       fmt.Sprintf("https://x.com/%s/status/%s", handle, tweet.ID),
			Published: tweet.CreatedAt,
		})
	}

	// Persist the newest tweet ID seen in this response.
	if result.Meta.NewestID != "" {
		if err := m.state.Set(m.stateKey(), result.Meta.NewestID); err != nil {
			fmt.Printf("twitter: failed to persist state for %s: %v\n", m.account.Handle, err)
		}
	}

	return posts, nil
}
