package release

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

func Repository(url string) (string, error) {
	repo := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(url, "https://github.com/"), "/"), ".git")
	if !regexp.MustCompile("^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$").MatchString(repo) || repo != strings.TrimSpace(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return "", errors.New("expected https://github.com/owner/project")
	}
	return repo, nil
}

func (p GitHubProvider) History(ctx context.Context, url, channel string) ([]Release, error) {
	repo, err := Repository(url)
	if err != nil {
		return nil, err
	}
	client, closeClient := releaseClient(p.Client)
	defer closeClient()
	var releases []Release
	err = metadata(ctx, client, "https://api.github.com/repos/"+repo+"/releases?per_page=30", &releases)
	if err != nil {
		return nil, err
	}
	var eligible []Release
	for _, r := range releases {
		if r.Draft || channel == "stable" && r.Prerelease || channel == "nightly" && !r.Prerelease {
			continue
		}
		eligible = append(eligible, r)
	}
	sort.SliceStable(eligible, func(i, j int) bool { return eligible[i].Published.After(eligible[j].Published) })
	if channel == "stable" {
		var latest Release
		if err := metadata(ctx, client, "https://api.github.com/repos/"+repo+"/releases/latest", &latest); err != nil {
			return nil, err
		}
		if latest.Draft || latest.Prerelease || latest.Tag == "" {
			return nil, errors.New("invalid stable release")
		}
		history := []Release{latest}
		for _, r := range eligible {
			if r.Tag != latest.Tag {
				history = append(history, r)
			}
		}
		return history, nil
	}
	if len(eligible) == 0 {
		return nil, errors.New("no eligible releases in recent history")
	}
	return eligible, nil
}

// AssetRule quotes literals. Only explicitly marked build and version fields vary.
func AssetRule(name string) (string, error) {
	lower := strings.ToLower(name)
	if strings.ContainsAny(name, "/\\") || !(strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".7z") || strings.HasSuffix(lower, ".tar.gz")) {
		return "", errors.New("choose a ZIP, tar.gz or 7z asset")
	}
	pattern := regexp.QuoteMeta(name)
	pattern = strings.ReplaceAll(pattern, regexp.QuoteMeta("{build}"), "[0-9]+")
	pattern = strings.ReplaceAll(pattern, regexp.QuoteMeta("{version}"), "[0-9]+([.][0-9]+)*")
	if strings.ContainsAny(pattern, "{}") {
		return "", errors.New("unknown variable field")
	}
	return "^" + pattern + "$", nil
}

// Suggest only generalizes a build identifier that agrees with the release tag.
func Suggest(name string, history []Release) string {
	if len(history) < 2 {
		return name
	}
	tag := history[0].Tag
	if !regexp.MustCompile("^b[0-9]+$").MatchString(tag) || strings.Count(name, tag) != 1 {
		return name
	}
	for _, r := range history[1:] {
		if r.Tag == tag {
			continue
		}
		for _, a := range r.Assets {
			if a.Name == strings.Replace(name, tag, r.Tag, 1) {
				return strings.Replace(name, tag, "b{build}", 1)
			}
		}
	}
	return name
}

func CheckRules(history []Release, source Source) []string {
	var rows []string
	for _, r := range history {
		counts := []int{}
		for _, rule := range append([]string{source.AssetPattern}, source.CompanionPatterns...) {
			matcher, err := regexp.Compile(rule)
			if err != nil {
				return []string{err.Error()}
			}
			n := 0
			for _, a := range r.Assets {
				if matcher.MatchString(a.Name) {
					n++
				}
			}
			counts = append(counts, n)
		}
		rows = append(rows, fmt.Sprintf("%s matches per rule %v", r.Tag, counts))
	}
	return rows
}
