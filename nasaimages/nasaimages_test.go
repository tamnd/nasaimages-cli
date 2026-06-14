package nasaimages_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/nasaimages-cli/nasaimages"
)

func newTestClient(ts *httptest.Server) *nasaimages.Client {
	cfg := nasaimages.DefaultConfig()
	cfg.BaseURL = ts.URL
	cfg.Rate = 0
	return nasaimages.NewClient(cfg)
}

const mockSearchResponse = `{
  "collection": {
    "items": [
      {
        "data": [{
          "nasa_id": "as11-40-5931",
          "title": "APOLLO 11 HASSELBLAD IMAGE",
          "description": "View of the Moon from Apollo 11.",
          "media_type": "image",
          "date_created": "1969-07-20T00:00:00Z",
          "keywords": ["moon","apollo"]
        }],
        "links": [{"href": "https://images-assets.nasa.gov/image/as11-40-5931/as11-40-5931~thumb.jpg", "rel": "preview", "render": "image"}]
      },
      {
        "data": [{
          "nasa_id": "sts-61a-5-007",
          "title": "STS-61A CREW VIDEO",
          "description": "Crew footage from STS-61A mission.",
          "media_type": "video",
          "date_created": "1985-10-30T00:00:00Z",
          "keywords": ["space shuttle","crew"]
        }],
        "links": [{"href": "https://images-assets.nasa.gov/video/sts-61a-5-007/sts-61a-5-007~thumb.jpg", "rel": "preview", "render": "image"}]
      }
    ],
    "metadata": {"total_hits": 5881},
    "links": []
  }
}`

const mockAssetResponse = `{
  "collection": {
    "items": [
      {"href": "https://images-assets.nasa.gov/image/as11-40-5931/as11-40-5931~orig.jpg"},
      {"href": "https://images-assets.nasa.gov/image/as11-40-5931/as11-40-5931~large.jpg"},
      {"href": "https://images-assets.nasa.gov/image/as11-40-5931/as11-40-5931~medium.jpg"},
      {"href": "https://images-assets.nasa.gov/image/as11-40-5931/as11-40-5931~small.jpg"},
      {"href": "https://images-assets.nasa.gov/image/as11-40-5931/as11-40-5931~thumb.jpg"},
      {"href": "https://images-assets.nasa.gov/image/as11-40-5931/metadata.json"}
    ]
  }
}`

func TestSearchSendsUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua := r.Header.Get("User-Agent")
		if ua == "" {
			t.Error("request carried no User-Agent")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, mockSearchResponse)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, err := c.Search(context.Background(), nasaimages.SearchParams{Query: "apollo"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSearchParsesAssets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, mockSearchResponse)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	assets, err := c.Search(context.Background(), nasaimages.SearchParams{Query: "apollo", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 2 {
		t.Fatalf("len(assets) = %d, want 2", len(assets))
	}
	if assets[0].Title != "APOLLO 11 HASSELBLAD IMAGE" {
		t.Errorf("assets[0].Title = %q, unexpected", assets[0].Title)
	}
	if assets[0].MediaType != "image" {
		t.Errorf("assets[0].MediaType = %q, want image", assets[0].MediaType)
	}
	if assets[0].Thumbnail == "" {
		t.Error("assets[0].Thumbnail is empty, want non-empty")
	}
	if assets[1].MediaType != "video" {
		t.Errorf("assets[1].MediaType = %q, want video", assets[1].MediaType)
	}
}

func TestSearchWithTypeFilter(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, mockSearchResponse)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, err := c.Search(context.Background(), nasaimages.SearchParams{
		Query:     "moon",
		MediaType: "image",
		Limit:     5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "media_type=image") {
		t.Errorf("query %q does not contain media_type=image", gotQuery)
	}
}

func TestAssetFilesParsesFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "as11-40-5931") {
			t.Errorf("unexpected path %q, want asset/as11-40-5931", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, mockAssetResponse)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	files, err := c.AssetFiles(context.Background(), "as11-40-5931")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 6 {
		t.Fatalf("len(files) = %d, want 6", len(files))
	}
	if !strings.Contains(files[0].Href, "as11-40-5931~orig.jpg") {
		t.Errorf("files[0].Href = %q, want href containing as11-40-5931~orig.jpg", files[0].Href)
	}
}

func TestRetryOn503(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, mockSearchResponse)
	}))
	defer srv.Close()

	cfg := nasaimages.DefaultConfig()
	cfg.BaseURL = srv.URL
	cfg.Rate = 0
	cfg.Retries = 5
	c := nasaimages.NewClient(cfg)

	start := time.Now()
	_, err := c.Search(context.Background(), nasaimages.SearchParams{Query: "apollo"})
	if err != nil {
		t.Fatal(err)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}
