// Design: docs/architecture/web-interface.md -- looking glass
// Related: server.go -- queryCtx, the one way to the engine

package lg

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// queriesAtOnce is how many looking glass queries the engine answers at a
	// time. A looking glass can be open to anybody, and one query can read and hold
	// a full table.
	queriesAtOnce = 8

	// queryWait is how long a query waits for its turn.
	queryWait = 10 * time.Second
)

// errQueriesBusy refuses a query that waited queryWait for its turn.
var errQueriesBusy = errors.New("lg server: too many looking glass queries at once")

// querying holds a place for each query that runs.
var querying = make(chan struct{}, queriesAtOnce)

// beginQuery takes a place among the running queries, and waits for one only when
// every place is taken. The caller MUST call release when its query ends.
func beginQuery(ctx context.Context) (release func(), err error) {
	// The free place comes first: a select with the wait picks one at random when
	// the client already left, so the same request had two different ends.
	select {
	case querying <- struct{}{}:
		return endQuery, nil
	default:
	}
	wait, cancel := context.WithTimeout(ctx, queryWait)
	defer cancel()
	select {
	case querying <- struct{}{}:
		return endQuery, nil
	case <-wait.Done():
		if ctx.Err() != nil {
			return nil, fmt.Errorf("lg server: the client left: %w", ctx.Err())
		}
		return nil, errQueriesBusy
	}
}

// endQuery gives back the place that beginQuery took.
func endQuery() { <-querying }
