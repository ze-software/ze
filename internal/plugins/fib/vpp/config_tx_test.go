// Design: docs/architecture/config/transaction-protocol.md -- fib-vpp's side of a table-id commit
// Related: fibvpp.go -- newFibVPPConfigTx, parseFibVPPSections
// Related: register.go -- runFibVPPWithOpener, the restart that reads the stored table

package fibvpp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// fibTree is a lowered config tree that holds `fib kernel`, and `fib vpp` with
// the leaves of vpp when vpp is not nil.
func fibTree(vpp map[string]any) map[string]any {
	fib := map[string]any{"kernel": map[string]any{"sweep-delay": "45"}}
	if vpp != nil {
		fib["vpp"] = vpp
	}
	return map[string]any{"fib": fib}
}

// reloadSections is what a reload from previous to candidate delivers to
// fib-vpp, built by the function the plugin server calls.
func reloadSections(t *testing.T, previous, candidate map[string]any) []sdk.ConfigSection {
	t.Helper()
	sections, err := config.BuildReloadSections(nil, previous, candidate, []string{configRoot}, nil)
	if err != nil {
		t.Fatalf("BuildReloadSections: %v", err)
	}
	return sections
}

// TestFibVPPParsesEveryReloadShape pins each shape a reload can deliver for
// fib/vpp and what the plugin reads from it.
//
// VALIDATES: deleting `fib vpp` while `fib kernel` stays arrives as `{}` and
// reads as table 0; an empty block reads as table 0; a delivery without the
// section is not present, so it changes nothing.
// PREVENTS: a commit that deletes the block being refused, and one that leaves
// the old table in use.
// METHOD: config.BuildReloadSections, the reload's own producer, into
// parseFibVPPSections.
func TestFibVPPParsesEveryReloadShape(t *testing.T) {
	seven := map[string]any{"table-id": "7"}
	cases := []struct {
		name                string
		previous, candidate map[string]any
		data                string // the one section's data, "" for no section
		table               uint32
		present             bool
	}{
		{"block set", fibTree(nil), fibTree(seven), `{"fib":{"vpp":{"table-id":"7"}}}`, 7, true},
		{"block emptied", fibTree(seven), fibTree(map[string]any{}), `{"fib":{"vpp":{}}}`, 0, true},
		{"vpp deleted, kernel kept", fibTree(seven), fibTree(nil), `{}`, 0, true},
		{"fib deleted", fibTree(seven), map[string]any{}, `{}`, 0, true},
		{"never configured", fibTree(nil), fibTree(nil), "", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sections := reloadSections(t, tc.previous, tc.candidate)
			data := ""
			if len(sections) == 1 {
				data = sections[0].Data
			}
			if data != tc.data {
				t.Fatalf("reload delivered %q, want %q", data, tc.data)
			}
			cfg, present, err := parseFibVPPSections(sections)
			if err != nil {
				t.Fatalf("refused %q: %v", data, err)
			}
			if present != tc.present {
				t.Errorf("present = %v, want %v", present, tc.present)
			}
			if cfg.tableID != tc.table {
				t.Errorf("table = %d, want %d", cfg.tableID, tc.table)
			}
		})
	}
}

// tableProbe runs the real plugin over a pipe, as the engine does, with an
// opener that records the table each restart asks for.
type tableProbe struct {
	t      *testing.T
	ctx    context.Context
	mux    *rpc.MuxConn
	bus    *syncBus
	tables chan uint32
}

// startTableProbe is startTableProbeWith an opener that refuses every writer.
func startTableProbe(t *testing.T) *tableProbe {
	t.Helper()
	return startTableProbeWith(t, func(uint32) (*fibVPP, error) {
		return nil, errors.New("this test reaches no VPP")
	})
}

// startTableProbeWith starts fib-vpp with `fib vpp table-id 0` and runs the
// five-stage startup. No VPP is reached: open answers each restart, after the
// probe recorded the table the restart asks for.
func startTableProbeWith(t *testing.T, open func(table uint32) (*fibVPP, error)) *tableProbe {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	probe := &tableProbe{t: t, ctx: ctx, bus: &syncBus{}, tables: make(chan uint32, 8)}

	previousBus := eventBusPtr.Load()
	setFibVPPEventBus(probe.bus)

	pluginEnd, engineEnd := net.Pipe()
	probe.mux = rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	exited := make(chan int, 1)
	go func() {
		exited <- runFibVPPWithOpener(pluginEnd, func(_ *vppcomp.Connector, table uint32, _ srv6StateStore) (*fibVPP, error) {
			probe.tables <- table
			return open(table)
		})
	}()
	t.Cleanup(func() {
		if err := probe.mux.Close(); err != nil {
			t.Logf("close the engine end: %v", err)
		}
		if err := engineEnd.Close(); err != nil {
			t.Logf("close the pipe: %v", err)
		}
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			t.Error("fib-vpp did not stop when its connection closed")
		}
		cancel()
		eventBusPtr.Store(previousBus)
	})

	probe.answer(rpc.MethodDeclareRegistration)
	probe.call("ze-plugin-callback:configure", rpc.ConfigureInput{
		Sections: reloadSections(t, nil, fibTree(map[string]any{"table-id": "0"})),
	})
	probe.answer("ze-plugin-engine:declare-capabilities")
	probe.call("ze-plugin-callback:share-registry", nil)
	probe.answer("ze-plugin-engine:ready")
	return probe
}

// answer waits for the plugin's next request, which MUST be method, and
// accepts it.
func (p *tableProbe) answer(method string) {
	p.t.Helper()
	select {
	case request, ok := <-p.mux.Requests():
		if !ok {
			p.t.Fatalf("fib-vpp closed its connection before %s", method)
		}
		if request.Method != method {
			p.t.Fatalf("fib-vpp sent %s, want %s", request.Method, method)
		}
		var err error
		if method == rpc.MethodDeclareRegistration {
			err = p.mux.SendResult(p.ctx, request.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion})
		} else {
			err = p.mux.SendOK(p.ctx, request.ID)
		}
		if err != nil {
			p.t.Fatalf("answer %s: %v", method, err)
		}
	case <-p.ctx.Done():
		p.t.Fatalf("fib-vpp never sent %s: %v", method, p.ctx.Err())
	}
}

// call sends one engine callback and requires the plugin to accept it.
func (p *tableProbe) call(method string, input any) {
	p.t.Helper()
	result, err := p.mux.CallRPC(p.ctx, method, input)
	if err != nil {
		p.t.Fatalf("%s: %v", method, err)
	}
	if len(result) == 0 {
		return
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(result, &out); err != nil {
		p.t.Fatalf("%s answered %s: %v", method, result, err)
	}
	if out.Error != "" {
		p.t.Fatalf("%s was refused: %s", method, out.Error)
	}
}

// commit drives verify and apply for a reload from previous to candidate.
func (p *tableProbe) commit(previous, candidate map[string]any) {
	p.t.Helper()
	p.call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: reloadSections(p.t, previous, candidate)})
	p.call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{{Root: configRoot}}})
}

// requireTable requires the next restart to ask for want.
func (p *tableProbe) requireTable(when string, want uint32) {
	p.t.Helper()
	select {
	case got := <-p.tables:
		if got != want {
			p.t.Fatalf("%s: the restart passes table %d to the writer, want %d", when, got, want)
		}
	case <-p.ctx.Done():
		p.t.Fatalf("%s: no writer was opened: %v", when, p.ctx.Err())
	}
}

// reconnect tells the plugin VPP is back, which restarts its writer.
func (p *tableProbe) reconnect() {
	p.t.Helper()
	if _, err := p.bus.Emit(vppevents.Namespace, vppevents.EventReconnected, ""); err != nil {
		p.t.Fatalf("emit reconnected: %v", err)
	}
}

// TestFibVPPTableIDReachesTheNextWriter follows a table-id commit from the
// engine's callbacks to the table the restart path passes to the writer.
//
// VALIDATES: 0 to 7 is in use at the next connect and not before; a rollback
// puts 0 back; a removed block means table 0; a delivery without the section
// changes nothing.
// PREVENTS: an accepted table-id commit that no reconnect ever uses.
// METHOD: the real plugin over a pipe, its callbacks, and the VPP reconnected
// event. No real VPP is reached: the opener stands where openFibVPPWriter does,
// records the table and refuses the writer, so nothing here proves what VPP
// does with that table.
func TestFibVPPTableIDReachesTheNextWriter(t *testing.T) {
	zero := fibTree(map[string]any{"table-id": "0"})
	seven := fibTree(map[string]any{"table-id": "7"})
	removed := fibTree(nil)

	t.Run("apply and rollback", func(t *testing.T) {
		p := startTableProbe(t)
		p.requireTable("start", 0)
		p.commit(zero, seven)
		if len(p.tables) != 0 {
			t.Fatal("the commit itself opened a writer")
		}
		p.reconnect()
		p.requireTable("after the commit of 7", 7)
		p.call("ze-plugin-callback:config-rollback", map[string]string{"transaction-id": "tx-1"})
		p.reconnect()
		p.requireTable("after the rollback", 0)
	})

	t.Run("section absent, then block removed", func(t *testing.T) {
		p := startTableProbe(t)
		p.requireTable("start", 0)
		p.commit(zero, seven)
		p.commit(removed, removed)
		p.reconnect()
		p.requireTable("after a delivery without the section", 7)
		p.commit(seven, removed)
		p.reconnect()
		p.requireTable("after the block was removed", 0)
	})
}
