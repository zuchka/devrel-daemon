package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration wraps time.Duration to support YAML string unmarshaling (e.g. "10m", "1h").
type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	dur, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	d.Duration = dur
	return nil
}

type Config struct {
	Slack     SlackConfig     `yaml:"slack"`
	StateFile string          `yaml:"state_file"`
	Platforms PlatformsConfig `yaml:"platforms"`
}

type SlackConfig struct {
	WebhookURL string `yaml:"webhook_url"`
}

type PlatformsConfig struct {
	Twitter  *TwitterConfig  `yaml:"twitter"`
	LinkedIn *LinkedInConfig `yaml:"linkedin"`
	YouTube  *YouTubeConfig  `yaml:"youtube"`
}

type TwitterConfig struct {
	BearerToken  string           `yaml:"bearer_token"`
	PollInterval Duration         `yaml:"poll_interval"`
	Accounts     []TwitterAccount `yaml:"accounts"`
}

type TwitterAccount struct {
	Handle string `yaml:"handle"`
	UserID string `yaml:"user_id"`
}

type LinkedInConfig struct {
	Mode         string           `yaml:"mode"` // "rss" | "stub"
	PollInterval Duration         `yaml:"poll_interval"`
	Accounts     []LinkedInAccount `yaml:"accounts"`
}

type LinkedInAccount struct {
	Handle string `yaml:"handle"`
	RSSURL string `yaml:"rss_url"`
}

type YouTubeConfig struct {
	APIKey       string           `yaml:"api_key"`
	PollInterval Duration         `yaml:"poll_interval"`
	Accounts     []YouTubeAccount `yaml:"accounts"`
}

type YouTubeAccount struct {
	ChannelID string `yaml:"channel_id"`
	Handle    string `yaml:"handle"`
}

// Load reads the YAML config file at path, expands environment variables,
// and returns a validated Config.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	expanded := os.ExpandEnv(string(raw))

	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, fmt.Errorf("parsing config file: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Validate checks required fields and sets defaults.
func (c *Config) Validate() error {
	if c.Slack.WebhookURL == "" {
		return fmt.Errorf("slack.webhook_url is required")
	}

	if c.StateFile == "" {
		c.StateFile = "./state.json"
	}

	defaultInterval := Duration{10 * time.Minute}

	if c.Platforms.Twitter != nil {
		if c.Platforms.Twitter.BearerToken == "" {
			return fmt.Errorf("platforms.twitter.bearer_token is required")
		}
		if c.Platforms.Twitter.PollInterval.Duration == 0 {
			c.Platforms.Twitter.PollInterval = defaultInterval
		}
		if len(c.Platforms.Twitter.Accounts) == 0 {
			return fmt.Errorf("platforms.twitter.accounts must not be empty")
		}
		for i, a := range c.Platforms.Twitter.Accounts {
			if a.UserID == "" {
				return fmt.Errorf("platforms.twitter.accounts[%d].user_id is required", i)
			}
		}
	}

	if c.Platforms.LinkedIn != nil {
		if c.Platforms.LinkedIn.Mode == "" {
			c.Platforms.LinkedIn.Mode = "stub"
		}
		if c.Platforms.LinkedIn.Mode != "rss" && c.Platforms.LinkedIn.Mode != "stub" {
			return fmt.Errorf("platforms.linkedin.mode must be \"rss\" or \"stub\"")
		}
		if c.Platforms.LinkedIn.PollInterval.Duration == 0 {
			c.Platforms.LinkedIn.PollInterval = defaultInterval
		}
		if c.Platforms.LinkedIn.Mode == "rss" {
			for i, a := range c.Platforms.LinkedIn.Accounts {
				if a.RSSURL == "" {
					return fmt.Errorf("platforms.linkedin.accounts[%d].rss_url is required when mode=rss", i)
				}
			}
		}
	}

	if c.Platforms.YouTube != nil {
		if c.Platforms.YouTube.APIKey == "" {
			return fmt.Errorf("platforms.youtube.api_key is required")
		}
		if c.Platforms.YouTube.PollInterval.Duration == 0 {
			c.Platforms.YouTube.PollInterval = defaultInterval
		}
		if len(c.Platforms.YouTube.Accounts) == 0 {
			return fmt.Errorf("platforms.youtube.accounts must not be empty")
		}
	}

	return nil
}
