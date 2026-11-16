package release

import (
	"errors"
	"strings"
	"testing"
)

func TestSelectionFailureIncludesBoundedLogEvidence(t *testing.T) {
	t.Parallel()
	source := Source{Provider: "github", Repository: "owner/app", AssetPattern: `^old-name.zip$`}
	for _, prerelease := range []bool{true, false} {
		releases := []Release{{Tag: "new-build", Prerelease: prerelease, Assets: []Asset{{Name: "new-name.zip"}}}}
		_, err := selectRelease(releases, source, "nightly")
		var failure *SelectionError
		if !errors.As(err, &failure) {
			t.Fatalf("missing diagnostics: %v", err)
		}
		for _, evidence := range []string{"owner/app", "nightly", "old-name", "new-build", "new-name.zip", "prerelease="} {
			if !strings.Contains(failure.LogDetails(), evidence) {
				t.Fatalf("missing %s: %s", evidence, failure.LogDetails())
			}
		}
		if strings.Contains(failure.Error(), "new-name.zip") {
			t.Fatal("asset inventory leaked into console error")
		}
	}
	long := strings.Repeat("x", 20000)
	details := selectionDetails([]Release{{Tag: long}}, source, "nightly")
	if len(details) > 8220 || !strings.Contains(details, "truncated") {
		t.Fatal("diagnostics are unbounded")
	}
}
