package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mstipanov/stremio-jellyfin/internal/config"
)

const Addon = "https://opensubtitles-v3.strem.io"

type Subtitle struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Lang string `json:"lang"`
}

type response struct {
	Subtitles []Subtitle `json:"subtitles"`
}

type Client struct {
	HTTP *http.Client
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 35 * time.Second}}
}

func (c *Client) Query(ctx context.Context, typ, id string) ([]Subtitle, error) {
	raw := fmt.Sprintf("%s/subtitles/%s/%s.json", Addon, typ, url.PathEscape(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "stremio-jellyfin/"+config.Version)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("opensubtitles %s: %s", raw, resp.Status)
	}
	var out response
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out.Subtitles, nil
}

func (c *Client) download(ctx context.Context, sub Subtitle, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sub.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "stremio-jellyfin/"+config.Version)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("subtitle download: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if len(data) < 100 || !strings.Contains(string(data), "-->") {
		return errors.New("not an SRT")
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	_ = os.Remove(dest)
	return os.Rename(tmp, dest)
}

var strmPath = regexp.MustCompile(`/play/(movie|series)/([^/\s]+)(?:/([0-9]+)/([0-9]+))?`)

type Summary struct {
	Files    int    `json:"files"`
	With     int    `json:"with"`
	Skipped  int    `json:"skipped"`
	Failed   int    `json:"failed"`
	Duration string `json:"duration"`
}

func Run(ctx context.Context, cfg *config.Config, limit int) (Summary, error) {
	start := time.Now()
	sum := Summary{}
	if !cfg.Subtitles {
		return sum, nil
	}
	files, err := findFiles(cfg)
	if err != nil {
		return sum, err
	}
	c := New()
	if limit > 0 && len(files) > limit {
		files = files[:limit]
	}
	sum.Files = len(files)
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		typ, id, ok := targetFromFile(path)
		if !ok {
			continue
		}
		base := strings.TrimSuffix(path, ".strm")
		missing := false
		targets := map[string]string{}
		for _, lang := range cfg.Languages {
			code := codeFor(lang)
			if code == "" {
				continue
			}
			dest := base + "." + code + ".srt"
			targets[lang] = dest
			if _, err := os.Stat(dest); err != nil {
				missing = true
			}
		}
		if !missing {
			sum.Skipped++
			continue
		}
		subs, err := c.Query(ctx, typ, id)
		if err != nil {
			sum.Failed++
			continue
		}
		okAny := false
		for lang, dest := range targets {
			if _, err := os.Stat(dest); err == nil {
				okAny = true
				continue
			}
			sub, found := pick(subs, lang)
			if !found {
				continue
			}
			if err := c.download(ctx, sub, dest); err == nil {
				okAny = true
			}
		}
		if okAny {
			sum.With++
		} else {
			sum.Failed++
		}
		select {
		case <-ctx.Done():
			return sum, ctx.Err()
		case <-time.After(350 * time.Millisecond):
		}
	}
	sum.Duration = time.Since(start).Round(time.Second).String()
	return sum, nil
}

func findFiles(cfg *config.Config) ([]string, error) {
	var files []string
	for _, root := range []string{cfg.MovieDir(), cfg.ShowDir()} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() && strings.HasSuffix(path, ".strm") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func targetFromFile(path string) (typ, id string, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	m := strmPath.FindStringSubmatch(string(b))
	if len(m) < 3 {
		return "", "", false
	}
	typ = m[1]
	id = m[2]
	if typ == "series" && len(m) >= 5 && m[3] != "" && m[4] != "" {
		id += ":" + m[3] + ":" + m[4]
	}
	return typ, id, true
}

func pick(subs []Subtitle, lang string) (Subtitle, bool) {
	code := strings.ToLower(lang)
	aliases := map[string][]string{
		"hrv": {"hrv", "hr"},
		"hr":  {"hr", "hrv"},
		"eng": {"eng", "en"},
		"en":  {"en", "eng"},
	}[code]
	for _, s := range subs {
		l := strings.ToLower(s.Lang)
		for _, a := range aliases {
			if l == a && s.URL != "" {
				return s, true
			}
		}
	}
	return Subtitle{}, false
}

func codeFor(lang string) string {
	switch strings.ToLower(lang) {
	case "hrv", "hr":
		return "hr"
	case "eng", "en":
		return "en"
	default:
		return ""
	}
}
