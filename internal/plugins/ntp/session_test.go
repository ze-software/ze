// VALIDATES: what the plugin keeps from one worker to the next: the servers each
// interface unit learned, which news calls for a round, how soon a server may be
// asked again, whether the clock was corrected, and what a saved time that
// cannot be read tells the operator. It also covers the time limit of one query.
// PREVENTS: two interfaces whose leases name different servers replacing each
// other's list at each renewal, and a name that does not resolve holding a
// reload.

package ntp

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: Ze asks the servers of every unit in one order, and a renewal that
// repeats them, in another order too, is no news.
// PREVENTS: two uplinks making Ze query its servers at each renewal of either.
func TestEachUnitKeepsItsOwnServers(t *testing.T) {
	eth0, vlan, eth1 := leaseUnit{"eth0", "0"}, leaseUnit{"eth0", "100"}, leaseUnit{"eth1", "0"}
	l := newLearnedServers()
	for _, step := range []struct {
		what    string
		unit    leaseUnit
		servers []string
		isNew   bool
		union   []string
		news    bool
	}{
		{"first lease", eth1, []string{"c"}, true, []string{"c"}, true},
		{"lease of another interface", eth0, []string{"b", "a"}, true, []string{"a", "b", "c"}, true},
		{"renewal of the first", eth1, []string{"c"}, false, []string{"a", "b", "c"}, false},
		{"renewal in another order", eth0, []string{"a", "b"}, false, []string{"a", "b", "c"}, false},
		{"another unit of one interface", vlan, []string{"a", "d"}, false, []string{"a", "b", "c", "d"}, true},
		{"renewal that names none", eth0, nil, false, []string{"a", "b", "c", "d"}, false},
		{"new lease with the same servers", eth1, []string{"c"}, true, []string{"a", "b", "c", "d"}, true},
		{"other servers", eth0, []string{"e"}, false, []string{"a", "c", "d", "e"}, true},
	} {
		l.record(step.unit, step.servers, step.isNew)
		union, _ := l.snapshot()
		assert.Equal(t, step.union, union, step.what)
		assert.Len(t, l.news, map[bool]int{false: 0, true: 1}[step.news], step.what)
		if step.news {
			<-l.news
		}
	}
}

// VALIDATES: which news calls for a round before the schedule does.
// PREVENTS: a new lease sending a query from a client that is synchronized, or
// one whose servers the configuration names.
func TestOnlySomeNewsOwesARound(t *testing.T) {
	unit := leaseUnit{name: "eth0", unit: "0"}
	for _, tc := range []struct {
		name         string
		configured   []string
		synchronized bool
		servers      []string
		isNew        bool
		want         bool
	}{
		{"other servers", nil, true, []string{"new"}, false, true},
		{"the same servers", nil, false, []string{"old"}, false, false},
		{"a new lease before the first synchronization", nil, false, []string{"old"}, true, true},
		{"a new lease after it", nil, true, []string{"old"}, true, false},
		{"other servers beside a configured one", []string{"srv"}, false, []string{"new"}, false, false},
		{"a new lease beside a configured one", []string{"srv"}, false, []string{"new"}, true, true},
		{"the same after the first synchronization", []string{"srv"}, true, []string{"new"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _ := newRoundWorker(t, ntpConfig{Servers: tc.configured})
			answerFrom(nil)
			learn(w, "old")
			w.doSync(loggerPtr.Load())
			w.session.synchronized.Store(tc.synchronized)
			require.False(t, w.roundOwed())
			w.session.learned.record(unit, tc.servers, tc.isNew)
			assert.Equal(t, tc.want, w.roundOwed())
		})
	}
}

// VALIDATES: when another interface brings a server, Ze asks that server at once
// and not the one it has just asked.
// PREVENTS: each change of the list asking every server again.
func TestAnAddedServerIsAskedAlone(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{IntervalSec: 3600})
	asked := map[string]int{}
	ntpQueryFn = func(addr string) (*ntp.Response, error) {
		asked[addr]++
		return validNTPResponse(5 * time.Millisecond), nil
	}
	learn(w, "first")
	require.True(t, w.doSync(loggerPtr.Load()))

	w.session.learned.record(leaseUnit{name: "eth1", unit: "0"}, []string{"second"}, true)
	hold(t, w)
	require.True(t, w.waitForRound())
	require.True(t, w.doSync(loggerPtr.Load()))
	assert.Equal(t, map[string]int{"first": 1, "second": 1}, asked)
}

// VALIDATES: a server that said RATE and is then silent keeps its longer
// interval, and a usable reply ends it.
// PREVENTS: one lost packet withdrawing what the server asked for.
func TestSilenceKeepsTheIntervalOfARate(t *testing.T) {
	p := newServerPace()
	p.answered("srv", testNow, time.Hour)
	assert.True(t, p.due("srv", testNow))
	p.rateExceeded("srv", testNow, time.Hour)
	assert.Equal(t, 2*time.Hour, p.remaining("srv", testNow))

	later := testNow.Add(2 * time.Hour)
	p.unanswered("srv", later)
	assert.Equal(t, 2*time.Hour, p.remaining("srv", later))
	assert.True(t, p.isSlowed("srv"))

	later = later.Add(2 * time.Hour)
	p.answered("srv", later, time.Hour)
	assert.False(t, p.isSlowed("srv"))
	p.rateExceeded("srv", later, time.Hour)
	assert.Equal(t, 2*time.Hour, p.remaining("srv", later), "the interval starts again from the configured one")
}

// VALIDATES: the pace of a server that left the list is dropped once it could be
// asked again, and not before.
// PREVENTS: a list that changes for years filling the memory of the router.
func TestThePaceOfADepartedServerEnds(t *testing.T) {
	p := newServerPace()
	p.rateExceeded("gone", testNow, 0)
	p.answered("kept", testNow, time.Hour)
	p.forget([]string{"kept"}, testNow.Add(pollIntervalMin-time.Second))
	assert.Len(t, p.servers, 2)
	p.forget([]string{"kept"}, testNow.Add(pollIntervalMin))
	assert.Len(t, p.servers, 1)
	assert.Contains(t, p.servers, "kept")
}

// VALIDATES: a client that has a time from neither the store nor a server saves
// nothing at its stop.
// PREVENTS: a wrong clock becoming the time the next start restores.
func TestAnUnsynchronizedClientSavesNothing(t *testing.T) {
	for _, trusted := range []bool{false, true} {
		store := &ntpStopStore{}
		w := newSyncWorker(ntpConfig{}, nil)
		w.state = store
		if trusted {
			w.session.trust(testNow, w.clock.Now())
		}
		close(w.done)
		require.Nil(t, finishNTPWorker(w))
		assert.Equal(t, trusted, len(store.keys) == 1, "trusted=%v", trusted)
	}
}

// VALIDATES: a stop saves the time the server gave plus the time that has passed
// since, whatever the system clock reads. The clock of this test stays 500 seconds
// away from the server's time, as one that somebody set wrong.
// PREVENTS: a clock set wrong after a synchronization coming back at the next
// start.
func TestAStopSavesTheTrustedTimeAndNotTheClock(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}})
	store := newTimeStore(t)
	w.state = store
	answerFrom(map[string]*ntp.Response{"srv": validNTPResponse(500 * time.Second)})
	require.True(t, w.doSync(loggerPtr.Load()))

	c, ok := w.clock.(*quickClock)
	require.True(t, ok)
	c.now = c.now.Add(time.Hour)
	close(w.done)
	require.Nil(t, finishNTPWorker(w))

	saved, err := loadTime(context.Background(), store)
	require.NoError(t, err)
	assert.Equal(t, testNow.Add(500*time.Second+time.Hour), saved.UTC())
}

// VALIDATES: the reading beside a trusted time keeps its monotonic part, on which
// the elapsed time is counted.
// PREVENTS: a conversion that drops it, so that a change of the system clock counts
// as time that has passed.
func TestATrustedTimeKeepsTheMonotonicReading(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}})
	w.clock = clock.RealClock{}
	answerFrom(map[string]*ntp.Response{"srv": validNTPResponse(500 * time.Second)})
	require.True(t, w.doSync(loggerPtr.Load()))
	assert.Contains(t, w.session.trusted.Load().reading.String(), " m=")
}

// VALIDATES: a stop that arrives during the last query of a round ends the worker
// there: the clock is not set and nothing is saved.
// PREVENTS: a reload that waits for a whole query and then for a save, which
// together take longer than the apply budget.
func TestAStopDuringTheLastQueryEndsTheRound(t *testing.T) {
	w, calls := newRoundWorker(t, ntpConfig{Servers: []string{"srv"}})
	store := &ntpStopStore{}
	w.state = store
	ntpQueryFn = func(string) (*ntp.Response, error) {
		w.requestStop()
		return validNTPResponse(500 * time.Second), nil
	}
	assert.False(t, w.doSync(loggerPtr.Load()))
	assert.Equal(t, clockCalls{}, *calls)
	assert.Empty(t, store.keys)
}

// VALIDATES: two server entries with one address are one server.
// PREVENTS: each round asking that server twice in a row.
func TestTwoEntriesWithOneAddressAreOneServer(t *testing.T) {
	cfg, err := parseNTPConfig(`{"environment":{"ntp":{"enabled":"true","server":{
		"a":{"address":"192.0.2.1","source-address":"auto"},"b":{"address":"192.0.2.2","source-address":"auto"},"c":{"address":"192.0.2.1","source-address":"auto"}}}}}`)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"192.0.2.1", "192.0.2.2"}, cfg.Servers)
}

// unreadableState is a store that refuses every read.
type unreadableState struct{ unavailableStateClient }

func (unreadableState) StateGet(context.Context, string) ([]byte, bool, error) {
	return nil, false, errors.New("test: the store is damaged")
}

// VALIDATES: a saved time that cannot be read is a warning with a code, and a
// store that is absent is not.
// PREVENTS: a router that restores nothing at each boot, with no line that says
// so.
func TestAnUnreadableSavedTimeIsAWarning(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state stateClient
		warns bool
	}{
		{"damaged store", unreadableState{}, true},
		{"no store", unavailableStateClient{}, false},
		{"no client", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, calls := newRoundWorker(t, ntpConfig{})
			w.state = tc.state
			var log bytes.Buffer
			w.restoreSavedTime(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn})))
			assert.Zero(t, calls.steps)
			if !tc.warns {
				assert.Empty(t, log.String())
				return
			}
			assert.Contains(t, log.String(), codeDoctorNTPTimePersistFailed)
			assert.Contains(t, log.String(), "the store is damaged")
		})
	}
}

// VALIDATES: the resolution of a server name has the time limit of the query. The
// resolver of this test blocks until the test ends, so only that limit can end the
// query.
// PREVENTS: a dead DNS server holding the worker, and the reload that waits for
// it, for as long as the resolver tries.
func TestResolvingAServerNameIsBounded(t *testing.T) {
	const limit = 500 * time.Millisecond
	lookedUp := make(chan struct{}, 1)
	release := make(chan struct{})
	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(ctx context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		select {
		case lookedUp <- struct{}{}:
		default: // the first one is enough
		}
		select {
		case <-ctx.Done():
			return nil, 0, "", ctx.Err()
		case <-release:
			return nil, 0, "", errors.New("test: no DNS server")
		}
	}))
	t.Cleanup(restoreDNS)

	answered := make(chan error, 1)
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		_, err := queryWithin("time.example", limit)
		answered <- err
	}()
	t.Cleanup(func() {
		close(release)
		<-returned // it reads the registered DNS client, which the next cleanup restores
	})

	guard := time.After(10 * time.Second)
	select {
	case <-lookedUp:
	case <-guard:
		t.Fatal("the name was not looked up")
	}
	select {
	case err := <-answered:
		require.Error(t, err)
	case <-guard:
		t.Fatal("the query still waits for the resolver")
	}
}
