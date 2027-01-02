package dataplane

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

// TestPolicyOwnersRecordRoleAndSPD proves the ledger keeps the role and SPD name of
// every entry Ze installs, template-free ones included, joins them back onto a kernel
// row by its selector, names every entry of an interface SPD from the one that
// carries the name, and reads a row Ze holds no record for as role "unknown" in an SPD
// that is still named. It then proves the label follows the kernel's lifetime: a
// confirmed removal drops it, a refused one keeps it. Method: label entries the way
// InstallPolicy does after the kernel accepted them, then read them back as
// policyInfoFromKernel and ListPolicies do (annotate, then nameInterfaceSPDs).
func TestPolicyOwnersRecordRoleAndSPD(t *testing.T) {
	const ifID = 7
	any4 := overlapTestNet(t, "0.0.0.0/0")
	child := SPParams{
		Src: overlapTestNet(t, "10.1.0.0/16"), Dst: overlapTestNet(t, "10.2.0.0/16"),
		Dir: SADirOut, Mode: ModeTunnel, IfID: ifID, Owner: "peer-a", Role: PolicyRoleChildSA,
	}
	catchAll := SPParams{
		Src: any4, Dst: any4, Dir: SADirOut, Action: SPActionDiscard,
		IfID: ifID, Role: PolicyRoleInterfaceCatchAll, SPD: "xfrm0",
	}
	bypass := SPParams{
		Src: any4, Dst: any4, Dir: SADirIn, Action: SPActionBypass,
		UpperProto: 17, DstPort: ExactPortMatch(500), Role: PolicyRoleIKEBypass,
	}

	var o policyOwners
	if _, err := o.claim(child); err != nil {
		t.Fatalf("claim(child): %v", err)
	}
	for _, p := range []SPParams{child, catchAll, bypass} {
		o.label(p)
	}

	asRead := func(p SPParams) PolicyInfo {
		return PolicyInfo{
			Src: p.Src, Dst: p.Dst, Dir: p.Dir, UpperProto: p.UpperProto,
			SrcPort: p.SrcPort, DstPort: p.DstPort, IfIndex: p.IfIndex, IfID: p.IfID,
		}
	}
	foreignSameSPD := asRead(SPParams{Src: overlapTestNet(t, "192.0.2.0/24"), Dst: any4, Dir: SADirFwd, IfID: ifID})
	foreignOtherSPD := asRead(SPParams{Src: any4, Dst: any4, Dir: SADirOut, IfID: 9})
	foreignNode := asRead(SPParams{Src: overlapTestNet(t, "198.51.100.0/24"), Dst: any4, Dir: SADirOut})
	rows := []PolicyInfo{asRead(child), asRead(catchAll), asRead(bypass), foreignSameSPD, foreignOtherSPD, foreignNode}
	for i := range rows {
		o.annotate(&rows[i])
	}
	nameInterfaceSPDs(rows)

	want := []struct {
		name, role, spd string
		ownerKnown      bool
	}{
		{"child sa", "child-sa", "xfrm0", true},
		{"interface catch-all", "interface-catch-all", "xfrm0", false},
		{"ike bypass", "ike-bypass", "node", false},
		{"foreign entry in a bound SPD", "unknown", "xfrm0", false},
		{"foreign entry in an unbound SPD", "unknown", "if-id 9", false},
		{"foreign entry in the node SPD", "unknown", "node", false},
	}
	for i, w := range want {
		if got := rows[i].Role.String(); got != w.role {
			t.Errorf("%s: role %q, want %q", w.name, got, w.role)
		}
		if got := rows[i].SPDName(); got != w.spd {
			t.Errorf("%s: spd %q, want %q", w.name, got, w.spd)
		}
		if rows[i].OwnerKnown != w.ownerKnown {
			t.Errorf("%s: owner-known %v, want %v", w.name, rows[i].OwnerKnown, w.ownerKnown)
		}
	}

	roleOf := func(p SPParams) PolicyRole {
		info := asRead(p)
		o.annotate(&info)
		return info.Role
	}
	// A removal the kernel refused leaves the entry, so its label stays.
	refused := errors.New("kernel refused")
	if err := o.deleteThenRelease(catchAll, func() error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("deleteThenRelease(refused) = %v, want the kernel's refusal", err)
	}
	if got := roleOf(catchAll); got != PolicyRoleInterfaceCatchAll {
		t.Fatalf("after a refused removal the catch-all reads %v, want it kept", got)
	}
	// ENOENT says the kernel holds no such entry, so the label goes with it.
	if err := o.deleteThenRelease(catchAll, func() error { return syscall.ENOENT }); !errors.Is(err, syscall.ENOENT) {
		t.Fatalf("deleteThenRelease(ENOENT) = %v, want ENOENT passed on", err)
	}
	if got := roleOf(catchAll); got != PolicyRoleUnspecified {
		t.Fatalf("after the kernel lost the catch-all it reads %v, want unknown", got)
	}
	if err := o.deleteThenRelease(child, func() error { return nil }); err != nil {
		t.Fatalf("deleteThenRelease(child): %v", err)
	}
	if got := roleOf(child); got != PolicyRoleUnspecified {
		t.Fatalf("after removal the child SA policy reads %v, want unknown", got)
	}
	o.releaseBySelector(bypass.Src, bypass.Dst, bypass.Dir)
	if got := roleOf(bypass); got != PolicyRoleUnspecified {
		t.Fatalf("after releaseBySelector the bypass reads %v, want unknown", got)
	}
}

func overlapTestNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, n, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatalf("ParseCIDR(%q): %v", cidr, err)
	}
	return n
}

// TestPolicySelectorsOverlapExported proves the exported predicate the IKE engine uses
// for its cross-peer tunnel check (RFC 3948 Section 5.1) answers exactly what the
// unexported selectorsOverlap answers over policyKey, on identical, overlapping,
// disjoint, different-if_id, different-protocol and port inputs, and that the verdict is
// symmetric. Method: a table of SPParams pairs, each judged both ways and against the
// unexported predicate.
func TestPolicySelectorsOverlapExported(t *testing.T) {
	base := func(src, dst string) SPParams {
		return SPParams{
			Src: overlapTestNet(t, src), Dst: overlapTestNet(t, dst),
			Dir: SADirOut, Mode: ModeTunnel, IfID: 1, Owner: "a",
		}
	}
	cases := []struct {
		name string
		a, b SPParams
		want bool
	}{
		{"identical", base("10.0.0.0/24", "10.1.2.3/32"), base("10.0.0.0/24", "10.1.2.3/32"), true},
		{"host inside wildcard", base("0.0.0.0/0", "10.1.2.3/32"), base("192.0.2.10/32", "10.1.2.3/32"), true},
		{"ipv6 host inside wildcard", base("::/0", "2001:db8::1/128"), base("2001:db8:1::/48", "::/0"), true},
		{"adjacent hosts", base("0.0.0.0/0", "10.1.2.3/32"), base("0.0.0.0/0", "10.1.2.4/32"), false},
		{"disjoint local sides", base("192.0.2.10/32", "10.1.2.3/32"), base("198.51.100.0/24", "10.1.2.3/32"), false},
		{"different if_id", base("0.0.0.0/0", "0.0.0.0/0"), func() SPParams {
			p := base("0.0.0.0/0", "0.0.0.0/0")
			p.IfID = 2
			return p
		}(), false},
		{"different protocol", func() SPParams {
			p := base("0.0.0.0/0", "10.1.2.3/32")
			p.UpperProto = 6
			return p
		}(), func() SPParams {
			p := base("0.0.0.0/0", "10.1.2.3/32")
			p.UpperProto = 17
			return p
		}(), false},
		{"port 65535 versus any", func() SPParams {
			p := base("0.0.0.0/0", "10.1.2.3/32")
			p.DstPort = ExactPortMatch(65535)
			return p
		}(), base("0.0.0.0/0", "10.1.2.3/32"), true},
		{"port 179 versus 180", func() SPParams {
			p := base("0.0.0.0/0", "10.1.2.3/32")
			p.DstPort = ExactPortMatch(179)
			return p
		}(), func() SPParams {
			p := base("0.0.0.0/0", "10.1.2.3/32")
			p.DstPort = ExactPortMatch(180)
			return p
		}(), false},
		{"owner and priority do not count", base("0.0.0.0/0", "10.1.2.3/32"), func() SPParams {
			p := base("0.0.0.0/0", "10.1.2.3/32")
			p.Owner = "b"
			p.Priority = 1500
			return p
		}(), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PolicySelectorsOverlap(tc.a, tc.b); got != tc.want {
				t.Fatalf("PolicySelectorsOverlap(a, b) = %v, want %v", got, tc.want)
			}
			if got := PolicySelectorsOverlap(tc.b, tc.a); got != tc.want {
				t.Fatalf("PolicySelectorsOverlap(b, a) = %v, want %v (not symmetric)", got, tc.want)
			}
			if got := selectorsOverlap(policyKey(tc.a), policyKey(tc.b)); got != tc.want {
				t.Fatalf("selectorsOverlap = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestPolicyOwnersOwnAChildSAForwardAllow proves the ledger owns a template-free entry a
// peer installs, here a tunnel Child SA's outbound forward allow; the Child's delivery
// allow in OUT takes the same Role branch of ownedEntry, so this row stands for both.
// The kernel tells policies apart by selector, never by action, so the allow and another
// peer's forward PROTECT policy on the same selector are one kernel policy. The PROTECT
// policy is the one that must be there: it may be written over the allow, and the allow
// is never written over it and waits instead. Neither peer deletes what the other has.
// A node-wide template-free entry on the same selector is refused too, since the kernel
// would replace the peer's entry with it whatever its priority
// (TestPolicyOwnersRefuseANodeWideEntryOnAnOwnedSelector). Method: claim,
// release and deleteThenRelease, the three calls InstallPolicy and RemovePolicyParams
// make, with a delete that records whether it ran.
func TestPolicyOwnersOwnAChildSAForwardAllow(t *testing.T) {
	src, dst := overlapTestNet(t, "10.2.0.0/24"), overlapTestNet(t, "10.1.0.0/24")
	allow := SPParams{
		Src: src, Dst: dst, Dir: SADirFwd, Action: SPActionBypass,
		Owner: "peer-a", Role: PolicyRoleChildSA, Priority: 2001,
	}
	protect := SPParams{
		Src: src, Dst: dst, Dir: SADirFwd, Action: SPActionProtect, Mode: ModeTunnel,
		Owner: "peer-b", Role: PolicyRoleChildSA, Priority: 2000,
	}
	operator := SPParams{Src: src, Dst: dst, Dir: SADirFwd, Action: SPActionBypass, Role: PolicyRoleOperator}

	var o policyOwners
	if created, err := o.claim(allow); err != nil || !created {
		t.Fatalf("claim(peer-a forward allow) = %v, %v; want a created record", created, err)
	}
	// A tunnel comes before an entry that only hands a packet on, so peer-b's PROTECT
	// policy may be written over peer-a's allow, which waits behind it.
	if created, err := o.claim(protect); err != nil || !created {
		t.Fatalf("claim(peer-b forward protect over peer-a's allow) = %v, %v; want a created record", created, err)
	}
	if owner, _ := o.ownerOf(protect); owner != "peer-b" {
		t.Fatalf("the selector's owner is %q once peer-b's PROTECT policy is written there, want peer-b", owner)
	}
	// The kernel refused that write, so peer-a's allow is what it holds, as before.
	if err := o.release(protect); err != nil {
		t.Fatalf("release(peer-b forward protect the kernel refused) = %v", err)
	}
	if owner, _ := o.ownerOf(allow); owner != "peer-a" {
		t.Fatalf("the selector's owner is %q after the refused write, want peer-a", owner)
	}
	var owned *PolicyOwnedError
	if _, err := o.claim(operator); !errors.As(err, &owned) || owned.HeldBy != "peer-a" || owned.WantedRole != PolicyRoleOperator {
		t.Fatalf("claim(node-wide operator bypass on peer-a's selector) = %v, want a PolicyOwnedError "+
			"held by peer-a and wanted by the operator role: the kernel would replace peer-a's allow with it", err)
	}
	ran := false
	foreign := allow
	foreign.Owner = "peer-b"
	if err := o.deleteThenRelease(foreign, func() error { ran = true; return nil }); !errors.As(err, &owned) || ran {
		t.Fatalf("peer-b delete of peer-a's forward allow = %v (delete ran %v), want a refusal before the kernel", err, ran)
	}
	if err := o.release(foreign); !errors.As(err, &owned) {
		t.Fatalf("peer-b release of peer-a's forward allow = %v, want PolicyOwnedError", err)
	}
	if err := o.deleteThenRelease(allow, func() error { ran = true; return syscall.ENOENT }); !errors.Is(err, syscall.ENOENT) || !ran {
		t.Fatalf("peer-a delete = %v (delete ran %v), want the kernel's ENOENT passed on", err, ran)
	}
	if created, err := o.claim(protect); err != nil || !created {
		t.Fatalf("claim(peer-b forward protect after peer-a left) = %v, %v; want a created record", created, err)
	}
	if _, err := o.claim(allow); !errors.As(err, &owned) {
		t.Fatalf("claim(peer-a forward allow on peer-b's protect) = %v, want PolicyOwnedError", err)
	}
	if !o.yield(allow) {
		t.Fatal("yield(peer-a forward allow on peer-b's protect) = false, want it to wait: peer-a's tunnel would be refused")
	}
	if owner, _ := o.ownerOf(protect); owner != "peer-b" {
		t.Fatalf("the selector's owner is %q while peer-a's allow waits, want peer-b", owner)
	}
}

// TestSharesSelectorIsSymmetric proves sharesSelector (and its exported wrapper
// PoliciesMayShareSelector) is symmetric across every policyPlace value, role, and
// direction, so the order in which two entries arrive never changes whether they may
// share a selector.
//
// VALIDATES: sharesSelector(a, b) == sharesSelector(b, a) for every pair of Tunnel,
// Operator (IN/OUT/FWD), Hold, PassOn (OUT/FWD), Gate, NodeWide, and Final entries.
// PREVENTS: asymmetric selector-sharing checks where A followed by B yields/shares while
// B followed by A fails with PolicyOwnedError (such as NodeWide after Hold).
func TestSharesSelectorIsSymmetric(t *testing.T) {
	any4 := overlapTestNet(t, "0.0.0.0/0")
	src := overlapTestNet(t, "10.2.0.0/24")
	dst := overlapTestNet(t, "10.1.0.0/24")

	makeEntry := func(dir SADir, action SPAction, mode uint8, owner string, role PolicyRole, prio int) SPParams {
		return SPParams{
			Src: src, Dst: dst, Dir: dir, Action: action, Mode: mode,
			Owner: owner, Role: role, Priority: prio,
			SrcPort: AnyPortMatch(), DstPort: AnyPortMatch(),
		}
	}

	entries := []struct {
		name  string
		place policyPlace
		p     SPParams
	}{
		{"tunnel-in", policyPlaceTunnel, makeEntry(SADirIn, SPActionProtect, ModeTunnel, "peer-a", PolicyRoleChildSA, PriorityChildSA)},
		{"tunnel-out", policyPlaceTunnel, makeEntry(SADirOut, SPActionProtect, ModeTunnel, "peer-a", PolicyRoleChildSA, PriorityChildSA)},
		{"tunnel-fwd", policyPlaceTunnel, makeEntry(SADirFwd, SPActionProtect, ModeTunnel, "peer-a", PolicyRoleChildSA, PriorityChildSA)},
		{"operator-in", policyPlaceOperator, makeEntry(SADirIn, SPActionBypass, 0, "", PolicyRoleOperator, 500)},
		{"operator-out", policyPlaceOperator, makeEntry(SADirOut, SPActionBypass, 0, "", PolicyRoleOperator, 500)},
		{"operator-fwd", policyPlaceOperator, makeEntry(SADirFwd, SPActionBypass, 0, "", PolicyRoleOperator, 500)},
		{"node-wide-out", policyPlaceNodeWide, makeEntry(SADirOut, SPActionBypass, 0, "", PolicyRoleInterfaceExemption, PriorityUnmatchedXFRMInterface)},
		{"node-wide-fwd", policyPlaceNodeWide, makeEntry(SADirFwd, SPActionBypass, 0, "", PolicyRoleInterfaceExemption, PriorityUnmatchedXFRMInterface)},
		{"hold-out", policyPlaceHold, makeEntry(SADirOut, SPActionDiscard, 0, "peer-a", PolicyRoleTunnelHold, PriorityTunnelHold)},
		{"pass-on-out", policyPlacePassOn, makeEntry(SADirOut, SPActionBypass, 0, "peer-a", PolicyRoleChildSA, PriorityTunnelDelivery)},
		{"pass-on-fwd", policyPlacePassOn, makeEntry(SADirFwd, SPActionBypass, 0, "peer-a", PolicyRoleChildSA, PriorityChildSA+1)},
		{"gate-fwd", policyPlaceGate, makeEntry(SADirFwd, SPActionBypass, 0, "", PolicyRoleOperator, PriorityTransitGate)},
		{"final-in", policyPlaceFinal, makeEntry(SADirIn, SPActionDiscard, 0, "", PolicyRoleCatchAll, PriorityUnmatched)},
		{"final-out", policyPlaceFinal, makeEntry(SADirOut, SPActionDiscard, 0, "", PolicyRoleCatchAll, PriorityUnmatched)},
		{"final-fwd", policyPlaceFinal, makeEntry(SADirFwd, SPActionDiscard, 0, "", PolicyRoleCatchAll, PriorityUnmatched)},
	}

	seenPlaces := make(map[policyPlace]bool)
	for _, e := range entries {
		got := placeOf(&e.p)
		if got != e.place {
			t.Fatalf("%s: placeOf = %v, want %v", e.name, got, e.place)
		}
		seenPlaces[got] = true
	}
	for p := policyPlaceTunnel; p <= policyPlaceFinal; p++ {
		if !seenPlaces[p] {
			t.Fatalf("missing test coverage for policyPlace %v", p)
		}
	}

	for i := range entries {
		for j := range entries {
			a, b := entries[i], entries[j]
			ab := sharesSelector(&a.p, &b.p)
			ba := sharesSelector(&b.p, &a.p)
			if ab != ba {
				t.Errorf("sharesSelector(%s, %s) = %v, but sharesSelector(%s, %s) = %v",
					a.name, b.name, ab, b.name, a.name, ba)
			}
			if PoliciesMayShareSelector(&a.p, &b.p) != ab {
				t.Errorf("PoliciesMayShareSelector(%s, %s) disagrees with sharesSelector", a.name, b.name)
			}
		}
	}

	// Verify specific sharing expectations involving PolicyRoleInterfaceExemption (NodeWide)
	// and wildcard Final entries.
	nodeWide := makeEntry(SADirOut, SPActionBypass, 0, "", PolicyRoleInterfaceExemption, PriorityUnmatchedXFRMInterface)
	hold := makeEntry(SADirOut, SPActionDiscard, 0, "peer-a", PolicyRoleTunnelHold, PriorityTunnelHold)
	passOnOut := makeEntry(SADirOut, SPActionBypass, 0, "peer-a", PolicyRoleChildSA, PriorityTunnelDelivery)
	passOnFwd := makeEntry(SADirFwd, SPActionBypass, 0, "peer-a", PolicyRoleChildSA, PriorityChildSA+1)
	operatorOut := makeEntry(SADirOut, SPActionBypass, 0, "", PolicyRoleOperator, 500)
	operatorFwd := makeEntry(SADirFwd, SPActionBypass, 0, "", PolicyRoleOperator, 500)
	tunnelOut := makeEntry(SADirOut, SPActionProtect, ModeTunnel, "peer-a", PolicyRoleChildSA, PriorityChildSA)
	finalWide := SPParams{
		Src: any4, Dst: any4, Dir: SADirOut, Action: SPActionDiscard,
		Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
		SrcPort: AnyPortMatch(), DstPort: AnyPortMatch(),
	}

	for _, tc := range []struct {
		name string
		a, b SPParams
		want bool
	}{
		{"node-wide and hold", nodeWide, hold, true},
		{"node-wide and pass-on", nodeWide, passOnOut, true},
		{"node-wide and tunnel", nodeWide, tunnelOut, true},
		{"node-wide and operator", nodeWide, operatorOut, true},
		{"node-wide and final", nodeWide, finalWide, true},
		{"operator out and pass-on out", operatorOut, passOnOut, true},
		{"operator fwd and pass-on fwd", operatorFwd, passOnFwd, false},
		{"hold and operator out", hold, operatorOut, false},
		{"pass-on out and final", passOnOut, finalWide, false},
	} {
		if got := sharesSelector(&tc.a, &tc.b); got != tc.want {
			t.Errorf("%s: sharesSelector(a, b) = %v, want %v", tc.name, got, tc.want)
		}
		if got := sharesSelector(&tc.b, &tc.a); got != tc.want {
			t.Errorf("%s: sharesSelector(b, a) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestPolicyOwnersInterfaceExemptionAndTunnelHold proves PolicyRoleInterfaceExemption
// (policyPlaceNodeWide) and PolicyRoleTunnelHold (policyPlaceHold) share one selector in
// either order of arrival: the exemption stays active in the kernel while the hold waits
// behind it, and removing the exemption restores the hold in one take-over upsert.
//
// VALIDATES: installing PolicyRoleInterfaceExemption after PolicyRoleTunnelHold (and in
// reverse order) succeeds, keeps PolicyRoleInterfaceExemption active in the kernel, and
// restores PolicyRoleTunnelHold when the exemption is removed.
// PREVENTS: PolicyOwnedError when an IPv6 source interface exemption meets a peer's hold
// on the same selector, or a hold overriding a higher-ranked interface exemption.
func TestPolicyOwnersInterfaceExemptionAndTunnelHold(t *testing.T) {
	src := overlapTestNet(t, "2001:db8:1::1/128")
	dst := overlapTestNet(t, "::/0")
	exemption := SPParams{
		Src: src, Dst: dst, Dir: SADirOut, Action: SPActionBypass,
		Role: PolicyRoleInterfaceExemption, Priority: PriorityUnmatchedXFRMInterface,
		SrcPort: AnyPortMatch(), DstPort: AnyPortMatch(),
	}
	hold := SPParams{
		Src: src, Dst: dst, Dir: SADirOut, Action: SPActionDiscard,
		Owner: "peer-a", Role: PolicyRoleTunnelHold, Priority: PriorityTunnelHold,
		SrcPort: AnyPortMatch(), DstPort: AnyPortMatch(),
	}
	if !PolicySelectorsEqual(exemption, hold) {
		t.Fatal("exemption and hold do not share one kernel selector")
	}

	type kernelSim struct {
		owners  policyOwners
		held    *SPParams
		updates int
		deletes int
	}
	install := func(t *testing.T, k *kernelSim, p SPParams) {
		t.Helper()
		if k.owners.yield(p) {
			return
		}
		created, err := k.owners.claim(p)
		if err != nil {
			t.Fatalf("claim(%v): %v", p.Role, err)
		}
		_ = created
		cp := p
		k.held = &cp
		k.updates++
		k.owners.label(p)
	}
	remove := func(t *testing.T, k *kernelSim, p SPParams) {
		t.Helper()
		handled, err := k.owners.takeOver(p, func(next SPParams) error {
			cp := next
			k.held = &cp
			k.updates++
			return nil
		})
		if err != nil {
			t.Fatalf("takeOver(%v): %v", p.Role, err)
		}
		if handled {
			return
		}
		if err := k.owners.deleteThenRelease(p, func() error {
			k.held = nil
			k.deletes++
			return nil
		}); err != nil {
			t.Fatalf("deleteThenRelease(%v): %v", p.Role, err)
		}
	}
	rowOf := func(k *kernelSim, p SPParams) PolicyInfo {
		info := PolicyInfo{
			Src: p.Src, Dst: p.Dst, Dir: p.Dir, UpperProto: p.UpperProto,
			SrcPort: p.SrcPort, DstPort: p.DstPort, IfIndex: p.IfIndex, IfID: p.IfID,
		}
		k.owners.annotate(&info)
		return info
	}

	t.Run("exemption after hold", func(t *testing.T) {
		var k kernelSim
		install(t, &k, hold)
		if k.held == nil || k.held.Role != PolicyRoleTunnelHold {
			t.Fatalf("after hold install: kernel holds %+v, want tunnel-hold", k.held)
		}

		install(t, &k, exemption)
		if k.held == nil || k.held.Role != PolicyRoleInterfaceExemption {
			t.Fatalf("after exemption install: kernel holds %+v, want interface-exemption", k.held)
		}
		row := rowOf(&k, exemption)
		if row.Role != PolicyRoleInterfaceExemption || !row.Displaced.Held() || row.Displaced.Role != PolicyRoleTunnelHold {
			t.Fatalf("annotated row = %+v, want interface-exemption displacing tunnel-hold", row)
		}

		remove(t, &k, exemption)
		if k.held == nil || k.held.Role != PolicyRoleTunnelHold {
			t.Fatalf("after exemption removal: kernel holds %+v, want tunnel-hold restored", k.held)
		}
		if k.deletes != 0 {
			t.Fatalf("exemption removal ran %d deletes, want 0 (take-over upsert)", k.deletes)
		}
		row = rowOf(&k, hold)
		if row.Role != PolicyRoleTunnelHold || row.Owner != "peer-a" || row.Displaced.Held() {
			t.Fatalf("restored hold row = %+v, want active tunnel-hold for peer-a", row)
		}

		remove(t, &k, hold)
		if k.held != nil {
			t.Fatalf("after hold removal: kernel holds %+v, want empty", k.held)
		}
	})

	t.Run("hold after exemption", func(t *testing.T) {
		var k kernelSim
		install(t, &k, exemption)
		updatesBefore := k.updates

		install(t, &k, hold)
		if k.updates != updatesBefore {
			t.Fatalf("installing hold after exemption sent %d kernel updates, want 0 (yield)", k.updates-updatesBefore)
		}
		if k.held == nil || k.held.Role != PolicyRoleInterfaceExemption {
			t.Fatalf("after hold install: kernel holds %+v, want interface-exemption active", k.held)
		}
		row := rowOf(&k, exemption)
		if row.Role != PolicyRoleInterfaceExemption || !row.Displaced.Held() || row.Displaced.Role != PolicyRoleTunnelHold {
			t.Fatalf("annotated row = %+v, want interface-exemption displacing waiting tunnel-hold", row)
		}

		remove(t, &k, exemption)
		if k.held == nil || k.held.Role != PolicyRoleTunnelHold {
			t.Fatalf("after exemption removal: kernel holds %+v, want tunnel-hold restored", k.held)
		}

		remove(t, &k, hold)
		if k.held != nil {
			t.Fatalf("after hold removal: kernel holds %+v, want empty", k.held)
		}
	})

	t.Run("waiting hold removed before exemption", func(t *testing.T) {
		var k kernelSim
		install(t, &k, exemption)
		install(t, &k, hold)
		updatesBefore, deletesBefore := k.updates, k.deletes

		remove(t, &k, hold)
		if k.updates != updatesBefore || k.deletes != deletesBefore {
			t.Fatalf("removing waiting hold touched kernel (%d updates, %d deletes), want none",
				k.updates-updatesBefore, k.deletes-deletesBefore)
		}
		if k.held == nil || k.held.Role != PolicyRoleInterfaceExemption {
			t.Fatalf("kernel holds %+v, want interface-exemption kept", k.held)
		}
		row := rowOf(&k, exemption)
		if row.Displaced.Held() {
			t.Fatalf("exemption still reports displaced %+v after waiting hold removed", row.Displaced)
		}

		remove(t, &k, exemption)
		if k.held != nil {
			t.Fatalf("after exemption removal: kernel holds %+v, want empty", k.held)
		}
	})

	t.Run("exemption yields behind tunnel and operator", func(t *testing.T) {
		tunnel := SPParams{
			Src: src, Dst: dst, Dir: SADirOut, Action: SPActionProtect, Mode: ModeTunnel,
			Owner: "peer-a", Role: PolicyRoleChildSA, Priority: PriorityChildSA,
			SrcPort: AnyPortMatch(), DstPort: AnyPortMatch(),
		}
		var kTunnel kernelSim
		install(t, &kTunnel, tunnel)
		updatesBefore := kTunnel.updates
		install(t, &kTunnel, exemption)
		if kTunnel.updates != updatesBefore || kTunnel.held.Role != PolicyRoleChildSA {
			t.Fatalf("exemption over tunnel updated kernel (%d -> %d) or displaced tunnel (%v)",
				updatesBefore, kTunnel.updates, kTunnel.held.Role)
		}

		op := SPParams{
			Src: src, Dst: dst, Dir: SADirOut, Action: SPActionBypass,
			Role: PolicyRoleOperator, Priority: 500,
			SrcPort: AnyPortMatch(), DstPort: AnyPortMatch(),
		}
		var kOp kernelSim
		install(t, &kOp, op)
		updatesBefore = kOp.updates
		install(t, &kOp, exemption)
		if kOp.updates != updatesBefore || kOp.held.Role != PolicyRoleOperator {
			t.Fatalf("exemption over operator updated kernel (%d -> %d) or displaced operator (%v)",
				updatesBefore, kOp.updates, kOp.held.Role)
		}
	})
}
