package release

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLinuxArchiveRule(t *testing.T) {
	rule, err := AssetRule("llama-b{build}-bin-ubuntu-x64.tar.gz")
	if err != nil || rule != `^llama-b[0-9]+-bin-ubuntu-x64\.tar\.gz$` {
		t.Fatal(rule, err)
	}
}
func TestBuildSelection(t *testing.T) {
	repo, err := Repository("https://github.com/owner/tool/")
	if err != nil || repo != "owner/tool" {
		t.Fatal(repo, err)
	}
	asset := func(name string) Asset {
		return Asset{Name: name, Size: 1, URL: "https://github.com/owner/tool/releases/download/v/" + name, Digest: "sha256:" + strings.Repeat("a", 64)}
	}
	history := []Release{
		{Tag: "b25", Published: time.Unix(25, 0), Assets: []Asset{asset("llama-b25-cuda-13.5.zip"), asset("runtime-13.5.zip")}},
		{Tag: "b24", Published: time.Unix(24, 0), Assets: []Asset{asset("llama-b24-cuda-13.5.zip"), asset("runtime-13.5.zip")}},
	}
	suggestion := Suggest(history[0].Assets[0].Name, history)
	if suggestion != "llama-b{build}-cuda-13.5.zip" {
		t.Fatal(suggestion)
	}
	main, err := AssetRule(suggestion)
	if err != nil {
		t.Fatal(err)
	}
	companion, err := AssetRule("runtime-13.5.zip")
	if err != nil {
		t.Fatal(err)
	}
	source := Source{Provider: "github", Repository: repo, StrictLatest: true, AssetPattern: main, CompanionPatterns: []string{companion}}
	if got := CheckRules(history, source); got[0] != "b25 matches per rule [1 1]" {
		t.Fatal(got)
	}
	if _, err = selectRelease(history, source, "latest"); err != nil {
		t.Fatal(err)
	}
	for _, assets := range [][]Asset{{asset("llama-b26-cuda-14.0.zip")}, {asset("llama-b26-cuda-13.5.zip")}, {asset("llama-b26-cuda-13.5.zip"), asset("llama-b27-cuda-13.5.zip")}} {
		history[0].Assets = assets
		if _, err = selectRelease(history, source, "latest"); err == nil {
			t.Fatal("unsafe fallback")
		}
	}
}

func TestHistoryUsesDesignatedStable(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		body := `[{"tag_name":"newer"},{"tag_name":"stable"}]`
		if strings.HasSuffix(r.URL.Path, "/latest") {
			body = `{"tag_name":"stable"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	history, err := (GitHubProvider{Client: client}).History(context.Background(), "owner/project", "stable")
	if err != nil || len(history) != 2 || history[0].Tag != "stable" || history[1].Tag != "newer" {
		t.Fatal(history, err)
	}
}

func TestMetadataTokenScope(t *testing.T) {
	t.Setenv("UPDATER_GITHUB_TOKEN", "test-only")
	calls := 0
	client := mockHTTP(t, func(r *http.Request) (*http.Response, error) {
		calls++
		auth := r.Header.Get("Authorization")
		if r.URL.Host == "api.github.com" {
			if auth != "Bearer test-only" {
				t.Fatal("missing API authorization")
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://example.org/redirect"}}, Body: http.NoBody}, nil
		}
		if auth != "" {
			t.Fatal("sent API token outside GitHub")
		}
		return jsonResponse("{}"), nil
	})
	var result Release
	if err := metadata(t.Context(), client, "https://api.github.com/repos/a/b/releases/latest", &result); err == nil || calls != 1 {
		t.Fatal("followed authenticated redirect")
	}
	if err := metadata(t.Context(), client, "https://example.org/feed", &result); err != nil {
		t.Fatal(err)
	}
}
