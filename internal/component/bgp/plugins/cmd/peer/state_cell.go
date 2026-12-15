// Design: docs/architecture/api/commands.md — the state cell of `show bgp | summary`
// Related: summary.go — the compact rows the cell reads
// Related: peer.go — the registrations of `show bgp`

package peer

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// stateCellDisabled is the word an administratively disabled peer's state cell
// reads (docs/architecture/api/commands.md, Design decisions, the fourth
// 2026-12-14 row).
const stateCellDisabled = "disabled"

// stateCellEstablished is the `state` value of an established session, the one
// state whose cell shows the route counts.
const stateCellEstablished = "established"

// stateCellNoReason is the `state-reason` value a peer with no reason writes.
const stateCellNoReason = "none"

// registerTableCells declares the one state cell of `show bgp | summary`: in
// `| text` and `| table`, each compact peer row shows the Junos
// `State|#Active/Received/Accepted/Damped` form in place of its `state`,
// `peer-state`, `state-reason` and `administrative-down` columns. The cell
// takes the `state` column's heading, and every other field of the compact
// table stays its own column, the route counts included. The structured
// formats keep the four fields apart. The child boundary of `show bgp` keeps
// the cell off `show bgp peer` and every other child.
func registerTableCells() {
	command.RegisterTableCells([]string{cmdBgp}, command.TableCell{
		Column:   fieldState,
		View:     pipeOpSummary,
		Replaces: []string{fieldPeerState, fieldStateReason, summaryFieldAdministrativeDown},
		Inputs: []string{
			fieldState, fieldStateReason, summaryFieldAdministrativeDown,
			fieldRoutesReceived, fieldRoutesAccepted,
		},
		Render: renderSummaryStateCell,
	})
}

// renderSummaryStateCell judges one compact row in this order:
//
//  1. A row with no `state` is declined (the speaker header, a `| count`).
//  2. `administrative-down` true writes `disabled`.
//  3. A `state` that is no string is declined.
//  4. A `state` other than `established` writes the state unchanged, the
//     lower-case FSM state name the field holds, followed by its reason in
//     brackets when `state-reason` is present and not `none`; a configured
//     peer with no session, whose row carries no `state-reason`, writes its
//     state alone.
//  5. `established` writes the active count, `-` because Ze does not count a
//     peer's active routes yet, then `routes-received` and `routes-accepted`,
//     each `-` where the row does not carry it, then the damped count, always
//     0 because Ze does no route flap damping: `-/10/8/0`.
//
// No state name is capitalised or respelled, so `| where state == active`
// selects the peer whose cell reads `active`.
func renderSummaryStateCell(row command.TableRow, buf *textbuf.Buffer) bool {
	if !row.Has(fieldState) {
		return false
	}
	// A row that carries no `administrative-down` (a configured peer with no
	// session) is judged by its state below.
	if down, held := row.Bool(summaryFieldAdministrativeDown); held {
		if down {
			buf.Str(stateCellDisabled)
			return true
		}
	}
	state, isText := row.Text(fieldState)
	if !isText {
		return false
	}
	if state != stateCellEstablished {
		buf.Str(state)
		// A configured peer with no session carries no state-reason, and its
		// cell is the state alone.
		if reason, hasReason := row.Text(fieldStateReason); hasReason {
			appendStateCellReason(buf, reason)
		}
		return true
	}
	buf.Byte('-')
	appendStateCellCount(buf, row, fieldRoutesReceived)
	appendStateCellCount(buf, row, fieldRoutesAccepted)
	buf.Str("/0")
	return true
}

// appendStateCellReason writes the reason in brackets after the state, unless
// it is `none`, the reason of a peer that has none.
func appendStateCellReason(buf *textbuf.Buffer, reason string) {
	if reason == "" {
		return
	}
	if reason == stateCellNoReason {
		return
	}
	buf.Str(" (").Str(reason).Byte(')')
}

// appendStateCellCount writes `/` and the count key holds, or `-` in its place
// when the row does not carry it: a count no producer answered (the RIB not
// loaded, or its answer failed) is never shown as 0.
func appendStateCellCount(buf *textbuf.Buffer, row command.TableRow, key string) {
	buf.Byte('/')
	count, held := row.NumberText(key)
	if !held {
		buf.Byte('-')
		return
	}
	buf.Str(count)
}
