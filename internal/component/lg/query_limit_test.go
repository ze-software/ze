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

// VALIDATES: a query takes a free place at once, and one whose client left is refused
// only when every place is taken.
// PREVENTS: the same request reaching the engine on one run and not on the next.
func TestAFreePlaceIsTakenWithoutWaiting(t *testing.T) {
	left, cancel := context.WithCancel(t.Context())
	cancel()
	for range 100 {
		release, err := beginQuery(left)
		if err != nil {
			t.Fatalf("refused with a free place: %v", err)
		}
		release()
	}

	for range queriesAtOnce {
		release, err := beginQuery(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
	}
	if _, err := beginQuery(left); !errors.Is(err, context.Canceled) {
		t.Errorf("a client that left gets %v when every place is taken, want %v", err, context.Canceled)
	}
}
