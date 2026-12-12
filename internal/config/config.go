package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	AppName         = "stremio-jellyfin"
	Version         = "0.1.0"
	DefaultHTTPAddr = ":8101"
	DefaultSyncTime = "04:15"
)

// Catalog describes one Cinemeta catalog. Extra is the optional Stremio
// "extra" path segment, for example "genre=2024".
type Catalog struct {
	Name  string `json:"name"`
	Addon string `json:"addon"`
	ID    string `json:"id"`
	Extra string `json:"extra,omitempty"`
}

type Config struct {
	MediaDir        string    `json:"media_dir"`
	BridgeBaseURL   string    `json:"bridge_base_url"`
	HTTPAddr        string    `json:"http_addr"`
	JellyfinURL     string    `json:"jellyfin_url"`
	JellyfinAPIKey  string    `json:"jellyfin_api_key"`
	RealDebridToken string    `json:"real_debrid_token"`
	AdminPassword   string    `json:"admin_password,omitempty"`
	TargetMovies    int       `json:"target_movies"`
	TargetSeries    int       `json:"target_series"`
	SyncTime        string    `json:"sync_time"`
	SyncOnStart     bool      `json:"sync_on_start"`
	Subtitles       bool      `json:"subtitles"`
	SubtitleLimit   int       `json:"subtitle_limit"`
	Images          bool      `json:"images"`
	Languages       []string  `json:"languages"`
	MovieCatalogs   []Catalog `json:"movie_catalogs"`
	SeriesCatalogs  []Catalog `json:"series_catalogs"`
	SeriesIDs       []string  `json:"series_ids,omitempty"`
	DefaultQuality  string    `json:"default_quality"`
	ExcludeX265     bool      `json:"exclude_x265"`
}

func DefaultConfigPath() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, AppName, "config.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(home, ".config", AppName, "config.json")
}

func DefaultMediaDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Media/Stremio"
	}
	return filepath.Join(home, "Media", "Stremio")
}

func defaultCatalogs(kind string, years int) []Catalog {
	base := "https://v3-cinemeta.strem.io"
	out := []Catalog{
		{Name: "Popular", Addon: base, ID: "top"},
		{Name: "Featured", Addon: base, ID: "imdbRating"},
	}
	now := time.Now().Year()
	for y := now; y > now-years; y-- {
		out = append(out, Catalog{
			Name:  fmt.Sprintf("%s %d", strings.Title(kind), y),
			Addon: base,
			ID:    "year",
			Extra: "genre=" + strconv.Itoa(y),
		})
	}
	return out
}

func Default() *Config {
	return &Config{
		MediaDir:       DefaultMediaDir(),
		BridgeBaseURL:  "http://127.0.0.1:8101",
		HTTPAddr:       DefaultHTTPAddr,
		JellyfinURL:    "http://127.0.0.1:8096",
		TargetMovies:   500,
		TargetSeries:   500,
		SyncTime:       DefaultSyncTime,
		SyncOnStart:    false,
		Subtitles:      true,
		SubtitleLimit:  1500,
		Images:         true,
		Languages:      []string{"hrv", "eng"},
		MovieCatalogs:  defaultCatalogs("Movie", 15),
		SeriesCatalogs: defaultCatalogs("Series", 15),
		DefaultQuality: "1080p",
		ExcludeX265:    true,
	}
}

func Expand(path string) string {
	if path == "" {
		return path
	}
	if path == "~" {
		home, _ := os.UserHomeDir()
		return home
	}
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, path[2:])
	}
	return path
}

func Load(path string) (*Config, bool, error) {
	if path == "" {
		path = DefaultConfigPath()
	}
	path = Expand(path)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		c := Default()
		c.HTTPAddr = DefaultHTTPAddr
		return c, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	c := Default()
	if err := json.Unmarshal(b, c); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", path, err)
	}
	c.Normalize()
	return c, true, nil
}

func (c *Config) Normalize() {
	if c.HTTPAddr == "" {
		c.HTTPAddr = DefaultHTTPAddr
	}
	if c.MediaDir == "" {
		c.MediaDir = DefaultMediaDir()
	}
	c.MediaDir = Expand(c.MediaDir)
	if c.TargetMovies <= 0 {
		c.TargetMovies = 500
	}
	if c.TargetSeries <= 0 {
		c.TargetSeries = 500
	}
	if c.SyncTime == "" {
		c.SyncTime = DefaultSyncTime
	}
	if c.SubtitleLimit <= 0 {
		c.SubtitleLimit = 1500
	}
	if c.DefaultQuality == "" {
		c.DefaultQuality = "1080p"
	}
	if len(c.MovieCatalogs) == 0 {
		c.MovieCatalogs = defaultCatalogs("Movie", 15)
	}
	if len(c.SeriesCatalogs) == 0 {
		c.SeriesCatalogs = defaultCatalogs("Series", 15)
	}
}

func (c *Config) Validate() error {
	if c.MediaDir == "" {
		return errors.New("media_dir is required")
	}
	if c.BridgeBaseURL == "" {
		return errors.New("bridge_base_url is required")
	}
	u, err := url.Parse(c.BridgeBaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("bridge_base_url must be a full http(s) URL")
	}
	if strings.Contains(c.BridgeBaseURL, "127.0.0.1") || strings.Contains(c.BridgeBaseURL, "localhost") {
		return errors.New("bridge_base_url must be reachable from the TV/Jellyfin clients, not localhost")
	}
	if c.TargetMovies <= 0 || c.TargetSeries <= 0 {
		return errors.New("targets must be positive")
	}
	if c.RealDebridToken == "" {
		return errors.New("real_debrid_token is required")
	}
	if _, err := time.Parse("15:04", c.SyncTime); err != nil {
		return errors.New("sync_time must be HH:MM")
	}
	if c.JellyfinURL != "" {
		u, err := url.Parse(c.JellyfinURL)
		if err != nil || u.Host == "" {
			return errors.New("jellyfin_url must be a full URL")
		}
	}
	return nil
}

func (c *Config) Save(path string) error {
	if path == "" {
		path = DefaultConfigPath()
	}
	path = Expand(path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// Write directly rather than renaming over an existing file: os.Rename
	// cannot replace an existing destination on Windows.
	return os.WriteFile(path, b, 0600)
}

// Redacted returns a copy safe for a browser response. Tokens are replaced
// with a marker, while the presence of a value is still visible.
func (c *Config) Redacted() *Config {
	cp := *c
	if cp.RealDebridToken != "" {
		cp.RealDebridToken = "********"
	}
	if cp.JellyfinAPIKey != "" {
		cp.JellyfinAPIKey = "********"
	}
	if cp.AdminPassword != "" {
		cp.AdminPassword = "********"
	}
	return &cp
}

func (c *Config) MovieDir() string { return filepath.Join(c.MediaDir, "Movies") }
func (c *Config) ShowDir() string  { return filepath.Join(c.MediaDir, "Shows") }

func (c *Config) EnsureDirs() error {
	if err := os.MkdirAll(c.MovieDir(), 0755); err != nil {
		return err
	}
	return os.MkdirAll(c.ShowDir(), 0755)
}
