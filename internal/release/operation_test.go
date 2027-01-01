package release

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInteractiveReleaseSelection(t *testing.T) {
	s := Source{Provider: "github", Repository: "owner/tool", StrictLatest: true, AssetPattern: "^tool-[0-9]+[.]zip$", CompanionPatterns: []string{"^runtime[.]zip$"}}
	asset := func(name string) Asset {
		return Asset{Name: name, Size: 42, Digest: "sha256:" + strings.Repeat("a", 64), URL: "https://github.com/owner/tool/releases/download/v/" + name}
	}
	complete := Release{Tag: "b10", Prerelease: true, Published: time.Unix(10, 0), Assets: []Asset{asset("tool-10.zip"), asset("runtime.zip")}}
	latest := Release{Tag: "b12", Prerelease: true, Published: time.Unix(12, 0), Assets: []Asset{asset("runtime.zip")}}
	history := []Release{latest, {Tag: "b11", Prerelease: true, Published: time.Unix(11, 0), Assets: []Asset{asset("tool-11.zip")}}, complete}
	lookup := 0
	p := GitHubProvider{Client: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		var response any
		switch r.URL.Path {
		case "/repos/owner/tool/releases":
			lookup++
			response = history
		case "/repos/owner/tool/releases/tags/b10":
			response = complete
		default:
			t.Fatal(r.URL)
		}
		b, _ := json.Marshal(response)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})}}
	ctx := context.Background()
	selection, err := p.ResolveInteractive(ctx, s, "nightly", nil)
	var offer *Alternative
	if !errors.As(err, &offer) || selection.Tag != "" || offer.Latest != "b12" || offer.Candidate.Tag != "b10" {
		t.Fatal(selection, err)
	}
	history[0].Assets = append(history[0].Assets, asset("tool-12.zip"))
	pinned, err := p.ResolveInteractive(ctx, s, "nightly", &offer.Candidate)
	if err != nil || pinned.Tag != "b10" || lookup != 1 {
		t.Fatal(pinned, err, lookup)
	}
	next, err := p.ResolveInteractive(ctx, s, "nightly", nil)
	if err != nil || next.Tag != "b12" {
		t.Fatal(next, err)
	}
	complete.Assets[1].Digest = "sha256:" + strings.Repeat("b", 64)
	if _, err = p.ResolveInteractive(ctx, s, "nightly", &offer.Candidate); err == nil {
		t.Fatal("changed companion accepted")
	}
	history[0].Assets[0].Digest = ""
	if _, err = p.ResolveInteractive(ctx, s, "nightly", nil); err == nil || errors.As(err, &offer) {
		t.Fatal("missing digest treated as incomplete release")
	}
	history[0].Assets = []Asset{asset("tool-12.zip"), asset("tool-13.zip")}
	if _, err = p.ResolveInteractive(ctx, s, "nightly", nil); err == nil || errors.As(err, &offer) {
		t.Fatal("ambiguous match offered fallback")
	}
}
