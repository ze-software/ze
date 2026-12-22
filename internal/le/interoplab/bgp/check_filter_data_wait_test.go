// Design: docs/architecture/testing/interop.md -- both polarities of the filter-data wait predicates.
package bgp

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	filterWaitTestZe     = byte(2)
	filterWaitTestDaemon = byte(3)
	filterWaitTestIRR    = byte(16)
)

// filterWaitTape builds a capture from whole TCP conversations.
type filterWaitTape struct {
	records []filterWaitTestRecord
}

type filterWaitTestRecord struct {
	at    time.Duration
	frame []byte
}

// filterWaitTestTCP is one connection. Index 0 is the side that dialed.
type filterWaitTestTCP struct {
	tape *filterWaitTape
	host [2]byte
	port [2]uint16
	next [2]uint32
}

func (tape *filterWaitTape) dial(at time.Duration, from, to byte, source, target uint16) *filterWaitTestTCP {
	conversation := &filterWaitTestTCP{tape: tape, host: [2]byte{from, to}, port: [2]uint16{source, target}, next: [2]uint32{100, 200}}
	conversation.packet(at, 0, 0x02, nil)
	conversation.next[0]++
	conversation.packet(at+time.Millisecond, 1, 0x12, nil)
	conversation.next[1]++
	conversation.packet(at+2*time.Millisecond, 0, 0x10, nil)
	return conversation
}

func (c *filterWaitTestTCP) packet(at time.Duration, side int, flags byte, body []byte) {
	frame := make([]byte, 54+len(body))
	binary.BigEndian.PutUint16(frame[12:], 0x0800)
	ip := frame[14:]
	ip[0], ip[9] = 0x45, 6
	binary.BigEndian.PutUint16(ip[2:], uint16(40+len(body)))
	copy(ip[12:], []byte{172, 30, 0, c.host[side]})
	copy(ip[16:], []byte{172, 30, 0, c.host[1-side]})
	tcp := ip[20:]
	binary.BigEndian.PutUint16(tcp, c.port[side])
	binary.BigEndian.PutUint16(tcp[2:], c.port[1-side])
	binary.BigEndian.PutUint32(tcp[4:], c.next[side])
	if flags != 0x02 {
		binary.BigEndian.PutUint32(tcp[8:], c.next[1-side])
	}
	tcp[12], tcp[13] = 0x50, flags
	copy(tcp[20:], body)
	c.tape.records = append(c.tape.records, filterWaitTestRecord{at: at, frame: frame})
}

func (c *filterWaitTestTCP) send(at time.Duration, side int, body []byte) {
	c.packet(at, side, 0x18, body)
	c.next[side] += uint32(len(body))
}

func (c *filterWaitTestTCP) finish(at time.Duration, side int) {
	c.packet(at, side, 0x11, nil)
	c.next[side]++
}

func (tape *filterWaitTape) bytes(t *testing.T) []byte {
	t.Helper()
	slices.SortStableFunc(tape.records, func(a, b filterWaitTestRecord) int { return int(a.at - b.at) })
	var out bytes.Buffer
	if err := pcap.WriteFileHeader(&out, 65535, pcap.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	for _, record := range tape.records {
		if err := pcap.WriteRecord(&out, time.Unix(1700000000, 0).Add(record.at), record.frame, len(record.frame)); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

// filterWaitTestStory is one phase as the wire shows it. The daemon connects
// every 3 seconds: cycles times Ze holds and closes, and the last connection
// stays. A zero answer or open never happens.
type filterWaitTestStory struct {
	cycles              int
	answer, open, after time.Duration
	notify, zeDials     bool
	daemonCloses        bool
	noLast              bool
}

func (story filterWaitTestStory) wire(t *testing.T) filterWaitWire {
	t.Helper()
	tape := &filterWaitTape{}
	query := tape.dial(10*time.Millisecond, filterWaitTestZe, filterWaitTestIRR, 50000, filterWaitIRRPort)
	query.send(15*time.Millisecond, 0, []byte("!a4AS-V4ONLY\n"))
	if story.answer != 0 {
		query.send(story.answer, 1, []byte("A1\n192.0.2.0/24\nC\n"))
	}
	if story.zeDials {
		tape.dial(20*time.Millisecond, filterWaitTestZe, filterWaitTestDaemon, 50001, 179)
	}
	daemonOpen := speakerMessage(bgpOpen, []byte{4, 253, 233, 0, 4, 172, 30, 0, 3, 0})
	for cycle := range story.cycles + 1 {
		start := time.Duration(cycle)*3*time.Second + 100*time.Millisecond
		last := cycle == story.cycles
		if last && story.noLast {
			break
		}
		connection := tape.dial(start, filterWaitTestDaemon, filterWaitTestZe, uint16(41000+cycle), 179)
		opened := start + 10*time.Millisecond
		connection.send(opened, 0, daemonOpen)
		if last {
			if story.open != 0 {
				connection.send(story.open, 1, speakerMessage(bgpOpen, []byte{4, 253, 232, 0, 90, 172, 30, 0, 2, 0}))
			}
			break
		}
		closed := opened + story.after
		if story.daemonCloses {
			connection.finish(closed-10*time.Millisecond, 0)
		}
		if story.notify {
			connection.send(closed-time.Millisecond, 1, speakerMessage(bgpNotification, []byte{6, 0}))
		}
		connection.finish(closed, 1)
	}
	wire, err := decodeFilterWaitWire(tape.bytes(t), netip.AddrFrom4([4]byte{172, 30, 0, filterWaitTestZe}))
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

// VALIDATES: each phase passes on the traffic of a Ze that waits.
// PREVENTS: a Ze that opens or dials before the list, sends a NOTIFICATION, or
// closes at another moment than half the hold time, passing any phase.
func TestFilterDataWaitWire(t *testing.T) {
	fast := filterWaitTestStory{answer: 50 * time.Millisecond, open: 200 * time.Millisecond}
	slow := filterWaitTestStory{cycles: 1, after: filterWaitHalfHold, answer: 5 * time.Second, open: 5100 * time.Millisecond}
	unreachable := filterWaitTestStory{cycles: 2, after: filterWaitHalfHold}
	change := func(story filterWaitTestStory, edit func(*filterWaitTestStory)) filterWaitTestStory {
		edit(&story)
		return story
	}
	for _, test := range []struct {
		name  string
		story filterWaitTestStory
		judge func(filterWaitWire, netip.Addr, string) error
		want  string
	}{
		{"fast", fast, requireFilterWaitFast, ""},
		{"fast: OPEN before the list", change(fast, func(s *filterWaitTestStory) { s.answer = 500 * time.Millisecond }), requireFilterWaitFast, "before its list was stored"},
		{"fast: dial before the list", change(fast, func(s *filterWaitTestStory) { s.zeDials = true }), requireFilterWaitFast, "ze dialed"},
		{"fast: no OPEN at all", change(fast, func(s *filterWaitTestStory) { s.open = 0 }), requireFilterWaitFast, "no OPEN after"},
		{"fast: no list", change(fast, func(s *filterWaitTestStory) { s.answer = 0 }), requireFilterWaitFast, "answered no list"},
		{"fast: slow server", slow, requireFilterWaitFast, "was not fast"},

		{"slow", slow, requireFilterWaitSlow, ""},
		{"slow: OPEN before the list", change(slow, func(s *filterWaitTestStory) { s.open = 3200 * time.Millisecond }), requireFilterWaitSlow, "before its list was stored"},
		{"slow: NOTIFICATION at the close", change(slow, func(s *filterWaitTestStory) { s.notify = true }), requireFilterWaitSlow, "BGP message of type 3"},
		{"slow: closed too soon", change(slow, func(s *filterWaitTestStory) { s.after = time.Second }), requireFilterWaitSlow, "want half its hold time"},
		{"slow: held the whole hold time", change(slow, func(s *filterWaitTestStory) { s.after = 4500 * time.Millisecond }), requireFilterWaitSlow, "its whole hold time"},
		{"slow: the daemon closed", change(slow, func(s *filterWaitTestStory) { s.daemonCloses = true }), requireFilterWaitSlow, "no connection that Ze held"},
		{"slow: never closed", change(slow, func(s *filterWaitTestStory) { s.cycles, s.open = 0, 5100*time.Millisecond }), requireFilterWaitSlow, "no connection that Ze held"},
		{"slow: the daemon stayed away", change(slow, func(s *filterWaitTestStory) { s.noLast = true }), requireFilterWaitSlow, "no connection that Ze held"},
		{"slow: fast server", change(slow, func(s *filterWaitTestStory) { s.answer = time.Second }), requireFilterWaitSlow, "was not slow"},
		{"slow: Ze gave up", change(slow, func(s *filterWaitTestStory) { s.answer = 0 }), requireFilterWaitSlow, "ze gave up"},

		{"unreachable", unreachable, requireFilterWaitUnreachable, ""},
		{"unreachable: one cycle", change(unreachable, func(s *filterWaitTestStory) { s.cycles = 1 }), requireFilterWaitUnreachable, "want at least 2"},
		{"unreachable: OPEN", change(unreachable, func(s *filterWaitTestStory) { s.open = 6200 * time.Millisecond }), requireFilterWaitUnreachable, "before its list was stored"},
		{"unreachable: NOTIFICATION", change(unreachable, func(s *filterWaitTestStory) { s.notify = true }), requireFilterWaitUnreachable, "BGP message of type 3"},
		{"unreachable: a list came", change(unreachable, func(s *filterWaitTestStory) { s.answer = 6 * time.Second }), requireFilterWaitUnreachable, "stopped IRR server answered"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.judge(test.story.wire(t), netip.AddrFrom4([4]byte{172, 30, 0, filterWaitTestDaemon}), filterWaitConfiguredSet)
			requireFilterWaitVerdict(t, err, test.want)
		})
	}
}

func requireFilterWaitVerdict(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if err == nil {
		t.Fatalf("passed, want an error holding %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want it to hold %q", err, want)
	}
}

// VALIDATES: the daemon's own UPDATEs prove what it announced, and in which order.
// PREVENTS: a route that was never announced counting as one Ze refused.
func TestFilterDataWaitAnnounced(t *testing.T) {
	inside, outside := netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24")
	peer := netip.MustParseAddr("172.30.0.3")
	update := func(third ...[4]byte) delayOpenMessage {
		body := []byte{0, 0, 0, 0}
		for _, prefix := range third {
			body = append(body, prefix[:]...)
		}
		return delayOpenMessage{Type: bgpUpdate, Body: body}
	}
	insideNLRI, outsideNLRI := [4]byte{24, 192, 0, 2}, [4]byte{24, 198, 51, 100}
	for _, test := range []struct {
		name     string
		messages []delayOpenMessage
		needsEOR bool
		want     string
	}{
		{"one UPDATE", []delayOpenMessage{update(insideNLRI, outsideNLRI)}, false, ""},
		{"outside first", []delayOpenMessage{update(outsideNLRI), update(insideNLRI)}, false, ""},
		{"outside last", []delayOpenMessage{update(insideNLRI), update(outsideNLRI)}, true, ""},
		{"outside never", []delayOpenMessage{update(insideNLRI)}, false, "did not announce both"},
		{"truncated", []delayOpenMessage{{Type: bgpUpdate, Body: []byte{0, 0, 0, 0, 24, 192}}}, false, "truncated"},
	} {
		t.Run(test.name, func(t *testing.T) {
			history := []*delayOpenConnection{{Flow: pcap.Flow{TargetAddr: peer}, FRR: test.messages}}
			needsEOR, err := filterWaitAnnounced(history, peer, inside, outside)
			requireFilterWaitVerdict(t, err, test.want)
			if needsEOR != test.needsEOR {
				t.Fatalf("needs End-of-RIB = %t, want %t", needsEOR, test.needsEOR)
			}
		})
	}
}

// VALIDATES: Ze's row names the wait, its reason and its fix.
// PREVENTS: a peer that is down for another reason, or without the fix, passing.
func TestFilterDataWaitReason(t *testing.T) {
	row := func(reason, detail string) string {
		return `[{"address":"172.30.0.3","state-reason":"` + reason + `","reason-detail":"` + detail + `"}]`
	}
	const detail = "no IRR prefix list is stored for AS-V4ONLY: the IRR server did not answer; fix: update irr as-set AS-V4ONLY"
	for _, test := range []struct{ name, output, want string }{
		{"waits", row(filterWaitStateReason, detail), ""},
		{"another reason", row("connect-failed", detail), "want filter-data-wait"},
		{"no fix", row(filterWaitStateReason, "the IRR server did not answer"), "want it to hold"},
		{"another peer", strings.Replace(row(filterWaitStateReason, detail), "0.3", "0.9", 1), "shows no peer"},
	} {
		t.Run(test.name, func(t *testing.T) {
			requireFilterWaitVerdict(t, requireFilterWaitReason(test.output, "172.30.0.3", "did not answer", "update irr as-set AS-V4ONLY"), test.want)
		})
	}
}

// VALIDATES: a `show bgp peer` row as Ze prints it is read, its End-of-RIB counter included.
// PREVENTS: the checker refusing every row of a peer that sent End-of-RIB, or reading a missing count as zero.
func TestFilterDataWaitEORCount(t *testing.T) {
	row := func(fields string) string {
		return `[{"address":"172.30.0.3","state-reason":"` + filterWaitStateReason + `","reason-detail":"AS-V4ONLY",` + fields + `}]`
	}
	for _, test := range []struct {
		name, output string
		count        uint32
		want         string
	}{
		{"counted", row(`"eor-received":2`), 2, ""},
		{"none yet", row(`"eor-received":0`), 0, ""},
		{"no count", row(`"eor-sent":2`), 0, "holds no eor-received"},
	} {
		t.Run(test.name, func(t *testing.T) {
			count, err := filterWaitEORCount(test.output, "172.30.0.3")
			requireFilterWaitVerdict(t, err, test.want)
			if count != test.count {
				t.Fatalf("End-of-RIB count = %d, want %d", count, test.count)
			}
			requireFilterWaitVerdict(t, requireFilterWaitReason(test.output, "172.30.0.3", "AS-V4ONLY"), "")
		})
	}
}

// VALIDATES: the route inside the list is held and the one outside is not.
// PREVENTS: an empty table, or a table that took both, passing.
func TestFilterDataWaitTable(t *testing.T) {
	table := func(prefixes ...string) string {
		rows := make([]string, 0, len(prefixes))
		for _, prefix := range prefixes {
			rows = append(rows, `{"prefix":"`+prefix+`","family":"ipv4/unicast","attributes":{"peer":"172.30.0.3","direction":"received"}}`)
		}
		return `{"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"received"}],"routes":[` + strings.Join(rows, ",") + `]}`
	}
	for _, test := range []struct {
		name, output        string
		missing, refusedErr string
	}{
		{"inside only", table(filterWaitConfiguredInside), "", ""},
		{"both", table(filterWaitConfiguredInside, filterWaitOutside), "", "ze accepted"},
		{"none", table(), "does not hold", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			refused, err := judgeFilterWaitTable(test.output, "172.30.0.3", filterWaitConfiguredInside, filterWaitOutside)
			requireFilterWaitVerdict(t, err, test.missing)
			requireFilterWaitVerdict(t, refused, test.refusedErr)
		})
	}
}

// VALIDATES: a daemon's state is read from its answer, and a missing one is an error.
// PREVENTS: an answer without a state reading as "the session is down".
func TestFilterDataWaitDaemonState(t *testing.T) {
	const ze = "172.30.0.2"
	for _, test := range []struct {
		name, output string
		read         func(string, string) (string, error)
		state, want  string
	}{
		{"FRR", `{"172.30.0.2":{"bgpState":"Active"}}`, filterWaitFRRState, "Active", ""},
		{"FRR without a state", `{"172.30.0.2":{}}`, filterWaitFRRState, "", "no bgpState"},
		{"FRR without the neighbor", `{}`, filterWaitFRRState, "", "no neighbor"},
		{"BIRD", "ze_member  BGP\n  BGP state:          Established\n", filterWaitBIRDState, "Established", ""},
		{"BIRD without a state", "ze_member  BGP\n", filterWaitBIRDState, "", "no BGP state"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, err := test.read(test.output, ze)
			requireFilterWaitVerdict(t, err, test.want)
			if state != test.state {
				t.Fatalf("state = %q, want %q", state, test.state)
			}
		})
	}
}

// VALIDATES: the first capture listens before Ze starts.
// PREVENTS: Ze asking and dialing before the capture that judges the order.
func TestFilterDataWaitPreparation(t *testing.T) {
	peers, err := prepareFilterDataWait([]interoplab.PeerConfig{{Name: peerIRR}, {Name: "ze"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(peers[1].Prestart, filterWaitFastCapture.file()) {
		t.Fatalf("Ze's prestart does not start the capture: %q", peers[1].Prestart)
	}
	if peers[0].Prestart != "" {
		t.Fatalf("the IRR server got a prestart: %q", peers[0].Prestart)
	}
	if _, err := prepareFilterDataWait([]interoplab.PeerConfig{{Name: peerIRR}}, ""); err == nil {
		t.Fatal("a scenario without Ze was prepared")
	}
}
