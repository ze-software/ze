// VALIDATES: VPP backend Child SA make-before-break rekey, upsert-by-selector,
// RemoveSA PROTECT cleanup and verified deletion, duplicate/orphan recordedEntry
// handling, fast-path absent-entry delete recovery via IpsecSpdDump, and SA
// identity reuse safety (spec-ipsec-vpp-policy-interface AC-5, C-3 (a), and the
// five owned journal rows).
// PREVENTS: duplicate outbound/operator SPD entries on rekey or edit, premature
// deletion of a coexistent inbound PROTECT entry during make-before-break rekey,
// retired SAs leaking past Close when VPP returns retval 0 while keeping the SA,
// stranded policies stuck behind ambiguous len(found)>1 or fast-path -1, and a
// reused (SPI, dst, proto) deleting a live SA's PROTECT entry.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
)

// testSAWords answers the words that name one SA in a `vppctl ipsec policy del` line.
func testSAWords(sadID uint32) string {
	return "sa " + strconv.FormatUint(uint64(sadID), 10) + " "
}

const (
	testRekeyLocalCIDR  = "192.0.2.0/24"
	testRekeyRemoteCIDR = "198.51.100.0/24"
)

func mustTestCIDR(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, n, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatalf("ParseCIDR(%q): %v", cidr, err)
	}
	return n
}

func mustTestSAIdentity(t *testing.T, sa SAParams) saIdentity {
	t.Helper()
	id, err := saIdentityOf(sa.SPI, sa.Dst, sa.Proto)
	if err != nil {
		t.Fatalf("saIdentityOf: %v", err)
	}
	return id
}

func testInboundSAParams(spi uint32) SAParams {
	sa := testSAParams()
	sa.Dir = SADirIn
	sa.SPI = spi
	sa.Src, sa.Dst = sa.Dst, sa.Src
	return sa
}

func testInboundSPParams(spi uint32) SPParams {
	p := testSPParams()
	p.Dir = SADirIn
	p.SAID = spi
	p.Src, p.Dst = p.Dst, p.Src
	p.TunnelSrc, p.TunnelDst = p.TunnelDst, p.TunnelSrc
	return p
}

func TestVPPChildSARekeyUpsertsOutboundKeepsInboundCoexistentAndCleansRetiredSA(t *testing.T) {
	b, ch := newCapturingBackend()
	bindTestWAN(t, b, ch)

	// Install Child SA #1 (outbound + inbound).
	out1 := testSAParams()
	out1.SPI = 0x11111111
	in1 := testInboundSAParams(0x22222222)
	if err := b.InstallSA(out1); err != nil {
		t.Fatalf("InstallSA(out1): %v", err)
	}
	if err := b.InstallSA(in1); err != nil {
		t.Fatalf("InstallSA(in1): %v", err)
	}
	out1ID := b.sadIDs[saIdentity{spi: out1.SPI, dst: out1.Dst.String(), proto: out1.Proto}]
	in1ID := b.sadIDs[saIdentity{spi: in1.SPI, dst: in1.Dst.String(), proto: in1.Proto}]

	polOut1 := testSPParams()
	polOut1.SAID = out1.SPI
	polIn1 := testInboundSPParams(in1.SPI)
	if err := b.InstallPolicy(polOut1); err != nil {
		t.Fatalf("InstallPolicy(out1): %v", err)
	}
	if err := b.InstallPolicy(polIn1); err != nil {
		t.Fatalf("InstallPolicy(in1): %v", err)
	}
	if len(b.spdEntries) != 2 {
		t.Fatalf("after Child SA #1: spdEntries = %d, want 2", len(b.spdEntries))
	}

	// Make-before-break rekey installs Child SA #2 SAs.
	out2 := testSAParams()
	out2.SPI = 0x33333333
	in2 := testInboundSAParams(0x44444444)
	if err := b.InstallSA(out2); err != nil {
		t.Fatalf("InstallSA(out2): %v", err)
	}
	if err := b.InstallSA(in2); err != nil {
		t.Fatalf("InstallSA(in2): %v", err)
	}
	out2ID := b.sadIDs[saIdentity{spi: out2.SPI, dst: out2.Dst.String(), proto: out2.Proto}]
	in2ID := b.sadIDs[saIdentity{spi: in2.SPI, dst: in2.Dst.String(), proto: in2.Proto}]

	// Outbound PROTECT upserts by selector: add new BEFORE deleting old.
	ch.sent = nil
	polOut2 := testSPParams()
	polOut2.SAID = out2.SPI
	if err := b.InstallPolicy(polOut2); err != nil {
		t.Fatalf("InstallPolicy(out2): %v", err)
	}
	outMsgs := sentSPDEntries(ch)
	if len(outMsgs) != 2 {
		t.Fatalf("outbound rekey sent %d SPD messages, want 2 (add new, delete old)", len(outMsgs))
	}
	if !outMsgs[0].IsAdd || outMsgs[0].Entry.SaID != out2ID || !outMsgs[0].Entry.IsOutbound {
		t.Errorf("msg[0] = {IsAdd:%v SaID:%d Out:%v}, want add outbound SaID=%d",
			outMsgs[0].IsAdd, outMsgs[0].Entry.SaID, outMsgs[0].Entry.IsOutbound, out2ID)
	}
	if outMsgs[1].IsAdd || outMsgs[1].Entry.SaID != out1ID || !outMsgs[1].Entry.IsOutbound {
		t.Errorf("msg[1] = {IsAdd:%v SaID:%d Out:%v}, want del outbound SaID=%d",
			outMsgs[1].IsAdd, outMsgs[1].Entry.SaID, outMsgs[1].Entry.IsOutbound, out1ID)
	}
	localEP := netip.MustParseAddr("192.0.2.1")
	if len(b.ikeBypass[localEP]) != 4 {
		t.Errorf("IKE bypass entries after outbound upsert = %d, want 4", len(b.ikeBypass[localEP]))
	}

	// Inbound PROTECT coexists per (selector, SaID) during make-before-break rekey.
	ch.sent = nil
	polIn2 := testInboundSPParams(in2.SPI)
	if err := b.InstallPolicy(polIn2); err != nil {
		t.Fatalf("InstallPolicy(in2): %v", err)
	}
	inMsgs := sentSPDEntries(ch)
	if len(inMsgs) != 1 || !inMsgs[0].IsAdd || inMsgs[0].Entry.SaID != in2ID || inMsgs[0].Entry.IsOutbound {
		t.Fatalf("inbound rekey sent %+v, want single add inbound SaID=%d (keeping old inbound SaID=%d coexistent)",
			inMsgs, in2ID, in1ID)
	}
	if len(b.spdEntries) != 3 {
		t.Fatalf("during make-before-break rekey: spdEntries = %d, want 3 (out2 + in1 + in2)", len(b.spdEntries))
	}

	// Identical re-install of inbound PROTECT creates no duplicate.
	ch.sent = nil
	if err := b.InstallPolicy(polIn2); err != nil {
		t.Fatalf("identical re-install InstallPolicy(in2): %v", err)
	}
	if len(sentSPDEntries(ch)) != 0 {
		t.Errorf("identical re-install sent %d SPD messages, want 0", len(sentSPDEntries(ch)))
	}
	if len(b.spdEntries) != 3 {
		t.Errorf("after identical re-install: spdEntries = %d, want 3", len(b.spdEntries))
	}

	// Retire Child SA #1 the way removeChildSAKeeping does for shared policies:
	// RemoveSA only, with no prior RemovePolicyParams.
	ch.sent = nil
	if err := b.RemoveSA(out1.SPI, out1.Dst, out1.Proto); err != nil {
		t.Fatalf("RemoveSA(out1): %v", err)
	}
	if len(ch.sent) != 1 {
		t.Fatalf("RemoveSA(out1) sent %d requests, want 1 (deleteSAD alone, outbound policy already superseded)", len(ch.sent))
	}

	ch.sent = nil
	if err := b.RemoveSA(in1.SPI, in1.Dst, in1.Proto); err != nil {
		t.Fatalf("RemoveSA(in1): %v", err)
	}
	if len(ch.sent) != 2 {
		t.Fatalf("RemoveSA(in1) sent %d requests, want 2 (delete referencing inbound PROTECT, then deleteSAD)", len(ch.sent))
	}
	polDel, ok := ch.sent[0].(*ipsec.IpsecSpdEntryAddDelV2)
	if !ok || polDel.IsAdd || polDel.Entry.SaID != in1ID || polDel.Entry.IsOutbound {
		t.Fatalf("RemoveSA(in1) msg[0] = %#v, want delete of inbound PROTECT SaID=%d before deleteSAD", ch.sent[0], in1ID)
	}
	saDel, ok := ch.sent[1].(*ipsec.IpsecSadEntryAddDelV3)
	if !ok || saDel.IsAdd || saDel.Entry.SadID != in1ID {
		t.Fatalf("RemoveSA(in1) msg[1] = %#v, want deleteSAD SaID=%d", ch.sent[1], in1ID)
	}

	// Final state: one entry per direction naming live Child SA #2, zero retired state.
	if len(b.spdEntries) != 2 {
		t.Fatalf("after rekey teardown: spdEntries = %d, want 2 (out2 + in2)", len(b.spdEntries))
	}
	if len(b.sadIDs) != 2 {
		t.Fatalf("after rekey teardown: sadIDs = %d, want 2 (out2 + in2)", len(b.sadIDs))
	}
	for _, e := range b.spdEntries {
		if e.SaID == out1ID || e.SaID == in1ID {
			t.Errorf("retired SA id %d survived in b.spdEntries: %+v", e.SaID, e)
		}
	}
	if slices.Contains(ch.sads, out1ID) || slices.Contains(ch.sads, in1ID) {
		t.Errorf("retired SA survived in simulated VPP SAD: %v", ch.sads)
	}
	if len(b.ikeBypass[localEP]) != 4 {
		t.Errorf("IKE bypass entries after retiring SA #1 = %d, want 4 (live Child SA #2 still needs them)", len(b.ikeBypass[localEP]))
	}
}

func TestVPPRemoveSARetvalZeroWithSurvivingSAFailsAndKeepsTracking(t *testing.T) {
	t.Run("RemoveSA rejects retval 0 when VPP dump still reports SA present", func(t *testing.T) {
		b, ch := newCapturingBackend()
		sa := testSAParams()
		if err := b.InstallSA(sa); err != nil {
			t.Fatalf("InstallSA: %v", err)
		}
		identity, err := saIdentityOf(sa.SPI, sa.Dst, sa.Proto)
		if err != nil {
			t.Fatalf("saIdentityOf: %v", err)
		}
		sadID := b.sadIDs[identity]

		// Simulate VPP returning retval 0 while keeping sadID in its SAD.
		ch.keepSAD = func(id uint32) bool { return id == sadID }
		err = b.RemoveSA(sa.SPI, sa.Dst, sa.Proto)
		if err == nil {
			t.Fatal("RemoveSA = nil when VPP kept SA present despite retval 0, want error")
		}
		if !strings.Contains(err.Error(), "retval 0") {
			t.Errorf("RemoveSA error = %q, want mention of retval 0 surviving SA", err.Error())
		}
		if got, ok := b.sadIDs[identity]; !ok || got != sadID {
			t.Fatalf("b.sadIDs dropped surviving SA (ok=%v got=%d, want %d)", ok, got, sadID)
		}

		// Once VPP actually drops the SA, Close removes it cleanly and forgets it.
		ch.keepSAD = nil
		if err := b.Close(); err != nil {
			t.Fatalf("Close after VPP releases SA: %v", err)
		}
		if len(b.sadIDs) != 0 {
			t.Errorf("b.sadIDs after Close = %d, want 0", len(b.sadIDs))
		}
	})

	t.Run("RemoveSA fails and keeps tracking when SA verification dump errors", func(t *testing.T) {
		b, ch := newCapturingBackend()
		sa := testSAParams()
		if err := b.InstallSA(sa); err != nil {
			t.Fatalf("InstallSA: %v", err)
		}
		ch.dumpErr = map[string]error{
			(&ipsec.IpsecSaV3Dump{}).GetMessageName(): errors.New("vpp api disconnected"),
		}
		if err := b.RemoveSA(sa.SPI, sa.Dst, sa.Proto); err == nil {
			t.Fatal("RemoveSA = nil when verification dump failed, want error")
		}
		if len(b.sadIDs) != 1 {
			t.Errorf("b.sadIDs = %d after failed verification dump, want 1", len(b.sadIDs))
		}
	})

	t.Run("RemoveSA refuses to drop SA when deleting referencing PROTECT entry fails", func(t *testing.T) {
		b, ch := installedPolicyBackend(t)
		p := testSPParams()
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy: %v", err)
		}
		ch.sent = nil
		ch.refuse = map[string]int32{(&ipsec.IpsecSpdEntryAddDelV2{}).GetMessageName(): -1}

		sa := testSAParams()
		if err := b.RemoveSA(sa.SPI, sa.Dst, sa.Proto); err == nil {
			t.Fatal("RemoveSA = nil while referencing PROTECT entry refused delete, want error")
		}
		for _, msg := range ch.sent {
			if _, isSAD := msg.(*ipsec.IpsecSadEntryAddDelV3); isSAD {
				t.Errorf("RemoveSA sent deleteSAD despite referencing PROTECT entry still held in VPP")
			}
		}
		if len(b.sadIDs) != 1 || len(b.spdEntries) != 1 {
			t.Errorf("state after refused PROTECT delete: sadIDs=%d spdEntries=%d, want 1 and 1",
				len(b.sadIDs), len(b.spdEntries))
		}
	})
}

func TestVPPOperatorPolicyUpsertReplacesOldEntry(t *testing.T) {
	localNet := mustTestCIDR(t, testRekeyLocalCIDR)
	remoteNet := mustTestCIDR(t, testRekeyRemoteCIDR)

	t.Run("outbound operator edits upsert add-before-delete and dedup identical installs", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)

		bypass100 := SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionBypass,
			Role: PolicyRoleOperator, Priority: 100, UpperProto: 17,
			SrcPort: AnyPortMatch(), DstPort: ExactPortMatch(53),
		}
		if err := b.InstallPolicy(bypass100); err != nil {
			t.Fatalf("InstallPolicy(bypass100): %v", err)
		}

		// Edit priority 100 -> 200 on the same selector.
		ch.sent = nil
		bypass200 := bypass100
		bypass200.Priority = 200
		if err := b.InstallPolicy(bypass200); err != nil {
			t.Fatalf("InstallPolicy(bypass200): %v", err)
		}
		msgs := sentSPDEntries(ch)
		if len(msgs) != 2 {
			t.Fatalf("priority edit sent %d SPD messages, want 2 (add -200, del -100)", len(msgs))
		}
		if !msgs[0].IsAdd || msgs[0].Entry.Priority != -200 {
			t.Errorf("msg[0] = {IsAdd:%v Priority:%d}, want add -200", msgs[0].IsAdd, msgs[0].Entry.Priority)
		}
		if msgs[1].IsAdd || msgs[1].Entry.Priority != -100 {
			t.Errorf("msg[1] = {IsAdd:%v Priority:%d}, want del -100", msgs[1].IsAdd, msgs[1].Entry.Priority)
		}

		// Edit action BYPASS -> DISCARD on the same selector.
		ch.sent = nil
		discard200 := bypass200
		discard200.Action = SPActionDiscard
		if err := b.InstallPolicy(discard200); err != nil {
			t.Fatalf("InstallPolicy(discard200): %v", err)
		}
		msgs = sentSPDEntries(ch)
		if len(msgs) != 2 {
			t.Fatalf("action edit sent %d SPD messages, want 2 (add DISCARD, del BYPASS)", len(msgs))
		}
		if !msgs[0].IsAdd || msgs[0].Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_DISCARD {
			t.Errorf("msg[0] = {IsAdd:%v Policy:%v}, want add DISCARD", msgs[0].IsAdd, msgs[0].Entry.Policy)
		}
		if msgs[1].IsAdd || msgs[1].Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
			t.Errorf("msg[1] = {IsAdd:%v Policy:%v}, want del BYPASS", msgs[1].IsAdd, msgs[1].Entry.Policy)
		}
		if len(b.spdEntries) != 1 || len(ch.spdEntries) != 1 {
			t.Fatalf("entries after upsert: backend=%d vpp=%d, want 1 and 1", len(b.spdEntries), len(ch.spdEntries))
		}

		// Identical re-install sends no duplicate add.
		ch.sent = nil
		if err := b.InstallPolicy(discard200); err != nil {
			t.Fatalf("identical InstallPolicy(discard200): %v", err)
		}
		if len(sentSPDEntries(ch)) != 0 {
			t.Errorf("identical re-install sent %d messages, want 0", len(sentSPDEntries(ch)))
		}
		if len(b.spdEntries) != 1 || len(ch.spdEntries) != 1 {
			t.Errorf("entries after identical re-install: backend=%d vpp=%d, want 1 and 1", len(b.spdEntries), len(ch.spdEntries))
		}
	})

	t.Run("inbound template-free edit replaces old entry add-before-delete", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)

		inDiscard := SPParams{
			Src: remoteNet, Dst: localNet, Dir: SADirIn, Action: SPActionDiscard,
			Role: PolicyRoleOperator, Priority: 100,
		}
		if err := b.InstallPolicy(inDiscard); err != nil {
			t.Fatalf("InstallPolicy(inDiscard): %v", err)
		}
		ch.sent = nil
		inBypass := inDiscard
		inBypass.Action = SPActionBypass
		inBypass.Priority = 150
		if err := b.InstallPolicy(inBypass); err != nil {
			t.Fatalf("InstallPolicy(inBypass): %v", err)
		}
		msgs := sentSPDEntries(ch)
		if len(msgs) != 2 || !msgs[0].IsAdd || msgs[0].Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS ||
			msgs[1].IsAdd || msgs[1].Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_DISCARD {
			t.Fatalf("inbound template-free edit sent %+v, want add BYPASS then del DISCARD", msgs)
		}
		if len(b.spdEntries) != 1 {
			t.Errorf("spdEntries = %d, want 1", len(b.spdEntries))
		}
	})

	t.Run("replacing outbound PROTECT with DISCARD releases protect-only IKE bypass", func(t *testing.T) {
		b, ch := installedPolicyBackend(t)
		p := testSPParams()
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy(protect): %v", err)
		}
		localEP := netip.MustParseAddr("192.0.2.1")
		if len(b.ikeBypass[localEP]) != 4 {
			t.Fatalf("setup: IKE bypass count = %d, want 4", len(b.ikeBypass[localEP]))
		}

		ch.sent = nil
		replace := SPParams{
			Src: p.Src, Dst: p.Dst, Dir: SADirOut, Action: SPActionDiscard,
			Role: PolicyRoleOperator, Priority: 100,
		}
		if err := b.InstallPolicy(replace); err != nil {
			t.Fatalf("InstallPolicy(replace discard): %v", err)
		}
		msgs := sentSPDEntries(ch)
		// 1 DISCARD add + 1 superseded PROTECT del + 4 IKE bypass dels + 1 outbound encap bypass del = 7 messages.
		if len(msgs) != 7 {
			t.Fatalf("sent %d SPD messages, want 7 (add DISCARD, del PROTECT, del 4 IKE bypasses, del outbound encap bypass)", len(msgs))
		}
		if !msgs[0].IsAdd || msgs[0].Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_DISCARD {
			t.Errorf("msg[0] = %+v, want add DISCARD first", msgs[0])
		}
		if msgs[1].IsAdd || msgs[1].Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
			t.Errorf("msg[1] = %+v, want del superseded PROTECT second", msgs[1])
		}
		if len(b.ikeBypass) != 0 || len(b.protectLocal) != 0 || len(b.encapBypass) != 0 || len(b.protectEncap) != 0 {
			t.Errorf("after replacing last PROTECT: ikeBypass=%d protectLocal=%d encapBypass=%d protectEncap=%d, want all 0",
				len(b.ikeBypass), len(b.protectLocal), len(b.encapBypass), len(b.protectEncap))
		}
	})
}

func TestVPPRecordedEntryHandlesDuplicatesAndOrphans(t *testing.T) {
	t.Run("identical duplicate entries delete one per call instead of refusing forever", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)

		localNet := mustTestCIDR(t, "192.0.2.0/24")
		remoteNet := mustTestCIDR(t, "198.51.100.0/24")
		p := SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionBypass,
			Role: PolicyRoleOperator, Priority: 100,
		}
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy: %v", err)
		}
		// Inject a second identical copy to exercise duplicate candidate handling.
		dup := b.spdEntries[0]
		b.spdEntries = append(b.spdEntries, dup)
		ch.spdEntries = append(ch.spdEntries, dup)

		if _, err := b.PolicyDeleteCommand(p); err != nil {
			t.Fatalf("PolicyDeleteCommand with identical duplicates failed: %v", err)
		}
		if err := b.RemovePolicyParams(p); err != nil {
			t.Fatalf("first RemovePolicyParams failed: %v", err)
		}
		if len(b.spdEntries) != 1 {
			t.Fatalf("after first remove: spdEntries = %d, want 1", len(b.spdEntries))
		}
		if err := b.RemovePolicyParams(p); err != nil {
			t.Fatalf("second RemovePolicyParams failed: %v", err)
		}
		if len(b.spdEntries) != 0 {
			t.Fatalf("after second remove: spdEntries = %d, want 0", len(b.spdEntries))
		}
		if err := b.RemovePolicyParams(p); !errors.Is(err, ErrNotSupported) {
			t.Fatalf("third RemovePolicyParams = %v, want ErrNotSupported", err)
		}
	})

	t.Run("multiple stranded orphan PROTECT entries delete one by one", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)

		in1 := testInboundSAParams(0x11110001)
		in2 := testInboundSAParams(0x11110002)
		if err := b.InstallSA(in1); err != nil {
			t.Fatalf("InstallSA(in1): %v", err)
		}
		if err := b.InstallSA(in2); err != nil {
			t.Fatalf("InstallSA(in2): %v", err)
		}
		p1 := testInboundSPParams(in1.SPI)
		p2 := testInboundSPParams(in2.SPI)
		if err := b.InstallPolicy(p1); err != nil {
			t.Fatalf("InstallPolicy(p1): %v", err)
		}
		if err := b.InstallPolicy(p2); err != nil {
			t.Fatalf("InstallPolicy(p2): %v", err)
		}
		if len(b.spdEntries) != 2 {
			t.Fatalf("setup: spdEntries = %d, want 2", len(b.spdEntries))
		}

		// Both SAs are already gone, leaving two stranded orphans on the same selector.
		id1 := mustTestSAIdentity(t, in1)
		id2 := mustTestSAIdentity(t, in2)
		sad1 := b.sadIDs[id1]
		sad2 := b.sadIDs[id2]
		delete(b.sadIDs, id1)
		delete(b.sadIDs, id2)

		cmd, err := b.PolicyDeleteCommand(p1)
		if err != nil {
			t.Fatalf("PolicyDeleteCommand with two orphans failed: %v", err)
		}
		if !strings.Contains(cmd, testSAWords(sad1)) && !strings.Contains(cmd, testSAWords(sad2)) {
			t.Errorf("PolicyDeleteCommand = %q, want sa %d or sa %d", cmd, sad1, sad2)
		}

		ch.sent = nil
		if err := b.RemovePolicyParams(p1); err != nil {
			t.Fatalf("first orphan RemovePolicyParams failed: %v", err)
		}
		if req := sentSPD(t, ch); req.IsAdd || req.Entry.SaID != sad1 {
			t.Errorf("first remove sent add=%v SaID=%d, want del SaID=%d", req.IsAdd, req.Entry.SaID, sad1)
		}
		if len(b.spdEntries) != 1 {
			t.Fatalf("after first orphan remove: spdEntries = %d, want 1", len(b.spdEntries))
		}

		ch.sent = nil
		if err := b.RemovePolicyParams(p1); err != nil {
			t.Fatalf("second orphan RemovePolicyParams failed: %v", err)
		}
		if req := sentSPD(t, ch); req.IsAdd || req.Entry.SaID != sad2 {
			t.Errorf("second remove sent add=%v SaID=%d, want del SaID=%d", req.IsAdd, req.Entry.SaID, sad2)
		}
		if len(b.spdEntries) != 0 {
			t.Fatalf("after second orphan remove: spdEntries = %d, want 0", len(b.spdEntries))
		}
	})
}

func TestVPPRemovePolicyAbsentInSPDForgetsRecordedEntry(t *testing.T) {
	t.Run("refused delete whose entry is absent in IpsecSpdDump forgets entry and releases IKE bypass", func(t *testing.T) {
		b, ch := installedPolicyBackend(t)
		p := testSPParams()
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy: %v", err)
		}
		added := b.spdEntries[0]

		// Simulate operator deleting the policy via `vppctl ipsec policy del`,
		// then VPP returning -1 on fast-path delete for the absent entry.
		idx := slices.Index(ch.spdEntries, added)
		if idx < 0 {
			t.Fatal("setup: added entry missing from simulated VPP SPD")
		}
		ch.spdEntries = slices.Delete(ch.spdEntries, idx, idx+1)
		ch.refuseIf = func(msg api.Message) bool {
			req, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
			return ok && !req.IsAdd && req.Entry == added
		}
		ch.dumps = nil

		if err := b.RemovePolicyParams(p); err != nil {
			t.Fatalf("RemovePolicyParams for operator-deleted entry = %v, want nil", err)
		}
		sawDump := false
		for _, d := range ch.dumps {
			if _, ok := d.(*ipsec.IpsecSpdDump); ok {
				sawDump = true
			}
		}
		if !sawDump {
			t.Error("expected IpsecSpdDump verification after refused delete")
		}
		if len(b.spdEntries) != 0 || len(b.protectLocal) != 0 || len(b.ikeBypass) != 0 {
			t.Errorf("after forgetting absent entry: spdEntries=%d protectLocal=%d ikeBypass=%d, want all 0",
				len(b.spdEntries), len(b.protectLocal), len(b.ikeBypass))
		}
	})

	t.Run("refused delete whose entry is still present in SPD returns error and keeps entry", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)
		localNet := mustTestCIDR(t, "192.0.2.0/24")
		remoteNet := mustTestCIDR(t, "198.51.100.0/24")
		p := SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionDiscard,
			Role: PolicyRoleOperator, Priority: 100,
		}
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy: %v", err)
		}
		ch.refuse = map[string]int32{(&ipsec.IpsecSpdEntryAddDelV2{}).GetMessageName(): -1}

		err := b.RemovePolicyParams(p)
		if err == nil {
			t.Fatal("RemovePolicyParams = nil while entry is still present in VPP SPD, want error")
		}
		if errors.Is(err, ErrNotSupported) {
			t.Errorf("error = %v, must not wrap ErrNotSupported while entry is still present", err)
		}
		if len(b.spdEntries) != 1 {
			t.Errorf("spdEntries = %d, want 1 still recorded", len(b.spdEntries))
		}
	})

	t.Run("refused delete when IpsecSpdDump fails keeps entry and returns error", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)
		localNet := mustTestCIDR(t, "192.0.2.0/24")
		remoteNet := mustTestCIDR(t, "198.51.100.0/24")
		p := SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionDiscard,
			Role: PolicyRoleOperator, Priority: 100,
		}
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy: %v", err)
		}
		ch.refuse = map[string]int32{(&ipsec.IpsecSpdEntryAddDelV2{}).GetMessageName(): -1}
		ch.dumpErr = map[string]error{(&ipsec.IpsecSpdDump{}).GetMessageName(): errors.New("dump failed")}

		if err := b.RemovePolicyParams(p); err == nil {
			t.Fatal("RemovePolicyParams = nil when IpsecSpdDump failed, want error")
		}
		if len(b.spdEntries) != 1 {
			t.Errorf("spdEntries = %d after failed SPD dump, want 1 still recorded", len(b.spdEntries))
		}
	})
}

func TestVPPSADIdentityReuseDoesNotDeleteLiveSAEntry(t *testing.T) {
	t.Run("reused identity with no new policy yet still removes stranded entry instead of missing it", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)

		sa := testInboundSAParams(0x11223344)
		if err := b.InstallSA(sa); err != nil {
			t.Fatalf("InstallSA #1: %v", err)
		}
		identity := mustTestSAIdentity(t, sa)
		sad1 := b.sadIDs[identity]

		p := testInboundSPParams(sa.SPI)
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy #1: %v", err)
		}
		// Simulate SA #1 removed while its PROTECT entry stayed stranded.
		delete(b.sadIDs, identity)

		// Install new SA #2 reusing the exact same (SPI, dst, proto).
		if err := b.InstallSA(sa); err != nil {
			t.Fatalf("InstallSA #2 (reused identity): %v", err)
		}
		sad2 := b.sadIDs[identity]
		if sad2 == sad1 {
			t.Fatalf("setup: reused identity got same sadID %d", sad2)
		}

		// Retry removal of the stranded policy must target sad1, not return ErrNotSupported.
		ch.sent = nil
		if err := b.RemovePolicyParams(p); err != nil {
			t.Fatalf("RemovePolicyParams on reused identity failed: %v", err)
		}
		if req := sentSPD(t, ch); req.IsAdd || req.Entry.SaID != sad1 {
			t.Errorf("sent add=%v SaID=%d, want delete of stranded SaID=%d", req.IsAdd, req.Entry.SaID, sad1)
		}
		if len(b.spdEntries) != 0 {
			t.Errorf("spdEntries = %d, want 0", len(b.spdEntries))
		}
	})

	t.Run("reused identity with live policy installed deletes stranded entry and spares live entry", func(t *testing.T) {
		b, ch := newCapturingBackend()
		bindTestWAN(t, b, ch)

		sa := testInboundSAParams(0x11223344)
		if err := b.InstallSA(sa); err != nil {
			t.Fatalf("InstallSA #1: %v", err)
		}
		identity := mustTestSAIdentity(t, sa)
		sad1 := b.sadIDs[identity]

		p := testInboundSPParams(sa.SPI)
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("InstallPolicy #1: %v", err)
		}
		strandedEntry := b.spdEntries[0]

		// Simulate SA #1 gone while strandedEntry stayed in VPP and b.spdEntries.
		delete(b.sadIDs, identity)

		// Install new SA #2 reusing the exact same (SPI, dst, proto) -> fresh sad2.
		if err := b.InstallSA(sa); err != nil {
			t.Fatalf("InstallSA #2: %v", err)
		}
		sad2 := b.sadIDs[identity]

		// Install SA #2's live inbound PROTECT policy while VPP transiently refuses
		// deleting strandedEntry so both strandedEntry (sad1) and liveEntry (sad2)
		// coexist in b.spdEntries and VPP.
		ch.refuseIf = func(msg api.Message) bool {
			req, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
			return ok && !req.IsAdd && req.Entry == strandedEntry
		}
		if err := b.InstallPolicy(p); err == nil {
			t.Fatal("InstallPolicy(p) = nil while VPP refused deleting stranded orphan, want error")
		}
		ch.refuseIf = nil
		if len(b.spdEntries) != 2 {
			t.Fatalf("setup: spdEntries = %d, want 2 (stranded sad1 + live sad2)", len(b.spdEntries))
		}

		// PolicyDeleteCommand must name the stranded entry (sad1), not the live entry (sad2).
		cmd, err := b.PolicyDeleteCommand(p)
		if err != nil {
			t.Fatalf("PolicyDeleteCommand: %v", err)
		}
		if !strings.Contains(cmd, testSAWords(sad1)) {
			t.Errorf("PolicyDeleteCommand = %q, want stranded sa %d", cmd, sad1)
		}

		// Stranded retry must delete strandedEntry (sad1) and SPARE liveEntry (sad2).
		ch.sent = nil
		if err := b.RemovePolicyParams(p); err != nil {
			t.Fatalf("stranded retry RemovePolicyParams: %v", err)
		}
		if req := sentSPD(t, ch); req.IsAdd || req.Entry.SaID != sad1 {
			t.Fatalf("stranded retry deleted SaID=%d (add=%v), want stranded SaID=%d", req.Entry.SaID, req.IsAdd, sad1)
		}
		if len(b.spdEntries) != 1 || b.spdEntries[0].SaID != sad2 {
			t.Fatalf("after stranded retry: spdEntries = %+v, want only live SaID=%d", b.spdEntries, sad2)
		}

		// Removing SA #2's own policy afterwards deletes liveEntry (sad2) cleanly.
		ch.sent = nil
		if err := b.RemovePolicyParams(p); err != nil {
			t.Fatalf("live SA #2 RemovePolicyParams: %v", err)
		}
		if req := sentSPD(t, ch); req.IsAdd || req.Entry.SaID != sad2 {
			t.Fatalf("live remove deleted SaID=%d (add=%v), want live SaID=%d", req.Entry.SaID, req.IsAdd, sad2)
		}
		if len(b.spdEntries) != 0 {
			t.Errorf("after live remove: spdEntries = %d, want 0", len(b.spdEntries))
		}
	})
}
