package release

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestLlamaCPPSelectsMatchingCUDAArchives(t *testing.T) {
	source := adapterSource(t, "llamacpp")
	names := []string{
		"llama-b12428-bin-win-cuda-13.5-x64.zip",
		"cudart-llama-bin-win-cuda-13.5-x64.zip",
		"llama-b12428-bin-win-cuda-13.5-arm64.zip",
		"cudart-llama-bin-win-cuda-13.5-arm64.zip",
		"llama-b12428-bin-win-cuda-12.4-x64.zip",
		"cudart-llama-bin-win-cuda-12.4-x64.zip",
	}
	var assets []Asset
	for _, name := range names {
		asset := testAsset([]byte(name), "https://github.com/ggml-org/llama.cpp/releases/download/b12428/"+name)
		asset.Name = name
		assets = append(assets, asset)
	}
	releases := []Release{{Tag: "b12428", Prerelease: true, Assets: assets}}
	body, err := json.Marshal(releases)
	if err != nil {
		t.Fatal(err)
	}
	client := mockHTTP(t, func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=30" {
			t.Fatalf("unexpected release endpoint: %s", request.URL)
		}
		return jsonResponse(string(body)), nil
	})

	provider := GitHubProvider{Client: client}
	selected, err := provider.Latest(context.Background(), source, "nightly")
	if err != nil {
		t.Fatal(err)
	}
	if selected.Asset.Name != names[0] || len(selected.Companions) != 1 || selected.Companions[0].Name != names[1] {
		t.Fatalf("unexpected CUDA archive pair: %+v", selected)
	}

	releases[0].Assets = assets[:1]
	_, err = selectRelease(releases, source, "nightly")
	if err == nil {
		t.Fatal("accepted application archive without its CUDA runtime")
	}
}
