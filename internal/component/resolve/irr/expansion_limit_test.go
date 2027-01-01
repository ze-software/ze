// Design: docs/architecture/resolve.md -- IRR client
// Related: client.go -- resolveASSetRecursive, whose expansion is bounded

package irr

import (
	"fmt"
	"strings"
	"testing"
)

// VALIDATES: an expansion ends with an error past maxExpandedSets sets, without one
// more query, and past maxExpandedASNs AS numbers.
// PREVENTS: a set that somebody registered to name others keeping the router asking.
func TestAnExpansionIsBounded(t *testing.T) {
	address, cleanup := fakeIRRServer(t, replyWith("A8\nAS4200000000\nC\n"))
	defer cleanup()
	client := mustNewIRR(t, address)

	seen := make(map[string]bool, maxExpandedSets)
	for i := range maxExpandedSets {
		seen[fmt.Sprintf("AS-%d", i)] = true
	}
	err := client.resolveASSetRecursive(t.Context(), "AS-NEXT", seen, map[uint32]bool{}, 1)
	if err == nil || !strings.Contains(err.Error(), "passes 20000 sets") {
		t.Errorf("one set too many answered %v", err)
	}

	result := make(map[uint32]bool, maxExpandedASNs)
	for i := range uint32(maxExpandedASNs) {
		result[i] = true
	}
	err = client.resolveASSetRecursive(t.Context(), "AS-NEXT", map[string]bool{}, result, 1)
	if err == nil || !strings.Contains(err.Error(), "passes 200000 AS numbers") {
		t.Errorf("one AS number too many answered %v", err)
	}
}
