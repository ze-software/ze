// Design: docs/architecture/testing/interop.md -- ExaBGP wire compatibility
// Related: exabgp_case_test.go -- ordinary group comparison

//go:build ze_bgp && ze_exabgp

package bgp

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// VALIDATES: the Ze-mode mock checks frame five after substituting frame one
// and matching three ordinary frames in their own groups.
// PREVENTS: a declared first divergence hiding a mutation in the final group.
func TestExaBGPAllowanceChecksLaterFrame(t *testing.T) {
	const changedWithdraw = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001B02000418CB00720000"
	fixture := "option=allowed:test substitute\noption=allowed-wire:A1 1 raw:" + caseFrameEOR +
		" => raw:" + caseFrameEORIPv6 + "\n1:raw:" + caseFrameEOR + "\n2:raw:" + caseFrameWithdraw +
		"\n3:raw:" + caseFrameEOR + "\n4:raw:" + caseFrameEORIPv6 + "\n5:raw:" + caseFrameWithdraw + "\n"
	path := writeCase(t, fixture)
	for _, tc := range []struct {
		name string
		last string
		want string
	}{
		{"matches", caseFrameWithdraw, ""},
		{"mutated", changedWithdraw, "unexpected message = " + changedWithdraw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := runAllowanceMock(t, path, "ze", caseFrameEORIPv6, caseFrameWithdraw, caseFrameEOR, caseFrameEORIPv6, tc.last)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			require.ErrorContains(t, err, tc.want)
			require.ErrorContains(t, err, "sequence 5")
			require.ErrorContains(t, err, "first: "+caseFrameWithdraw)
		})
	}
}

// runAllowanceMock drives the public mock personality on its assigned loopback port.
func runAllowanceMock(t *testing.T, path, dut string, frames ...string) error {
	t.Helper()
	return runAllowanceSessions(t, path, dut, "", frames)
}

func runAllowanceSessions(t *testing.T, path, dut, saveDir string, sessions ...[]string) error {
	t.Helper()
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	result := make(chan error, 1)
	go func() {
		var args []string
		if dut != "" {
			args = append(args, "--dut", dut)
		}
		if saveDir != "" {
			args = append(args, "--save", saveDir)
		}
		err := runExaBGPServer(append(args, path), writer)
		_ = writer.Close()
		result <- err
	}()
	lines := bufio.NewScanner(reader)
	if !lines.Scan() {
		return <-result
	}
	var port int
	if _, err := fmt.Sscanf(lines.Text(), "PORT %d", &port); err != nil {
		t.Fatal(err)
	}
	for _, frames := range sessions {
		playAllowanceSession(t, port, frames)
	}

	seen := ""
	for lines.Scan() {
		seen = lines.Text()
	}
	if err := <-result; err != nil {
		return err
	}
	if seen != "successful" {
		t.Fatalf("last mock record %q, want successful", seen)
	}
	return nil
}

func playAllowanceSession(t *testing.T, port int, frames []string) {
	t.Helper()
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(t.Context(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	open, err := hex.DecodeString(caseFrameOpen)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(open); err != nil {
		t.Fatal(err)
	}
	for _, want := range []byte{bgpOpen, bgpKeepalive} {
		got, _, err := readBGPWireMessage(conn)
		require.NoError(t, err)
		require.Equal(t, want, got, "mock handshake")
	}
	for _, frame := range frames {
		data, err := hex.DecodeString(frame)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(data); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatalf("draining mock after its script: %v", err)
	}
}

// VALIDATES: release proof compares the original script while Ze rejects a stale exception.
// PREVENTS: selecting Ze's expected difference when proving the historic release itself.
func TestExaBGPAllowanceLeavesProofOnOriginal(t *testing.T) {
	fixture := "option=allowed:test substitute\noption=allowed-wire:A1 1 raw:" + caseFrameEOR +
		" => raw:" + caseFrameEORIPv6 + "\n1:raw:" + caseFrameEOR + "\n"
	path := writeCase(t, fixture)
	for _, mode := range []string{"", "exabgp"} {
		if err := runAllowanceMock(t, path, mode, caseFrameEOR); err != nil {
			t.Fatalf("release proof in mode %q refused its original frame: %v", mode, err)
		}
	}
	err := runAllowanceMock(t, path, "ze", caseFrameEOR)
	require.ErrorContains(t, err, "remove", "Ze sent the original frame")
}

// VALIDATES: declarations bind to a particular session, group, value and occurrence.
// PREVENTS: an obsolete or duplicated fixture annotation being silently ignored.
func TestExaBGPAllowanceRefusesInvalidBinding(t *testing.T) {
	const before = "raw:" + caseFrameEOR
	const after = "raw:" + caseFrameEORIPv6
	const valid = "option=allowed-wire:A1 1 " + before + " => " + after + "\n"
	for _, line := range []string{
		"option=allowed-wire:A1 2 " + before + " => " + after + "\n",
		"option=allowed-wire:B1 1 " + before + " => " + after + "\n",
		"option=allowed-wire:A2 1 " + before + " => " + after + "\n",
		"option=allowed-wire:A1 1 " + after + " => " + before + "\n",
		"option=allowed-wire:A1 1 " + before + " => " + before + "\n",
		"option=allowed-wire:A1 1 - => -\n",
		valid + valid,
	} {
		path := writeCase(t, "option=allowed:test binding\n"+line+"1:"+before+"\n")
		if _, err := readExaBGPCase(path); err == nil {
			t.Errorf("accepted invalid declaration %q", line)
		}
	}
}

// VALIDATES: an omission is observed over a live peer, including the negotiated keepalives.
// PREVENTS: the mock causing Hold Timer Expired or accepting a dead peer as proof of silence.
func TestExaBGPAllowanceKeepsOmissionSessionAlive(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(fmt.Sprintf("peer-alive-%t", live), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mock, speaker := net.Pipe()
				defer func() { _ = mock.Close() }()
				defer func() { _ = speaker.Close() }()
				wire := exabgpWire{connection: mock, messageTimeout: 7 * time.Second, holdTime: 3 * time.Second, sessionEnd: time.Now().Add(time.Minute)}
				done := make(chan int, 1)
				go func() {
					n := 0
					for {
						kind, _, err := readBGPWireMessage(speaker)
						if err != nil {
							break
						}
						if kind != bgpKeepalive {
							break
						}
						n++
						if live {
							if _, err := speaker.Write(speakerKeepalive()); err != nil {
								break
							}
						}
					}
					done <- n
				}()
				step := exabgpStep{kind: exabgpStepFrame, sequence: 1, allowance: &exabgpWireAllowance{}}
				err := observeWireOmissions(&wire, []exabgpStep{step}, nil, false)
				_ = mock.Close()
				count := <-done
				if live {
					require.NoError(t, err)
					require.GreaterOrEqual(t, count, 3, "keepalives during a healthy session")
				} else {
					require.ErrorContains(t, err, "peer hold timer expired")
				}
			})
		})
	}
}

// VALIDATES: only silence, or a clean close after a matched NOTIFICATION, proves an omission.
// PREVENTS: a partial frame, early group, or unexpected connection close being excused.
func TestExaBGPAllowanceOmissionRejectsOtherFailures(t *testing.T) {
	original, err := hex.DecodeString(caseFrameWithdraw)
	if err != nil {
		t.Fatal(err)
	}
	other, err := hex.DecodeString(caseFrameEORIPv6)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name          string
		send          []byte
		closePeer     bool
		expectedClose bool
		want          string
	}{
		{"quiet", nil, false, false, ""},
		{"partial header", original[:2], false, false, "incomplete BGP frame"},
		{"partial body", original[:bgpHeaderLength], false, false, "incomplete BGP frame"},
		{"unexpected EOF", nil, true, false, "cannot establish"},
		{"expected EOF", nil, true, true, ""},
		{"returned omitted original", original, false, false, "remove stale"},
		{"other frame", other, false, false, "unexpected message"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mock, speaker := net.Pipe()
				defer func() { _ = mock.Close() }()
				defer func() { _ = speaker.Close() }()
				done := make(chan struct{})
				go func() {
					defer close(done)
					if len(tc.send) > 0 {
						if _, err := speaker.Write(tc.send); err != nil {
							t.Error(err)
						}
					}
					if tc.closePeer {
						_ = speaker.Close()
					}
				}()
				wire := exabgpWire{connection: mock, messageTimeout: time.Second, sessionEnd: time.Now().Add(time.Minute)}
				step := exabgpStep{kind: exabgpStepFrame, sequence: 2, frame: original}
				step.allowance = &exabgpWireAllowance{original: step}
				err := observeWireOmissions(&wire, []exabgpStep{step}, nil, tc.expectedClose)
				<-done
				if tc.want == "" {
					if err != nil {
						t.Fatal(err)
					}
				} else {
					require.ErrorContains(t, err, tc.want)
				}
			})
		})
	}
}

// VALIDATES: the helper's own usage states how to select the recorded or Ze expectations.
// PREVENTS: foreground debugging silently selecting the wrong comparison.
func TestExaBGPAllowanceHelperUsage(t *testing.T) {
	var out strings.Builder
	require.NoError(t, runExaBGPServer([]string{"--help"}, &out))
	require.Contains(t, out.String(), "--dut exabgp|ze")
	err := runExaBGPServer([]string{"--dut", "unknown", "fixture.ci"}, &out)
	require.ErrorContains(t, err, "--dut exabgp|ze")
}

// VALIDATES: a duplicate release value can fill its unmodified occurrence before
// the alternate, and the counterfactual second original makes the allowance stale.
// PREVENTS: binding by arrival order inside an unordered group.
func TestExaBGPAllowanceBindsDuplicateOccurrence(t *testing.T) {
	const reason = "option=allowed:second occurrence differs\n"
	const decl = "option=allowed-wire:A1 2 raw:" + caseFrameEOR + " => raw:" + caseFrameWithdraw + "\n"
	path := writeCase(t, reason+decl+"1:raw:"+caseFrameEOR+"\n1:raw:"+caseFrameEOR+"\n")
	for _, pair := range [][2]string{{caseFrameWithdraw, caseFrameEOR}, {caseFrameEOR, caseFrameWithdraw}} {
		if err := runAllowanceMock(t, path, "ze", pair[0], pair[1]); err != nil {
			t.Fatalf("both expected occurrences: %v", err)
		}
	}
	err := runAllowanceMock(t, path, "ze", caseFrameEOR, caseFrameEOR)
	require.ErrorContains(t, err, "remove stale", "second original")
}

// VALIDATES: the decoded route, not the UPDATE frame transporting it, is bound
// to a 4.2 substitution. A later decoded route is still checked.
// PREVENTS: an excused decoded route accidentally discharging its whole group.
func TestExaBGPAllowanceChecksDecodedRoute(t *testing.T) {
	const fixture = "option=allowed:changed withdrawal\n" +
		"option=allowed-wire:1 1 withdraw:198.51.100.0/24 => withdraw:203.0.113.0/24\n" +
		"1:withdraw:198.51.100.0/24\n2:withdraw:203.0.113.0/24\n"
	path := writeCase(t, fixture)
	if err := runAllowanceMock(t, path, "ze", caseFrameWithdraw, caseFrameWithdraw); err != nil {
		t.Fatal(err)
	}
	const changed = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001B02000418CB00720000"
	err := runAllowanceMock(t, path, "ze", caseFrameWithdraw, changed)
	require.ErrorContains(t, err, "203.0.114.0/24", "unexpected later route")
}

// VALIDATES: inspected OPENs use the alternate OPEN bytes and still complete subsequent groups.
// PREVENTS: returning success as soon as the expected OPEN difference is seen.
func TestExaBGPAllowanceChecksInspectedOpen(t *testing.T) {
	const originalOpen = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001D0104FDE9005A0101010200"
	path := writeCase(t, "option=allowed:changed router ID\noption=open:inspect-open-message\n"+
		"option=allowed-wire:1 1 raw:"+originalOpen+" => raw:"+caseFrameOpen+"\n"+
		"1:raw:"+originalOpen+"\n2:raw:"+caseFrameWithdraw+"\n")
	if err := runAllowanceMock(t, path, "ze", caseFrameWithdraw); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: an omission receives a full message interval after the last positive;
// the remaining script then gets back its unspent ordinary session budget.
// PREVENTS: the near-expired default session timer being mistaken for observed absence.
func TestExaBGPAllowanceObservesWholeWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mock, peer := net.Pipe()
		defer func() { _ = mock.Close() }()
		defer func() { _ = peer.Close() }()
		start := time.Now()
		wire := exabgpWire{connection: mock, sessionEnd: start.Add(time.Minute), messageTimeout: time.Minute}
		const ordinaryLeft = time.Millisecond
		time.Sleep(time.Minute - ordinaryLeft)
		from := time.Now()
		group := []exabgpStep{{kind: exabgpStepFrame, allowance: &exabgpWireAllowance{}}}
		if err := observeWireOmissions(&wire, group, nil, false); err != nil {
			t.Fatal(err)
		}
		if observed := time.Since(from); observed != time.Minute {
			t.Fatalf("observed %s of a one-minute omission", observed)
		}
		if left := time.Until(wire.sessionEnd); left != ordinaryLeft {
			t.Fatalf("next group has %s ordinary budget, want %s", left, ordinaryLeft)
		}
		time.Sleep(ordinaryLeft)
		err := observeWireOmissions(&wire, group, nil, false)
		require.ErrorContains(t, err, "expired before")
	})
}

// VALIDATES: an externally interrupted observation cannot earn a complete wire verdict.
// PREVENTS: accounting a short externally bounded read as the full interval.
func TestExaBGPAllowanceInterruptedWindowFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mock, peer := net.Pipe()
		defer func() { _ = mock.Close() }()
		defer func() { _ = peer.Close() }()
		wire := exabgpWire{connection: mock, sessionEnd: time.Now().Add(time.Minute), messageTimeout: time.Minute}
		go func() {
			time.Sleep(time.Second)
			_ = mock.Close()
		}()
		group := []exabgpStep{{kind: exabgpStepFrame, allowance: &exabgpWireAllowance{}}}
		if err := observeWireOmissions(&wire, group, nil, false); err == nil {
			t.Fatal("externally interrupted omission reported success")
		}
	})
}

// VALIDATES: a declaration can name two full extended messages and an attached
// document; the shared scanner still refuses an input beyond its fixture limit.
// PREVENTS: discovery accepting a fixture the mock silently stops reading midway.
func TestExaBGPAllowanceCaseLineBounds(t *testing.T) {
	const maxFrame = 65535
	const header = "FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:FF:02:"
	common := header + strings.Repeat("00:", maxFrame-bgpHeaderLength-1)
	release, alternate := common+"01", common+"02"
	doc := "{\"padding\":\"" + strings.Repeat("v", bufio.MaxScanTokenSize-100) + "\"}"
	path := writeCase(t, "option=allowed:changed bytes\noption=allowed-wire:1 1 raw:"+release+" => raw:"+alternate+
		" | json:"+doc+"\n1:raw:"+release+"\n")
	if err := ValidateExaBGPWireAllowances(path); err != nil {
		t.Fatal(err)
	}
	scanner := NewExaBGPCaseScanner(strings.NewReader(strings.Repeat("q", exabgpCaseLineMax-1) + "\n"))
	require.True(t, scanner.Scan(), "largest line with newline")
	require.NoError(t, scanner.Err())
	scanner = NewExaBGPCaseScanner(strings.NewReader(strings.Repeat("q", exabgpCaseLineMax) + "\n"))
	require.False(t, scanner.Scan(), "oversized line")
	require.Error(t, scanner.Err())
}

// VALIDATES: KEEPALIVEs are background traffic for the comparison in every role.
// PREVENTS: an omission being reported as observed while the peer sends that very frame.
func TestExaBGPAllowanceCannotNameKeepalive(t *testing.T) {
	const keepalive = "raw:FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001304"
	const ordinary = "raw:" + caseFrameEOR
	for _, operands := range []string{keepalive + " => -", "- => " + keepalive, ordinary + " => " + keepalive, keepalive + " => " + ordinary} {
		_, err := parseWireAllowance("A1 1 " + operands)
		require.ErrorContains(t, err, "KEEPALIVE", "operands %q", operands)
	}
}

// VALIDATES: save mode retains the failed verdict and records frames from later
// groups and sessions after a returned original identifies a stale exception.
// PREVENTS: losing the evidence needed to judge a fixture, or excusing the stale value.
func TestExaBGPAllowanceCaptureContinuesAfterStale(t *testing.T) {
	const otherOpen = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001D0104FDE9005A0101010200"
	for _, tc := range []struct {
		name   string
		script string
		frames []string
		last   string
	}{
		{"raw", "option=allowed-wire:1 1 raw:" + caseFrameEOR + " => raw:" + caseFrameWithdraw + "\n1:raw:" + caseFrameEOR + "\n2:raw:" + caseFrameEORIPv6, []string{caseFrameEOR, caseFrameEORIPv6}, caseFrameEORIPv6},
		{"OPEN", "option=open:inspect-open-message\noption=allowed-wire:1 1 raw:" + caseFrameOpen + " => raw:" + otherOpen + "\n1:raw:" + caseFrameOpen + "\n2:raw:" + caseFrameWithdraw, []string{caseFrameWithdraw}, caseFrameWithdraw},
		{"route", "option=allowed-wire:1 1 withdraw:203.0.113.0/24 => withdraw:203.0.114.0/24\n1:withdraw:203.0.113.0/24\n2:withdraw:203.0.113.0/24", []string{caseFrameWithdraw, caseFrameWithdraw}, caseFrameWithdraw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			script := "option=allowed:test capture\n" + tc.script + "\n"
			sessions := [][]string{tc.frames}
			if tc.name == "raw" {
				script += "B1:raw:" + caseFrameWithdraw + "\n"
				sessions = append(sessions, []string{caseFrameWithdraw})
			}
			err := runAllowanceSessions(t, writeCase(t, script), "ze", dir, sessions...)
			require.ErrorContains(t, err, "remove stale", "completed capture")
			output, err := os.ReadFile(filepath.Join(dir, "case.1.frames"))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Fields(string(output))
			require.GreaterOrEqual(t, len(lines), 2)
			require.Equal(t, tc.last, lines[len(lines)-1], "last captured frame")
			if tc.name == "raw" {
				second, err := os.ReadFile(filepath.Join(dir, "case.2.frames"))
				require.NoError(t, err)
				require.Equal(t, caseFrameWithdraw, strings.TrimSpace(string(second)), "second session capture")
			}
		})
	}
}

// VALIDATES: an already closed pipe exposes which end closed through Read,
// even when SetReadDeadline sees the close before the omission observer.
// PREVENTS: mistaking local shutdown for the expected end of the peer's session.
func TestExaBGPAllowanceCloseBeforeDeadlineSetup(t *testing.T) {
	for _, tc := range []struct {
		name        string
		peerClosed  bool
		closing     bool
		wantSuccess bool
	}{
		{"expected peer closed", true, true, true},
		{"unexplained peer closed", true, false, false},
		{"local closed after notification", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock, peer := net.Pipe()
			defer func() { _ = mock.Close() }()
			defer func() { _ = peer.Close() }()
			if tc.peerClosed {
				_ = peer.Close()
			} else {
				_ = mock.Close()
			}
			wire := exabgpWire{connection: mock, messageTimeout: time.Second, sessionEnd: time.Now().Add(time.Minute)}
			group := []exabgpStep{{kind: exabgpStepFrame, allowance: &exabgpWireAllowance{}}}
			err := observeWireOmissions(&wire, group, nil, tc.closing)
			if (err == nil) != tc.wantSuccess {
				t.Fatalf("observation error %v, want success %t", err, tc.wantSuccess)
			}
		})
	}
}

// VALIDATES: only the ordered historical prefix ends at the repeated final UPDATE.
// PREVENTS: a premature exit, a reordered prefix or a stale omission satisfying the case.
func TestExaBGPAllowanceOrderedPrefix(t *testing.T) {
	// ORIGIN, an empty AS_PATH, NEXT_HOP and LOCAL_PREF precede one /24 NLRI.
	const update = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00300200000015400101004002004003040A0A0A0A4005040000006418CB00"
	const announce = update + "71"
	const other = update + "72"
	const alteredRoute = update + "73"
	const otherWithdraw = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001B02000418CB00720000"
	const invalidKeepalive = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00140400"
	corruptAnnounce := "00" + announce[2:]
	const options = "option=allowed:the historical helper repeats\n" +
		"option=timeout:0.1\noption=allowed-wire:1 1 raw:" + caseFrameEORIPv6 + " => -\n"
	const window = "option=allowed-wire-window:ordered-prefix interleave 1,3\n"
	raw := func(frames ...string) string {
		return "1:raw:" + strings.Join(frames, "\n1:raw:") + "\n"
	}
	recording := raw(caseFrameEOR, caseFrameEORIPv6, announce, other, caseFrameWithdraw, announce)
	for _, tc := range []struct {
		name   string
		option string
		ze     bool
		frames []string
		want   string
	}{
		{"complete", window, true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, announce}, ""},
		{"other announcement first", window, true, []string{caseFrameEOR, other, announce, caseFrameWithdraw, announce}, ""},
		{"other announcement after withdrawal", window, true, []string{caseFrameEOR, announce, caseFrameWithdraw, other, announce}, ""},
		{"altered terminal route", window, true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, alteredRoute}, "unexpected message = " + alteredRoute},
		{"corrupt terminal marker", window, true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, corruptAnnounce}, "invalid BGP marker"},
		{"invalid keepalive before terminal", window, true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, invalidKeepalive, announce}, "invalid KEEPALIVE length"},
		{"invalid keepalive during silence", "", true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, announce, invalidKeepalive}, "invalid KEEPALIVE length"},
		{"corrupt marker during silence", "", true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, announce, corruptAnnounce}, "invalid BGP marker"},
		{"after terminal", window, true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, announce, other}, ""},
		{"extra before anchor", window, true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, other}, "unexpected message"},
		{"duplicate EOR", window, true, []string{caseFrameEOR, caseFrameEOR}, "unexpected message"},
		{"duplicate A", window, true, []string{caseFrameEOR, announce, announce}, "unexpected message"},
		{"duplicate B", window, true, []string{caseFrameEOR, other, other}, "unexpected message"},
		{"early withdrawal", window, true, []string{caseFrameEOR, caseFrameWithdraw}, "unexpected message"},
		{"terminal before B", window, true, []string{caseFrameEOR, announce, caseFrameWithdraw, announce, other}, "before the terminal"},
		{"terminal before EOR", window, true, []string{other, announce, caseFrameWithdraw, announce, caseFrameEOR}, "before the terminal"},
		{"missing B", window, true, []string{caseFrameEOR, announce, caseFrameWithdraw}, "never arrived"},
		{"withdraw B", window, true, []string{caseFrameEOR, other, announce, otherWithdraw}, "unexpected message"},
		{"A return before withdrawal", window, true, []string{caseFrameEOR, announce, other, announce}, "unexpected message"},
		{"stale omission", window, true, []string{caseFrameEOR, caseFrameEORIPv6}, "remove stale"},
		{"missing anchor", window, true, []string{caseFrameEOR, announce, other, caseFrameWithdraw}, "never arrived"},
		{"ordinary requires silence", "", true, []string{caseFrameEOR, announce, other, caseFrameWithdraw, announce, caseFrameEORIPv6}, "remove stale"},
		{"release unordered", window, false, []string{announce, other, caseFrameEORIPv6, announce, caseFrameWithdraw, caseFrameEOR}, ""},
		{"release needs original", window, false, []string{caseFrameEOR, announce, other, caseFrameWithdraw, announce}, "never arrived"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := readExaBGPCaseForDUT(writeCase(t, options+tc.option+recording), tc.ze)
			require.NoError(t, err)
			var frames [][]byte
			for _, s := range tc.frames {
				frame, err := hex.DecodeString(s)
				require.NoError(t, err)
				frames = append(frames, frame)
			}
			err = serveCaseOverPipe(t, spec, frames)
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
			switch tc.name {
			case "extra before anchor":
				require.ErrorContains(t, err, "unexpected message = "+other)
				require.ErrorContains(t, err, "first: "+announce)
			case "missing anchor", "altered terminal route":
				require.ErrorContains(t, err, "first: "+announce)
			}
		})
	}
	// A has to precede its withdrawal. E and B can each occupy any other
	// pre-restoration position. These are all 4!/2 permitted wire orders.
	for _, order := range []string{
		"AWEB", "AWBE", "AEWB", "ABWE", "AEBW", "ABEW",
		"EAWB", "BAWE", "EABW", "BAEW", "EBAW", "BEAW",
	} {
		t.Run(order, func(t *testing.T) {
			spec, err := readExaBGPCaseForDUT(writeCase(t, options+window+recording), true)
			require.NoError(t, err)
			values := map[rune]string{'A': announce, 'W': caseFrameWithdraw, 'E': caseFrameEOR, 'B': other}
			var frames [][]byte
			for _, key := range order + "A" {
				frame, err := hex.DecodeString(values[key])
				require.NoError(t, err)
				frames = append(frames, frame)
			}
			require.NoError(t, serveCaseOverPipe(t, spec, frames))
		})
	}
	t.Run("capture ends on first restoration", func(t *testing.T) {
		path := writeCase(t, options+window+recording)
		err := runAllowanceSessions(t, path, "ze", t.TempDir(), []string{announce, caseFrameWithdraw, announce})
		require.ErrorContains(t, err, "2 independent UPDATE(s) still owed before the terminal")
	})
	t.Run("timeout before terminal", func(t *testing.T) {
		path := writeCase(t, options+window+recording)
		err := runAllowanceMock(t, path, "ze", caseFrameEOR, announce, other, caseFrameWithdraw)
		require.ErrorContains(t, err, "never arrived")
		require.ErrorContains(t, err, "i/o timeout")
	})
}

// VALIDATES: release proof also refuses an ambiguous or unreachable Ze boundary.
func TestExaBGPAllowanceOrderedPrefixRefusesInvalidWindow(t *testing.T) {
	const omitted = "option=allowed-wire:1 1 raw:" + caseFrameEORIPv6 + " => -\n"
	const window = "option=allowed-wire-window:ordered-prefix interleave 1,3\n"
	const announceFrame = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001B020000000018CB0071"
	const announce = "1:raw:" + announceFrame + "\n"
	const omitSecond = "option=allowed-wire:1 2 raw:" + announceFrame + " => -\n"
	const omitFrame = "1:raw:" + caseFrameEORIPv6 + "\n"
	const refresh = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00170500010001"
	const replaceRefresh = "option=allowed-wire:1 1 raw:" + refresh + " => raw:" + caseFrameWithdraw + "\n"
	for _, tc := range []struct{ name, fixture, want string }{
		{"no declarations", announce + announce, "omission"},
		{"repeated window", window + omitted + omitFrame + announce + announce, "repeats"},
		{"addition", omitted + "option=allowed-wire:1 1 - => raw:" + caseFrameEOR + "\n" + omitFrame + announce + announce, "addition"},
		{"ambiguous interleave", omitted + omitFrame + "1:raw:" + caseFrameEOR + "\n" + announce + omitFrame + announce, "stale release value"},
		{"ambiguous stale boundary", omitSecond + announce + "1:raw:" + caseFrameWithdraw + "\n" + announce + announce, "ambiguous terminal"},
		{"omitted boundary", omitted + announce + announce + omitFrame, "terminal"},
		{"unrepeated boundary", omitted + omitFrame + announce, "repeated"},
		{"malformed raw", omitted + omitFrame + announce + "1:raw:FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001302\n" + announce, "raw UPDATEs"},
		{"replaced non-UPDATE", omitted + replaceRefresh + omitFrame + announce + "1:raw:" + refresh + "\n" + announce, "release position"},
		{"earlier group omission", omitted + omitFrame + "2:raw:" + caseFrameEOR + "\n", "omission"},
		{"multiple sessions", omitted + omitFrame + announce + announce + "B1:raw:" + caseFrameEOR + "\n", "one session"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readExaBGPCase(writeCase(t, window+"option=allowed:reason\n"+tc.fixture))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// VALIDATES: every independent ordinal binds one distinguishable nonterminal
// positive after omissions and substitutions, in release and Ze mode alike.
func TestExaBGPAllowanceInterleavedOccurrence(t *testing.T) {
	const prefix = "option=allowed-wire-window:ordered-prefix"
	const announce = "1:raw:FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001B020000000018CB0071\n"
	const omit = "option=allowed:script repeats\noption=allowed-wire:1 1 raw:" + caseFrameEORIPv6 + " => -\n"
	const script = omit + "1:raw:" + caseFrameEORIPv6 + "\n1:raw:" + caseFrameEOR + "\n" +
		announce + "1:raw:" + caseFrameWithdraw + "\n" + announce
	for _, tc := range []struct{ selector, want string }{
		{"", "use ordered-prefix interleave"},
		{" interleave x", "positive integer"},
		{" interleave 0", "positive integer"},
		{" interleave 1,", "positive integer"},
		{" interleave 1,,3", "positive integer"},
		{" interleave 1", ""},
		{" interleave 1,3", ""},
		{" interleave 1,1", "repeated interleaved occurrence"},
		{" interleave 1,4", "must precede the terminal"},
		{" interleave 4", "must precede the terminal"},
		{" interleave 8", "must precede the terminal"},
		{" interleave 2", "distinguishable"},
		{" interleave 3", ""},
	} {
		t.Run(tc.selector, func(t *testing.T) {
			path := writeCase(t, prefix+tc.selector+"\n"+script)
			for _, ze := range []bool{false, true} {
				_, err := readExaBGPCaseForDUT(path, ze)
				if tc.want == "" {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, tc.want)
				}
			}
		})
	}
}
