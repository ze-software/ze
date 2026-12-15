// Design: docs/architecture/bgp/filter-irr.md -- re-admitting a route the list did not yet authorize
// Overview: readmit.go -- the worker these commands serve
// RFC: standards/rfc/short/rfc2918.md -- ROUTE-REFRESH sent to the peer

package filter_irr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errReadmitPeerAbsent   = errors.New("the peer detail answer does not name the peer")
	errReadmitNotDone      = errors.New("the engine did not complete the command")
	errReadmitAnswerShape  = errors.New("show bgp peer answered neither a list of peer rows nor a piped data/pipe envelope")
	errReadmitRowNoAddress = errors.New("a show bgp peer row has no address")
	errReadmitRowNoState   = errors.New("the show bgp peer row of the peer has no state")
	errReadmitRowNoRefresh = errors.New("the show bgp peer row of an established peer has no capabilities > route-refresh")
)

const (
	// sendNotPermittedText is the text of the reactor's errSendNotPermitted
	// (reactor/send_permission.go). An engine refusal reaches a plugin as an
	// RPC error string, so the worker recognizes it by this text.
	sendNotPermittedText = "send refused: no peer this selector names attaches this process"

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
	plugin *sdk.Plugin
}

// peerDetailRow is the part of one `show bgp peer` row the worker reads. Each
// field is a pointer so that a row missing one is refused, never read as a
// peer that is down or that lacks Route Refresh. A configured peer with no
// live session answers a row with no capabilities branch, so capabilities is
// required only of an established peer.
type peerDetailRow struct {
	Address      *string `json:"address"`
	State        *string `json:"state"`
	Capabilities *struct {
		RouteRefresh *bool `json:"route-refresh"`
	} `json:"capabilities"`
}

func (e dispatchEngine) session(ctx context.Context, peer netip.Addr) (peerSession, error) {
	var tb textbuf.Buffer
	command := tb.Str("show bgp peer | limit peer ").Str(peer.String()).Str(" | recursive").String()
	status, data, err := e.plugin.DispatchCommand(ctx, command)
	if err != nil {
		return peerSession{}, err
	}
	if status != dispatchStatusDone {
		return peerSession{}, errReadmitNotDone
	}
	return sessionFromPeerAnswer(data, peer)
}

// sessionFromPeerAnswer reads peer's session from the answer of `show bgp
// peer | limit peer <peer> | recursive`. It answers errReadmitPeerAbsent only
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
// metadata, as `| limit peer` does, answers that list wrapped as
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
	status, _, err := e.plugin.DispatchCommand(ctx, command)
	if err != nil {
		return err
	}
	if status != dispatchStatusDone {
		return errReadmitNotDone
	}
	return nil
}
