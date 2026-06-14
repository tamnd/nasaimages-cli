// Package nasaimages is the library behind the nasaimages command line:
// the HTTP client, request shaping, and typed data models for the NASA Image
// and Video Library API.
//
// The Client sets a real User-Agent, paces requests, and retries transient
// failures (429 and 5xx) with exponential backoff. Two operations are provided:
// search the NASA media archive and retrieve asset file lists by NASA ID.
package nasaimages

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// Host is the API host this client talks to.
const Host = "images-api.nasa.gov"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// Config holds tunable knobs for the HTTP client.
type Config struct {
	BaseURL   string
	UserAgent string
	Rate      time.Duration
	Timeout   time.Duration
	Retries   int
}

// DefaultConfig returns sensible defaults for production use.
func DefaultConfig() Config {
	return Config{
		BaseURL:   BaseURL,
		UserAgent: "nasaimages-cli/0.1.0 (github.com/tamnd/nasaimages-cli)",
		Rate:      200 * time.Millisecond,
		Timeout:   30 * time.Second,
		Retries:   3,
	}
}

// Client talks to the NASA Image and Video Library API over HTTP.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	last time.Time
}

// NewClient returns a Client configured with cfg.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// Asset is a single media item from the NASA archive.
type Asset struct {
	NasaID      string   `json:"nasa_id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	MediaType   string   `json:"media_type"`
	DateCreated string   `json:"date_created"`
	Keywords    []string `json:"keywords"`
	Thumbnail   string   `json:"thumbnail,omitempty"`
}

// AssetFile is a single file URL within an asset's collection.
type AssetFile struct {
	Href string `json:"href"`
}

// SearchParams controls what the Search method queries for.
type SearchParams struct {
	Query     string
	MediaType string // "image", "video", "audio", or "" for all
	Limit     int
	YearStart string
	YearEnd   string
}

// internal response shapes

type searchResponse struct {
	Collection struct {
		Items []struct {
			Data  []Asset    `json:"data"`
			Links []itemLink `json:"links"`
		} `json:"items"`
		Metadata struct {
			TotalHits int `json:"total_hits"`
		} `json:"metadata"`
	} `json:"collection"`
}

type itemLink struct {
	Href   string `json:"href"`
	Rel    string `json:"rel"`
	Render string `json:"render"`
}

type assetResponse struct {
	Collection struct {
		Items []AssetFile `json:"items"`
	} `json:"collection"`
}

// Search returns media assets matching the given parameters.
func (c *Client) Search(ctx context.Context, p SearchParams) ([]Asset, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	pageSize := limit
	if pageSize > 100 {
		pageSize = 100
	}

	var out []Asset
	page := 1
	for {
		rawURL := c.buildSearchURL(p, page, pageSize)
		b, err := c.get(ctx, rawURL)
		if err != nil {
			return nil, err
		}
		var resp searchResponse
		if err := json.Unmarshal(b, &resp); err != nil {
			return nil, fmt.Errorf("decode search: %w", err)
		}
		items := resp.Collection.Items
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			if len(item.Data) == 0 {
				continue
			}
			a := item.Data[0]
			// Extract thumbnail from links where rel == "preview"
			for _, l := range item.Links {
				if l.Rel == "preview" {
					a.Thumbnail = l.Href
					break
				}
			}
			out = append(out, a)
			if len(out) >= limit {
				break
			}
		}
		if len(out) >= limit {
			break
		}
		// If the page returned fewer items than requested, we're at the last page.
		if len(items) < pageSize {
			break
		}
		page++
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// AssetFiles returns the list of file URLs for a given NASA asset ID.
func (c *Client) AssetFiles(ctx context.Context, nasaID string) ([]AssetFile, error) {
	rawURL := c.cfg.BaseURL + "/asset/" + url.PathEscape(nasaID)
	b, err := c.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	var resp assetResponse
	if err := json.Unmarshal(b, &resp); err != nil {
		return nil, fmt.Errorf("decode asset: %w", err)
	}
	return resp.Collection.Items, nil
}

func (c *Client) buildSearchURL(p SearchParams, page, pageSize int) string {
	params := url.Values{}
	params.Set("q", p.Query)
	params.Set("page_size", fmt.Sprintf("%d", pageSize))
	params.Set("page", fmt.Sprintf("%d", page))
	if p.MediaType != "" {
		params.Set("media_type", p.MediaType)
	}
	if p.YearStart != "" {
		params.Set("year_start", p.YearStart)
	}
	if p.YearEnd != "" {
		params.Set("year_end", p.YearEnd)
	}
	return c.cfg.BaseURL + "/search?" + params.Encode()
}

// get fetches url and returns the response body. It paces and retries.
func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Rate <= 0 {
		return
	}
	if wait := c.cfg.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
