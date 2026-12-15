// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- dynamic address-group kernel semantics
// Related: lower_linux.go -- expr.Dynset lowering and single-counter helper chains
// Related: backend_linux.go -- in-place atomic reload preserving surviving dynamic sets
// Related: restore_linux.go -- in-place filter-input restore and rollback

//go:build linux

package firewallnft

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/google/nftables"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/userns"
)

// bindUDPListener opens a UDPv4 listener on addr and registers its cleanup.
func bindUDPListener(t *testing.T, addr string) net.PacketConn {
	t.Helper()
	pc, err := new(net.ListenConfig).ListenPacket(t.Context(), "udp4", addr)
	if err != nil {
		t.Fatalf("listen udp4 %s: %v", addr, err)
	}
	t.Cleanup(func() { pc.Close() }) //nolint:errcheck // test namespace cleanup
	return pc
}

// sendAndCheckUDP sends one UDP datagram from srcIP to dstAddr and reports
// whether listener received it within wait.
func sendAndCheckUDP(t *testing.T, listener net.PacketConn, srcIP, dstAddr string, wait time.Duration) bool {
	t.Helper()
	dialer := net.Dialer{
		LocalAddr: &net.UDPAddr{IP: net.ParseIP(srcIP)},
	}
	conn, err := dialer.DialContext(t.Context(), "udp4", dstAddr)
	if err != nil {
		t.Fatalf("dial udp4 %s -> %s: %v", srcIP, dstAddr, err)
	}
	defer conn.Close() //nolint:errcheck // test socket cleanup

	if _, err := conn.Write([]byte("ze-dyn-probe")); err != nil {
		t.Fatalf("send udp4 %s -> %s: %v", srcIP, dstAddr, err)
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
	t.Fatalf("unexpected udp read error: %v", err)
	return false
}

func dynamicSetElemMap(t *testing.T, b *backend, tableName string, family firewall.TableFamily, setName string) map[string]firewall.SetElement { //nolint:unparam // family parameter keeps helper reusable across table families
	t.Helper()
	elems, err := b.ReadDynamicSetElements(tableName, family, setName)
	if err != nil {
		t.Fatalf("ReadDynamicSetElements(%q, %q): %v", tableName, setName, err)
	}
	out := make(map[string]firewall.SetElement, len(elems))
	for _, e := range elems {
		out[e.Value] = e
	}
	return out
}

func parseAndValidateDynamic(t *testing.T, cfg string, groups policygroup.Lookup) []firewall.Table {
	t.Helper()
	tables, err := firewall.ParseFirewallConfig(cfg, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if err := firewall.ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables: %v", err)
	}
	return tables
}

// VALIDATES: spec-firewall-dynamic-address-group AC-1, AC-2, AC-3, AC-7, AC-8,
// AC-9, AC-10 and Decision 12 -- in a real Linux kernel namespace, a single
// inet table shares one dynamic set across writer chains A and C and read-only
// match chain B; NFT_DYNSET_OP_UPDATE refreshes expiry in place even at full
// capacity without consuming a slot; read-only lookups never extend expiry;
// full sets preserve both accept and drop verdicts while incrementing operator
// term counters strictly once; field destination learns only destination
// addresses; and overlapping mixed matches execute and count strictly once.
// PREVENTS: plain add failing to renew timeouts or skipping drop verdicts at
// saturation, double-counting across helper chains, or read-only matches
// extending sliding deadlines.
func TestDynamicSlidingExpiry(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loopbackUp(t)

	b := newNftIntegrationBackend(t)

	// Sub-scenario 1: multi-chain sharing, sliding expiry, full-set capacity
	// with accept & drop verdicts, and single-counter accounting.
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"recent": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 4, "size": 1},
			},
		},
	})
	const cfg = `{"firewall":{"table":{"dyn":{"family":"inet","chain":{` +
		`"writer_a":{"type":"filter","hook":"input","priority":"0","policy":"accept","@term":["learn-accept","learn-drop"],"term":{` +
		`"learn-accept":{"when":{"protocol":"udp","destination-port":"24501"},"then":{"add-to-group":{"group":"@recent","field":"source"},"accept":""}},` +
		`"learn-drop":{"when":{"protocol":"udp","destination-port":"24504"},"then":{"add-to-group":{"group":"@recent","field":"source"},"drop":""}}` +
		`}},` +
		`"reader_b":{"type":"filter","hook":"input","priority":"10","policy":"accept","term":{` +
		`"drop-recent":{"when":{"protocol":"udp","destination-port":"24502","source-address":"@recent"},"then":{"drop":""}}` +
		`}},` +
		`"writer_c":{"type":"filter","hook":"input","priority":"20","policy":"accept","term":{` +
		`"refresh-c":{"when":{"protocol":"udp","destination-port":"24503"},"then":{"add-to-group":{"group":"@recent","field":"source"},"accept":""}}` +
		`}}` +
		`}}}}}`

	tables := parseAndValidateDynamic(t, cfg, groups)
	if err := b.Apply(tables); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	lnLearnAccept := bindUDPListener(t, "127.0.0.1:24501")
	lnReadDrop := bindUDPListener(t, "127.0.0.1:24502")
	lnRefreshC := bindUDPListener(t, "127.0.0.1:24503")
	lnLearnDrop := bindUDPListener(t, "127.0.0.1:24504")

	// 1. Writer A learns 127.0.0.2 with accept verdict and increments counter once.
	if !sendAndCheckUDP(t, lnLearnAccept, "127.0.0.2", "127.0.0.1:24501", 500*time.Millisecond) {
		t.Fatal("packet from 127.0.0.2 to learn-accept was not delivered")
	}
	elems := dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent")
	if _, ok := elems["127.0.0.2"]; !ok {
		t.Fatalf("pg4_recent missing 127.0.0.2 after insertion: %+v", elems)
	}
	if len(elems) != 1 {
		t.Fatalf("pg4_recent count = %d, want 1", len(elems))
	}
	ctrsA := chainTermCounters(t, b, "ze_dyn", "writer_a")
	if ctrsA["learn-accept"].Packets != 1 {
		t.Fatalf("learn-accept packets = %d, want 1", ctrsA["learn-accept"].Packets)
	}

	// 2. Read-only chain B immediately drops 127.0.0.2 while still accepting unlearned 127.0.0.3.
	if sendAndCheckUDP(t, lnReadDrop, "127.0.0.2", "127.0.0.1:24502", 200*time.Millisecond) {
		t.Fatal("127.0.0.2 was accepted by reader_b despite being learned in writer_a")
	}
	if !sendAndCheckUDP(t, lnReadDrop, "127.0.0.3", "127.0.0.1:24502", 500*time.Millisecond) {
		t.Fatal("unlearned 127.0.0.3 was dropped by reader_b")
	}

	// 3. Full set (size 1): 127.0.0.3 cannot displace 127.0.0.2, and both
	// accept and drop verdicts still execute with strictly single counters.
	if !sendAndCheckUDP(t, lnLearnAccept, "127.0.0.3", "127.0.0.1:24501", 500*time.Millisecond) {
		t.Fatal("full-set accept verdict skipped for 127.0.0.3")
	}
	if sendAndCheckUDP(t, lnLearnDrop, "127.0.0.3", "127.0.0.1:24504", 200*time.Millisecond) {
		t.Fatal("full-set drop verdict was skipped for 127.0.0.3 (dynset aborted verdict rule)")
	}
	elems = dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent")
	if _, ok := elems["127.0.0.2"]; !ok || len(elems) != 1 {
		t.Fatalf("full set displaced existing entry: %+v", elems)
	}
	ctrsA = chainTermCounters(t, b, "ze_dyn", "writer_a")
	if ctrsA["learn-accept"].Packets != 2 {
		t.Fatalf("learn-accept packets = %d, want 2", ctrsA["learn-accept"].Packets)
	}
	if ctrsA["learn-drop"].Packets != 1 {
		t.Fatalf("learn-drop packets = %d, want 1", ctrsA["learn-drop"].Packets)
	}

	// 4. Sliding expiry: wait past half the 4s timeout, then refresh 127.0.0.2
	// via writer chain C at full capacity and verify remaining expiry increases.
	time.Sleep(2200 * time.Millisecond)
	beforeRefresh := dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent")["127.0.0.2"].Expires
	if beforeRefresh <= 0 || beforeRefresh >= 2500*time.Millisecond {
		t.Fatalf("remaining expiry before refresh = %v, want in (0, 2.5s)", beforeRefresh)
	}
	if !sendAndCheckUDP(t, lnRefreshC, "127.0.0.2", "127.0.0.1:24503", 500*time.Millisecond) {
		t.Fatal("refresh packet to writer_c was not accepted")
	}
	afterRefresh := dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent")["127.0.0.2"].Expires
	if afterRefresh <= beforeRefresh {
		t.Fatalf("duplicate insertion at capacity did not renew timeout: before=%v after=%v", beforeRefresh, afterRefresh)
	}
	ctrsC := chainTermCounters(t, b, "ze_dyn", "writer_c")
	if ctrsC["refresh-c"].Packets != 1 {
		t.Fatalf("refresh-c packets = %d, want 1", ctrsC["refresh-c"].Packets)
	}

	// 5. Wait past original 4s deadline: entry still lives; read-only match in
	// reader_b drops traffic and never extends remaining expiry.
	time.Sleep(2200 * time.Millisecond)
	beforeRead := dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent")["127.0.0.2"].Expires
	if beforeRead <= 0 {
		t.Fatal("refreshed 127.0.0.2 expired at original deadline instead of refreshed deadline")
	}
	if sendAndCheckUDP(t, lnReadDrop, "127.0.0.2", "127.0.0.1:24502", 200*time.Millisecond) {
		t.Fatal("refreshed 127.0.0.2 was not dropped by reader_b")
	}
	afterRead := dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent")["127.0.0.2"].Expires
	if afterRead > beforeRead {
		t.Fatalf("read-only lookup extended deadline: before=%v after=%v", beforeRead, afterRead)
	}

	// 6. Wait for refreshed deadline to expire; entry vanishes everywhere and
	// reader_b accepts 127.0.0.2 again.
	deadline := time.Now().Add(3500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if len(dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent")) == 0 {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if got := dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_recent"); len(got) != 0 {
		t.Fatalf("127.0.0.2 did not expire after refreshed deadline: %+v", got)
	}
	if !sendAndCheckUDP(t, lnReadDrop, "127.0.0.2", "127.0.0.1:24502", 500*time.Millisecond) {
		t.Fatal("expired 127.0.0.2 was still dropped by reader_b")
	}

	// Sub-scenario 2: field destination (AC-7) and overlapping mixed matches
	// with single-counter enforcement (AC-10).
	groupsMixed := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"src_a": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 30, "size": 8},
			},
			"src_b": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 30, "size": 8},
			},
			"dst_seen": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 30, "size": 8},
			},
		},
	})
	const cfgMixed = `{"firewall":{"table":{"dyn":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"accept","@term":["seed-src-a","seed-src-b","seed-dst","mixed-overlap"],"term":{` +
		`"seed-src-a":{"when":{"protocol":"udp","destination-port":"24510"},"then":{"add-to-group":{"group":"@src_a","field":"source"},"accept":""}},` +
		`"seed-src-b":{"when":{"protocol":"udp","destination-port":"24511"},"then":{"add-to-group":{"group":"@src_b","field":"source"},"accept":""}},` +
		`"seed-dst":{"when":{"protocol":"udp","destination-port":"24512"},"then":{"add-to-group":{"group":"@dst_seen","field":"destination"},"accept":""}},` +
		`"mixed-overlap":{"when":{"protocol":"udp","destination-port":"24513","source-address":["@src_a","@src_b","127.0.0.0/8"],"destination-address":["@dst_seen","127.0.0.20/32"]},"then":{"accept":""}}` +
		`}}}}}}}`

	mixedTables := parseAndValidateDynamic(t, cfgMixed, groupsMixed)
	if err := b.Apply(mixedTables); err != nil {
		t.Fatalf("Apply mixed: %v", err)
	}

	lnSeedSrcA := bindUDPListener(t, "127.0.0.20:24510")
	lnSeedSrcB := bindUDPListener(t, "127.0.0.20:24511")
	lnSeedDst := bindUDPListener(t, "127.0.0.20:24512")
	lnMixed := bindUDPListener(t, "127.0.0.20:24513")

	if !sendAndCheckUDP(t, lnSeedSrcA, "127.0.0.2", "127.0.0.20:24510", 500*time.Millisecond) {
		t.Fatal("seed-src-a packet not delivered")
	}
	if !sendAndCheckUDP(t, lnSeedSrcB, "127.0.0.2", "127.0.0.20:24511", 500*time.Millisecond) {
		t.Fatal("seed-src-b packet not delivered")
	}
	if !sendAndCheckUDP(t, lnSeedDst, "127.0.0.2", "127.0.0.20:24512", 500*time.Millisecond) {
		t.Fatal("seed-dst packet not delivered")
	}

	dstElems := dynamicSetElemMap(t, b, "ze_dyn", firewall.FamilyInet, "pg4_dst_seen")
	if _, ok := dstElems["127.0.0.20"]; !ok {
		t.Fatalf("field destination did not learn 127.0.0.20: %+v", dstElems)
	}
	if _, wrongSrc := dstElems["127.0.0.2"]; wrongSrc {
		t.Fatalf("field destination learned source address 127.0.0.2: %+v", dstElems)
	}

	if !sendAndCheckUDP(t, lnMixed, "127.0.0.2", "127.0.0.20:24513", 500*time.Millisecond) {
		t.Fatal("mixed-overlap packet not delivered")
	}
	mixedCtrs := chainTermCounters(t, b, "ze_dyn", "input")
	if mixedCtrs["mixed-overlap"].Packets != 1 {
		t.Fatalf("mixed-overlap packets = %d, want strictly 1 (goto helper chains must not double-count)",
			mixedCtrs["mixed-overlap"].Packets)
	}
}

// VALIDATES: spec-firewall-dynamic-address-group AC-13, AC-15, Decision 15,
// and Fact F-1 -- in-place atomic reload via Apply and PrepareTableRestore /
// rollback preserves live dynamic entries and their exact remaining timeouts
// across unrelated rule edits, non-dynamic set updates, and timeout edits;
// timeout edits apply the new timeout to subsequent insertions and refreshes
// via per-rule expr.Dynset.Timeout; changing size recreates and flushes the
// dynamic set cleanly in one atomic batch; rejected batches preserve live
// state; and ListTables/AuditTables stay drift-clean with _ze_dyn_ helpers.
// PREVENTS: wiping learned dynamic entries during unrelated reloads/restores,
// resetting remaining deadlines, or false drift from synthetic helper chains.
func TestDynamicRebuild(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loopbackUp(t)

	b := newNftIntegrationBackend(t)

	buildCfg := func(timeout, size int, staticCIDR, extraTerm string) []firewall.Table {
		t.Helper()
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"recent": map[string]any{
					"dynamic": map[string]any{"family": "ipv4", "timeout": timeout, "size": size},
				},
				"allowed": map[string]any{
					"cidr": []any{staticCIDR},
				},
			},
		})
		var tb textbuf.Buffer
		tb.Str(`{"firewall":{"table":{"rebuild":{"family":"inet","chain":{"input":{` +
			`"type":"filter","hook":"input","priority":"0","policy":"accept","@term":["learn","allow-static"`)
		if extraTerm != "" {
			tb.Str(`,"`).Str(extraTerm).Byte('"')
		}
		tb.Str(`],"term":{` +
			`"learn":{"when":{"protocol":"udp","destination-port":"24601"},"then":{"add-to-group":{"group":"@recent","field":"source"},"accept":""}},` +
			`"allow-static":{"when":{"source-address":"@allowed"},"then":{"accept":""}}`)
		if extraTerm != "" {
			tb.Str(`,"`).Str(extraTerm).Str(`":{"when":{"protocol":"udp","destination-port":"24699"},"then":{"accept":""}}`)
		}
		tb.Str(`}}}}}}}`)
		return parseAndValidateDynamic(t, tb.String(), groups)
	}

	// 1. Initial apply (timeout 60, size 8) and learn key 1 (127.0.0.2).
	initialTables := buildCfg(60, 8, "10.0.0.1/32", "")
	if err := b.Apply(initialTables); err != nil {
		t.Fatalf("initial Apply: %v", err)
	}

	lnLearn := bindUDPListener(t, "127.0.0.1:24601")
	if !sendAndCheckUDP(t, lnLearn, "127.0.0.2", "127.0.0.1:24601", 500*time.Millisecond) {
		t.Fatal("initial learning packet not delivered")
	}
	elems := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")
	if _, ok := elems["127.0.0.2"]; !ok {
		t.Fatalf("key 1 (127.0.0.2) missing after initial learn: %+v", elems)
	}

	// Verify ListTables filters synthetic _ze_dyn_ helper chains so chain/term counts match operator view (AC-15).
	listed, err := b.ListTables()
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	if len(listed) != 1 || len(listed[0].Chains) != 1 || len(listed[0].Chains[0].Terms) != 2 {
		t.Fatalf("ListTables operator view mismatch: %+v", listed)
	}
	if listed[0].Chains[0].Terms[0].Name != "learn" {
		t.Fatalf("ListTables term[0].Name = %q, want learn", listed[0].Chains[0].Terms[0].Name)
	}

	// 2. Wait 2.1s, then apply unrelated rule edit + non-dynamic set change.
	time.Sleep(2100 * time.Millisecond)
	expBeforeReload := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")["127.0.0.2"].Expires
	if expBeforeReload >= 59*time.Second {
		t.Fatalf("expBeforeReload = %v, expected < 59s after sleep", expBeforeReload)
	}

	reloadTables := buildCfg(60, 8, "10.0.0.2/32", "extra-one")
	if err := b.Apply(reloadTables); err != nil {
		t.Fatalf("in-place reload Apply: %v", err)
	}
	elemsAfterReload := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")
	el1, ok := elemsAfterReload["127.0.0.2"]
	if !ok {
		t.Fatalf("key 1 (127.0.0.2) was lost on unrelated reload: %+v", elemsAfterReload)
	}
	if el1.Expires > expBeforeReload {
		t.Fatalf("key 1 remaining expiry reset on unrelated reload: before=%v after=%v", expBeforeReload, el1.Expires)
	}

	// Verify non-dynamic set pg4_allowed was updated in the same atomic batch.
	allowedElems := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_allowed")
	if el, ok := allowedElems["10.0.0.2"]; !ok || el.IntervalEnd {
		t.Fatalf("non-dynamic set pg4_allowed did not update to 10.0.0.2: %+v", allowedElems)
	}
	if el, oldPresent := allowedElems["10.0.0.1"]; oldPresent && !el.IntervalEnd {
		t.Fatalf("non-dynamic set pg4_allowed still contains stale 10.0.0.1: %+v", allowedElems)
	}

	// 3. PrepareTableRestore + Select(true) + racing learn + rollback Select(false).
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	candTables := buildCfg(60, 8, "10.0.0.3/32", "extra-cand")
	plan, err := b.PrepareTableRestore(ctx, reloadTables, candTables, "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("PrepareTableRestore: %v", err)
	}
	expBeforeRestore := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")["127.0.0.2"].Expires
	outcome, err := plan.Select(ctx, true)
	if err != nil {
		t.Fatalf("Select(candidate): %v", err)
	}
	if outcome != firewall.TableRestoreCandidate {
		t.Fatalf("Select(candidate) outcome = %v, want candidate", outcome)
	}
	el1AfterCand := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")["127.0.0.2"]
	if el1AfterCand.Value != "127.0.0.2" || el1AfterCand.Expires > expBeforeRestore {
		t.Fatalf("key 1 not preserved across candidate restore: before=%v after=%+v", expBeforeRestore, el1AfterCand)
	}

	// Learn racing key 2 (127.0.0.3) while candidate is active, then roll back.
	if !sendAndCheckUDP(t, lnLearn, "127.0.0.3", "127.0.0.1:24601", 500*time.Millisecond) {
		t.Fatal("racing key 2 packet not delivered")
	}
	outcome, err = plan.Select(ctx, false)
	if err != nil {
		t.Fatalf("Select(rollback): %v", err)
	}
	if outcome != firewall.TableRestorePrevious {
		t.Fatalf("Select(rollback) outcome = %v, want previous", outcome)
	}
	afterRollback := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")
	if _, ok := afterRollback["127.0.0.2"]; !ok {
		t.Fatalf("key 1 lost on restore rollback: %+v", afterRollback)
	}
	if _, ok := afterRollback["127.0.0.3"]; !ok {
		t.Fatalf("racing key 2 lost on restore rollback: %+v", afterRollback)
	}

	// 4. Timeout edit (60 -> 90, Fact F-1): key 1 keeps its original remaining
	// deadline (< 60s), new key 3 gets ~90s via expr.Dynset.Timeout, and
	// refreshing key 1 extends it to ~90s.
	expBeforeTimeoutEdit := afterRollback["127.0.0.2"].Expires
	timeout90Tables := buildCfg(90, 8, "10.0.0.2/32", "extra-one")
	if err := b.Apply(timeout90Tables); err != nil {
		t.Fatalf("timeout edit Apply: %v", err)
	}
	afterTimeoutEdit := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")
	if el, ok := afterTimeoutEdit["127.0.0.2"]; !ok || el.Expires > expBeforeTimeoutEdit {
		t.Fatalf("key 1 remaining deadline not preserved on timeout edit: before=%v after=%+v", expBeforeTimeoutEdit, el)
	}
	if !sendAndCheckUDP(t, lnLearn, "127.0.0.4", "127.0.0.1:24601", 500*time.Millisecond) {
		t.Fatal("key 3 learning packet not delivered after timeout edit")
	}
	key3 := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")["127.0.0.4"]
	if key3.Expires <= 70*time.Second || key3.Expires > 90*time.Second {
		t.Fatalf("new key 3 expires = %v after timeout=90 edit, want in (70s, 90s]", key3.Expires)
	}
	if !sendAndCheckUDP(t, lnLearn, "127.0.0.2", "127.0.0.1:24601", 500*time.Millisecond) {
		t.Fatal("key 1 refresh packet not delivered after timeout edit")
	}
	key1Refreshed := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")["127.0.0.2"]
	if key1Refreshed.Expires <= 70*time.Second || key1Refreshed.Expires > 90*time.Second {
		t.Fatalf("refreshed key 1 expires = %v after timeout=90 edit, want in (70s, 90s]", key1Refreshed.Expires)
	}
	ks, err := b.conn.GetSetByName(&nftables.Table{Name: "ze_rebuild", Family: nftables.TableFamilyINet}, "pg4_recent")
	if err != nil {
		t.Fatalf("GetSetByName after timeout edit: %v", err)
	}
	t.Logf("Fact F-1 probe: kernel set-level Timeout=%v Size=%d while per-rule expr.Dynset.Timeout applied 90s (key3=%v key1Refreshed=%v)",
		ks.Timeout, ks.Size, key3.Expires, key1Refreshed.Expires)

	// 5. Rejected batch leaves prior rules and all live entries untouched.
	badConn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for rejected batch: %v", err)
	}
	rebuildTbl := &nftables.Table{Name: "ze_rebuild", Family: nftables.TableFamilyINet}
	badConn.FlushChain(&nftables.Chain{Table: rebuildTbl, Name: "input"})
	badConn.DelChain(&nftables.Chain{Table: rebuildTbl, Name: "nonexistent_chain"})
	if err := badConn.Flush(); err == nil {
		t.Fatal("expected kernel rejection for deleting nonexistent chain in batch")
	}
	afterReject := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")
	if len(afterReject) != 3 {
		t.Fatalf("rejected batch disturbed live entries: got %d, want 3 (%+v)", len(afterReject), afterReject)
	}

	// 6. Size edit (8 -> 16): dynamic set is cleanly recreated and flushed in one atomic batch.
	size16Tables := buildCfg(90, 16, "10.0.0.2/32", "extra-one")
	if err := b.Apply(size16Tables); err != nil {
		t.Fatalf("size edit Apply: %v", err)
	}
	afterResize := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")
	if len(afterResize) != 0 {
		t.Fatalf("size edit did not flush recreated dynamic set: %+v", afterResize)
	}
	ksResized, err := b.conn.GetSetByName(&nftables.Table{Name: "ze_rebuild", Family: nftables.TableFamilyINet}, "pg4_recent")
	if err != nil {
		t.Fatalf("GetSetByName after size edit: %v", err)
	}
	if ksResized.Size != 16 {
		t.Fatalf("resized kernel set Size = %d, want 16", ksResized.Size)
	}
	if !sendAndCheckUDP(t, lnLearn, "127.0.0.5", "127.0.0.1:24601", 500*time.Millisecond) {
		t.Fatal("packet not delivered after resize")
	}
	if _, ok := dynamicSetElemMap(t, b, "ze_rebuild", firewall.FamilyInet, "pg4_recent")["127.0.0.5"]; !ok {
		t.Fatal("resized set did not learn 127.0.0.5")
	}
}

// VALIDATES: spec-firewall-dynamic-address-group Fact F-2 -- confirms on the
// real Linux nf_tables kernel the exact jump-stack depth boundary with
// generated _ze_dyn_ helper chains (accepting depth 16 and rejecting depth 17
// with unix.EMLINK, matching ValidateTables pre-apply enforcement).
// PREVENTS: silent kernel EMLINK rejections on valid configs or drift between
// Ze's pre-apply jump-depth bound and Linux NFT_JUMP_STACK_SIZE.
func TestDynamicJumpDepthKernelLimit(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loopbackUp(t)

	b := newNftIntegrationBackend(t)

	buildJumpDepthTable := func(stackDepth int) []firewall.Table {
		t.Helper()
		// stackDepth counts chains on the jump stack (base chain + hops).
		// Linux NFT_JUMP_STACK_SIZE = 16 allows 16 stack frames (15 hops:
		// 14 user jumps + 1 synthetic _ze_dyn_*_act jump) and rejects 17 stack
		// frames (16 hops: 15 user jumps + 1 synthetic _ze_dyn_*_act jump)
		// with EMLINK.
		totalJumps := stackDepth - 1
		userJumps := totalJumps - 1
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"recent": map[string]any{
					"dynamic": map[string]any{"family": "ipv4", "timeout": 60, "size": 16},
				},
			},
		})
		var tb textbuf.Buffer
		tb.Str(`{"firewall":{"table":{"jdepth":{"family":"inet","chain":{`)
		for i := range userJumps + 1 {
			if i > 0 {
				tb.Byte(',')
			}
			tb.Str(`"c`).Int(int64(i)).Str(`":{`)
			if i == 0 {
				tb.Str(`"type":"filter","hook":"input","priority":"0","policy":"accept",`)
			}
			tb.Str(`"term":{"step":{`)
			if i < userJumps {
				tb.Str(`"then":{"jump":"c`).Int(int64(i + 1)).Str(`"}`)
			} else {
				tb.Str(`"when":{"protocol":"udp","destination-port":"24701"},"then":{"add-to-group":{"group":"@recent","field":"source"},"accept":""}`)
			}
			tb.Str(`}}}`)
		}
		tb.Str(`}}}}}`)
		tables, err := firewall.ParseFirewallConfig(tb.String(), groups)
		if err != nil {
			t.Fatalf("ParseFirewallConfig(depth=%d): %v", totalJumps, err)
		}
		return tables
	}

	// Depth 16: accepted by ValidateTables and accepted by Linux nf_tables.
	depth16 := buildJumpDepthTable(16)
	if err := firewall.ValidateTables(depth16); err != nil {
		t.Fatalf("ValidateTables(depth=16) rejected valid depth: %v", err)
	}
	if err := b.Apply(depth16); err != nil {
		t.Fatalf("Apply(depth=16) failed in Linux kernel (EMLINK=%v): %v", errors.Is(err, unix.EMLINK), err)
	}

	// Depth 17: refused by ValidateTables before apply, and refused by Linux
	// nf_tables with unix.EMLINK when submitted directly.
	depth17 := buildJumpDepthTable(17)
	if err := firewall.ValidateTables(depth17); err == nil {
		t.Fatal("ValidateTables(depth=17) accepted depth exceeding NFT_JUMP_STACK_SIZE")
	}
	err := b.Apply(depth17)
	if err == nil {
		t.Fatal("Apply(depth=17) unexpectedly succeeded in Linux kernel")
	}
	if !errors.Is(err, unix.EMLINK) {
		t.Fatalf("Apply(depth=17) error = %v, want unix.EMLINK", err)
	}
}
