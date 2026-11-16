package release

import (
	"context"
	"net/http"
)

type ForgejoProvider struct{ Client *http.Client }

func (p ForgejoProvider) Latest(ctx context.Context, source Source, channel string) (Selection, error) {
	client, closeClient := releaseClient(p.Client)
	defer closeClient()
	endpoint := source.Host + "/api/v1/repos/" + source.Repository + "/releases"
	var releases []Release
	if channel == "stable" || channel == "latest" {
		var release Release
		if e := metadata(ctx, client, endpoint+"/latest", &release); e != nil {
			return Selection{}, e
		}
		releases = []Release{release}
	} else {
		if e := metadata(ctx, client, endpoint+"?limit=30", &releases); e != nil {
			return Selection{}, e
		}
	}
	return selectRelease(releases, source, channel)
}
