package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/httpx"
)

type Source struct {
	StrictLatest      bool      `json:"-"`
	Provider          string    `json:"provider"`
	Repository        string    `json:"repository"`
	AssetPattern      string    `json:"asset_pattern"`
	Host              string    `json:"host,omitempty"`
	Checksum          string    `json:"checksum,omitempty"`
	Feed              *JSONFeed `json:"feed,omitempty"`
	CompanionPatterns []string  `json:"companion_patterns,omitempty"`
}
type Asset struct {
	Name      string `json:"name"`
	URL       string `json:"browser_download_url"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	ID        int64  `json:"id,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}
type Release struct {
	Tag        string    `json:"tag_name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Published  time.Time `json:"published_at"`
	Assets     []Asset   `json:"assets"`
}
type Selection struct {
	Tag        string  `json:"tag"`
	Asset      Asset   `json:"asset"`
	Companions []Asset `json:"companions,omitempty"`
}
type ReleaseProvider interface {
	Latest(context.Context, Source, string) (Selection, error)
}
type GitHubProvider struct{ Client *http.Client }

func metadata(ctx context.Context, client *http.Client, url string, target any) error {
	req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return e
	}
	req.Header.Set("User-Agent", "PortableUpdaterPilot/0.1")
	req.Header.Set("Accept", "application/vnd.github+json")
	if token := os.Getenv("UPDATER_GITHUB_TOKEN"); token != "" && req.URL.Scheme == "https" && req.URL.Host == "api.github.com" && strings.HasPrefix(req.URL.Path, "/repos/") {
		req.Header.Set("Authorization", "Bearer "+token)
		// Never forward the token to an asset host or a custom feed.
		scoped := *client
		scoped.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &scoped
	}
	response, e := client.Do(req)
	if e != nil {
		return e
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return fmt.Errorf("release lookup returned HTTP %d", response.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 8<<20))
	decoder.UseNumber()
	return decoder.Decode(target)
}
func (p GitHubProvider) Latest(ctx context.Context, source Source, channel string) (Selection, error) {
	client, closeClient := releaseClient(p.Client)
	defer closeClient()
	var releases []Release
	url := "https://api.github.com/repos/" + source.Repository + "/releases"
	if channel == "stable" {
		var r Release
		if e := metadata(ctx, client, url+"/latest", &r); e != nil {
			return Selection{}, e
		}
		releases = []Release{r}
	} else {
		if e := metadata(ctx, client, url+"?per_page=30", &releases); e != nil {
			return Selection{}, e
		}
	}
	return selectRelease(releases, source, channel)
}
func selectRelease(releases []Release, source Source, channel string) (Selection, error) {
	selected, err := selectRepositoryRelease(releases, source, channel)
	if err != nil {
		return Selection{}, &SelectionError{cause: err, details: selectionDetails(releases, source, channel)}
	}
	return selected, nil
}

func selectRepositoryRelease(releases []Release, source Source, channel string) (Selection, error) {
	pattern, e := regexp.Compile(source.AssetPattern)
	if e != nil {
		return Selection{}, e
	}
	sort.Slice(releases, func(i, j int) bool { return releases[i].Published.After(releases[j].Published) })
	for _, r := range releases {
		if r.Draft || (channel == "stable" && r.Prerelease) || (channel == "nightly" && !r.Prerelease) {
			continue
		}
		var assets []Asset
		for _, a := range r.Assets {
			if pattern.MatchString(a.Name) {
				assets = append(assets, a)
			}
		}
		if source.StrictLatest && len(assets) == 0 {
			return Selection{}, fmt.Errorf("no matching asset in %s, review selection", r.Tag)
		}
		if len(assets) > 1 {
			return Selection{}, errors.New("upstream package selection is ambiguous")
		}
		if len(assets) == 1 {
			selection := Selection{Tag: r.Tag, Asset: assets[0]}
			seen := map[string]bool{strings.ToLower(assets[0].Name): true}
			for _, expression := range source.CompanionPatterns {
				matcher, e := regexp.Compile(expression)
				if e != nil {
					return Selection{}, e
				}
				var matches []Asset
				for _, asset := range r.Assets {
					if matcher.MatchString(asset.Name) {
						matches = append(matches, asset)
					}
				}
				if len(matches) != 1 {
					return Selection{}, fmt.Errorf("companion package selection matched %d assets; expected one", len(matches))
				}
				key := strings.ToLower(matches[0].Name)
				if seen[key] {
					return Selection{}, errors.New("a release asset was selected more than once")
				}
				seen[key] = true
				selection.Companions = append(selection.Companions, matches[0])
			}
			for _, asset := range append([]Asset{selection.Asset}, selection.Companions...) {
				if err := validateRepositoryAsset(asset, source); err != nil {
					return Selection{}, err
				}
			}
			return selection, nil
		}
	}
	return Selection{}, errors.New("no matching portable package found for the configured channel")
}

func Supports(name string) bool {
	switch name {
	case "github", "forgejo", "json-feed":
		return true
	}
	return false
}

func Lookup(name string) (ReleaseProvider, error) {
	switch name {
	case "github":
		return GitHubProvider{}, nil
	case "forgejo":
		return ForgejoProvider{}, nil
	case "json-feed":
		return JSONFeedProvider{}, nil
	}
	return nil, fmt.Errorf("unsupported release provider: %s", name)
}

// A supplied client is borrowed; the provider closes only transports it creates.
func releaseClient(client *http.Client) (*http.Client, func()) {
	if client != nil {
		return client, func() {}
	}
	client = httpx.NewClient()
	return client, client.CloseIdleConnections
}

func validateRepositoryAsset(a Asset, source Source) error {
	if _, err := files.Relative(a.Name); err != nil || strings.ContainsAny(a.Name, "/\\") {
		return errors.New("unsafe upstream filename")
	}
	host := "https://github.com"
	if source.Provider == "forgejo" {
		host = source.Host
	}
	if !strings.HasPrefix(a.URL, host+"/"+source.Repository+"/releases/download/") {
		return errors.New("unexpected upstream download URL")
	}
	if a.Digest == "" && source.Checksum == "when-published" {
		// No publisher identity is claimed for the locally computed cache digest.
	} else if !regexp.MustCompile(`^sha256:[a-f0-9]{64}$`).MatchString(a.Digest) {
		return errors.New("upstream SHA-256 is missing; current application kept")
	}
	if a.Size <= 0 || a.Size > 2<<30 {
		return errors.New("upstream package size is outside limits")
	}
	return nil
}
