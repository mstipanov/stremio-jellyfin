package realdebrid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mstipanov/stremio-jellyfin/internal/config"
)

const BaseURL = "https://api.real-debrid.com/rest/1.0"

type User struct {
	ID         int    `json:"id"`
	Username   string `json:"username"`
	Email      string `json:"email"`
	Type       string `json:"type"`
	Premium    int    `json:"premium"`
	Expiration string `json:"expiration"`
}

type File struct {
	ID       int    `json:"id"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Selected int    `json:"selected"`
}

type Torrent struct {
	ID       string   `json:"id"`
	Hash     string   `json:"hash"`
	Status   string   `json:"status"`
	Filename string   `json:"filename"`
	Links    []string `json:"links"`
	Files    []File   `json:"files"`
	Progress int      `json:"progress"`
}

type Client struct {
	Token string
	HTTP  *http.Client
	Base  string
	UA    string
}

func New(token string) *Client {
	return &Client{
		Token: token,
		HTTP:  &http.Client{Timeout: 15 * time.Second},
		Base:  BaseURL,
		UA:    "stremio-jellyfin/" + config.Version,
	}
}

func (c *Client) do(ctx context.Context, method, path string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("User-Agent", c.UA)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("real-debrid %s %s: %s: %.300s", method, path, resp.Status, string(data))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("real-debrid decode: %w", err)
		}
	}
	return nil
}

func (c *Client) User(ctx context.Context) (*User, error) {
	var u User
	if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (c *Client) AddMagnet(ctx context.Context, magnet string) (string, error) {
	var out struct {
		ID  string `json:"id"`
		URI string `json:"uri"`
	}
	err := c.do(ctx, http.MethodPost, "/torrents/addMagnet", url.Values{"magnet": {magnet}}, &out)
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("real-debrid returned no torrent id")
	}
	return out.ID, nil
}

func (c *Client) SelectAll(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/torrents/selectFiles/"+url.PathEscape(id), url.Values{"files": {"all"}}, nil)
}

func (c *Client) Torrent(ctx context.Context, id string) (*Torrent, error) {
	var t Torrent
	if err := c.do(ctx, http.MethodGet, "/torrents/info/"+url.PathEscape(id), nil, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (c *Client) Unrestrict(ctx context.Context, link string) (string, error) {
	var out struct {
		Download string `json:"download"`
	}
	if err := c.do(ctx, http.MethodPost, "/unrestrict/link", url.Values{"link": {link}}, &out); err != nil {
		return "", err
	}
	if out.Download == "" {
		return "", errors.New("real-debrid returned no download URL")
	}
	return out.Download, nil
}

// ResolveMagnet adds a magnet, selects files, waits for RD to mark it
// downloaded, and returns an unrestricted HTTPS URL.
func (c *Client) ResolveMagnet(ctx context.Context, magnet string, fileIdx int) (string, error) {
	id, err := c.AddMagnet(ctx, magnet)
	if err != nil {
		return "", err
	}
	if err := c.SelectAll(ctx, id); err != nil {
		return "", err
	}
	// Only cached torrents are useful here. If RD starts a real download,
	// move on to the next candidate instead of blocking the player for minutes.
	deadline := time.Now().Add(8 * time.Second)
	for {
		t, err := c.Torrent(ctx, id)
		if err != nil {
			return "", err
		}
		switch t.Status {
		case "downloaded":
			if len(t.Links) == 0 {
				return "", errors.New("real-debrid torrent has no links")
			}
			idx := fileIdx
			if idx < 0 || idx >= len(t.Links) {
				idx = 0
			}
			return c.Unrestrict(ctx, t.Links[idx])
		case "magnet_error", "error", "virus", "dead", "failed":
			return "", fmt.Errorf("real-debrid torrent %s: %s", id, t.Status)
		case "waiting_files_selection":
			// selectFiles is normally enough; retry briefly.
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("real-debrid torrent %s timed out at %s", id, t.Status)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (c *Client) String() string {
	return "real-debrid(" + strconv.Itoa(len(c.Token)) + " token chars)"
}
