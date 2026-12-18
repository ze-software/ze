// Design: docs/architecture/testing/interop.md -- the document a piped Ze row query prints.
// Related: check_extras.go -- zeCommand, whose --format json lowers to | json.
// Related: check_llgr.go -- llgrReceivedRoutesPresent reads received rows through it.
package bgp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// zeRIBRowsKey is the envelope key of every route answer of show rib, the
	// best routes included. bgp-rib names it (showRowsEnvelopeKey,
	// internal/component/bgp/plugins/rib); a checker holds its own spelling
	// because it reads the daemon as an operator's script does, from the
	// printed document alone.
	zeRIBRowsKey = "routes"
	// zePipeChainKey is where `| json` records the operations that shaped the
	// rows, in chain order (docs/architecture/api/json-format.md).
	zePipeChainKey = "pipe"
)

// The pipe operations the checkers type and then require in the recorded
// chain: the BGP scopes of `show rib bgp`, and the row operations of
// `show rib bgp | best`.
const (
	zePipeReceived     = "received"
	zePipeAdvertised   = "advertised"
	zePipeSentReceived = "sent-received"
	zePipeBest         = "best"
	zePipeFirst        = "first"
	zePipePrefix       = "prefix"
	zePipeLimit        = "limit"
)

// zePipeStep is one recorded operation of the chain.
type zePipeStep struct {
	Op  string `json:"op"`
	Arg string `json:"arg"`
}

// names reports whether operation names the step: by its word alone, or by its
// word and its argument, as in `limit prefix 10.0.0.0/24`.
func (step zePipeStep) names(operation string) bool {
	if step.Op == operation {
		return true
	}
	if step.Arg == "" {
		return false
	}
	return step.Op+" "+step.Arg == operation
}

// decodeZePipedRows reads the rows of the document Ze prints for a row command
// sent with a row-shaping pipe operation and `| json`:
//
//	{"pipe":[{"op":"received"}],"routes":[ ... ]}
//
// The rows sit under the command's envelope key beside the chain that shaped
// them. A line with no such operation prints a bare array instead, because
// `| json` unwraps a document of one key; that array is NOT this document, and
// it is refused here: it carries no chain, and a checker that accepts it would
// pass against a line whose scope operation never reached the daemon.
//
// operation is the pipe operation the caller typed and relies on, such as
// `received`. A caller relying on a `| limit` of `show rib bgp` MUST name it
// with its argument (`limit prefix 10.0.0.0/24`): the line as read is
// `show rib | limit protocol bgp`, so its chain always holds a limit. The
// operation's absence from the recorded chain is an error rather than an empty
// row set: rows that no scope narrowed are another question's answer.
// rows MUST be a pointer to a slice. A null or absent envelope is an error,
// so the caller's empty slice always means a measured answer with no row.
func decodeZePipedRows(output, envelope, operation string, rows any) error {
	var document map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return fmt.Errorf("ze piped row answer is not the %q document: %w", envelope, err)
	}
	if document == nil {
		return errors.New("ze piped row answer is null")
	}
	rawChain, chained := document[zePipeChainKey]
	if !chained {
		return fmt.Errorf("ze answer carries no %q chain, so no pipe operation shaped it", zePipeChainKey)
	}
	var chain []zePipeStep
	if err := json.Unmarshal(rawChain, &chain); err != nil {
		return fmt.Errorf("ze answer %q chain: %w", zePipeChainKey, err)
	}
	if !slices.ContainsFunc(chain, func(step zePipeStep) bool { return step.names(operation) }) {
		return fmt.Errorf("ze answer was not shaped by | %s: chain %s", operation, rawChain)
	}
	rawRows, held := document[envelope]
	if !held {
		return fmt.Errorf("ze answer carries no %q rows", envelope)
	}
	if bytes.Equal(bytes.TrimSpace(rawRows), []byte("null")) {
		return fmt.Errorf("ze answer carries null %q rows", envelope)
	}
	if err := json.Unmarshal(rawRows, rows); err != nil {
		return fmt.Errorf("ze answer %q rows: %w", envelope, err)
	}
	return nil
}

// zeBGPRouteRow is what the checkers judge of one row of `show rib bgp`:
// received, advertised, sent-received and best rows alike (showRow,
// internal/component/bgp/plugins/rib). The core keys of a show rib row sit at
// the top, and BGP's own facts under `attributes`. The `| adj-rib-in` view
// prints the same core keys, but its `attributes` are the bgp-adj-rib-in
// plugin's own and carry no direction, so its rows are not decoded here.
//
// Every row MUST pass requireZeBGPRouteRows before a checker reads it. A
// pointer field is nil when the row lacks the key.
type zeBGPRouteRow struct {
	Prefix  string `json:"prefix"`
	Family  string `json:"family"`
	NextHop string `json:"next-hop"`
	Hidden  *bool  `json:"hidden"`
	// HiddenReason is kept raw so a row without the key (nil) is told apart
	// from the null of a path that is not hidden.
	HiddenReason json.RawMessage      `json:"hidden-reason"`
	Attributes   zeBGPRouteAttributes `json:"attributes"`
}

// zeBGPRouteAttributes is the part of a row's `attributes` the checkers judge.
// Stale and StaleLevel are nil on a fresh route, which writes neither.
type zeBGPRouteAttributes struct {
	Peer       string               `json:"peer"`
	Direction  rpc.MessageDirection `json:"direction"`
	Best       *bool                `json:"best"`
	Stale      *bool                `json:"stale"`
	StaleLevel *uint8               `json:"stale-level"`
}

// winner reports whether the row is the path the decision process ranked
// first. A multipath sibling is selected too and is not the winner.
func (row *zeBGPRouteRow) winner() (bool, error) {
	if row.Attributes.Best == nil {
		return false, fmt.Errorf("ze route row of %s from %s carries no attributes.best", row.Prefix, row.Attributes.Peer)
	}
	return *row.Attributes.Best, nil
}

// exclusion reports whether the decision process refuses the row's path, and
// why. A row that lacks either key, or whose two keys disagree, is an error.
func (row *zeBGPRouteRow) exclusion() (hidden bool, reason string, err error) {
	if row.Hidden == nil {
		return false, "", fmt.Errorf("ze route row of %s from %s carries no hidden", row.Prefix, row.Attributes.Peer)
	}
	if row.HiddenReason == nil {
		return false, "", fmt.Errorf("ze route row of %s from %s carries no hidden-reason", row.Prefix, row.Attributes.Peer)
	}
	var text *string
	if err := json.Unmarshal(row.HiddenReason, &text); err != nil {
		return false, "", fmt.Errorf("ze route row of %s hidden-reason: %w", row.Prefix, err)
	}
	if !*row.Hidden {
		if text != nil {
			return false, "", fmt.Errorf("ze route row of %s is not hidden and gives the reason %q", row.Prefix, *text)
		}
		return false, "", nil
	}
	if text == nil {
		return false, "", fmt.Errorf("ze route row of %s is hidden with no reason", row.Prefix)
	}
	return true, *text, nil
}

// requireZeBGPRouteRows refuses a row that lacks a key every BGP row carries.
// A checker skips the rows of another peer or direction, so a row naming
// neither would be skipped too and read as a route Ze does not hold.
func requireZeBGPRouteRows(rows []zeBGPRouteRow) error {
	for index := range rows {
		row := &rows[index]
		if row.Prefix == "" {
			return fmt.Errorf("ze route row %d carries no prefix", index)
		}
		if row.Family == "" {
			return fmt.Errorf("ze route row %d of %s carries no family", index, row.Prefix)
		}
		if row.Attributes.Peer == "" {
			return fmt.Errorf("ze route row %d of %s carries no attributes.peer", index, row.Prefix)
		}
		if row.Attributes.Direction == rpc.DirectionUnspecified {
			return fmt.Errorf("ze route row %d of %s carries no attributes.direction", index, row.Prefix)
		}
	}
	return nil
}

// decodeZeBGPRoutes reads the rows of a `show rib bgp` line whose chain holds
// operation (decodeZePipedRows), every row checked by requireZeBGPRouteRows.
func decodeZeBGPRoutes(output, operation string) ([]zeBGPRouteRow, error) {
	var rows []zeBGPRouteRow
	if err := decodeZePipedRows(output, zeRIBRowsKey, operation, &rows); err != nil {
		return nil, err
	}
	if err := requireZeBGPRouteRows(rows); err != nil {
		return nil, err
	}
	return rows, nil
}
