package testdeployment

import (
	"strings"
	"testing"
)

const memoryTestConflict = `{"findings":[{"code":"doctor-other","message":"another"},` +
	`{"code":"doctor-ipsec-spd-interface-conflict","message":"the interface already holds another VPP SPD"}]}`

// VALIDATES: the conflict is named with its cause and with what ze says, under either
// code, and an answer that nobody can read is no proof that there is none.
// PREVENTS: a red run that says only "no tunnel", and a green one without an answer.
func TestSPDConflictFault(t *testing.T) {
	for _, code := range spdConflictCodes {
		fault := spdConflictFault(strings.Replace(memoryTestConflict, spdConflictCodes[0], code, 1))
		wantFault(t, fault, "holds the SPD of the ze that was killed")
		wantFault(t, fault, "No IPsec tunnel comes up until VPP restarts")
		wantFault(t, fault, code+": the interface already holds another VPP SPD")
	}
	wantFault(t, spdConflictFault(`{"code":"`+spdConflictCodes[0]+`"}`), "(no message)")
	wantFault(t, spdConflictFault("error "+spdConflictCodes[0]), "is no JSON")
	wantFault(t, spdConflictFault(`{"findings":[]}`), "")
	wantFault(t, spdConflictFault(""), "")
	wantFault(t, noSPDConflictFault(memoryTestConflict), "holds the SPD of the ze that was killed")
	wantFault(t, noSPDConflictFault(`{"findings":[]}`), "")
	wantFault(t, noSPDConflictFault(""), "gave no JSON")
	wantFault(t, noSPDConflictFault("connection refused"), "gave no JSON")
}

// VALIDATES: only an established tunnel with two new SAs has come back.
// PREVENTS: a pass for what the new ze reads of the SAs that the killed one left.
func TestTunnelBackFault(t *testing.T) {
	const back = `[{"peer-name":"branch-1","state":"established","child-sa":{"inbound-spi":11,"outbound-spi":12}}]`
	now, fault := tunnelBackFault(ipsecTunnelShowSA{InboundSPI: 1, OutboundSPI: 2}, []byte(back))
	wantFault(t, fault, "")
	if now.InboundSPI != 11 || now.OutboundSPI != 12 {
		t.Errorf("the tunnel has the SPIs %d and %d, want 11 and 12", now.InboundSPI, now.OutboundSPI)
	}
	for _, test := range []struct {
		name string
		old  ipsecTunnelShowSA
		raw  string
		want string
	}{
		{"the old inbound SA", ipsecTunnelShowSA{InboundSPI: 11, OutboundSPI: 2}, back, "the inbound SA of the ze that was killed"},
		{"the old outbound SA", ipsecTunnelShowSA{InboundSPI: 1, OutboundSPI: 12}, back, "the outbound SA of the ze that was killed"},
		{"not established", ipsecTunnelShowSA{}, strings.Replace(back, "established", "connecting", 1), "want established"},
		{"no answer", ipsecTunnelShowSA{}, "", "decode show vpn ipsec"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, fault := tunnelBackFault(test.old, []byte(test.raw))
			wantFault(t, fault, test.want)
		})
	}
}

// VALIDATES: one SPD on the one interface passes, whatever its number is.
// PREVENTS: a judge that knows a number, and a second SPD that nobody sees.
func TestOneSPDFault(t *testing.T) {
	const one = "spd 1000000000\n ip4-outbound:\n" +
		"   [1] priority -2000 action protect type ip4-outbound protocol any sa 1000000001\n" +
		"SPD Bindings:\n  1000000000 -> tap52\n"
	wantFault(t, oneSPDFault(one), "")
	wantFault(t, oneSPDFault(strings.ReplaceAll(one, "1000000000", "1")), "")
	for _, test := range []struct{ name, all, want string }{
		{"two SPDs", "spd 1\n" + one, "holds 2 SPDs (1, 1000000000)"},
		{"no SPD", "SPD Bindings:\n  1000000000 -> tap52\n", "holds 0 SPDs"},
		{"no binding", strings.Replace(one, "  1000000000 -> tap52\n", "", 1), "binds 0 interfaces"},
		{"two bindings", one + "  1000000000 -> tap51\n", "binds 2 interfaces"},
		{"another interface", strings.Replace(one, "-> tap52", "-> tap51", 1), "want that SPD on tap52"},
		{"another number", strings.Replace(one, "1000000000 -> tap52", "7 -> tap52", 1), "want that SPD on tap52"},
		{"no answer", "", "holds 0 SPDs"},
	} {
		t.Run(test.name, func(t *testing.T) { wantFault(t, oneSPDFault(test.all), test.want) })
	}
}

// VALIDATES: an SA beside the two of the new tunnel fails, and so does a missing one,
// whatever the numbers of the SAs are.
// PREVENTS: a key of the killed ze that stays in VPP and that nobody sees.
func TestTunnelSAsOnlyFault(t *testing.T) {
	const (
		out   = "[4] sa 1000000002 (0x3b9aca02) spi 12 (0x0000000c) protocol:esp flags:[tunnel ]\n"
		in    = "[7] sa 1000000003 (0x3b9aca03) spi 11 (0x0000000b) protocol:esp flags:[tunnel inbound ]\n"
		stale = "[0] sa 1000000000 (0x3b9aca00) spi 2 (0x00000002) protocol:esp flags:[tunnel ]\n"
	)
	tunnel := &ipsecTunnelShowSA{InboundSPI: 11, OutboundSPI: 12}
	wantFault(t, tunnelSAsOnlyFault(out+in, tunnel), "")
	wantFault(t, tunnelSAsOnlyFault(stale+out+in, tunnel), "holds 3 SAs")
	wantFault(t, tunnelSAsOnlyFault(out, tunnel), "no SA for spi 11")
	wantFault(t, tunnelSAsOnlyFault(in, tunnel), "no SA for spi 12")
	wantFault(t, tunnelSAsOnlyFault("", tunnel), "no SA for spi 12")
	if got := strings.Join(vppSAIndexes(stale+out+"  tunnel src 192.0.2.1\n"+in), " "); got != "0 4 7" {
		t.Errorf("the indexes of VPP are %q, want \"0 4 7\"", got)
	}
}

// VALIDATES: cleartext fails whether or not the tunnel came back, and a tunnel that came
// back owes packets both ways.
// PREVENTS: a leak that hides behind the conflict, and a capture that saw nothing.
func TestReturnWireFault(t *testing.T) {
	full := wireTraffic{ESPOut: memoryDirectionFloor, ESPIn: memoryDirectionFloor, WireGuardOut: memoryDirectionFloor, WireGuardIn: memoryDirectionFloor}
	wantFault(t, returnWireFault(&full, true), "")
	wantFault(t, returnWireFault(&wireTraffic{}, false), "")
	wantFault(t, returnWireFault(&wireTraffic{}, true), "0 packets of ESP from VPP")
	quiet := full
	quiet.WireGuardIn--
	wantFault(t, returnWireFault(&quiet, true), "WireGuard to VPP")
	leak := full
	leak.ClearOut = 1
	wantFault(t, returnWireFault(&leak, true), "cleartext on the cable: 1 packets from VPP")
	wantFault(t, returnWireFault(&wireTraffic{ClearIn: 1}, false), "cleartext on the cable")
}

// VALIDATES: a leak is named before the fault that was found first, and both are there.
// PREVENTS: a report of the conflict that does not say that packets left in the clear.
func TestAddReturnWireNamesCleartextFirst(t *testing.T) {
	m := &memoryTunnels{ends: &ipsecTunnelEnds{}}
	conflict := failVPPCheck(memoryCheckComesBack, "VPP refuses the rules", "the SPD of VPP", nil)
	check := m.addReturnWire(&conflict, &wireTraffic{ClearOut: 3})
	if check.Verdict != VPPProofFail {
		t.Errorf("the verdict is %s, want fail", check.Verdict)
	}
	if !strings.HasPrefix(check.Detail, "cleartext on the cable: 3 packets from VPP") || !strings.HasSuffix(check.Detail, "VPP refuses the rules") {
		t.Errorf("the fault is %q", check.Detail)
	}
	quiet := m.addReturnWire(&conflict, &wireTraffic{})
	if quiet.Detail != "VPP refuses the rules" || quiet.Verdict != VPPProofFail {
		t.Errorf("without a leak the check answers %s %q", quiet.Verdict, quiet.Detail)
	}
	if evidence := strings.Join(quiet.Evidence, "\n"); !strings.Contains(evidence, "the SPD of VPP") || !strings.Contains(evidence, "cleartext: 0 from VPP") {
		t.Errorf("the evidence is %q", evidence)
	}
}

// memoryTestOutbound is the outbound list of VPP with count operator entries ahead of the
// tunnel entry, in the form that `show ipsec all` prints.
func memoryTestOutbound(count int) string {
	const (
		router = "     local addr range 192.0.2.1 - 192.0.2.1 port range 0 - 65535\n"
		lan    = "     local addr range 10.151.1.0 - 10.151.1.255 port range 0 - 65535\n"
	)
	return "spd 1000000000\n ip4-outbound:\n" +
		strings.Repeat("   [1] priority 2147483647 action bypass type ip4-outbound protocol UDP\n"+router, 3) +
		strings.Repeat("   [2] priority -1000 action bypass type ip4-outbound protocol TCP\n"+lan, count) +
		"   [3] priority -2000 action protect type ip4-outbound protocol any sa 1000000000\n" + lan +
		"   [4] priority -2147483647 action bypass type ip4-outbound protocol any\n" +
		"     local addr range 0.0.0.0 - 255.255.255.255 port range 0 - 65535\n"
}

// VALIDATES: the lab asks its question only where VPP can pass over the tunnel entry.
// PREVENTS: a green answer from a list whose groups of four keep the two entries apart.
func TestSharedGroupPosition(t *testing.T) {
	good := memoryTestOutbound(len(memoryEntryProtocols))
	position, err := sharedGroupPosition(outboundSPDEntries(good))
	if err != nil {
		t.Fatal(err)
	}
	if position != 7 {
		t.Errorf("the tunnel entry is at place %d, want 7", position)
	}
	const tunnelHead = "action protect type ip4-outbound protocol any sa 1000000000\n"
	for _, test := range []struct{ name, all, want string }{
		{"no operator entry", memoryTestOutbound(0), "no entry of its group of four"},
		{"the tunnel entry begins a group", memoryTestOutbound(1), "at place 4"},
		{"no tunnel entry", strings.Replace(good, "action protect", "action bypass", 1), "no outbound tunnel entry"},
		{"two tunnel entries", strings.Replace(good, "action bypass type ip4-outbound protocol TCP\n", tunnelHead, 1), "two outbound tunnel entries"},
		{"another tunnel", strings.Replace(good, tunnelHead+"     local addr range 10.151.1.0", tunnelHead+"     local addr range 10.99.1.0", 1), "addresses of the LAN"},
		{"no answer", "", "no outbound tunnel entry"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := sharedGroupPosition(outboundSPDEntries(test.all))
			if err == nil {
				t.Fatal("the list was accepted")
			}
			wantFault(t, err.Error(), test.want)
		})
	}
}

// VALIDATES: cleartext, a packet that was not sent, and a packet without an answer fail,
// and only the first two blame the lookup of VPP.
// PREVENTS: an entry that VPP passes over and that looks like a lost packet.
func TestSkippedEntryFault(t *testing.T) {
	good := wireTraffic{ESPOut: memoryBurst, ESPIn: memoryBurst}
	wantFault(t, skippedEntryFault(&good, memoryBurst), "")
	leak := good
	leak.ClearOut = memoryBurst
	wantFault(t, skippedEntryFault(&leak, memoryBurst), "VPP passes over an IPsec entry")
	wantFault(t, skippedEntryFault(&leak, memoryBurst), "in the clear")
	wantFault(t, skippedEntryFault(&wireTraffic{}, 0), "0 left encrypted")
	fault := skippedEntryFault(&good, memoryBurst-1)
	wantFault(t, fault, "4 of 5 packets were answered")
	if strings.Contains(fault, "passes over") {
		t.Errorf("a lost answer blames the lookup of VPP: %s", fault)
	}
}

// VALIDATES: the operator entries stand ahead of the tunnel, with its addresses, and only
// the configuration that asks for them has them.
// PREVENTS: a check that runs on a configuration without the entries it is about.
func TestMemoryOperatorEntries(t *testing.T) {
	m := &memoryTunnels{VPP: newVPP(t.TempDir())}
	config := m.gatewayConfigBesideEntries("LOGIN")
	for _, want := range []string{
		"policy ahead-6 {", "policy ahead-17 {", "policy ahead-47 {", "policy ahead-132 {",
		"order 1000;", "order 1003;", "direction out;", "local { prefix 10.151.1.0/24; }", "remote { prefix 10.151.2.0/24; }",
		"unmatched bypass;", "peer branch-1 {", "LOGIN",
	} {
		if !strings.Contains(config, want) {
			t.Errorf("the configuration has no %q:\n%s", want, config)
		}
	}
	if plain := m.gatewayConfig("LOGIN"); strings.Contains(plain, "policy ahead-") {
		t.Errorf("the usual configuration holds an operator entry:\n%s", plain)
	}
}
