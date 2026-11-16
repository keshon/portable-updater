package release

import (
	"fmt"
	"strings"
)

// SelectionError keeps release evidence in logs without flooding console output.
type SelectionError struct {
	cause   error
	details string
}

func (e *SelectionError) Error() string      { return e.cause.Error() }
func (e *SelectionError) Unwrap() error      { return e.cause }
func (e *SelectionError) LogDetails() string { return e.details }

func selectionDetails(releases []Release, source Source, channel string) string {
	var log strings.Builder
	fmt.Fprintf(&log, "Release selection: provider=%s repository=%s channel=%s\nAsset pattern: %s\nCompanion patterns: %q\nFetched releases: %d\n", source.Provider, source.Repository, channel, source.AssetPattern, source.CompanionPatterns, len(releases))
	for i, release := range releases {
		if i == 3 {
			fmt.Fprintln(&log, "Additional releases omitted.")
			break
		}
		fmt.Fprintf(&log, "Release %s: draft=%t prerelease=%t assets=%d\n", release.Tag, release.Draft, release.Prerelease, len(release.Assets))
		for j, asset := range release.Assets {
			if j == 64 {
				fmt.Fprintln(&log, "Additional assets omitted.")
				break
			}
			fmt.Fprintf(&log, "  %q\n", asset.Name)
		}
	}
	const maxDetails = 8192
	details := log.String()
	if len(details) > maxDetails {
		return details[:maxDetails] + "\nDetails truncated."
	}
	return details
}
