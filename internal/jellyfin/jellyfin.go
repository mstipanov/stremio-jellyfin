package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mstipanov/stremio-jellyfin/internal/config"
)

type Client struct {
	Base string
	Key  string
	HTTP *http.Client
	UA   string
}

func New(base, key string) *Client {
	return &Client{
		Base: strings.TrimRight(base, "/"),
		Key:  key,
		HTTP: &http.Client{Timeout: 30 * time.Second},
		UA:   "stremio-jellyfin/" + config.Version,
	}
}

func (c *Client) req(ctx context.Context, method, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf(`MediaBrowser Token="%s", App="stremio-jellyfin", Client="stremio-jellyfin", Device="server", DeviceId="stremio-jellyfin", Version="%s"`, c.Key, config.Version))
	req.Header.Set("X-Emby-Token", c.Key)
	req.Header.Set("User-Agent", c.UA)
	return c.HTTP.Do(req)
}

func (c *Client) Test(ctx context.Context) error {
	if c.Base == "" || c.Key == "" {
		return fmt.Errorf("jellyfin URL and API key are required")
	}
	resp, err := c.req(ctx, http.MethodGet, "/System/Info")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("jellyfin: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

func (c *Client) Refresh(ctx context.Context) error {
	if c.Base == "" || c.Key == "" {
		return nil
	}
	resp, err := c.req(ctx, http.MethodPost, "/Library/Refresh")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("jellyfin refresh: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

type Counts struct {
	Movies   int `json:"Movie"`
	Series   int `json:"Series"`
	Episodes int `json:"Episode"`
}

func (c *Client) Counts(ctx context.Context) (Counts, error) {
	var out Counts
	for typ, dst := range map[string]*int{"Movie": &out.Movies, "Series": &out.Series, "Episode": &out.Episodes} {
		u := fmt.Sprintf("%s/Items?Recursive=true&IncludeItemTypes=%s&Limit=1", c.Base, typ)
		resp, err := c.req(ctx, http.MethodGet, strings.TrimPrefix(u, c.Base))
		if err != nil {
			return out, err
		}
		var data struct {
			Total int `json:"TotalRecordCount"`
		}
		err = json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if err != nil {
			return out, err
		}
		*dst = data.Total
	}
	return out, nil
}
