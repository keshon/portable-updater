package release

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
)

type Alternative struct {
	Latest    string
	Candidate Selection
}

func (a *Alternative) Error() string {
	return "incomplete release " + a.Latest + "; compatible release " + a.Candidate.Tag + " requires confirmation"
}

// ResolveInteractive never substitutes a different build without a decision.
func (p GitHubProvider) ResolveInteractive(ctx context.Context, s Source, channel string, pin *Selection) (Selection, error) {
	if pin != nil {
		client, closeClient := releaseClient(p.Client)
		defer closeClient()
		var r Release
		if err := metadata(ctx, client, "https://api.github.com/repos/"+s.Repository+"/releases/tags/"+url.PathEscape(pin.Tag), &r); err != nil {
			return Selection{}, err
		}
		current, err := selectRelease([]Release{r}, s, channel)
		if err != nil {
			return Selection{}, err
		}
		if current.Tag != pin.Tag || current.Asset != pin.Asset || !slices.Equal(current.Companions, pin.Companions) {
			return Selection{}, errors.New("release files changed, preview again")
		}
		return current, nil
	}
	if !s.StrictLatest {
		return p.Latest(ctx, s, channel)
	}
	history, err := p.History(ctx, s.Repository, channel)
	if err != nil {
		return Selection{}, err
	}
	return compatible(history, s, channel)
}

func compatible(history []Release, s Source, channel string) (Selection, error) {
	if len(history) == 0 {
		return Selection{}, errors.New("no releases in this channel")
	}
	latest := history[0]
	selected, err := selectRelease([]Release{latest}, s, channel)
	if err == nil {
		return selected, nil
	}
	missing := false
	for _, pattern := range append([]string{s.AssetPattern}, s.CompanionPatterns...) {
		re, e := regexp.Compile(pattern)
		if e != nil {
			return Selection{}, e
		}
		count := 0
		for _, a := range latest.Assets {
			if re.MatchString(a.Name) {
				if validateRepositoryAsset(a, s) != nil {
					return Selection{}, err
				}
				count++
			}
		}
		if count > 1 {
			return Selection{}, err
		}
		if count == 0 {
			missing = true
		}
	}
	if !missing {
		return Selection{}, err
	}
	for _, r := range history[1:] {
		if r.Tag == latest.Tag || r.Tag == "" || r.Published.After(latest.Published) {
			continue
		}
		candidate, e := selectRelease([]Release{r}, s, channel)
		if e != nil {
			continue
		}

		return Selection{}, &Alternative{Latest: latest.Tag, Candidate: candidate}
	}
	return Selection{}, err
}
