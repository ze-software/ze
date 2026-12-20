//go:build linux

// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Linux nf_tables external unary address-group set preservation
// Related: lower_linux.go -- lowerSet
// Related: backend_linux.go -- findSurvivingStatefulSets, applyTableInPlace
// Related: restore_linux.go -- PrepareTableRestore, stageNftRestoreBatchInPlace
// Related: readback_linux.go -- readLiveSetFromKernel, raiseKernelSet
// Related: integration_linux_test.go -- newNftIntegrationBackend

package firewallnft

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/google/nftables"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	extTestTable         = "ze_ext"
	extTestSetUnary      = "pg4_ext_bypass"
	extCollideTable      = "ze_ext_collide"
	extCollideSet        = "pg4_ext_collide"
	extTestUnaryExpected = "192.0.2.0/24"
	extCollideElemIP     = "10.10.10.1"
	udpAllowWait         = 500 * time.Millisecond
	udpDropWait          = 200 * time.Millisecond
)

// VALIDATES: spec-tproxy-intercept-3-composite-and-external-sets AC-2 -- in
// isolated Linux network namespaces, out-of-band elements written over netlink
// to external unary address-group sets are readable via readLiveSetFromKernel,
// report zero drift in AuditTables, survive both unrelated Apply reloads and
// PrepareTableRestore rollback, and an incompatible pre-existing external
// kernel set is refused without wiping its live elements.
//
// PREVENTS: readback drift on external sets, reloads/rollbacks wiping external
// control-plane state, or silent wiping of incompatible external kernel sets.
func TestPIPAPOAndExternalSetPreservationNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}

	// userns.Enter already isolated the entire test process (including helper
	// goroutines spawned by PrepareTableRestore/Select) inside its own network
	// namespace; do not wrap subtests in per-thread withNftNetNS.
	t.Run("ext_preserve", func(t *testing.T) {
		testExternalSetPreservationAndRefusal(t)
	})
}

func testExternalSetPreservationAndRefusal(t *testing.T) {
	t.Helper()

	loopbackUp(t)

	buildExtTables := func(extraTerm string) []firewall.Table {
		t.Helper()
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"ext_bypass": map[string]any{
					"external": map[string]any{"family": "ipv4", "interval": true, "size": 1024},
				},
			},
		})
		var tb textbuf.Buffer
		tb.Str(`{"firewall":{"table":{"ext":{"family":"inet","chain":{"input":{` +
			`"type":"filter","hook":"input","priority":"0","policy":"accept","@term":["match-ext-addr"`)
		if extraTerm != "" {
			tb.Str(`,"`).Str(extraTerm).Byte('"')
		}
		tb.Str(`],"term":{` +
			`"match-ext-addr":{"when":{"source-address":"@ext_bypass"},"then":{"accept":""}}`)
		if extraTerm != "" {
			tb.Str(`,"`).Str(extraTerm).Str(`":{"when":{"protocol":"udp","destination-port":"24999"},"then":{"accept":""}}`)
		}
		tb.Str(`}}}}}}}`)
		return parseAndValidateDynamic(t, tb.String(), groups)
	}

	b := loadAuditBackend(t)
	t.Cleanup(func() { _ = b.Apply(nil) })
	initialTables := buildExtTables("")
	if err := b.Apply(initialTables); err != nil {
		t.Fatalf("initial Apply(ext): %v", err)
	}
	firewall.StoreLastApplied(initialTables)

	// Populate the external set directly via netlink (simulating an external daemon).
	extConn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for external write: %v", err)
	}
	extTbl := &nftables.Table{Name: extTestTable, Family: nftables.TableFamilyINet}
	ksUnary, err := extConn.GetSetByName(extTbl, extTestSetUnary)
	if err != nil {
		t.Fatalf("GetSetByName(%s): %v", extTestSetUnary, err)
	}
	if err := extConn.SetAddElements(ksUnary, []nftables.SetElement{
		{Key: []byte{192, 0, 2, 0}},
		{Key: []byte{192, 0, 3, 0}, IntervalEnd: true},
	}); err != nil {
		t.Fatalf("SetAddElements(%s): %v", extTestSetUnary, err)
	}
	if err := extConn.Flush(); err != nil {
		t.Fatalf("Flush external set elements: %v", err)
	}

	assertExternalElementsIntact := func(stage string) {
		t.Helper()
		gotUnary, err := b.readLiveSetFromKernel(extTestTable, firewall.FamilyInet, extTestSetUnary)
		if err != nil {
			t.Fatalf("%s: readLiveSetFromKernel(%s): %v", stage, extTestSetUnary, err)
		}
		if len(gotUnary.Elements) != 1 || gotUnary.Elements[0].Value != extTestUnaryExpected {
			t.Fatalf("%s: %s elements = %+v, want [%s]", stage, extTestSetUnary, gotUnary.Elements, extTestUnaryExpected)
		}
	}

	assertExternalElementsIntact("after external netlink write")

	// Live externally populated elements must not cause drift.
	findings, err := firewall.AuditTables()
	if err != nil {
		t.Fatalf("AuditTables after external write: %v", err)
	}
	if findings != 0 {
		t.Fatalf("AuditTables findings after external write = %d, want 0", findings)
	}

	// Unrelated firewall reload preserves the external set intact.
	reloadTables := buildExtTables("extra-allow")
	if err := b.Apply(reloadTables); err != nil {
		t.Fatalf("unrelated reload Apply: %v", err)
	}
	firewall.StoreLastApplied(reloadTables)
	assertExternalElementsIntact("after unrelated reload")

	findings, err = firewall.AuditTables()
	if err != nil {
		t.Fatalf("AuditTables after reload: %v", err)
	}
	if findings != 0 {
		t.Fatalf("AuditTables findings after reload = %d, want 0", findings)
	}

	// PrepareTableRestore candidate apply and rollback preserve the external set.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	candTables := buildExtTables("cand-term")
	plan, err := b.PrepareTableRestore(ctx, reloadTables, candTables, "fedcba9876543210fedcba9876543210")
	if err != nil {
		t.Fatalf("PrepareTableRestore: %v", err)
	}
	outcome, err := plan.Select(ctx, true)
	if err != nil {
		t.Fatalf("Select(candidate): %v", err)
	}
	if outcome != firewall.TableRestoreCandidate {
		t.Fatalf("Select(candidate) outcome = %v, want candidate", outcome)
	}
	assertExternalElementsIntact("after restore candidate")

	outcome, err = plan.Select(ctx, false)
	if err != nil {
		t.Fatalf("Select(rollback): %v", err)
	}
	if outcome != firewall.TableRestorePrevious {
		t.Fatalf("Select(rollback) outcome = %v, want previous", outcome)
	}
	assertExternalElementsIntact("after restore rollback")

	// Incompatible pre-existing out-of-band external kernel set is refused without wiping it.
	collideConn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for collision setup: %v", err)
	}
	collideTbl := collideConn.AddTable(&nftables.Table{
		Name:   extCollideTable,
		Family: nftables.TableFamilyINet,
	})
	collideSet := &nftables.Set{
		Table:    collideTbl,
		Name:     extCollideSet,
		KeyType:  nftables.TypeIPAddr,
		Interval: false,
		Size:     64,
	}
	if err := collideConn.AddSet(collideSet, []nftables.SetElement{
		{Key: []byte{10, 10, 10, 1}},
	}); err != nil {
		t.Fatalf("AddSet(%s): %v", extCollideSet, err)
	}
	if err := collideConn.Flush(); err != nil {
		t.Fatalf("Flush(%s): %v", extCollideTable, err)
	}

	collideGroups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"ext_collide": map[string]any{
				"external": map[string]any{"family": "ipv4", "interval": true, "size": 1024},
			},
		},
	})
	const collideCfg = `{"firewall":{"table":{"ext_collide":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"accept","term":{` +
		`"match-collide":{"when":{"source-address":"@ext_collide"},"then":{"accept":""}}` +
		`}}}}}}}`
	collideTables := parseAndValidateDynamic(t, collideCfg, collideGroups)

	fresh := newNftIntegrationBackend(t)
	applyErr := fresh.Apply(collideTables)
	if applyErr == nil {
		t.Fatal("fresh.Apply accepted incompatible pre-existing external kernel set, want refusal")
	}
	if _, isOp := errors.AsType[*opererr.Error](applyErr); !isOp {
		t.Fatalf("incompatible external set error = %T (%v), want *opererr.Error", applyErr, applyErr)
	}

	kept, err := fresh.readLiveSetFromKernel(extCollideTable, firewall.FamilyInet, extCollideSet)
	if err != nil {
		t.Fatalf("pre-existing incompatible set %s was deleted or unreadable after refusal: %v", extCollideSet, err)
	}
	if len(kept.Elements) != 1 || kept.Elements[0].Value != extCollideElemIP {
		t.Fatalf("pre-existing incompatible set elements = %+v, want [%s]", kept.Elements, extCollideElemIP)
	}
}

func loadAuditBackend(t *testing.T) *backend {
	t.Helper()

	if err := firewall.LoadBackend("kernel"); err != nil {
		t.Fatalf("firewall.LoadBackend(kernel): %v", err)
	}
	t.Cleanup(func() {
		firewall.StoreLastApplied(nil)
		_ = firewall.CloseBackend() //nolint:errcheck // test cleanup
	})
	be := firewall.GetBackend()
	b, ok := be.(*backend)
	if !ok {
		t.Fatalf("firewall.GetBackend() = %T, want *backend", be)
	}
	return b
}

func bindUDPListenerOn(t *testing.T, network, addr string) net.PacketConn {
	t.Helper()

	pc, err := new(net.ListenConfig).ListenPacket(t.Context(), network, addr)
	if err != nil {
		t.Fatalf("listen %s %s: %v", network, addr, err)
	}
	t.Cleanup(func() { pc.Close() }) //nolint:errcheck // test namespace cleanup
	return pc
}

func sendAndCheckUDPOn(t *testing.T, listener net.PacketConn, network, srcIP, dstAddr string, wait time.Duration) bool {
	t.Helper()

	dialer := net.Dialer{
		LocalAddr: &net.UDPAddr{IP: net.ParseIP(srcIP)},
	}
	conn, err := dialer.DialContext(t.Context(), network, dstAddr)
	if err != nil {
		t.Fatalf("dial %s %s -> %s: %v", network, srcIP, dstAddr, err)
	}
	defer conn.Close() //nolint:errcheck // test socket cleanup

	if _, err := conn.Write([]byte("ze-udp-probe")); err != nil {
		t.Fatalf("send %s %s -> %s: %v", network, srcIP, dstAddr, err)
	}
	if err := listener.SetReadDeadline(time.Now().Add(wait)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	buf := make([]byte, 64)
	_, _, err = listener.ReadFrom(buf)
	if err == nil {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	t.Fatalf("unexpected %s read error: %v", network, err)
	return false
}
