// Design: docs/architecture/web-interface.md -- looking glass
// Related: query_limit.go -- beginQuery

package lg

import (
	"context"
	"errors"
	"testing"
	"time"
)

// VALIDATES: a query waits for its turn, stops waiting when its client leaves, and
// runs when another one ends.
// PREVENTS: visitors of an open looking glass reading many full tables at once.
func TestQueriesWaitForTheirTurn(t *testing.T) {
	var releases []func()
	for range queriesAtOnce {
		release, err := beginQuery(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	leaving, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := beginQuery(leaving); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a query past the bound answered %v", err)
	}
	releases[0]()
	release, err := beginQuery(t.Context())
	if err != nil {
		t.Fatalf("no turn came after a query ended: %v", err)
	}
	release()
	for _, end := range releases[1:] {
		end()
	}
}
