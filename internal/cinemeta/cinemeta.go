package cinemeta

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

const DefaultAddon = "https://v3-cinemeta.strem.io"

type Video struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Season   int    `json:"season"`
	Number   int    `json:"number"`
	Overview string `json:"overview"`
	Released string `json:"released"`
}

type Meta struct {
	ID          string  `json:"id"`
	IMDBID      string  `json:"imdb_id"`
	Type        string  `json:"type"`
	Name        string  `json:"name"`
	ReleaseInfo string  `json:"releaseInfo"`
	Poster      string  `json:"poster"`
	Background  string  `json:"background"`
	Description string  `json:"description"`
	Videos      []Video `json:"videos"`
}

type catalogResponse struct {
	Metas []Meta `json:"metas"`
}

type metaResponse struct {
	Meta Meta `json:"meta"`
}

type Client struct {
	HTTP *http.Client
	UA   string
}

func New() *Client {
	return &Client{
		HTTP: &http.Client{Timeout: 35 * time.Second},
		UA:   "stremio-jellyfin/" + config.Version,
	}
}

func (c *Client) catalogURL(cat config.Catalog, typ string) string {
	base := strings.TrimRight(cat.Addon, "/")
	if base == "" {
		base = DefaultAddon
	}
	id := cat.ID
	if id == "" {
		id = "top"
	}
	u := fmt.Sprintf("%s/catalog/%s/%s", base, typ, url.PathEscape(id))
	if cat.Extra != "" {
		u += "/" + cat.Extra
	}
	return u + ".json"
}

func (c *Client) getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.UA)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("cinemeta %s: %s: %.200s", rawURL, resp.Status, string(body))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("cinemeta decode: %w", err)
	}
	return nil
}

func (c *Client) Catalog(ctx context.Context, typ string, cat config.Catalog, limit int) ([]Meta, error) {
	var out catalogResponse
	if err := c.getJSON(ctx, c.catalogURL(cat, typ), &out); err != nil {
		return nil, err
	}
	if limit > 0 && len(out.Metas) > limit {
		out.Metas = out.Metas[:limit]
	}
	return out.Metas, nil
}

func (c *Client) Meta(ctx context.Context, typ, id string) (*Meta, error) {
	base := DefaultAddon
	raw := fmt.Sprintf("%s/meta/%s/%s.json", base, typ, url.PathEscape(id))
	var out metaResponse
	if err := c.getJSON(ctx, raw, &out); err != nil {
		return nil, err
	}
	if out.Meta.ID == "" {
		out.Meta.ID = id
	}
	return &out.Meta, nil
}
