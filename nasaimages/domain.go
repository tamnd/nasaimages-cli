package nasaimages

import (
	"context"
	"fmt"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

func init() { kit.Register(Domain{}) }

// Domain is the nasaimages kit driver. It carries no state; the per-run
// client is built by the factory Register hands to kit.
type Domain struct{}

// Info describes the scheme, hostnames, and the identity used in help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "nasaimages",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "nasaimages",
			Short:  "A command line for the NASA Image and Video Library.",
			Long: `A command line for the NASA Image and Video Library.

nasaimages reads public media from images-api.nasa.gov over plain HTTPS, shapes
it into clean records, and prints output that pipes into the rest of your tools.
No API key, nothing to run alongside it.

Search NASA's archive of images, videos, and audio, or retrieve all file URLs
for a specific asset by its NASA ID.`,
			Site: Host,
			Repo: "https://github.com/tamnd/nasaimages-cli",
		},
	}
}

// Register installs the client factory and all operations onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{Name: "search", Group: "read", List: true,
		Summary: "Search NASA images, videos, and audio",
		Args:    []kit.Arg{{Name: "query", Help: "search query"}}}, searchOp)

	kit.Handle(app, kit.OpMeta{Name: "asset", Group: "read", List: true,
		Summary: "Get all file URLs for a NASA asset",
		Args:    []kit.Arg{{Name: "nasa-id", Help: "NASA asset ID (e.g. as11-40-5931)"}}}, assetOp)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := DefaultConfig()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.Timeout = cfg.Timeout
	}
	return NewClient(c), nil
}

// --- input structs ---

type searchInput struct {
	Query     string  `kit:"arg" help:"search query"`
	Type      string  `kit:"flag" help:"media type: image, video, audio, or empty for all"`
	Limit     int     `kit:"flag,inherit" help:"max results"`
	From      string  `kit:"flag" help:"year start filter (YYYY)"`
	To        string  `kit:"flag" help:"year end filter (YYYY)"`
	Client    *Client `kit:"inject"`
}

type assetInput struct {
	NasaID string  `kit:"arg" help:"NASA asset ID"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func searchOp(ctx context.Context, in searchInput, emit func(Asset) error) error {
	params := SearchParams{
		Query:     in.Query,
		MediaType: in.Type,
		Limit:     in.Limit,
		YearStart: in.From,
		YearEnd:   in.To,
	}
	assets, err := in.Client.Search(ctx, params)
	if err != nil {
		return err
	}
	for _, a := range assets {
		if err := emit(a); err != nil {
			return err
		}
	}
	return nil
}

func assetOp(ctx context.Context, in assetInput, emit func(AssetFile) error) error {
	files, err := in.Client.AssetFiles(ctx, in.NasaID)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := emit(f); err != nil {
			return err
		}
	}
	return nil
}

// Classify turns a NASA asset ID into (type, id).
func (Domain) Classify(input string) (string, string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty nasaimages reference")
	}
	return "asset", input, nil
}

// Locate returns the live API URL for a (type, id).
func (Domain) Locate(t, id string) (string, error) {
	if t != "asset" {
		return "", errs.Usage("nasaimages has no resource type %q", t)
	}
	return fmt.Sprintf("%s/asset/%s", BaseURL, id), nil
}
