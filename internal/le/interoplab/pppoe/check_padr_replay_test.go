//go:build ze_l2tp

package pppoe

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	discovery "github.com/ze-software/ze/internal/component/l2tp/pppoe"
	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/le/interoplab"
)

var (
	replayClientMAC = [discovery.EthALen]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}
	replayACMAC     = [discovery.EthALen]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x02}
)

// buildCapture writes one classic pcap file carrying frames, in order, so a
// test can hand observeDiscoveryFrames exactly the bytes stopDiscoveryCapture
// would have handed it.
func buildCapture(t *testing.T, frames ...[]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := pcap.WriteFileHeader(&buf, discovery.EthMaxLen, pcap.LinkTypeEthernet); err != nil {
		t.Fatalf("write pcap file header: %v", err)
	}
	for _, frame := range frames {
		if err := pcap.WriteRecord(&buf, time.Unix(0, 0), frame, len(frame)); err != nil {
			t.Fatalf("write pcap record: %v", err)
		}
	}
	return buf.Bytes()
}

func padrFrame(t *testing.T, cookie []byte) []byte {
	t.Helper()
	var padoBuf [discovery.EthMaxLen]byte
	padoFrame := discovery.BuildPADO(
		padoBuf[:],
		replayACMAC,
		&discovery.Packet{SrcMAC: replayClientMAC, Code: discovery.CodePADI},
		"ze-bng",
		nil,
		cookie,
	)
	pado, err := discovery.ParseDiscovery(padoFrame)
	if err != nil {
		t.Fatalf("parse synthetic PADO: %v", err)
	}
	var padrBuf [discovery.EthMaxLen]byte
	padr := discovery.BuildPADR(padrBuf[:], replayClientMAC, &pado, "internet", nil)
	if padr == nil {
		t.Fatal("BuildPADR returned nil (truncated)")
	}
	return append([]byte(nil), padr...)
}

func padsFrame(t *testing.T, padr []byte, sid uint16) []byte {
	t.Helper()
	pkt, err := discovery.ParseDiscovery(padr)
	if err != nil {
		t.Fatalf("parse synthetic PADR: %v", err)
	}
	var buf [discovery.EthMaxLen]byte
	pads := discovery.BuildPADS(buf[:], replayACMAC, &pkt, "ze-bng", sid)
	if pads == nil {
		t.Fatal("BuildPADS returned nil (truncated)")
	}
	return append([]byte(nil), pads...)
}

func padsErrorFrame(t *testing.T, padr []byte) []byte {
	t.Helper()
	pkt, err := discovery.ParseDiscovery(padr)
	if err != nil {
		t.Fatalf("parse synthetic PADR: %v", err)
	}
	var buf [discovery.EthMaxLen]byte
	pads := discovery.BuildPADSError(buf[:], replayACMAC, &pkt, "ze-bng", discovery.TagACSystemError)
	if pads == nil {
		t.Fatal("BuildPADSError returned nil (truncated)")
	}
	return append([]byte(nil), pads...)
}

func TestObserveDiscoveryFramesReadsPADRAndPADS(t *testing.T) {
	// VALIDATES: the replay checker's cross-reference of the wire against
	// REST reads the SAME session id BuildPADS actually wrote.
	// PREVENTS: an off-by-endianness or field-offset regression in
	// observeDiscoveryFrames silently reporting the wrong session id.
	padr := padrFrame(t, []byte("cookie-1"))
	pads := padsFrame(t, padr, 0x1234)
	capture := buildCapture(t, padr, pads)

	observed, err := observeDiscoveryFrames(capture)
	if err != nil {
		t.Fatalf("observeDiscoveryFrames: %v", err)
	}
	if observed.padrCount != 1 || observed.padsCount != 1 {
		t.Fatalf("counts = %+v, want 1 PADR and 1 PADS", observed)
	}
	if observed.padsSID != 0x1234 {
		t.Fatalf("padsSID = %#04x, want 0x1234", observed.padsSID)
	}
	if observed.padsHadACSystemError {
		t.Fatal("a normal PADS must not report an AC-System-Error tag")
	}
	if !bytes.Equal(observed.firstPADR, padr) {
		t.Fatal("firstPADR did not preserve the exact captured PADR bytes")
	}
}

func TestObserveDiscoveryFramesReadsTheCapRefusal(t *testing.T) {
	// VALIDATES: the over-cap discriminating assertion -- session id 0x0000
	// alongside an AC-System-Error tag -- is what observeDiscoveryFrames
	// reports for a PADS built by BuildPADSError.
	// PREVENTS: a refusal being misread as an ordinary session (SID nonzero,
	// no error tag), which is exactly what a broken admitPerMACCap produces.
	padr := padrFrame(t, []byte("cookie-2"))
	pads := padsErrorFrame(t, padr)
	capture := buildCapture(t, padr, pads)

	observed, err := observeDiscoveryFrames(capture)
	if err != nil {
		t.Fatalf("observeDiscoveryFrames: %v", err)
	}
	if observed.padsSID != 0 {
		t.Fatalf("padsSID = %#04x, want 0x0000", observed.padsSID)
	}
	if !observed.padsHadACSystemError {
		t.Fatal("a refusal PADS must report the AC-System-Error tag")
	}
}

func TestJudgeOverCapRefusalWantsOneRefusalPerPADR(t *testing.T) {
	// VALIDATES: the over-cap verdict accepts pppd's real behavior, three PADR
	// each answered by a refusal, and refuses a dropped PADR or an admitted one.
	// PREVENTS: a verdict that reads only the last PADS, so one admitted
	// session among refusals passes, or one that demands a single PADS and
	// fails a conforming AC because pppd resends after each refusal.
	// METHOD: captures built from BuildPADS and BuildPADSError go through
	// observeDiscoveryFrames, then judgeOverCapRefusal.
	padr := padrFrame(t, []byte("cookie-3"))
	refusal := padsErrorFrame(t, padr)
	admitted := padsFrame(t, padr, 0x0002)
	cases := []struct {
		name   string
		frames [][]byte
		valid  bool
	}{
		{"three PADR, three refusals", [][]byte{padr, refusal, padr, refusal, padr, refusal}, true},
		{"one PADR, one refusal", [][]byte{padr, refusal}, true},
		{"no PADR", [][]byte{refusal}, false},
		{"a PADR left unanswered", [][]byte{padr, refusal, padr, refusal, padr}, false},
		{"an admitted session before the last refusal", [][]byte{padr, admitted, padr, refusal}, false},
		{"an admitted session last", [][]byte{padr, refusal, padr, admitted}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observed, err := observeDiscoveryFrames(buildCapture(t, tc.frames...))
			if err != nil {
				t.Fatalf("observeDiscoveryFrames: %v", err)
			}
			err = judgeOverCapRefusal(observed)
			if tc.valid && err != nil {
				t.Fatalf("judgeOverCapRefusal refused a conforming exchange: %v", err)
			}
			if !tc.valid && err == nil {
				t.Fatal("judgeOverCapRefusal accepted a nonconforming exchange")
			}
		})
	}
}

func TestObserveDiscoveryFramesRejectsNonEthernetCapture(t *testing.T) {
	// VALIDATES: a capture the checker cannot trust is refused explicitly.
	// PREVENTS: silently reading a cooked-header capture as Ethernet and
	// misparsing every offset in it.
	var buf bytes.Buffer
	if err := pcap.WriteFileHeader(&buf, discovery.EthMaxLen, pcap.LinkTypeLinuxSLL); err != nil {
		t.Fatalf("write pcap file header: %v", err)
	}
	if _, err := observeDiscoveryFrames(buf.Bytes()); err == nil || !strings.Contains(err.Error(), "link type") {
		t.Fatalf("non-Ethernet capture error = %v, want a link-type complaint", err)
	}
}

func TestObserveDiscoveryFramesFailsClosedOnACorruptFrame(t *testing.T) {
	// VALIDATES: the capture is trusted to be PPPoE discovery only (the
	// tcpdump filter's job), so a frame that fails to parse is reported as a
	// corrupt capture, matching checkDiscoveryServiceNameTags's rule, rather
	// than silently skipped.
	// PREVENTS: a truncated or unrelated frame being read as "no PADR seen",
	// which would pass the over-cap check's absence assertion for the wrong
	// reason.
	capture := buildCapture(t, []byte{0x00, 0x01, 0x02})
	if _, err := observeDiscoveryFrames(capture); err == nil || !strings.Contains(err.Error(), "did not parse") {
		t.Fatalf("corrupt-frame error = %v, want a parse complaint", err)
	}
}

// clientProcesses models the client container's process table for the
// over-cap dial: each entry is one running command line, keyed by the
// executable pkill -x matches. The first entry is the pppd that owns the one
// live session, and Ze reports that session over REST only while it runs.
type clientProcesses struct {
	running []string
}

// liveSessionPPPD is the command line of the original dial's pppd, the one
// that holds the session the per-MAC cap is counting.
const liveSessionPPPD = "pppd plugin pppoe.so nic-eth0 user alice nodetach debug"

// start records the command a detached `sh -c "...; exec <cmd> ..."` runs.
func (p *clientProcesses) start(argv []string) {
	shell := argv[len(argv)-1]
	_, command, found := strings.Cut(shell, "exec ")
	if !found {
		return
	}
	p.running = append(p.running, command)
}

// executable is the first word of a command line.
func executable(command string) string {
	name, _, _ := strings.Cut(command, " ")
	return name
}

// signal applies pkill's two selectors the checker uses: -x matches the
// executable name exactly, -f matches anywhere in the full command line.
func (p *clientProcesses) signal(argv []string) {
	selector, pattern := argv[len(argv)-2], argv[len(argv)-1]
	kept := p.running[:0]
	for _, command := range p.running {
		matched := false
		switch selector {
		case "-x":
			matched = executable(command) == pattern
		case "-f":
			matched = strings.Contains(command, pattern)
		}
		if !matched {
			kept = append(kept, command)
		}
	}
	p.running = kept
}

func (p *clientProcesses) runs(name string) bool {
	for _, command := range p.running {
		if executable(command) == name {
			return true
		}
	}
	return false
}

func (p *clientProcesses) sessionLive() bool {
	return slices.Contains(p.running, liveSessionPPPD)
}

func TestOverCapDialCleanupSparesTheLiveSession(t *testing.T) {
	// VALIDATES: after the over-cap dial is refused, the checker stops only
	// the pppd it started for that dial, so the session the cap is counting
	// is still in Ze's table when the checker reads it.
	// PREVENTS: the nightly pppoe-padr-replay red of 2026-10-17 (run
	// 39015310430): a cleanup of `pkill -x pppd` also stopped the original
	// dial's pppd, which closed the live session, so the checker read 0
	// sessions and blamed the per-MAC cap. Method: a fake client container
	// whose process table pkill acts on, and a Ze REST table that lists the
	// session only while its pppd runs.
	padr := padrFrame(t, []byte("cookie-over-cap"))
	capture := base64.StdEncoding.EncodeToString(buildCapture(t, padr, padsErrorFrame(t, padr)))
	processes := &clientProcesses{running: []string{liveSessionPPPD}}
	lab := &fakeLab{
		detachedFn: func(peer string, argv []string) error {
			if peer != clientImageName {
				return errors.New("unexpected detached peer " + peer)
			}
			processes.start(argv)
			return nil
		},
		execFn: func(peer string, argv []string) (interoplab.CommandResult, error) {
			switch argv[0] {
			case "sh":
				return interoplab.CommandResult{}, nil
			case "pgrep":
				if processes.runs(argv[len(argv)-1]) {
					return interoplab.CommandResult{}, nil
				}
				return interoplab.CommandResult{ExitCode: 1}, errors.New("no process")
			case commandPkill:
				processes.signal(argv)
				return interoplab.CommandResult{}, nil
			}
			return interoplab.CommandResult{}, errors.New("unexpected exec " + strings.Join(argv, " "))
		},
		queryFn: func(peer string, argv []string) (string, error) {
			if peer == clientImageName {
				return capture, nil
			}
			if !processes.sessionLive() {
				return `{"status":"done","data":{"sessions":[]}}`, nil
			}
			return `{"status":"done","data":{"sessions":[{"sid":1,"service-name":"internet","interface":"eth0"}]}}`, nil
		},
	}

	if err := checkSecondDialAtCapIsRefused(context.Background(), lab); err != nil {
		t.Fatalf("checkSecondDialAtCapIsRefused: %v", err)
	}
	if !processes.sessionLive() {
		t.Fatal("the over-cap cleanup stopped the pppd that holds the live session")
	}
	for _, command := range processes.running {
		if executable(command) == pppdExecutable && command != liveSessionPPPD {
			t.Fatalf("the over-cap dial's pppd is still running: %q", command)
		}
	}
}
