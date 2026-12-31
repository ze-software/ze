// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures that a .ci drives
// Related: register_end_of_rib_table.go -- the registration of the driver of this file
// Related: plugin_fixture_gr_restart_defers.go -- the configuration, the sessions and the next hops
// Related: plugin_fixture_end_of_rib_relay.go -- the scenes of bgp-rs and bgp-rr
// Related: plugin_fixture_end_of_rib_deferred.go -- the same table in a start after `request restart`
// Related: storage_consumer_restart.go -- storageConsumerDaemon and storageConsumerCLI
// RFC: standards/rfc/short/rfc4724.md -- Sections 4, 4.1 and 4.2, the End-of-RIB follows the initial update
package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// eorTablePrefixes is the number of prefixes that the first neighbor announces.
	eorTablePrefixes = 2000

	// eorTablePage is how many of them eorTableAnnounceSelected sends before it waits.
	// On 2026-12-30 a forked bgp-rib needed between 1 and 5 ms for each one.
	eorTablePage = 250

	// eorTableCommunities makes each UPDATE about 1,000 octets long. The half of the
	// table that is unread when the second neighbor stops reading is then about one
	// megabyte, several times what the buffers of the connection hold. Ze sets its
	// send buffer to 64 KB and eorTableReadBuffer sets the other one, and Linux
	// doubles both.
	eorTableCommunities = 240
	eorTableReadBuffer  = 64 << 10

	// The second neighbor stops reading after eorTableStall prefixes. When Ze still
	// writes its own routes then, it stops once more after eorTableStallAgain.
	eorTableStall      = 1000
	eorTableStallAgain = 1300

	// What `request quiesce` answers when it runs out of time.
	eorTableQuiesceFailed = "quiesce failed for"
	eorTableNeighborOwed  = "peer " + roleIncomingDest + ": "
	eorTableOwnRoutesOwed = "its initial routes are still being written"
	eorTableNotReported   = eorTableNeighborOwed + "a peer-up replay to it has not reported done"
	eorTableWaitingFor    = eorTableNotReported + " (waiting for "
)

// eorTableReader is the second neighbor on one session. want holds the prefixes that
// Ze has for it, seen the ones that it announced so far, both as NLRI.
type eorTableReader struct {
	conn       net.Conn
	want, seen map[string]bool
}

// eorTableScene is what one daemon of endOfRIBFollowsTable runs with. sender names the
// plugin that sends the table to the second neighbor, in the words of the verdict.
type eorTableScene struct {
	config, sender    string
	firstAS, secondAS uint16
	// internalAttrs is what the first neighbor adds to each announcement: LOCAL_PREF on
	// an internal session, nothing on an external one.
	internalAttrs []byte
	// owner is the plugin whose report ze waits for before it sends the marker.
	owner string
}

// owed requires that answer, what `request quiesce` said while the second neighbor did
// not read, names the state in which a marker could leave too early: the sender of the
// table has not reported. bgp-rib reports once its routes are written, and a relay once
// its last one is, so neither can while the neighbor does not read.
func (scene *eorTableScene) owed(answer string) error {
	want := eorTableWaitingFor + scene.owner
	if !strings.Contains(answer, want) {
		return fmt.Errorf("request quiesce does not say %q while %s still sends its first routes: %s", want, scene.sender, answer)
	}
	return nil
}

// eorTableScenes builds the scene of each sender the driver can be asked for.
var eorTableScenes = map[string]func(port string) eorTableScene{
	sysribPlacementInternal: func(port string) eorTableScene { return eorTableRIBScene(port, false) },
	sysribPlacementForked:   func(port string) eorTableScene { return eorTableRIBScene(port, true) },
	eorTableRouteServer:     eorTableRouteServerScene,
	eorTableReflector:       eorTableReflectorScene,
}

func eorTableRIBScene(port string, forked bool) eorTableScene {
	scene := eorTableScene{
		config: grDeferConfig(port, forked), sender: "internal bgp-rib",
		owner: eorTableRIB, firstAS: 65001, secondAS: 65002,
	}
	if forked {
		scene.sender = "forked bgp-rib"
	}
	return scene
}

// endOfRIBFollowsTable runs one daemon that keeps no startup hold. Its goal is to
// prove that a neighbor reads the whole table and then one End-of-RIB, in its first
// session and in the next. Method: the first neighbor announces 2,000 prefixes in pages.
// The second one connects once bgp-rib selected them all, stops reading in the middle of
// the table until `request quiesce` ran out of time, and reads on. The routes come from
// bgp-rib, or from the bgp-rs or bgp-rr of plugin_fixture_end_of_rib_relay.go.
func endOfRIBFollowsTable(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/end-of-rib-follows-table <internal|forked|bgp-rs|bgp-rr> <port>")
	}
	build, known := eorTableScenes[args[0]]
	if !known {
		return fmt.Errorf("unknown sender %q: want internal, forked, bgp-rs or bgp-rr", args[0])
	}
	port := args[1]
	scene := build(port)
	dir, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	daemon, sshPort, err := storageConsumerDaemon(ctx, dir, scene.config, "end-of-rib.log")
	if err != nil {
		return err
	}
	defer daemon.stop()
	if err := eorTableSessions(ctx, sshPort, port, &scene); err != nil {
		return fmt.Errorf("%w\n%s", err, daemon.contents())
	}
	var verdict textbuf.Buffer
	verdict.Str("OK: with ").Str(scene.sender).Str(", one End-of-RIB followed the table in both sessions\n")
	_, err = os.Stderr.WriteString(verdict.String())
	return err
}

func eorTableSessions(ctx context.Context, sshPort, port string, scene *eorTableScene) error {
	first, err := grDeferConnect(ctx, port, roleIncomingSource, scene.firstAS)
	if err != nil {
		return fmt.Errorf("the session of the first neighbor: %w", err)
	}
	defer first.Close() //nolint:errcheck // owned socket, closed after every assertion
	table, err := eorTableAnnounceSelected(first, func(count int) error {
		return eorTableAwaitSelected(ctx, sshPort, count)
	}, scene.internalAttrs...)
	if err != nil {
		return err
	}
	if err := storageConsumerCLI(sshPort, grDeferQuiesce, nil); err != nil {
		return fmt.Errorf("before the second neighbor connects: %w", err)
	}

	judge := func(fence []byte) (string, error) {
		conn, err := eorTableReconnect(ctx, port, scene.secondAS)
		if err != nil {
			return "", err
		}
		defer conn.Close() //nolint:errcheck // owned socket, closed after every assertion
		return eorTableJudge(sshPort, first, conn, table, fence, scene.internalAttrs...)
	}
	answer, err := judge([]byte{24, 10, 254, 11})
	if err != nil {
		return fmt.Errorf("the first session of the second neighbor: %w", err)
	}
	if err := scene.owed(answer); err != nil {
		return err
	}
	if err := eorTableAwaitDown(ctx, sshPort); err != nil {
		return err
	}
	if _, err := judge([]byte{24, 10, 254, 12}); err != nil {
		return fmt.Errorf("the second session of the second neighbor: %w", err)
	}
	return nil
}

// eorTableReconnect brings the second neighbor up. Ze can refuse it while it still ends
// the session before, so a session that does not come up is tried again. The caller MUST
// close the connection.
func eorTableReconnect(ctx context.Context, port string, asn uint16) (net.Conn, error) {
	var conn net.Conn
	var refused error
	if err := grDeferAwait(ctx, "the session", func() (bool, error) {
		conn, refused = grDeferConnect(ctx, port, roleIncomingDest, asn)
		return refused == nil, nil
	}); err != nil {
		return nil, errors.Join(err, refused)
	}
	return conn, nil
}

// endOfRIBAfterRestart judges the same order in a start after `request restart`, with
// both neighbors up. The selection waits for the End-of-RIB of both, so Ze has nothing
// to send to the second one before it.
func endOfRIBAfterRestart(_ context.Context, run *grDeferRun) error {
	table, err := eorTableAnnounce(run.first)
	if err != nil {
		return err
	}
	if err := grDeferEndOfRIB(run.first); err != nil {
		return err
	}
	if err := grDeferEndOfRIB(run.second); err != nil {
		return err
	}
	if _, err := eorTableJudge(run.sshPort, run.first, run.second, table, []byte{24, 10, 254, 11}); err != nil {
		return err
	}
	status, err := run.status()
	if err != nil {
		return err
	}
	if status.Reason != "converged" {
		return fmt.Errorf("the hold did not end with the second End-of-RIB: %+v", status)
	}
	_, err = os.Stderr.WriteString("OK: after request restart, one End-of-RIB followed the table\n")
	return err
}

// eorTableAnnounce sends the whole table of the first neighbor at once, and answers its
// prefixes.
func eorTableAnnounce(conn net.Conn) (map[string]bool, error) {
	table, updates := eorTableUpdates()
	return table, eorTableSend(conn, updates)
}

// eorTableAnnounceSelected sends the table of the first neighbor in pages of
// eorTablePage prefixes, and answers its prefixes. selected MUST return nil only once
// Ze selected count prefixes: the next page waits for that.
//
// A forked bgp-rib installs each route that it selects with a request of its own, while
// it handles the UPDATE. Ze gives it five seconds for the events of one delivery, and a
// table that comes at once can take longer. `request quiesce` then fails for as long as
// that bgp-rib runs, so the test would end before the second neighbor connects.
func eorTableAnnounceSelected(conn net.Conn, selected func(count int) error, internalAttrs ...byte) (map[string]bool, error) {
	table, updates := eorTableUpdates(internalAttrs...)
	sent := 0
	for page := range slices.Chunk(updates, eorTablePage) {
		if err := eorTableSend(conn, page); err != nil {
			return nil, err
		}
		sent += len(page)
		if err := selected(sent); err != nil {
			return nil, err
		}
	}
	return table, nil
}

// eorTableAttributes answers ORIGIN, AS_PATH and NEXT_HOP of the first neighbor, then
// internalAttrs.
func eorTableAttributes(internalAttrs []byte) []byte {
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, byte(len(grDeferFirstPath))} //nolint:gosec // the path is a few octets
	attrs = append(attrs, grDeferFirstPath...)
	attrs = append(attrs, 0x40, 3, 4, 192, 0, 2, 1)
	return append(attrs, internalAttrs...)
}

// eorTableUpdates answers the prefixes of the table, and one UPDATE for each of them.
// The last community of each UPDATE is its own. With equal
// attributes, what was left of a relayed table fitted into the buffers of the connection
// (seen on 2026-12-31 with bgp-rs and bgp-rr).
func eorTableUpdates(internalAttrs ...byte) (table map[string]bool, updates [][]byte) {
	attrs := append(eorTableAttributes(internalAttrs), 0xd0, 8) // COMMUNITIES with a two-octet length.
	attrs = binary.BigEndian.AppendUint16(attrs, 4*eorTableCommunities)
	for value := range uint32(eorTableCommunities - 1) {
		attrs = binary.BigEndian.AppendUint32(attrs, 65001<<16|value)
	}
	shared := len(attrs)

	table = make(map[string]bool, eorTablePrefixes)
	updates = make([][]byte, 0, eorTablePrefixes)
	for index := range uint16(eorTablePrefixes) {
		nlri := binary.BigEndian.AppendUint16([]byte{24, 10}, 240<<8+index)
		table[string(nlri)] = true
		attrs = binary.BigEndian.AppendUint32(attrs[:shared], 65001<<16|uint32(eorTableCommunities+index))
		updates = append(updates, message.PackTo(&message.Update{PathAttributes: attrs, NLRI: nlri}, nil))
	}
	return table, updates
}

func eorTableSend(conn net.Conn, updates [][]byte) error {
	if err := conn.SetWriteDeadline(time.Now().Add(WaitBudget(30, 30*time.Second))); err != nil {
		return err
	}
	if _, err := conn.Write(bytes.Join(updates, nil)); err != nil {
		return fmt.Errorf("send the table of the first neighbor: %w", err)
	}
	return conn.SetWriteDeadline(time.Time{})
}

// eorTableAwaitSelected waits until bgp-rib selected count prefixes.
func eorTableAwaitSelected(ctx context.Context, sshPort string, count int) error {
	return eorTableAwaitCount(ctx, sshPort, "the prefixes of the first neighbor selected", "show rib | limit protocol bgp | best | count", count)
}

// eorTableAwaitCount waits until command, which ends in `| count`, answers count.
func eorTableAwaitCount(ctx context.Context, sshPort, what, command string, count int) error {
	return grDeferAwait(ctx, what, func() (bool, error) {
		var answer struct {
			Count *int `json:"count"`
		}
		if err := storageConsumerCLI(sshPort, command, &answer); err != nil {
			return false, err
		}
		if answer.Count == nil {
			return false, errors.New("the answer has no count")
		}
		return *answer.Count == count, nil
	})
}

// eorTableAwaitDown waits until Ze ended the session of the second neighbor.
func eorTableAwaitDown(ctx context.Context, sshPort string) error {
	return grDeferAwait(ctx, "the end of the first session of the second neighbor", func() (bool, error) {
		var answer any
		if err := storageConsumerCLI(sshPort, bgpPeerRowsCommand(roleIncomingDest), &answer); err != nil {
			return false, err
		}
		rows, err := bgpPeerRowsOf(answer)
		if err != nil {
			return false, err
		}
		if len(rows) != 1 {
			return false, fmt.Errorf("show bgp peer has %d rows for %s, want 1", len(rows), roleIncomingDest)
		}
		state, ok := rows[0][fieldState].(string)
		if !ok {
			return false, fmt.Errorf("the row of %s has no %s", roleIncomingDest, fieldState)
		}
		return state != stateEstablished, nil
	})
}

// eorTableJudge requires that conn delivers every prefix of table, then one End-of-RIB
// and, before the prefix fence that the first neighbor announces after it, no second
// one. It adds fence to table, and answers what `request quiesce` said while the second
// neighbor did not read.
//
// The stop makes an early marker certain instead of likely. A route writer of Ze is
// then blocked on the full connection, with a large part of the table behind it, for the
// ten seconds of the quiesce. A marker that waits for no owner is by then either sent,
// or next in line for the connection.
func eorTableJudge(sshPort string, first, conn net.Conn, table map[string]bool, fence []byte, internalAttrs ...byte) (string, error) {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return "", fmt.Errorf("the session of the second neighbor is a %T, want a TCP connection", conn)
	}
	if err := tcp.SetReadBuffer(eorTableReadBuffer); err != nil {
		return "", err
	}
	reader := &eorTableReader{conn: conn, want: table, seen: make(map[string]bool, len(table)+1)}
	if err := reader.readPrefixes(eorTableStall); err != nil {
		return "", err
	}
	answer, err := reader.stall(sshPort)
	if err != nil {
		return "", err
	}
	if strings.Contains(answer, eorTableOwnRoutesOwed) {
		// Ze had not written its own routes when the neighbor stopped reading. They
		// were next in line during the stop, so they are out at this one.
		if err := reader.readPrefixes(eorTableStallAgain); err != nil {
			return "", err
		}
		if answer, err = reader.stall(sshPort); err != nil {
			return "", err
		}
	}
	if err := reader.readPrefixes(len(table)); err != nil {
		return "", err
	}
	if err := reader.readMarker(); err != nil {
		return "", err
	}

	table[string(fence)] = true
	announcement := &message.Update{PathAttributes: eorTableAttributes(internalAttrs), NLRI: fence}
	if _, err := first.Write(message.PackTo(announcement, nil)); err != nil {
		return "", fmt.Errorf("announce the prefix after the End-of-RIB: %w", err)
	}
	return answer, reader.readFence(fence)
}

// stall reads nothing until `request quiesce` ran out of time, and answers its refusal.
func (r *eorTableReader) stall(sshPort string) (string, error) {
	return r.stalled(storageConsumerCLI(sshPort, grDeferQuiesce, nil))
}

// stalled answers the text of refusal when it proves that Ze waited for the second
// neighbor. A quiesce that failed for something else alone, such as a plugin that missed
// an event, can come back at once, and then the neighbor stopped reading for no time.
func (r *eorTableReader) stalled(refusal error) (string, error) {
	if refusal == nil {
		return "", fmt.Errorf("request quiesce ended while the second neighbor had read %d of %d prefixes: the rest fits into the buffers of the connection, so this test cannot judge the order", len(r.seen), len(r.want))
	}
	if !strings.Contains(refusal.Error(), eorTableQuiesceFailed) {
		return "", refusal
	}
	if !strings.Contains(refusal.Error(), eorTableNeighborOwed) {
		return "", fmt.Errorf("request quiesce did not wait for the second neighbor, which had read %d of %d prefixes, so this test cannot judge the order: %w", len(r.seen), len(r.want), refusal)
	}
	return refusal.Error(), nil
}

// readPrefixes reads until Ze announced count prefixes. An End-of-RIB before that is
// the defect that the test looks for.
func (r *eorTableReader) readPrefixes(count int) error {
	for len(r.seen) < count {
		marker, err := r.next()
		if err != nil {
			return err
		}
		if marker {
			return fmt.Errorf("the End-of-RIB came after %d of %d prefixes, want it after the last one", len(r.seen), len(r.want))
		}
	}
	return nil
}

// readMarker reads until the End-of-RIB.
func (r *eorTableReader) readMarker() error {
	for {
		marker, err := r.next()
		if err != nil {
			return fmt.Errorf("no End-of-RIB followed the table: %w", err)
		}
		if marker {
			return nil
		}
	}
}

// readFence reads until Ze announced fence, and refuses another End-of-RIB before it.
func (r *eorTableReader) readFence(fence []byte) error {
	for !r.seen[string(fence)] {
		marker, err := r.next()
		if err != nil {
			return fmt.Errorf("the prefix announced after the End-of-RIB: %w", err)
		}
		if marker {
			return errors.New("ze sent a second End-of-RIB for the family")
		}
	}
	return nil
}

// next reads one UPDATE and records its prefixes. It answers true for an End-of-RIB.
func (r *eorTableReader) next() (bool, error) {
	update, err := atomicAggregatePolicyRead(r.conn)
	if err != nil {
		return false, fmt.Errorf("read an UPDATE after %d of %d prefixes: %w", len(r.seen), len(r.want), err)
	}
	if update.IsEndOfRIBAnyFamily() {
		return true, nil
	}
	withdrawn, err := eorTableSplit(update.WithdrawnRoutes)
	if err != nil {
		return false, err
	}
	for _, prefix := range withdrawn {
		delete(r.seen, prefix)
	}
	announced, err := eorTableSplit(update.NLRI)
	if err != nil {
		return false, err
	}
	for _, prefix := range announced {
		if !r.want[prefix] {
			return false, fmt.Errorf("ze announced %x, which the first neighbor did not send", prefix)
		}
		r.seen[prefix] = true
	}
	return false, nil
}

// eorTableSplit answers each prefix of an IPv4 section of an UPDATE as its NLRI.
func eorTableSplit(section []byte) ([]string, error) {
	var prefixes []string
	for rest := section; len(rest) > 0; {
		size := 1 + (int(rest[0])+7)/8
		if size > len(rest) {
			return nil, fmt.Errorf("ze sent a truncated prefix: %x", section)
		}
		prefixes = append(prefixes, string(rest[:size]))
		rest = rest[size:]
	}
	return prefixes, nil
}
