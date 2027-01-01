// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the drift check beside a commit
// Related: drift.go -- checkDriftWhile, the code under test
// Related: register.go -- OnConcurrentDriftCheck and the config callbacks

package fibvpp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const callbackDriftCheckFV = "ze-plugin-callback:drift-check"

// answerDriftCheck answers one check that nothing stops.
func answerDriftCheck(f *fibVPP, unreachable error) rpc.DriftCheckOutput {
	return answerDriftCheckWhile(context.Background(), f, unreachable)
}

// driftAnswer is what the plugin answered to one drift-check callback.
type driftAnswer struct {
	out rpc.DriftCheckOutput
	err error
}

// holdDriftCheck starts a check of the running plugin and waits until it is inside
// the dump of a route table. letGo lets the dump go on.
func holdDriftCheck(t *testing.T, p *tableProbe, w *driftWriter) (answer <-chan driftAnswer, letGo func()) {
	t.Helper()
	entered, release := make(chan struct{}), make(chan struct{})
	letGo = sync.OnceFunc(func() { close(release) })
	t.Cleanup(letGo) // runs before the probe ends, which waits for the check
	hold := sync.OnceFunc(func() {
		close(entered)
		<-release
	})
	w.ch.onDump = func(msg api.Message) {
		if _, ok := msg.(*ip.IPRouteV2Dump); ok {
			hold()
		}
	}
	answers := make(chan driftAnswer, 1)
	go func() {
		var got driftAnswer
		raw, err := p.mux.CallRPC(p.ctx, callbackDriftCheckFV, rpc.DriftCheckInput{Subsystem: driftSubsystem})
		if err != nil {
			got.err = err
		} else {
			got.err = json.Unmarshal(raw, &got.out)
		}
		answers <- got
	}()
	select {
	case <-entered:
	case got := <-answers:
		t.Fatalf("the check ended before it listed a table: %+v", got)
	case <-p.ctx.Done():
		t.Fatal("the check did not list a table")
	}
	return answers, letGo
}

// requireAnswer lets the held check go on and returns what it answered.
func requireAnswer(t *testing.T, p *tableProbe, answer <-chan driftAnswer, letGo func()) rpc.DriftCheckOutput {
	t.Helper()
	select {
	case got := <-answer:
		t.Fatalf("the held check answered: %+v", got)
	default:
	}
	letGo()
	select {
	case got := <-answer:
		require.NoError(t, got.err)
		return got.out
	case <-p.ctx.Done():
		t.Fatal("the check did not answer")
		return rpc.DriftCheckOutput{}
	}
}

// TestFibVPPCommitDoesNotWaitForTheDriftCheck commits fib/vpp while VPP still lists
// a table for a drift check.
//
// VALIDATES: config-verify, config-apply, config-rollback and a doctor check are
// answered while the check is held inside the dump, the commit takes effect, and the
// check then answers clean.
// PREVENTS: a commit that is refused or rolled back every time it meets a check of a
// full table, because the plugin has one second for it.
// Red when: register.go registers the check with OnDriftCheck, or holds the lifecycle
// lock while the check runs.
func TestFibVPPCommitDoesNotWaitForTheDriftCheck(t *testing.T) {
	zero := fibTree(map[string]any{"table-id": "0"})
	seven := fibTree(map[string]any{"table-id": "7"})
	w := newDriftWriter(t)
	w.program()
	w.mirror()
	p := startTableProbeWith(t, func(uint32) (*fibVPP, error) { return w.f, nil })
	p.requireTable("start", 0)
	answer, letGo := holdDriftCheck(t, p, w)

	p.commit(zero, seven)
	p.rollback()
	p.commit(zero, seven)
	require.Len(t, p.tableFindings(), 1, "the committed table is not pending")

	out := requireAnswer(t, p, answer, letGo)
	assert.Equal(t, string(drift.StatusClean), out.Status, out.Error)
	assert.Empty(t, out.Findings)
}

// TestFibVPPRetireBesideTheDriftCheck retires the table of a network instance while
// VPP lists a table for a drift check.
//
// VALIDATES: the section-retire waits for no lock of the check, and the routes it
// takes out are not drift: the check says that it cannot tell.
// PREVENTS: a deadlock between the two, and a warning for a commit that removes a
// network instance. A real VPP answers the removals only when its dump is done, which
// this fake does not copy.
// Red when: checkDriftWhile holds the writer's lock over a dump, or forget does not
// disturb a check.
func TestFibVPPRetireBesideTheDriftCheck(t *testing.T) {
	w := newDriftWriter(t)
	w.program()
	w.mirror()
	p := startTableProbeWith(t, func(uint32) (*fibVPP, error) { return w.f, nil })
	p.requireTable("start", 0)
	answer, letGo := holdDriftCheck(t, p, w)

	p.call("ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "retire-beside-check",
		Operation: rpc.ConfigOperation{
			Type: rpc.OperationSectionRetire,
			Params: rpc.ConfigOperationParams{Config: json.RawMessage(
				fmt.Sprintf(`[{"root":"fib/vpp","table":%d,"network-instance":"red"}]`, testInstanceOne))},
		},
	})

	out := requireAnswer(t, p, answer, letGo)
	assert.Equal(t, string(drift.StatusUnavailable), out.Status)
	assert.Contains(t, out.Error, "changed during")
	assert.Empty(t, out.Findings)
}

// TestFibVPPDriftCheckStops ends the context of a check inside its first dump.
//
// VALIDATES: the check sends VPP nothing more, ends its long read, and never answers
// clean or drifted.
// PREVENTS: a removal of the plugin that waits for the dump of every table, and the
// rest of the tables taken for missing routes.
// Red when: compareWithVPP or named gets the channel without the look at the context.
func TestFibVPPDriftCheckStops(t *testing.T) {
	w := newDriftWriter(t)
	w.program()
	w.loseRoute(driftPlain)
	ctx, stop := context.WithCancel(t.Context())
	sent := 0
	w.ch.onDump = func(msg api.Message) {
		sent++
		if _, ok := msg.(*ip.IPRouteV2Dump); ok {
			stop()
		}
	}
	out := answerDriftCheckWhile(ctx, w.f, nil)
	assert.Equal(t, string(drift.StatusError), out.Status)
	assert.Contains(t, out.Error, context.Canceled.Error())
	assert.Empty(t, out.Findings)
	assert.Equal(t, 2, sent, "the list of the tables and one dump")
	assert.Zero(t, w.ch.lookups)
	assert.Zero(t, w.reading, "a long read was left open")
}
