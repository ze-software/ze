// Design: docs/contributing/rfc-conformance-gates.md -- interop evidence tier
// Related: rfc/carriers.go -- workflowCommand and scheduledActionsFrom
// Related: register.go -- the composition root that links every le area

package le_test

import (
	"testing"

	_ "github.com/ze-software/ze/internal/le"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// TestUnlinkedInteropAreasHoldNoDefaultOrNestedAction proves the full le
// registry matches what internal/le/rfc and internal/le/test/health see
// without blank-importing internal/le/test/deployment or
// internal/le/test/integration.
//
// VALIDATES: neither `test integration` nor `test deployment` declares a
// Default: true verb or a KindWords nested-command parameter, and every
// registered area that declares a KindWords parameter is `test qemu` (already
// linked into internal/le/rfc by production code).
// PREVENTS: a future Default verb or KindWords wrapper in an unlinked area
// silently diverging between the full le binary and rfc/test-health unit tests.
func TestUnlinkedInteropAreasHoldNoDefaultOrNestedAction(t *testing.T) {
	unlinkedInterop := []string{"test integration", "test deployment"}
	for _, area := range unlinkedInterop {
		list, ok := leroot.ActionsOf(area)
		if !ok {
			t.Fatalf("full le registry has no action table for %q", area)
		}
		for _, row := range list.Actions {
			if row.Default {
				t.Errorf("%s/%s declares Default: true; rfc and test/health unit tests do not link %q",
					area, row.Verb, area)
			}
			for _, param := range row.Parameters {
				if param.Kind == leaction.KindWords {
					t.Errorf("%s/%s parameter %q declares KindWords; rfc and test/health unit tests do not link %q",
						area, row.Verb, param.Keyword, area)
				}
			}
		}
	}

	// Every KindWords wrapper across the full le binary must be linked into
	// internal/le/rfc so scheduledActionsFrom sees its live table.
	linkedInRFC := map[string]bool{"test qemu": true}
	for _, area := range leroot.Owned() {
		list, ok := leroot.ActionsOf(area)
		if !ok {
			continue
		}
		for _, row := range list.Actions {
			for _, param := range row.Parameters {
				if param.Kind == leaction.KindWords && !linkedInRFC[area] {
					t.Errorf("%s/%s parameter %q declares KindWords, which is not linked into internal/le/rfc",
						area, row.Verb, param.Keyword)
				}
			}
		}
	}
}
