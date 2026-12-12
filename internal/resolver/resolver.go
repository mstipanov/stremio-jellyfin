package resolver

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mstipanov/stremio-jellyfin/internal/config"
	"github.com/mstipanov/stremio-jellyfin/internal/realdebrid"
	"github.com/mstipanov/stremio-jellyfin/internal/torrentio"
)

type cached struct {
	url     string
	expires time.Time
}

type flight struct {
	done chan struct{}
	url  string
	err  error
}

type Resolver struct {
	cfg     *config.Config
	tor     *torrentio.Client
	rd      *realdebrid.Client
	mu      sync.Mutex
	cache   map[string]cached
	flights map[string]*flight
}

func New(cfg *config.Config) *Resolver {
	return &Resolver{
		cfg:     cfg,
		tor:     torrentio.New(),
		rd:      realdebrid.New(cfg.RealDebridToken),
		cache:   make(map[string]cached),
		flights: make(map[string]*flight),
	}
}

func (r *Resolver) Resolve(ctx context.Context, typ, id string) (string, error) {
	key := typ + ":" + id
	r.mu.Lock()
	if c, ok := r.cache[key]; ok && time.Now().Before(c.expires) {
		r.mu.Unlock()
		return c.url, nil
	}
	if f, ok := r.flights[key]; ok {
		r.mu.Unlock()
		select {
		case <-f.done:
			return f.url, f.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	f := &flight{done: make(chan struct{})}
	r.flights[key] = f
	r.mu.Unlock()

	f.url, f.err = r.resolve(ctx, typ, id)

	r.mu.Lock()
	close(f.done)
	delete(r.flights, key)
	if f.err == nil {
		r.cache[key] = cached{url: f.url, expires: time.Now().Add(8 * time.Minute)}
	}
	r.mu.Unlock()
	return f.url, f.err
}

func (r *Resolver) resolve(ctx context.Context, typ, id string) (string, error) {
	streams, err := r.tor.Streams(ctx, typ, id)
	if err != nil {
		return "", err
	}
	streams = selectStreams(streams, r.cfg.DefaultQuality, r.cfg.ExcludeX265)
	if len(streams) == 0 {
		return "", errors.New("no usable cached stream found")
	}
	// Try the best stream first, then a few fallbacks. RD magnets can fail
	// (dead torrents, bad file selection), and Torrentio often has mirrors.
	var lastErr error
	for i, s := range streams {
		if i >= 5 {
			break
		}
		if s.URL != "" {
			return s.URL, nil
		}
		if s.InfoHash == "" {
			continue
		}
		fileIdx := 0
		if s.FileIdx != nil {
			fileIdx = *s.FileIdx
		}
		magnet := buildMagnet(s)
		u, err := r.rd.ResolveMagnet(ctx, magnet, fileIdx)
		if err == nil {
			return u, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no resolvable stream")
	}
	return "", lastErr
}

func buildMagnet(s torrentio.Stream) string {
	name := ""
	if s.BehaviorHints != nil {
		name = s.BehaviorHints.Filename
	}
	if name == "" {
		name = s.Title
	}
	if len(name) > 180 {
		name = name[:180]
	}
	magnet := "magnet:?xt=urn:btih:" + s.InfoHash
	if name != "" {
		magnet += "&dn=" + url.QueryEscape(name)
	}
	return magnet
}

func selectStreams(in []torrentio.Stream, quality string, excludeX265 bool) []torrentio.Stream {
	q := strings.ToLower(quality)
	if q == "" {
		q = "1080p"
	}
	type scored struct {
		s     torrentio.Stream
		score int
	}
	out := make([]scored, 0, len(in))
	for _, s := range in {
		if s.InfoHash == "" && s.URL == "" {
			continue
		}
		text := strings.ToLower(s.Name + " " + s.Title)
		if s.BehaviorHints != nil {
			text += " " + strings.ToLower(s.BehaviorHints.Filename)
		}
		if excludeX265 && (strings.Contains(text, "x265") || strings.Contains(text, "hevc") || strings.Contains(text, "h265")) {
			continue
		}
		score := 0
		if strings.Contains(text, "cached") || strings.Contains(text, "💾") || strings.Contains(text, "⚡") {
			score += 1000
		}
		switch {
		case strings.Contains(text, q):
			score += 200
		case strings.Contains(text, "1080p"):
			score += 150
		case strings.Contains(text, "2160p") || strings.Contains(text, "4k"):
			score += 120
		case strings.Contains(text, "720p"):
			score += 80
		case strings.Contains(text, "480p"):
			score += 20
		}
		if strings.Contains(text, "cam") || strings.Contains(text, "ts ") || strings.Contains(text, "telesync") {
			score -= 500
		}
		out = append(out, scored{s: s, score: score})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	res := make([]torrentio.Stream, len(out))
	for i := range out {
		res[i] = out[i].s
	}
	return res
}

func (r *Resolver) ClearCache() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cache = make(map[string]cached)
}

func (r *Resolver) String() string {
	return fmt.Sprintf("resolver(cache=%d)", len(r.cache))
}
