// Related: export_worker.go -- the worker these tests ask for exports

package isis

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// VALIDATES: a burst of changed LSPs makes a few exports and not one each, the
// last export has the last change, and asking for one does not wait for it.
// PREVENTS: a host that repeats one LSP keeping the receive path, and so the Hellos
// of every circuit, behind an export of the whole database for each copy.
func TestABurstOfLSPsMakesFewExports(t *testing.T) {
	bus := &bgplsTestBus{handlers: make(map[[2]string]map[int]func(any))}
	eng := newEngine(transport.New(&fakeBackend{}))
	eng.setEventSink(newEventSink(bus))
	cfg, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00"}}`))
	if err != nil {
		t.Fatal(err)
	}
	eng.setConfig(cfg)
	t.Cleanup(eng.shutdown)

	var exports, nodes atomic.Int64
	var held atomic.Bool
	release := make(chan struct{})
	t.Cleanup(isisLinkState.Subscribe(bus, func(snapshot *linkstateevents.Snapshot) {
		if snapshot.Domain.Protocol != linkstateevents.ISISLevel1 {
			return
		}
		exports.Add(1)
		nodes.Store(int64(len(snapshot.Nodes)))
		if held.Load() {
			<-release
		}
	}))
	eng.startBGPLS()
	eng.startExportWorker()
	eng.startExportWorker() // A second start changes nothing.
	held.Store(true)
	before := exports.Load()

	const burst = 200
	start := time.Now()
	for i := range burst {
		id := types.LSPID{0, 0, 0, 0, 1, byte(i), 0, 0}
		bgplsStoreLSP(t, eng, lsdb.Level1, id, 1, 1200, []packet.TLV{{Type: packet.TLVDynamicHostname, Value: []byte("remote")}})
		eng.publishLSPChange("l1", id.String(), 1, "add")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the burst waited %s for an export that is held", took)
	}
	held.Store(false)
	close(release)

	deadline := time.Now().Add(10 * time.Second)
	for nodes.Load() != burst {
		if time.Now().After(deadline) {
			t.Fatalf("the last export has %d of %d LSPs", nodes.Load(), burst)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if made := exports.Load() - before; made > burst/10 {
		t.Errorf("%d changes made %d exports", burst, made)
	}
}
