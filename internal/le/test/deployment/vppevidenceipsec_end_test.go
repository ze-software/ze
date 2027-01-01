package testdeployment

import (
	"strings"
	"testing"
)

const (
	ipsecTunnelTestTunnelRows = `
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "child-sa", "action": "protect", "mode": "tunnel", "priority": 2000, "direction": "out", "src": "10.151.1.0/24", "dst": "10.151.2.0/24", "tunnel-src": "192.0.2.1", "tunnel-dst": "192.0.2.2", "src-port": "any", "dst-port": "any", "upper-proto": 0},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "child-sa", "action": "protect", "mode": "tunnel", "priority": 2000, "direction": "in", "src": "10.151.2.0/24", "dst": "10.151.1.0/24", "tunnel-src": "192.0.2.2", "tunnel-dst": "192.0.2.1", "src-port": "any", "dst-port": "any", "upper-proto": 0},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "tunnel-encap-bypass", "action": "bypass", "priority": -2147483647, "direction": "out", "src": "192.0.2.1/32", "dst": "192.0.2.2/32", "src-port": "any", "dst-port": "any", "upper-proto": 50},`

	ipsecTunnelTestFinalRows = `
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "catch-all", "action": "bypass", "priority": 4294967295, "direction": "out", "src": "0.0.0.0/0", "dst": "0.0.0.0/0", "src-port": "any", "dst-port": "any", "upper-proto": 0},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "catch-all", "action": "bypass", "priority": 4294967295, "direction": "out", "src": "::/0", "dst": "::/0", "src-port": "any", "dst-port": "any", "upper-proto": 0},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "catch-all", "action": "bypass", "priority": 4294967295, "direction": "in", "src": "0.0.0.0/0", "dst": "0.0.0.0/0", "src-port": "any", "dst-port": "any", "upper-proto": 0},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "catch-all", "action": "bypass", "priority": 4294967295, "direction": "in", "src": "::/0", "dst": "::/0", "src-port": "any", "dst-port": "any", "upper-proto": 0}`

	// ipsecTunnelTestInterfaceRows are the policies of the interface, which stay when the
	// peer is deleted.
	ipsecTunnelTestInterfaceRows = `
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "ike-bypass", "action": "bypass", "priority": -2147483647, "direction": "out", "src": "192.0.2.1/32", "dst": "0.0.0.0/0", "src-port": "500", "dst-port": "any", "upper-proto": 17},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "ike-bypass", "action": "bypass", "priority": -2147483647, "direction": "in", "src": "0.0.0.0/0", "dst": "192.0.2.1/32", "src-port": "any", "dst-port": "500", "upper-proto": 17},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "ike-bypass", "action": "bypass", "priority": -2147483647, "direction": "out", "src": "192.0.2.1/32", "dst": "0.0.0.0/0", "src-port": "4500", "dst-port": "any", "upper-proto": 17},
		{"spd": "tap52", "if-id": 0, "if-index": 1, "role": "ike-bypass", "action": "bypass", "priority": -2147483647, "direction": "in", "src": "0.0.0.0/0", "dst": "192.0.2.1/32", "src-port": "any", "dst-port": "4500", "upper-proto": 17},` + ipsecTunnelTestFinalRows

	// ipsecTunnelTestPolicies is what VPP holds while the tunnel is up.
	ipsecTunnelTestPolicies = "[" + ipsecTunnelTestTunnelRows + ipsecTunnelTestInterfaceRows + "\n]"
	ipsecTunnelTestPeerGone = "[" + ipsecTunnelTestInterfaceRows + "\n]"

	ipsecTunnelTestProcess = "42 (vpp main) S 1 42 42 0 -1 4194560 1 0 0 0 5 6 0 0 20 0 3 0 987654 100 200\n"
)

// changedOnce replaces the only occurrence of old. A change that applies nowhere would
// make the test of it prove nothing.
func changedOnce(t *testing.T, text, old, changed string) string {
	t.Helper()
	if count := strings.Count(text, old); count != 1 {
		t.Fatalf("%q occurs %d times, want 1", old, count)
	}
	return strings.Replace(text, old, changed, 1)
}

// VALIDATES: the policies of a tunnel hold four final entries, one for each direction and
// address family, with the action of `vpn ipsec unmatched`, each matched after all others.
// PREVENTS: a lab that accepts any row with the role catch-all, or that passes when a
// final entry is absent.
func TestIPsecTunnelFinalEntries(t *testing.T) {
	const (
		out4 = `"direction": "out", "src": "0.0.0.0/0", "dst": "0.0.0.0/0"`
		out6 = `"direction": "out", "src": "::/0", "dst": "::/0"`
		in4  = `"direction": "in", "src": "0.0.0.0/0", "dst": "0.0.0.0/0"`
		in6  = `"direction": "in", "src": "::/0", "dst": "::/0"`
		head = `"role": "catch-all", "action": "bypass", "priority": 4294967295, `
		tail = `, "src-port": "any", "dst-port": "any", "upper-proto": 0}`
	)
	if rows, err := parseIPsecTunnelDataplanePolicyJSON([]byte(ipsecTunnelTestPolicies), ipsecTunnelWanVPPIf, 1); err != nil || len(rows) != 11 {
		t.Fatalf("the policies of a tunnel gave %d rows and %v, want 11 and no error", len(rows), err)
	}
	for _, entry := range []struct{ name, row string }{{"out IPv4", out4}, {"out IPv6", out6}, {"in IPv4", in4}, {"in IPv6", in6}} {
		for _, test := range []struct{ name, old, changed, want string }{
			{"another role", head + entry.row, `"role": "operator", "action": "bypass", "priority": 1000, ` + entry.row, "unexpected policy role operator"},
			{"action", head + entry.row, `"role": "catch-all", "action": "discard", "priority": 4294967295, ` + entry.row, "has action=discard, want bypass"},
			{"not last", head + entry.row, `"role": "catch-all", "action": "bypass", "priority": 1000, ` + entry.row, "has priority=1000, want 4294967295"},
			{"no priority", head + entry.row, `"role": "catch-all", "action": "bypass", ` + entry.row, "has no priority"},
			{"no such direction", head + entry.row, head + strings.Replace(strings.Replace(entry.row, `"out"`, `"fwd"`, 1), `"in"`, `"fwd"`, 1), "is no final entry"},
			{"one protocol", entry.row + tail, entry.row + `, "src-port": "any", "dst-port": "any", "upper-proto": 17}`, "is limited to one protocol"},
			{"one source port", entry.row + tail, entry.row + `, "src-port": "500", "dst-port": "any", "upper-proto": 0}`, "has src-port=500"},
			{"one destination port", entry.row + tail, entry.row + `, "src-port": "any", "dst-port": "500", "upper-proto": 0}`, "has dst-port=500"},
		} {
			t.Run(entry.name+"/"+test.name, func(t *testing.T) {
				wantPolicyFault(t, changedOnce(t, ipsecTunnelTestPolicies, test.old, test.changed), test.want)
			})
		}
		t.Run(entry.name+"/missing", func(t *testing.T) {
			raw := changedOnce(t, ipsecTunnelTestPolicies, "\n\t\t{\"spd\": \"tap52\", \"if-id\": 0, \"if-index\": 1, "+head+entry.row+tail, "")
			raw = strings.Replace(strings.Replace(raw, ",,", ",", 1), ",\n]", "\n]", 1)
			wantPolicyFault(t, raw, "missing the catch-all: ")
		})
	}
	for _, test := range []struct{ name, old, changed, want string }{
		{"IPv6 read as IPv4", in6, in4, "has the catch-all twice: in 0.0.0.0/0"},
		{"IPv6 start read as IPv4", in6, `"direction": "in", "src": "0.0.0.0/0", "dst": "::/0"`, "does not have one address family"},
		{"IPv6 of no family", in6, `"direction": "in", "src": "0.0.0.0/0 or ::/0", "dst": "0.0.0.0/0 or ::/0"`, "is no final entry"},
		{"only part of IPv6", in6, `"direction": "in", "src": "2000::/3", "dst": "2000::/3"`, "is no final entry"},
		{"the tunnel is matched as late as the final entry", `"priority": 2000, "direction": "out"`, `"priority": 4294967295, "direction": "out"`, "child-sa policy row is not matched before the final entry"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantPolicyFault(t, changedOnce(t, ipsecTunnelTestPolicies, test.old, test.changed), test.want)
		})
	}
}

func wantPolicyFault(t *testing.T, raw, want string) {
	t.Helper()
	_, err := parseIPsecTunnelDataplanePolicyJSON([]byte(raw), ipsecTunnelWanVPPIf, 1)
	if err == nil {
		t.Fatalf("the policies are accepted, want an error that holds %q:\n%s", want, raw)
	}
	wantFault(t, err.Error(), want)
}

// VALIDATES: after the peer is deleted, VPP holds the entries for IKE and the final
// entries, and none of the tunnel.
// PREVENTS: a check that passes when ze leaves an entry of the tunnel in VPP, or takes
// the entries of the interface out with it.
func TestIPsecTunnelPeerGoneFault(t *testing.T) {
	if err := ipsecTunnelPeerGoneFault([]byte(ipsecTunnelTestPeerGone), ipsecTunnelWanVPPIf, 1); err != nil {
		t.Fatalf("the policies of the interface are refused: %v", err)
	}
	rows := strings.Split(strings.TrimSpace(ipsecTunnelTestTunnelRows), "\n")
	if len(rows) != 3 {
		t.Fatalf("the tunnel has %d rows, want 3", len(rows))
	}
	for _, test := range []struct{ name, raw, want string }{
		{"outbound protect stays", "[" + rows[0] + ipsecTunnelTestInterfaceRows + "]", "still holds a child-sa policy"},
		{"inbound protect stays", "[" + rows[1] + ipsecTunnelTestInterfaceRows + "]", "still holds a child-sa policy"},
		{"ESP bypass stays", "[" + rows[2] + ipsecTunnelTestInterfaceRows + "]", "still holds a tunnel-encap-bypass policy"},
		{"IKE bypass is gone", "[" + ipsecTunnelTestFinalRows + "]", "missing outbound UDP 500"},
		{"IKE bypass discards", changedOnce(t, ipsecTunnelTestPeerGone, `"action": "bypass", "priority": -2147483647, "direction": "out", "src": "192.0.2.1/32", "dst": "0.0.0.0/0", "src-port": "500"`,
			`"action": "discard", "priority": -2147483647, "direction": "out", "src": "192.0.2.1/32", "dst": "0.0.0.0/0", "src-port": "500"`), "ike-bypass policy row has action=discard"},
		{"a final entry discards", changedOnce(t, ipsecTunnelTestPeerGone, `"action": "bypass", "priority": 4294967295, "direction": "in", "src": "::/0"`,
			`"action": "discard", "priority": 4294967295, "direction": "in", "src": "::/0"`), "has action=discard"},
		{"another interface", changedOnce(t, ipsecTunnelTestPeerGone, `"if-index": 1, "role": "catch-all", "action": "bypass", "priority": 4294967295, "direction": "in", "src": "::/0"`,
			`"if-index": 2, "role": "catch-all", "action": "bypass", "priority": 4294967295, "direction": "in", "src": "::/0"`), "has if-index=2"},
		{"nothing is left", "[]", "returned no policies"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := ipsecTunnelPeerGoneFault([]byte(test.raw), ipsecTunnelWanVPPIf, 1)
			if err == nil {
				t.Fatalf("the policies are accepted, want an error that holds %q", test.want)
			}
			wantFault(t, err.Error(), test.want)
		})
	}
}

// VALIDATES: a VPP of the same PID with another start time is another VPP.
// PREVENTS: a restart of VPP that passes for a clean removal, because a new VPP holds
// nothing of IPsec.
func TestSameVPPFault(t *testing.T) {
	before := vppProcess{pid: 42, startTime: "987654"}
	wantFault(t, sameVPPFault(before, before), "")
	wantFault(t, sameVPPFault(before, vppProcess{pid: 43, startTime: "987654"}), "the commit replaced VPP")
	wantFault(t, sameVPPFault(before, vppProcess{pid: 42, startTime: "987655"}), "the commit replaced VPP")
}

// VALIDATES: VPP ended only when its process is gone, is a zombie, or its PID belongs to
// a process that started at another time.
// PREVENTS: an empty or unreadable answer that passes for the end of VPP.
func TestVPPEndedFault(t *testing.T) {
	before := vppProcess{pid: 42, startTime: "987654"}
	for _, test := range []struct{ name, stat, want string }{
		{"gone", vppProcessGone + "\n", ""},
		{"zombie", changedOnce(t, ipsecTunnelTestProcess, ") S ", ") Z "), ""},
		{"PID used again", changedOnce(t, ipsecTunnelTestProcess, "987654", "987999"), ""},
		{"runs", ipsecTunnelTestProcess, "VPP still runs as process 42"},
		{"empty", "", "cannot tell whether VPP ended"},
		{"cut", "42 (vpp main) S 1 42\n", "cannot tell whether VPP ended"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantFault(t, vppEndedFault(test.stat, before), test.want)
		})
	}
}

// VALIDATES: ze starts the VPP of ipsec-vpp-tunnel. Each of its three configurations has
// the same vpp and interface blocks, so a commit between them keeps VPP.
// PREVENTS: a lab that starts a VPP of its own, which ze refuses (doctor-vpp-not-ours).
func TestIPsecTunnelRunsTheVPPOfZe(t *testing.T) {
	v := newVPP(t.TempDir())
	v.Scenarios = []string{VPPScenarioIPsecVPPTunnel}
	steps, err := v.selectedScenarioRuns()
	if err != nil {
		t.Fatal(err)
	}
	if needsExternalVPP(steps) {
		t.Error("the lab starts a VPP of its own")
	}
	full := vppIPsecTunnelGWConfig("LOGIN")
	noPeer := vppIPsecTunnelGWConfigWith(vppIPsecTunnelGWVPNWith(""), "LOGIN")
	noVPN := vppIPsecTunnelGWConfigWith("", "LOGIN")
	for name, config := range map[string]string{"full": full, "without peer": noPeer, "without vpn": noVPN} {
		if strings.Contains(config, "/run/vpp/api.sock") {
			t.Errorf("%s: the configuration names the socket of another VPP:\n%s", name, config)
		}
		if opened, closed := strings.Count(config, "{"), strings.Count(config, "}"); opened != closed {
			t.Errorf("%s: the configuration opens %d blocks and closes %d:\n%s", name, opened, closed, config)
		}
		if !strings.HasPrefix(config, strings.TrimSuffix(noVPN, "LOGIN")) {
			t.Errorf("%s: the part before vpn differs:\n%s", name, config)
		}
	}
	if !strings.Contains(full, "site-to-site {") {
		t.Errorf("the configuration has no peer:\n%s", full)
	}
	if strings.Contains(noPeer, "site-to-site") {
		t.Errorf("the configuration without the peer has one:\n%s", noPeer)
	}
	if !strings.Contains(noPeer, "unmatched "+ipsecTunnelUnmatched+";") {
		t.Errorf("the configuration without the peer has no final entry:\n%s", noPeer)
	}
	if strings.Contains(noVPN, "vpn {") {
		t.Errorf("the configuration without vpn has it:\n%s", noVPN)
	}
}
