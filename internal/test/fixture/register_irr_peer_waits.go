// Design: docs/architecture/bgp/filter-irr.md -- the observers of a peer that waits for its IRR list
// Related: irr_live_policy_fixture.go -- irrReload, irrAwaitNoSession and the policies of a running session
// Related: irr_session_policy_fixture.go -- irrPolicy and the readers used here
// Related: irr_commit_gate_fixture.go -- irrAppendHeader, irrExpectMessage, the BGP framing of irr-member

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	irrDataWait = "filter-data-wait"

	// irrMemberOpened is the file plugin/irr-member writes when it has read ze's
	// OPEN.
	irrMemberOpened = "member-opened"
	// irrMemberAsked is the file plugin/irr-member writes when it answers a
	// ROUTE-REFRESH.
	irrMemberAsked = "member-asked"
	// irrListGone releases a peer's routes once its session is up and the filter
	// enforces no list for it.
	irrListGone = "irr-list-gone"
	// irrMayAnswer starts the mock IRR server of irr-first-add-readmits.ci.
	irrMayAnswer = "irr-may-answer"

	irrBGPTypeRefresh = 5
)

func init() {
	observers := map[string]ObserverScenario{
		"plugin/filter-irr-peer-waits":              irrPeerWaits,
		"plugin/filter-irr-peer-waits-unreachable":  irrPeerWaitsUnreachable,
		"plugin/filter-irr-dynamic-waits":           irrDynamicWaits,
		"plugin/filter-irr-dynamic-member-readmits": irrDynamicMemberReadmits,
		"reload/irr-first-add-readmits":             irrFirstAddReadmits,
	}
	for name, scenario := range observers {
		n, s := name, scenario
		Register(n, func(ctx context.Context, _ []string) error {
			return Observe(ctx, n, &sdk.Registration{}, s)
		}, StopsDaemon)
	}
	Register("plugin/irr-member", irrMemberSpeaker)
}

// irrPeerWaits observes test/plugin/filter-irr-peer-waits.ci. Its goal is to
// prove that a configured peer starts only once its list is stored, and then by
// itself. Method: read the wait while the mock IRR holds its answer, then wait
// for the list, the session and the end of the peer's script. The Adj-RIB-In must
// hold the listed prefix alone. The peer's script refuses a ROUTE-REFRESH, so the
// prefix was accepted the one time the peer sent it.
func irrPeerWaits(ctx context.Context, p *sdk.Plugin) error {
	row, err := irrAwaitDataWait(ctx, p, irrTestASSet, "fix: ze update irr as-set "+irrTestASSet)
	if err != nil {
		return err
	}
	if row["peer-state"] != "idle-hold" {
		return fmt.Errorf("the waiting peer is %v, want idle-hold: %s", row["peer-state"], text07(row))
	}
	if sessions := number07(row[fieldConnectionsEstablished]); sessions != 0 {
		return fmt.Errorf("the waiting peer had %d sessions already: %s", sessions, text07(row))
	}

	listed := irrPolicy{peers: []string{"waits"}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	if err := irrAwaitSlowPolicy(ctx, p, listed); err != nil {
		return err
	}
	if err := irrScriptJudged(ctx, p, addrLoopback); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{addrLoopback: {irrListedPrefix}}); err != nil {
		return err
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: the peer waited for ").Str(irrTestASSet).Str(" and its first UPDATE was accepted\n").StdErr() //nolint:errcheck // stderr is the report channel; the verdict is already decided
	return nil
}

// irrPeerWaitsUnreachable observes
// test/plugin/filter-irr-peer-waits-unreachable.ci. Its goal is to prove what an
// operator sees, and can do, when no server gives the list. Method: read the
// reason of the waiting peer beside a second peer that needs no list, then commit
// `session irr enabled false` and require the first peer up with every route it
// sent, the one AS-TEST does not list included.
func irrPeerWaitsUnreachable(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeersEOR08(ctx, p, addrLoopbackSecond); err != nil {
		return err
	}
	if _, err := irrAwaitDataWait(ctx, p, irrTestASSet, "did not answer", "fix: ze update irr as-set "+irrTestASSet); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{addrLoopbackSecond: {irrV4OnlyPrefix}}); err != nil {
		return fmt.Errorf("while the first peer waits: %w", err)
	}

	if err := irrReload(ctx, p, irrReloadOK); err != nil {
		return err
	}
	if err := irrScriptJudged(ctx, p, addrLoopback); err != nil {
		return fmt.Errorf("after the commit of `session irr enabled false`: %w", err)
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{
		addrLoopback:       {irrListedPrefix, irrCustomersPrefix},
		addrLoopbackSecond: {irrV4OnlyPrefix},
	}); err != nil {
		return fmt.Errorf("after the commit of `session irr enabled false`: %w", err)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback, addrLoopbackSecond); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: the peer said why it waited, and the opt-out started it unfiltered\n").StdErr() //nolint:errcheck // stderr is the report channel; the verdict is already decided
	return nil
}

// irrDynamicWaits observes test/plugin/filter-irr-dynamic-waits.ci. Its goal is
// to prove that ze answers the OPEN of a listen-range member only once the list of
// the AS number in it is stored. Method: the mock IRR holds its answer, and it is
// asked only because of that OPEN. During the hold the peer must show the wait and
// plugin/irr-member must not have read an OPEN of ze. After it, the member's one
// UPDATE leaves its listed prefix alone in the Adj-RIB-In; irr-member fails on a
// ROUTE-REFRESH.
func irrDynamicWaits(ctx context.Context, p *sdk.Plugin) error {
	// The first reason names the AS number, a later one the AS-SET it registers.
	if _, err := irrAwaitDataWait(ctx, p, "no IRR prefix list is stored for AS", "fix: ze update irr as"); err != nil {
		return err
	}
	if _, err := os.Stat(irrMemberOpened); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("ze sent its OPEN while the member waited for its list (stat %s: %w)", irrMemberOpened, err)
	}
	member := irrFirstMember()
	if err := irrAwaitSlowPolicy(ctx, p, member); err != nil {
		return fmt.Errorf("%w; %s", err, irrMemberEvidence(ctx, p))
	}
	if err := irrScriptJudged(ctx, p, addrLoopback); err != nil {
		return fmt.Errorf("%w; %s", err, irrMemberEvidence(ctx, p))
	}
	if err := irrMemberIsFiltered(ctx, p, member, irrListedPrefix, irrMemberSecondPrefix); err != nil {
		return fmt.Errorf("%w; %s", err, irrMemberEvidence(ctx, p))
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: ze answered the member's OPEN once the list of its AS was stored\n").StdErr() //nolint:errcheck // stderr is the report channel; the verdict is already decided
	return nil
}

// irrDynamicMemberReadmits observes
// test/plugin/filter-irr-dynamic-member-readmits.ci. Its goal is to prove that a
// listen-range member gets back the route it was refused while the list of its AS
// was missing. Method: the member's list is removed under its session, and only
// then does it send its one UPDATE. The Adj-RIB-In must stay empty and the session
// up. Once the list is stored again the member's listed prefix must be there alone,
// and irr-member must have written that ze asked for its routes, which it had not
// written before.
func irrDynamicMemberReadmits(ctx context.Context, p *sdk.Plugin) error {
	member := irrFirstMember()
	if err := waitPeersEOR08(ctx, p, addrLoopback); err != nil {
		return fmt.Errorf("%w; %s", err, irrMemberEvidence(ctx, p))
	}
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{member}); err != nil {
		return err
	}
	if err := irrClearNamesTheFilter(ctx, p); err != nil {
		return err
	}
	cleared := member
	cleared.status = irrPolicyPending
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{cleared}); err != nil {
		return fmt.Errorf("after the clear: %w", err)
	}
	if err := writeAtomicFile(irrListGone, []byte("ok"), 0o600); err != nil {
		return err
	}
	if err := irrRefusedInSession(ctx, p); err != nil {
		return err
	}
	if _, err := os.Stat(irrMemberAsked); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("ze asked for the routes before the list was stored (stat %s: %w)", irrMemberAsked, err)
	}

	if err := irrFetchAgain(ctx, p); err != nil {
		return err
	}
	if err := irrMemberIsFiltered(ctx, p, member, irrListedPrefix, irrMemberSecondPrefix); err != nil {
		return fmt.Errorf("once the list is stored: %w; %s", err, irrMemberEvidence(ctx, p))
	}
	if _, err := os.Stat(irrMemberAsked); err != nil {
		return fmt.Errorf("the route is there, and ze never asked for it again: %w", err)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: the member's refused route came in by ROUTE-REFRESH once its list was stored\n").StdErr() //nolint:errcheck // stderr is the report channel; the verdict is already decided
	return nil
}

// irrFirstAddReadmits observes test/reload/irr-first-add-readmits.ci. Its goal is
// to prove that a filter added to a running session never ends it, although no
// list is stored. Method: the IRR server starts only when this observer says so.
// The commit adds the filter, the peer then sends its route, which is refused, and
// the session must still be the first one. The server then starts, and the route
// must come in by ROUTE-REFRESH, which the peer's script requires.
func irrFirstAddReadmits(ctx context.Context, p *sdk.Plugin) error {
	if err := waitPeersEOR08(ctx, p, addrLoopback); err != nil {
		return err
	}
	if err := irrReload(ctx, p, irrReloadOK); err != nil {
		return err
	}
	added := irrPolicy{peers: []string{irrMovingPeer}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyPending}
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{added}); err != nil {
		return fmt.Errorf("after the commit that adds the filter: %w", err)
	}
	if err := writeAtomicFile(irrListGone, []byte("ok"), 0o600); err != nil {
		return err
	}
	if err := irrRefusedInSession(ctx, p); err != nil {
		return err
	}

	if err := writeAtomicFile(irrMayAnswer, []byte("ok"), 0o600); err != nil {
		return err
	}
	if err := irrFetchAgain(ctx, p); err != nil {
		return err
	}
	if err := irrAwaitStoredRoutes(ctx, p, map[string][]string{addrLoopback: {irrListedPrefix}}); err != nil {
		return fmt.Errorf("once the list is stored: %w", err)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback); err != nil {
		return err
	}
	_ = textbuf.New().Str("OK: the filter was added to the running session, and the route it refused came in with the list\n").StdErr() //nolint:errcheck // stderr is the report channel; the verdict is already decided
	return nil
}

// irrFirstMember is the policy of the member of AS 65003 once its list is stored.
func irrFirstMember() irrPolicy {
	return irrPolicy{peers: []string{irrMemberName}, asn: irrMemberFirstASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeeringDB, status: irrPolicyOK}
}

// irrRefusedInSession waits for the End-of-RIB behind the routes that the peer at
// 127.0.0.1 sent while no list was stored, which the session counts after the
// verdict on them. It requires the Adj-RIB-In empty and the session still the
// first one.
func irrRefusedInSession(ctx context.Context, p *sdk.Plugin) error {
	if !waitPeerCounter08(ctx, p, addrLoopback, "eor-received", 1, 40) {
		return errors.New("the End-of-RIB behind the refused routes never arrived")
	}
	if err := irrAwaitStoredRoutes(ctx, p, nil); err != nil {
		return fmt.Errorf("while no list is stored: %w", err)
	}
	if err := irrRequireOneSession(ctx, p, addrLoopback); err != nil {
		return fmt.Errorf("while no list is stored: %w", err)
	}
	return nil
}

// irrAwaitDataWait polls the peer at 127.0.0.1 until it waits for filter data with a detail
// that holds every part. The engine asks the filter again every 10 seconds, so a
// detail that depends on an outcome can take that long.
func irrAwaitDataWait(ctx context.Context, p *sdk.Plugin, parts ...string) (map[string]any, error) {
	var row map[string]any
	problem := errors.New("the peer was never read")
	if Poll(ctx, 150, 200*time.Millisecond, func() bool {
		row, problem = peerRow07(ctx, p, addrLoopback)
		if problem != nil {
			return false
		}
		problem = irrMatchDataWait(row, parts)
		return problem == nil
	}) {
		return row, nil
	}
	return nil, fmt.Errorf("peer %s: %w", addrLoopback, problem)
}

// irrMatchDataWait says what row lacks of a peer that waits for filter data.
func irrMatchDataWait(row map[string]any, parts []string) error {
	if row["state-reason"] != irrDataWait {
		return fmt.Errorf("state-reason %v, want %s: %s", row["state-reason"], irrDataWait, text07(row))
	}
	detail, _ := row["reason-detail"].(string)
	for _, part := range parts {
		if !strings.Contains(detail, part) {
			return fmt.Errorf("reason-detail %q does not say %q", detail, part)
		}
	}
	return nil
}

// irrAwaitSlowPolicy waits for the one policy to be enforced, for longer than the
// mock IRR holds its answer (--delay-first).
func irrAwaitSlowPolicy(ctx context.Context, p *sdk.Plugin, want irrPolicy) error {
	mismatch := errors.New("the command was never sent")
	if Poll(ctx, 125, 200*time.Millisecond, func() bool {
		mismatch = irrMatchPolicies(command07(ctx, p, cmdShowBGPIRR), []irrPolicy{want})
		return mismatch == nil
	}) {
		return nil
	}
	return fmt.Errorf("%s: %w", cmdShowBGPIRR, mismatch)
}

// irrScriptJudged waits until the peer is up and the End-of-RIB that ends its
// script is counted. The session counts it after the import verdict on every
// UPDATE before it.
func irrScriptJudged(ctx context.Context, p *sdk.Plugin, address string) error {
	if err := waitPeersEOR08(ctx, p, address); err != nil {
		return err
	}
	if !waitPeerCounter08(ctx, p, address, "eor-received", 1, 40) {
		return fmt.Errorf("the End-of-RIB of %s never arrived", address)
	}
	return nil
}

// irrFetchAgain runs `update irr as-set AS-TEST` until the server answers it.
func irrFetchAgain(ctx context.Context, p *sdk.Plugin) error {
	const command = "update irr as-set " + irrTestASSet
	result := until07(ctx, p, command, 60, 250*time.Millisecond, func(r commandResult07) bool { return r.status == statusDone })
	if result.status != statusDone {
		return fmt.Errorf("%s: status=%s error=%w", command, result.status, result.err)
	}
	return nil
}

// irrClearUnderSession takes the list of peer1 away while its session is up. A peer
// never starts without its list, so its UPDATE meets none only when the list goes, or
// the filter is added, under the session. The caller then writes irrListGone, which
// releases the peer's script.
func irrClearUnderSession(ctx context.Context, p *sdk.Plugin) error {
	policy := irrPolicy{peers: []string{peerNameOne}, asn: irrPolicyASN, filter: irrFilterBare, asSet: irrTestASSet, selectedBy: irrSelectedByPeer, status: irrPolicyOK}
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{policy}); err != nil {
		return err
	}
	if err := waitPeersEOR08(ctx, p, addrLoopback); err != nil {
		return err
	}
	if err := irrClearNamesTheFilter(ctx, p); err != nil {
		return err
	}
	policy.status = irrPolicyPending
	if err := irrAwaitPolicies(ctx, p, []irrPolicy{policy}); err != nil {
		return fmt.Errorf("after the clear: %w", err)
	}
	return nil
}

// irrMemberSpeaker implements `le test fixture plugin/irr-member <port> <asn>
// [file]`, a member of a listen range on 127.0.0.1. It sends its OPEN first, as FRR
// and BIRD do. ze-peer reads ze's OPEN before it writes its own, so it can never
// meet a ze that waits for the member's OPEN.
//
// Its script is one UPDATE that announces 10.0.0.0/24 and 203.0.113.0/24, then an
// End-of-RIB. It negotiates Route Refresh. Without file it fails when ze asks for
// its routes again: ze must judge that UPDATE right the first time. With file it
// sends nothing before file exists, and it answers one ROUTE-REFRESH: it writes
// irrMemberAsked and sends the same script again.
func irrMemberSpeaker(ctx context.Context, args []string) error {
	var release string
	switch len(args) {
	case 2:
	case 3:
		release = args[2]
	default:
		return errors.New("usage: plugin/irr-member <port> <asn> [file]")
	}
	number, err := strconv.ParseUint(args[1], 10, 16)
	if err != nil {
		return fmt.Errorf("the AS number: %w", err)
	}
	asn := uint16(number)

	var conn net.Conn
	refused := errors.New("never dialed")
	if !Poll(ctx, 300, 100*time.Millisecond, func() bool {
		conn, refused = (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(addrLoopback, args[0]))
		return refused == nil
	}) {
		return fmt.Errorf("dial ze: %w", refused)
	}
	defer conn.Close() //nolint:errcheck // the process ends with it
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	if _, err := conn.Write(irrMemberOpen(asn)); err != nil {
		return fmt.Errorf("write the OPEN: %w", err)
	}
	if err := irrExpectMessage(conn, irrBGPTypeOpen); err != nil {
		return fmt.Errorf("wait for ze's OPEN: %w", err)
	}
	if err := writeAtomicFile(irrMemberOpened, []byte("ok"), 0o600); err != nil {
		return err
	}
	keepalive := irrAppendHeader(nil, irrBGPTypeKeepalive, 0)
	if _, err := conn.Write(keepalive); err != nil {
		return fmt.Errorf("write the KEEPALIVE: %w", err)
	}
	if err := irrExpectMessage(conn, irrBGPTypeKeepalive); err != nil {
		return fmt.Errorf("wait for ze's KEEPALIVE: %w", err)
	}

	routes := irrMemberRoutes(asn)
	var again []byte
	if release != "" {
		// 45 seconds, inside the hold time of 180: the silence ends no session.
		if !waitForFile(ctx, release, 450, 100*time.Millisecond) {
			return fmt.Errorf("%s never appeared", release)
		}
		again = routes
	}
	if _, err := conn.Write(routes); err != nil {
		return fmt.Errorf("write the routes: %w", err)
	}
	return irrMemberHold(conn, keepalive, again)
}

// irrMemberHold keeps the session until ze or the test ends it. It answers the
// first ROUTE-REFRESH with again and fails on the next one. With an empty again it
// fails on the first.
func irrMemberHold(conn net.Conn, keepalive, again []byte) error {
	header := make([]byte, irrBGPHeaderLen)
	for {
		// refuse-by-default: guards irrMemberSpeaker -- a closed connection is how every session of this member ends
		if _, err := io.ReadFull(conn, header); err != nil {
			return nil //nolint:nilerr // the session ended, and the observer judges what it left
		}
		length := int(binary.BigEndian.Uint16(header[16:18]))
		if length < irrBGPHeaderLen {
			return fmt.Errorf("a message of %d octets, shorter than its header", length)
		}
		// refuse-by-default: guards irrMemberSpeaker -- a closed connection is how every session of this member ends
		if _, err := io.CopyN(io.Discard, conn, int64(length-irrBGPHeaderLen)); err != nil {
			return nil //nolint:nilerr // the session ended, and the observer judges what it left
		}
		switch header[18] {
		case irrBGPTypeRefresh:
			if len(again) == 0 {
				return errors.New("ze asked for the routes once more than this test allows, so it had judged an UPDATE without the member's list")
			}
			if err := writeAtomicFile(irrMemberAsked, []byte("ok"), 0o600); err != nil {
				return err
			}
			if _, err := conn.Write(again); err != nil {
				return fmt.Errorf("write the routes again: %w", err)
			}
			again = nil
		case irrBGPTypeKeepalive:
			// refuse-by-default: guards irrMemberSpeaker -- a closed connection is how every session of this member ends
			if _, err := conn.Write(keepalive); err != nil {
				return nil //nolint:nilerr // the session ended, and the observer judges what it left
			}
		}
	}
}

// irrMemberOpen builds the member's OPEN: hold time 180, identifier 127.0.0.1,
// and the IPv4 unicast, Route Refresh and four-octet AS capabilities.
func irrMemberOpen(asn uint16) []byte {
	capabilities := []byte{1, 4, 0, 1, 0, 1, 2, 0, 65, 4}
	capabilities = binary.BigEndian.AppendUint32(capabilities, uint32(asn))
	body := []byte{4}
	body = binary.BigEndian.AppendUint16(body, asn)
	body = binary.BigEndian.AppendUint16(body, 180)
	body = append(body, 127, 0, 0, 1, byte(len(capabilities)+2), 2, byte(len(capabilities)))
	body = append(body, capabilities...)
	return append(irrAppendHeader(nil, irrBGPTypeOpen, len(body)), body...)
}

// irrMemberRoutes builds the member's UPDATE and its End-of-RIB: ORIGIN IGP,
// AS_PATH [asn], NEXT_HOP 1.1.1.1, and the listed prefix of each member's set.
func irrMemberRoutes(asn uint16) []byte {
	attributes := []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1}
	attributes = binary.BigEndian.AppendUint32(attributes, uint32(asn))
	attributes = append(attributes, 0x40, 3, 4, 1, 1, 1, 1)
	prefixes := []string{irrListedPrefix, irrMemberSecondPrefix}
	nlri := make([]byte, 0, 4*len(prefixes)) // a length octet and three octets of a /24
	for _, prefix := range prefixes {
		address := netip.MustParsePrefix(prefix).Addr().As4()
		nlri = append(nlri, 24, address[0], address[1], address[2])
	}
	message := irrAppendHeader(nil, irrBGPTypeUpdate, 4+len(attributes)+len(nlri))
	message = append(message, 0, 0, 0, byte(len(attributes)))
	message = append(message, attributes...)
	message = append(message, nlri...)
	message = irrAppendHeader(message, irrBGPTypeUpdate, 4)
	return append(message, 0, 0, 0, 0)
}
