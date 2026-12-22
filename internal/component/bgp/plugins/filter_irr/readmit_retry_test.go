// Design: docs/architecture/bgp/filter-irr.md -- the worker while the engine refuses its peer rows
// Related: readmit.go -- run, pass and readmitRetry
// Related: readmit_engine.go -- unsettledOr, which recognizes the refusal

package filter_irr

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unsettledEngine refuses the peer rows, as the engine does, until settledAt.
type unsettledEngine struct {
	*fakeReadmitEngine
	settledAt time.Time
	refused   atomic.Int64
}

func (e *unsettledEngine) session(ctx context.Context, peer netip.Addr) (peerSession, error) {
	if time.Now().Before(e.settledAt) {
		e.refused.Add(1)
		return peerSession{}, unsettledOr(errors.New(peersUnsettledText + "a config transaction is in flight"))
	}
	return e.fakeReadmitEngine.session(ctx, peer)
}

// admitEverything is a source whose one list admits every prefix these tests hold.
type admitEverything struct{}

func (admitEverything) heldLists(session) ([]*irrPrefixList, bool) { return nil, true }

func (admitEverything) readmissionOf(session) (readmission, bool) { return readmission{}, false }

// workingOn runs the worker over engine with one admitted prefix held, and answers
// it with the function that stops it. The timer never ticks in the test.
func workingOn(engine readmitEngine) (*readmitter, func()) {
	r := newReadmitter(engine, admitEverything{}, time.Hour)
	holdPrefixes(r, netip.MustParseAddr(readmitTestPeer), "ipv4/unicast", []netip.Prefix{netip.MustParsePrefix(prefixOne)})
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		r.run(stop)
	}()
	return r, func() {
		close(stop)
		<-done
	}
}

// VALIDATES: a list that arrives while a config transaction is in flight wakes the
// worker, the engine refuses it, and the worker asks again within readmitRetryMax
// of the end of the transaction, after a few tries and never in a loop.
// PREVENTS: an admitted prefix left rejected until the worker's next minute.
// METHOD: synctest's clock; the transaction ends after five seconds.
// MUTATION: answer nil from readmit for errReadmitUnsettled.
func TestARefusedReadIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const inFlight = 5 * time.Second
		began := time.Now()
		engine := &unsettledEngine{fakeReadmitEngine: newFakeReadmitEngine(), settledAt: began.Add(inFlight)}
		worker, stop := workingOn(engine)
		defer stop()
		worker.notify()
		<-engine.sent
		assert.LessOrEqual(t, time.Since(began), inFlight+readmitRetryMax)
		assert.LessOrEqual(t, engine.refused.Load(), int64(6))
		synctest.Wait()
		assert.Zero(t, worker.heldCount())
	})
}

// VALIDATES: the tries are bounded: while the engine refuses for ever, the worker
// stops after readmitRetries of them, keeps what it holds, and starts again at the
// completion of the transaction.
// PREVENTS: a worker that asks the engine every two seconds for as long as a
// transaction hangs, each time one ERROR line in the log.
// MUTATION: never count down readmitRetry.left.
func TestRefusedReadsAreBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const inFlight = 50 * time.Minute
		began := time.Now()
		engine := &unsettledEngine{fakeReadmitEngine: newFakeReadmitEngine(), settledAt: began.Add(inFlight)}
		worker, stop := workingOn(engine)
		defer stop()
		worker.notify()
		time.Sleep(inFlight) // sleep(timer): synctest advances its own clock past every retry; no real time passes
		synctest.Wait()
		assert.Equal(t, int64(readmitRetries+1), engine.refused.Load())
		assert.Equal(t, 1, worker.heldCount())

		worker.notifyCompleted()
		<-engine.sent
		assert.Equal(t, inFlight+readmitRetryMin, time.Since(began))
	})
}

// VALIDATES: a completed transaction is served after readmitRetryMin, not at once:
// the engine answers config-complete before it ends the transaction, so the worker
// meets no refusal on a commit that ends promptly.
// PREVENTS: an ERROR line from the engine on every commit with prefixes held.
// MUTATION: run the pass at once on readmitter.completed.
func TestCompletionWaitsForTheEngineToSettle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		engine := &unsettledEngine{fakeReadmitEngine: newFakeReadmitEngine(), settledAt: began.Add(readmitRetryMin / 2)}
		worker, stop := workingOn(engine)
		defer stop()
		worker.notifyCompleted()
		<-engine.sent
		assert.Equal(t, readmitRetryMin, time.Since(began))
		assert.Zero(t, engine.refused.Load())
	})
}

// VALIDATES: the text the worker recognizes the refusal by is the engine's own, and
// any other error is not taken for it.
// PREVENTS: a reworded refusal that brings back the minute of waiting, silently.
func TestUnsettledTextIsTheEnginesOwn(t *testing.T) {
	source, err := os.ReadFile("../cmd/peer/session_facts.go")
	require.NoError(t, err)
	assert.Contains(t, string(source), `const peerInspectionUnsettledProblem = "`+peersUnsettledText+`"`)
	require.ErrorIs(t, unsettledOr(errors.New(peersUnsettledText+"a config transaction is in flight")), errReadmitUnsettled)
	assert.NotErrorIs(t, unsettledOr(context.DeadlineExceeded), errReadmitUnsettled)
}

// VALIDATES: the text the worker recognizes a refused family by is the reactor's own.
// PREVENTS: a reworded refusal that makes the worker ask for the family again every pass.
func TestFamilyRefusalTextIsTheEnginesOwn(t *testing.T) {
	source, err := os.ReadFile("../../reactor/session.go")
	require.NoError(t, err)
	assert.Regexp(t, `ErrFamilyNotNegotiated\s+= errors\.New\("`+familyNotNegotiatedText+`"\)`, string(source))
}
