package torrentio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mstipanov/stremio-jellyfin/internal/config"
)

const DefaultAddon = "https://torrentio.strem.fun"

type BehaviorHints struct {
	Filename   string `json:"filename"`
	BingeGroup string `json:"bingeGroup"`
}

type Stream struct {
	Name          string         `json:"name"`
	Title         string         `json:"title"`
	URL           string         `json:"url"`
	InfoHash      string         `json:"infoHash"`
	FileIdx       *int           `json:"fileIdx"`
	BehaviorHints *BehaviorHints `json:"behaviorHints"`
}

type response struct {
	Streams []Stream `json:"streams"`
}

type Client struct {
	HTTP  *http.Client
	Addon string
	UA    string
}

func New() *Client {
	return &Client{
		HTTP:  &http.Client{Timeout: 35 * time.Second},
		Addon: DefaultAddon,
		UA:    "stremio-jellyfin/" + config.Version,
	}
}

func (c *Client) Streams(ctx context.Context, typ, id string) ([]Stream, error) {
	addon := strings.TrimRight(c.Addon, "/")
	if addon == "" {
		addon = DefaultAddon
	}
	raw := fmt.Sprintf("%s/stream/%s/%s.json", addon, typ, url.PathEscape(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UA)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("torrentio %s: %s: %.200s", raw, resp.Status, string(body))
	}
	var out response
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("torrentio decode: %w", err)
	}
	return out.Streams, nil
}
