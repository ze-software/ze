// Design: docs/architecture/bgp/filter-irr.md -- re-admitting a route the list did not yet authorize
// Overview: readmit.go -- the worker these commands serve
// Related: members.go -- the sweep reads the members of listen ranges from the peer rows
// RFC: standards/rfc/short/rfc2918.md -- ROUTE-REFRESH sent to the peer

package filter_irr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	// errReadmitPeerAbsent: the engine shows this plugin no such peer. A bus filter
	// that hides the peer from the plugin reads the same as a peer that is gone.
	errReadmitPeerAbsent   = errors.New("ze shows no such peer")
	errReadmitNotDone      = errors.New("the engine did not complete the command")
	errReadmitAnswerShape  = errors.New("show bgp peer answered neither a list of peer rows nor a piped data/pipe envelope")
	errReadmitRowNoAddress = errors.New("a show bgp peer row has no address")
	errReadmitRowNoState   = errors.New("the show bgp peer row of the peer has no state")
	errReadmitRowNoRefresh = errors.New("the show bgp peer row of an established peer has no capabilities > route-refresh")
	errReadmitRowNoMember  = errors.New("the show bgp peer row of an established listen-range member has no group or no remote-as")

	// errReadmitUnsettled marks a read the engine refuses while a config transaction
	// or other work can still change which peers this plugin may see. The same read
	// succeeds once that work ends.
	errReadmitUnsettled = errors.New("ze does not show its peers while a configuration change is in progress")
)

const (
	// sendNotPermittedText is the text of the reactor's errSendNotPermitted
	// (reactor/send_permission.go). An engine refusal reaches a plugin as an
	// RPC error string, so the worker recognizes it by this text.
	sendNotPermittedText = "send refused: no peer this selector names attaches this process"

	// familyNotNegotiatedText is the text of the reactor's ErrFamilyNotNegotiated
	// (reactor/session.go), the cause of the refusal of a refresh for a family the
	// session does not carry. TestFamilyRefusalTextIsTheEnginesOwn compares the two.
	familyNotNegotiatedText = "address family not negotiated"

	// peersUnsettledText opens every refusal errReadmitUnsettled marks. It is
	// peerInspectionUnsettledProblem of bgp/plugins/cmd/peer/session_facts.go,
	// recognized by its text for the same reason.
	// TestUnsettledTextIsTheEnginesOwn compares the two.
	peersUnsettledText = "peer inspection refused for now: "

	// peerAbsentText opens the engine's refusal of a `| limit ip` that selects no
	// peer the caller may see: the command never answers it with no rows. It is the
	// problem of unmatchedSelectorResponse in bgp/plugins/cmd/peer/selector_refusal.go.
	// TestAbsentTextIsTheEnginesOwn compares the two.
	peerAbsentText = "no BGP peer matches "

	dispatchStatusDone = "done"
	peerStateUp        = "established"

	// The two members of the envelope a piped list answer becomes
	// (command.injectPipeMeta, internal/component/command/pipe.go).
	answerKeyData = "data"
	answerKeyPipe = "pipe"
)

// dispatchEngine reaches the engine through dispatched commands, the same
// commands an operator types. The ROUTE-REFRESH it asks for is gated by the
// peer's bus filter allowing bgp:refresh from /bus/endpoint/bgp-filter-irr,
// like any other endpoint's.
type dispatchEngine struct {
	plugin          commandDispatcher
	networkInstance string
}

// commandDispatcher runs one command in the engine. The production value is the SDK's
// *sdk.Plugin. A command the engine refuses is the error.
type commandDispatcher interface {
	DispatchCommand(ctx context.Context, command string) (status string, data json.RawMessage, err error)
}

type instanceCommandDispatcher interface {
	DispatchCommandInInstance(ctx context.Context, networkInstance, command string) (status string, data json.RawMessage, err error)
}

func (e dispatchEngine) dispatch(ctx context.Context, command string) (status string, data json.RawMessage, err error) {
	if e.networkInstance != "" {
		if inst, ok := e.plugin.(instanceCommandDispatcher); ok {
			return inst.DispatchCommandInInstance(ctx, e.networkInstance, command)
		}
	}
	return e.plugin.DispatchCommand(ctx, command)
}

// peerDetailRow is the part of one `show bgp peer` row the worker reads. Each
// field is a pointer so that a row missing one is refused, never read as a
// peer that is down or that lacks Route Refresh. A configured peer with no
// live session answers a row with no capabilities branch, so capabilities is
// required only of an established peer, and the name, group and AS number only
// of an established member of a listen range.
type peerDetailRow struct {
	Address      *string     `json:"address"`
	Name         *string     `json:"name"`
	Group        *string     `json:"group"`
	RemoteAS     *asn.Number `json:"remote-as"`
	State        *string     `json:"state"`
	Capabilities *struct {
		RouteRefresh *bool `json:"route-refresh"`
	} `json:"capabilities"`
}

func (e dispatchEngine) session(ctx context.Context, peer netip.Addr) (peerSession, error) {
	var tb textbuf.Buffer
	command := tb.Str("show bgp peer | limit ip ").Str(peer.String()).Str(" | recursive").String()
	data, err := e.show(ctx, command)
	if err != nil {
		return peerSession{}, absentOr(err)
	}
	return sessionFromPeerAnswer(data, peer)
}

// members reads the rows of every peer once, and answers the established members
// of listen ranges (memberEngine).
func (e dispatchEngine) members(ctx context.Context) (map[session]netip.Addr, error) {
	data, err := e.show(ctx, "show bgp peer")
	if err != nil {
		return nil, err
	}
	return membersFromPeerAnswer(data)
}

func (e dispatchEngine) show(ctx context.Context, command string) (json.RawMessage, error) {
	status, data, err := e.dispatch(ctx, command)
	if err != nil {
		return nil, unsettledOr(err)
	}
	if status != dispatchStatusDone {
		return nil, errReadmitNotDone
	}
	return data, nil
}

// unsettledOr marks the engine's refusal that ends by itself, and answers any
// other error as it is.
func unsettledOr(err error) error {
	if strings.Contains(err.Error(), peersUnsettledText) {
		return fmt.Errorf("%w: %w", errReadmitUnsettled, err)
	}
	return err
}

// absentOr marks the engine's refusal of an address that no peer it shows has, and
// answers any other error as it is.
func absentOr(err error) error {
	if strings.Contains(err.Error(), peerAbsentText) {
		return fmt.Errorf("%w: %w", errReadmitPeerAbsent, err)
	}
	return err
}

// membersFromPeerAnswer reads the established members of listen ranges from the
// answer of `show bgp peer`. A row it cannot read is an error, so the sweep never
// drops a member on an answer that does not say its session ended.
func membersFromPeerAnswer(data json.RawMessage) (map[session]netip.Addr, error) {
	rows, err := peerRowsOf(data)
	if err != nil {
		return nil, err
	}
	live := make(map[session]netip.Addr)
	for i := range rows {
		row := &rows[i]
		if row.State == nil {
			return nil, errReadmitRowNoState
		}
		if *row.State != peerStateUp {
			continue
		}
		if row.Name == nil {
			continue // a member always has a name, so this is a configured peer
		}
		if !strings.HasPrefix(*row.Name, dynamicNamePrefix) {
			continue
		}
		if row.Address == nil {
			return nil, errReadmitRowNoAddress
		}
		address, err := netip.ParseAddr(*row.Address)
		if err != nil {
			return nil, fmt.Errorf("show bgp peer row address: %w", err)
		}
		if row.Group == nil {
			return nil, errReadmitRowNoMember
		}
		if row.RemoteAS == nil {
			return nil, errReadmitRowNoMember
		}
		live[newSession(*row.Name, *row.Group, row.RemoteAS.Value())] = address
	}
	return live, nil
}

// sessionFromPeerAnswer reads peer's session from the answer of `show bgp
// peer | limit ip <address> | recursive`. It answers errReadmitPeerAbsent only
// when the answer is a well-formed list of rows none of which is peer; an
// answer of any other shape, or a row it cannot read, is an error, so the
// worker never drops what a peer holds on a read that failed.
func sessionFromPeerAnswer(data json.RawMessage, peer netip.Addr) (peerSession, error) {
	rows, err := peerRowsOf(data)
	if err != nil {
		return peerSession{}, err
	}
	for i := range rows {
		row := &rows[i]
		if row.Address == nil {
			return peerSession{}, errReadmitRowNoAddress
		}
		parsed, err := netip.ParseAddr(*row.Address)
		if err != nil {
			return peerSession{}, fmt.Errorf("show bgp peer row address: %w", err)
		}
		if parsed != peer {
			continue
		}
		return sessionOfRow(row)
	}
	return peerSession{}, errReadmitPeerAbsent
}

// sessionOfRow reads the session of the row that names the peer. routeRefresh
// is read only for an established peer: the worker drops what a peer that is
// not established holds before it asks about the capability.
func sessionOfRow(row *peerDetailRow) (peerSession, error) {
	if row.State == nil {
		return peerSession{}, errReadmitRowNoState
	}
	if *row.State != peerStateUp {
		return peerSession{established: false}, nil
	}
	if row.Capabilities == nil {
		return peerSession{}, errReadmitRowNoRefresh
	}
	if row.Capabilities.RouteRefresh == nil {
		return peerSession{}, errReadmitRowNoRefresh
	}
	return peerSession{established: true, routeRefresh: *row.Capabilities.RouteRefresh}, nil
}

// peerRowsOf reads the rows of a `show bgp peer` answer. The command answers
// a JSON list of rows (docs/architecture/api/commands.md, Design decisions,
// the second 2026-12-14 row), and a piped line whose chain records pipe
// metadata, as `| limit ip` does, answers that list wrapped as
// {"data": [...], "pipe": [...]}, because a list has no member to carry the
// metadata (command.injectPipeMeta). Any other shape is refused.
func peerRowsOf(data json.RawMessage) ([]peerDetailRow, error) {
	document := bytes.TrimSpace(data)
	if len(document) == 0 {
		return nil, errReadmitAnswerShape
	}
	if document[0] == '[' {
		return peerRowList(document)
	}
	if document[0] == '{' {
		return peerRowEnvelope(document)
	}
	return nil, errReadmitAnswerShape
}

// peerRowEnvelope reads the rows of a piped answer, an object holding the
// "data" list and the non-empty "pipe" metadata and nothing else.
func peerRowEnvelope(document []byte) ([]peerDetailRow, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(document, &members); err != nil {
		return nil, fmt.Errorf("show bgp peer answer: %w", err)
	}
	if len(members) != 2 {
		return nil, errReadmitAnswerShape
	}
	pipe, stated := members[answerKeyPipe]
	if !stated {
		return nil, errReadmitAnswerShape
	}
	var steps []json.RawMessage
	if err := json.Unmarshal(pipe, &steps); err != nil {
		return nil, fmt.Errorf("show bgp peer pipe metadata: %w", err)
	}
	if len(steps) == 0 {
		return nil, errReadmitAnswerShape
	}
	list, stated := members[answerKeyData]
	if !stated {
		return nil, errReadmitAnswerShape
	}
	return peerRowList(bytes.TrimSpace(list))
}

// peerRowList decodes a JSON list of peer rows; null is not a list.
func peerRowList(document []byte) ([]peerDetailRow, error) {
	var rows []peerDetailRow
	if err := json.Unmarshal(document, &rows); err != nil {
		return nil, fmt.Errorf("show bgp peer rows: %w", err)
	}
	if rows == nil {
		return nil, errReadmitAnswerShape
	}
	return rows, nil
}

// refresh asks the peer to send the family again.
// RFC 2918 Section 4.
func (e dispatchEngine) refresh(ctx context.Context, peer netip.Addr, family string) error {
	var tb textbuf.Buffer
	command := tb.Str("request peer ").Str(peer.String()).Str(" refresh ").Str(family).String()
	status, _, err := e.dispatch(ctx, command)
	if err != nil {
		return err
	}
	if status != dispatchStatusDone {
		return errReadmitNotDone
	}
	return nil
}
