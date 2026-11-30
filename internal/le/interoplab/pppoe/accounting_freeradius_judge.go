// Design: docs/architecture/testing/interop.md -- PPPoE accounting against FreeRADIUS
// Related: accounting_freeradius.go -- the scenario that reads the two detail files
//
// The verdict is a pure function of what FreeRADIUS wrote, so
// accounting_freeradius_judge_test.go judges it on detail text with no Docker.
//
// The detail format is rlm_detail's at the lab's 3.2.10: detail_do writes the
// header line, then one line per attribute through vp_print (a tab, then
// "Name = value"), then "\tTimestamp = N" and a blank line. value_data_prints
// quotes a string, prints an integer by its dictionary VALUE name when it has
// one (Start, Interim-Update, Stop, User-Request) and octets as "0x" and hex.
// mod_authorize logs the request packet with a Packet-Type line first;
// mod_accounting logs it in compatibility mode, with none.

//go:build ze_l2tp

package pppoe

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	attrAcctStatusType = "Acct-Status-Type"
	attrAcctSessionID  = "Acct-Session-Id"
	attrNASPort        = "NAS-Port"
	attrNASPortID      = "NAS-Port-Id"
	attrCallingStation = "Calling-Station-Id"
	attrClass          = "Class"
	attrPacketType     = "Packet-Type"
	attrUserName       = "User-Name"
	attrTerminateCause = "Acct-Terminate-Cause"

	acctStatusStart   = "Start"
	acctStatusInterim = "Interim-Update"
	acctStatusStop    = "Stop"

	// accountingNASIdentifier is ze.conf's nas-identifier, which its
	// nas-port-id-format expands as {nas-id}.
	accountingNASIdentifier = "bng1"

	// accountingPacketSlack bounds the network-phase packets a direction may
	// carry beyond the Echo traffic the checker sent.
	accountingPacketSlack = 10
)

// counterAttributes are the four counters every Interim-Update and Stop
// carry (spec-lifecycle-invariants AC-24).
var counterAttributes = [...]string{
	"Acct-Input-Octets", "Acct-Output-Octets", "Acct-Input-Packets", "Acct-Output-Packets",
}

// gigawordAttributes are absent from every record of this scenario: no count
// reaches 2^32, and Ze sends a Gigawords attribute only when its count
// wrapped (AC-32's survivor, RFC 2869 Sections 5.1 and 5.2).
var gigawordAttributes = [...]string{"Acct-Input-Gigawords", "Acct-Output-Gigawords"}

// accountingClass is the Class pair the scenario's users file returns, in its
// order, as the detail file prints octets.
var accountingClass = []string{"0x7a652d7070706f652d636c617373", "0x00ff7f80"}

// accountingFacts is what the records must name, read from the peers.
type accountingFacts struct {
	sid       int
	ifindex   int
	clientMAC string
}

// portLabels are a session's NAS-Port and NAS-Port-Id as one record prints them.
type portLabels struct {
	port   string
	portID string
}

// accountingSession is one Acct-Session-Id's records, in the order the server
// wrote them.
type accountingSession struct {
	start    detailRecord
	interims []detailRecord
	stop     detailRecord
}

// detailRecord is one block of a detail file: each attribute's values, in the
// order the block printed them, quotes removed.
type detailRecord struct {
	attributes map[string][]string
}

// value answers the first value of name, and false when the record has none.
func (r detailRecord) value(name string) (string, bool) {
	values := r.attributes[name]
	if len(values) == 0 {
		return "", false
	}
	return values[0], true
}

// count answers name as a 32-bit count, and refuses an absent or unreadable one.
func (r detailRecord) count(name string) (uint64, error) {
	text, held := r.value(name)
	if !held {
		return 0, fmt.Errorf("carries no %s", name)
	}
	n, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s %q is not a 32-bit count: %w", name, text, err)
	}
	return n, nil
}

// parseDetailRecords splits a detail file into its blocks. A line without
// " = " (the header, the blank line) ends the block before it.
func parseDetailRecords(text string) []detailRecord {
	var records []detailRecord
	current := detailRecord{attributes: map[string][]string{}}
	for line := range strings.SplitSeq(text+"\n\n", "\n") {
		name, value, found := strings.Cut(strings.TrimSpace(line), " = ")
		if !found {
			if len(current.attributes) != 0 {
				records = append(records, current)
				current = detailRecord{attributes: map[string][]string{}}
			}
			continue
		}
		current.attributes[name] = append(current.attributes[name], strings.Trim(value, `"`))
	}
	return records
}

// judgeAccounting answers nil when the server holds exactly one accounting
// session for the subscriber, Start then at least one Interim-Update then
// Stop, under one Acct-Session-Id that opens with the session's labels; every
// record carries the Access-Request's NAS-Port and NAS-Port-Id, the client's
// MAC as Calling-Station-Id and the Access-Accept's Class pair; and the
// counters follow the traffic the checker sent.
func judgeAccounting(facts accountingFacts, accounting, access []detailRecord) error {
	labels, err := accessLabels(facts, access)
	if err != nil {
		return err
	}
	session, err := oneAccountingSession(facts, accounting)
	if err != nil {
		return err
	}
	for _, record := range accounting {
		if err := judgeRecordLabels(facts, labels, record); err != nil {
			return err
		}
	}
	return judgeCounters(session)
}

// accessLabels answers the NAS-Port and NAS-Port-Id every Access-Request for
// the subscriber carried, and refuses labels other than the session's.
func accessLabels(facts accountingFacts, access []detailRecord) (portLabels, error) {
	var tb textbuf.Buffer
	want := portLabels{
		port: tb.Int(int64(facts.sid)).String(),
		portID: tb.Reset().Str(accountingNASIdentifier).Byte(':').Int(int64(facts.ifindex & 0xffff)).
			Byte('.').Int(int64(facts.sid)).String(),
	}
	requests := 0
	for _, record := range access {
		packet, _ := record.value(attrPacketType)
		if packet != "Access-Request" {
			continue
		}
		user, _ := record.value(attrUserName)
		if user != pppdUsername {
			continue
		}
		requests++
		got := portLabels{}
		got.port, _ = record.value(attrNASPort)
		got.portID, _ = record.value(attrNASPortID)
		if got != want {
			return portLabels{}, fmt.Errorf("the Access-Request for %s carried NAS-Port %q and NAS-Port-Id %q, want %q and %q",
				pppdUsername, got.port, got.portID, want.port, want.portID)
		}
	}
	if requests == 0 {
		return portLabels{}, fmt.Errorf("FreeRADIUS recorded no Access-Request for %s", pppdUsername)
	}
	return want, nil
}

// oneAccountingSession requires every accounting record to carry one
// Acct-Session-Id, opening with "<ifindex>-<session ID>-" as the
// Access-Request's labels do, in the order Start, Interim-Update..., Stop.
func oneAccountingSession(facts accountingFacts, accounting []detailRecord) (accountingSession, error) {
	if len(accounting) < 3 {
		return accountingSession{}, fmt.Errorf("FreeRADIUS recorded %d Accounting-Requests, want a Start, an Interim-Update and a Stop",
			len(accounting))
	}
	id, _ := accounting[0].value(attrAcctSessionID)
	var tb textbuf.Buffer
	prefix := tb.Int(int64(facts.ifindex & 0xffff)).Byte('-').Int(int64(facts.sid)).Byte('-').String()
	if !strings.HasPrefix(id, prefix) {
		return accountingSession{}, fmt.Errorf("Acct-Session-Id %q does not open with the session's labels %q", id, prefix)
	}
	statuses := make([]string, 0, len(accounting))
	for _, record := range accounting {
		got, _ := record.value(attrAcctSessionID)
		if got != id {
			return accountingSession{}, fmt.Errorf("two accounting sessions: Acct-Session-Id %q beside %q", got, id)
		}
		status, _ := record.value(attrAcctStatusType)
		statuses = append(statuses, status)
	}
	last := len(statuses) - 1
	if statuses[0] != acctStatusStart {
		return accountingSession{}, fmt.Errorf("records %v: the first is not a Start", statuses)
	}
	if statuses[last] != acctStatusStop {
		return accountingSession{}, fmt.Errorf("records %v: the last is not a Stop", statuses)
	}
	for _, status := range statuses[1:last] {
		if status != acctStatusInterim {
			return accountingSession{}, fmt.Errorf("records %v: want one Start, Interim-Updates and one Stop", statuses)
		}
	}
	return accountingSession{start: accounting[0], interims: accounting[1:last], stop: accounting[last]}, nil
}

// judgeRecordLabels requires one record to carry the Access-Request's labels,
// the client's MAC and the Class pair, and no Gigawords.
func judgeRecordLabels(facts accountingFacts, labels portLabels, record detailRecord) error {
	status, _ := record.value(attrAcctStatusType)
	got := portLabels{}
	got.port, _ = record.value(attrNASPort)
	got.portID, _ = record.value(attrNASPortID)
	if got != labels {
		return fmt.Errorf("the %s carried NAS-Port %q and NAS-Port-Id %q, the Access-Request %q and %q",
			status, got.port, got.portID, labels.port, labels.portID)
	}
	station, _ := record.value(attrCallingStation)
	if station != facts.clientMAC {
		return fmt.Errorf("the %s carried Calling-Station-Id %q, want the client's MAC %q", status, station, facts.clientMAC)
	}
	class := make([]string, 0, len(record.attributes[attrClass]))
	for _, value := range record.attributes[attrClass] {
		class = append(class, strings.ToLower(value))
	}
	if !slices.Equal(class, accountingClass) {
		return fmt.Errorf("the %s carried Class %v, want the Access-Accept's %v in its order", status, class, accountingClass)
	}
	for _, name := range gigawordAttributes {
		if value, held := record.value(name); held {
			return fmt.Errorf("the %s carried %s %s, though no count reached 2^32", status, name, value)
		}
	}
	return nil
}

// judgeCounters requires the Start to carry no counter, each later record all
// four, cumulative (RFC 2869 Section 2.1), the first Interim-Update one round
// of Echo traffic and the Stop two, and the Stop the User Request cause.
func judgeCounters(session accountingSession) error {
	for _, name := range counterAttributes {
		if value, held := session.start.value(name); held {
			return fmt.Errorf("the Start carried %s %s", name, value)
		}
	}
	previous := [len(counterAttributes)]uint64{}
	later := append(slices.Clone(session.interims), session.stop)
	for index, record := range later {
		status, _ := record.value(attrAcctStatusType)
		var counts [len(counterAttributes)]uint64
		for slot, name := range counterAttributes {
			n, err := record.count(name)
			if err != nil {
				return fmt.Errorf("the %s %w", status, err)
			}
			if n < previous[slot] {
				return fmt.Errorf("the %s counts %s %d below the record before it, %d", status, name, n, previous[slot])
			}
			counts[slot] = n
		}
		previous = counts
		rounds := roundsBefore(index, len(later))
		if rounds == 0 {
			continue
		}
		if err := judgeRound(status, counts, rounds); err != nil {
			return err
		}
	}
	cause, _ := session.stop.value(attrTerminateCause)
	if cause != "User-Request" {
		return fmt.Errorf("the Stop carried Acct-Terminate-Cause %q, want User-Request for pppd's own teardown", cause)
	}
	return nil
}

// roundsBefore answers how many Echo rounds a counted record follows: the
// Stop (the last) follows both, the first Interim-Update the first, and a
// later Interim-Update is bounded only by being cumulative, so it answers 0.
func roundsBefore(index, records int) uint64 {
	if index == records-1 {
		return 2
	}
	if index == 0 {
		return 1
	}
	return 0
}

// judgeRound bounds one record's counts by the Echo rounds sent before it:
// each round is accountingPings Echo-Requests in and as many Echo-Replies out,
// each an IPv4 packet of accountingPingPacket octets.
func judgeRound(status string, counts [len(counterAttributes)]uint64, rounds uint64) error {
	packets := rounds * accountingPings
	octets := packets * accountingPingPacket
	for slot, name := range counterAttributes {
		if strings.HasSuffix(name, "-Octets") {
			if counts[slot] < octets {
				return fmt.Errorf("the %s counts %s %d, fewer than the %d its %d Echo rounds carried",
					status, name, counts[slot], octets, rounds)
			}
			continue
		}
		if counts[slot] < packets {
			return fmt.Errorf("the %s counts %s %d, fewer than the %d its %d Echo rounds carried",
				status, name, counts[slot], packets, rounds)
		}
		if counts[slot] > packets+accountingPacketSlack {
			return fmt.Errorf("the %s counts %s %d, more than %d Echo packets and %d of slack",
				status, name, counts[slot], packets, accountingPacketSlack)
		}
	}
	return nil
}
