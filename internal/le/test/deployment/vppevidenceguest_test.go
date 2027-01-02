package testdeployment

import (
	"fmt"
	"strings"
	"testing"
)

const (
	guestTestESPOut     = "IP 192.0.2.1 > 192.0.2.2: ESP(spi=0x0000000c,seq=0x1), length 120"
	guestTestESPIn      = "IP 192.0.2.2 > 192.0.2.1: ESP(spi=0x0000000b,seq=0x1), length 120"
	guestTestControlOut = "IP 10.151.1.2 > 10.151.9.2: ICMP echo request, id 1, seq 1, length 64"
	guestTestControlIn  = "IP 10.151.9.2 > 10.151.1.2: ICMP echo reply, id 1, seq 1, length 64"
	guestTestLeak       = "IP 10.151.1.2 > 10.151.2.2: ICMP echo request, id 1, seq 1, length 64"

	guestTestMoments = "asked=1010.000000000\ngone=1012.000000000\nstarted=1017.500000000\n"
)

// guestTestCapture is a capture from second 1000 to 1030. Every 0.5 s it has a control packet
// each way, and one of the tunnel each way, while the two functions answer true for that time
// in tenths of a second.
func guestTestCapture(control, carried func(tenths int) bool) string {
	var lines strings.Builder
	for tenths := 10000; tenths < 10300; tenths += 5 {
		stamp := fmt.Sprintf("%d.%d00000 ", tenths/10, tenths%10)
		if control(tenths) {
			lines.WriteString(stamp + guestTestControlOut + "\n" + stamp + guestTestControlIn + "\n")
		}
		if carried(tenths) {
			lines.WriteString(stamp + guestTestESPOut + "\n" + stamp + guestTestESPIn + "\n")
		}
	}
	return lines.String()
}

func guestTestAlways(int) bool { return true }

// guestTestTunnel carries until ze is gone, and again 3 s after the start of the next one.
func guestTestTunnel(tenths int) bool { return tenths < 10120 || tenths > 10205 }

func guestTestRestart(t *testing.T) *GuestRestart {
	t.Helper()
	at, err := ParseGuestRestart(guestTestMoments)
	if err != nil {
		t.Fatal(err)
	}
	return &at
}

// VALIDATES: one clear packet of a protected network fails, with the count and its time after
// the command, wherever it is in the capture and whether or not the tunnel came back.
// PREVENTS: a leak that is taken for the control, or hidden behind a tunnel that stays away.
func TestGuestWireNamesEachLeakWithItsTime(t *testing.T) {
	tunnel, at := &GuestTunnel{}, guestTestRestart(t)
	clean := guestTestCapture(guestTestAlways, guestTestTunnel)
	fault, seen := tunnel.WireFault(clean, at, true)
	wantFault(t, fault, "")
	for _, want := range []string{
		"clear packets of a protected network: 0.", "gone +2s after the command", "started +7.5s after it", "never more than 500ms apart",
	} {
		if !strings.Contains(seen, want) {
			t.Errorf("the judge saw %q, want %q in it", seen, want)
		}
	}

	leaks := clean + "1011.250000 " + guestTestLeak + "\n" + "1018.000000 " + guestTestLeak + "\n"
	for _, back := range []bool{true, false} {
		fault, _ := tunnel.WireFault(leaks, at, back)
		wantFault(t, fault, "cleartext on the cable: 2 packets from VPP and 0 to VPP, the first +1.25s and the last +8s after the command")
		wantFault(t, fault, "+1.25s "+guestTestLeak)
	}
	early, _ := tunnel.WireFault("1009.500000 "+guestTestLeak+"\n"+clean, at, true)
	wantFault(t, early, "the first -500ms")
}

// VALIDATES: a leak is named also when no ze came back.
// PREVENTS: a red run that says only that ze is away.
func TestGuestWireWithoutANextZe(t *testing.T) {
	at, err := ParseGuestRestart("asked=1010.0\ngone=1012.0\n")
	if err == nil || !strings.Contains(err.Error(), "systemd did not start ze again") {
		t.Fatalf("the error is %v", err)
	}
	tunnel := &GuestTunnel{}
	fault, _ := tunnel.WireFault("1013.000000 "+guestTestLeak+"\n", &at, false)
	wantFault(t, fault, "1 packets from VPP and 0 to VPP, the first +3s")
	fault, _ = tunnel.WireFault("1013.000000 "+guestTestControlOut+"\n", &at, false)
	wantFault(t, fault, "")
}

// VALIDATES: the capture counts only when the control crossed it while no ze ran.
// PREVENTS: a pass because VPP forwarded nothing, or because the capture had stopped.
func TestGuestWireNeedsItsControl(t *testing.T) {
	tunnel, at := &GuestTunnel{}, guestTestRestart(t)
	for _, test := range []struct {
		name    string
		control func(int) bool
		want    string
	}{
		{"none while no ze runs", func(tenths int) bool { return tenths < 10120 || tenths > 10175 }, "shows 0 packets that VPP sent in the clear on purpose"},
		{"a long gap", func(tenths int) bool { return tenths < 10130 || tenths > 10150 }, "Want at most 2s"},
		{"none at the end", func(tenths int) bool { return tenths < 10150 }, "Want at most 2s"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fault, _ := tunnel.WireFault(guestTestCapture(test.control, guestTestTunnel), at, true)
			wantFault(t, fault, "the check proves nothing")
			wantFault(t, fault, test.want)
		})
	}
	oneWay := strings.ReplaceAll(guestTestCapture(guestTestAlways, guestTestTunnel), guestTestControlIn, "ARP, Reply")
	fault, _ := tunnel.WireFault(oneWay, at, true)
	wantFault(t, fault, "and 0 answers")
}

// VALIDATES: the tunnel owes packets before the command, and after it once it came back.
// PREVENTS: a restart without traffic, and a tunnel that is up by name alone.
func TestGuestWireNeedsTheTunnel(t *testing.T) {
	tunnel, at := &GuestTunnel{}, guestTestRestart(t)
	late := guestTestCapture(guestTestAlways, func(tenths int) bool { return tenths > 10205 })
	fault, _ := tunnel.WireFault(late, at, true)
	wantFault(t, fault, "0 ESP packets from VPP and 0 to VPP before the command")
	gone := guestTestCapture(guestTestAlways, func(tenths int) bool { return tenths < 10120 })
	fault, _ = tunnel.WireFault(gone, at, true)
	wantFault(t, fault, "after the start of the next ze")
	fault, _ = tunnel.WireFault(gone, at, false)
	wantFault(t, fault, "")
	fault, _ = tunnel.WireFault("tcpdump: no such file\n", at, true)
	wantFault(t, fault, "a line without a time")
}

// VALIDATES: each moment is read, and a missing one is an error.
// PREVENTS: a check that judges a restart which did not happen.
func TestParseGuestRestart(t *testing.T) {
	at := guestTestRestart(t)
	if got := at.Started.Sub(at.Asked).String(); got != "7.5s" {
		t.Errorf("the next ze started %s after the command, want 7.5s", got)
	}
	for _, test := range []struct{ text, want string }{
		{"", "nobody asked"},
		{"asked=1010.0\n", "did not end"},
		{"asked=ten\n", "read the time"},
		{"asked=10.1234567891\n", "finer than a nanosecond"},
	} {
		if _, err := ParseGuestRestart(test.text); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q answers %v, want %q", test.text, err, test.want)
		}
	}
}

// VALIDATES: the tunnel is back with two new SAs, and VPP then holds those two alone.
// PREVENTS: a pass for the SAs from before the restart, in the answer of ze or in VPP.
func TestGuestTunnelSAs(t *testing.T) {
	const (
		first  = `[{"peer-name":"branch-1","state":"established","child-sa":{"inbound-spi":1,"outbound-spi":2}}]`
		second = `[{"peer-name":"branch-1","state":"established","child-sa":{"inbound-spi":11,"outbound-spi":12}}]`
		spd    = "spd 1000000000\nSPD Bindings:\n  1000000000 -> tap52\n"
		sas    = "[4] sa 1000000002 (0x3b9aca02) spi 12 (0x0000000c) protocol:esp flags:[tunnel ]\n" +
			"[7] sa 1000000003 (0x3b9aca03) spi 11 (0x0000000b) protocol:esp flags:[tunnel inbound ]\n"
		old    = "[0] sa 1000000000 (0x3b9aca00) spi 2 (0x00000002) protocol:esp flags:[tunnel ]\n"
		doctor = `{"findings":[]}`
	)
	tunnel := &GuestTunnel{}
	wantFault(t, tunnel.Learn(first), "")
	wantFault(t, tunnel.Back(first), "inbound SA")
	wantFault(t, tunnel.Back(second), "")
	wantFault(t, tunnel.StateFault(doctor, spd, sas), "")
	wantFault(t, tunnel.StateFault(doctor, spd, old+sas), "holds 3 SAs")
	wantFault(t, tunnel.StateFault(doctor, "", sas), "holds 0 SPDs")
	wantFault(t, tunnel.StateFault("", spd, sas), "gave no JSON")
	wantFault(t, tunnel.Learn(second), "")
	wantFault(t, tunnel.BurstFault("5 packets transmitted, 5 received, 0% packet loss", 5), "")
	wantFault(t, tunnel.BurstFault("5 packets transmitted, 4 received, 20% packet loss", 5), "4 of 5 packets")
}
