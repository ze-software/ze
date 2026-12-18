// Design: docs/architecture/plugin/rib-storage-design.md -- cross-plugin BGP selection query client
// Related: list_filter.go -- configured-list inspection filters shared by bgp-rib and bgp-adj-rib-in

package ribinspect

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CommandQuerySelected is the hidden bgp-rib command that answers whether each
// queried received path is currently in BGP's selection (winner or multipath
// sibling).
const CommandQuerySelected = "request bgp rib query-selected"

// SelectionBatchMax bounds the path identities carried by one
// CommandQuerySelected dispatch. A query encodes to roughly 200 bytes, keeping
// a full batch far below rpc.MaxMessageSize and the 16 MiB YANG query leaf
// ceiling; callers with more rows send multiple chunks.
const SelectionBatchMax = 1024

// selectionStatusDone is the command dispatch status answered on success.
const selectionStatusDone = "done"

// SelectionQuery identifies one received BGP path whose selection state is
// asked of bgp-rib through CommandQuerySelected.
//
// For CIDR families, Prefix names the prefix; for non-CIDR families (VPN,
// EVPN, FlowSpec, etc.), NLRIHex holds the hex-encoded bare wire NLRI (without
// any RFC 7911 path identifier). PathID and AddPath distinguish RFC 7911
// ADD-PATH paths, including path identifier zero. PeerOwner and ConnectionID,
// when nonzero, disambiguate same-address peers and physical connections.
type SelectionQuery struct {
	Peer         netip.Addr    `json:"peer-address"`
	PeerOwner    uint64        `json:"peer-owner,omitempty"`
	ConnectionID uint64        `json:"connection-id,omitempty"`
	Family       family.Family `json:"family"`
	Prefix       netip.Prefix  `json:"prefix,omitzero"`
	PathID       uint32        `json:"path-id,omitempty"`
	AddPath      bool          `json:"add-path,omitempty"`
	NLRIHex      string        `json:"nlri-hex,omitempty"`
}

// selectionRequest is the JSON payload passed as the single query argument to
// CommandQuerySelected.
type selectionRequest struct {
	Queries []SelectionQuery `json:"queries"`
}

// SelectionAnswer is the JSON data returned by CommandQuerySelected: one
// boolean per query, in query order.
type SelectionAnswer struct {
	Selected []bool `json:"selected"`
}

// DispatchArgs sends one command with pre-split arguments to the engine and
// returns its status and JSON data payload: the shape of
// sdk.Plugin.DispatchCommandArgs without the peer argument.
type DispatchArgs func(ctx context.Context, command string, args ...string) (status string, data json.RawMessage, err error)

// SelectionFailureKind classifies why QuerySelectedBatch could not read BGP's
// selection from bgp-rib. Zero is Unspecified and is never a valid failure kind.
type SelectionFailureKind uint8

const (
	// SelectionFailureUnspecified is the invalid zero value.
	SelectionFailureUnspecified SelectionFailureKind = iota
	// SelectionFailureDispatch means command dispatch failed (for example bgp-rib is stopped or unreachable, or the command is undeclared).
	SelectionFailureDispatch
	// SelectionFailureTimeout means bgp-rib did not answer within the per-chunk timeout (ribevents.GateLookupTimeout).
	SelectionFailureTimeout
	// SelectionFailureStatus means the command returned a status other than "done".
	SelectionFailureStatus
	// SelectionFailureDecode means the response JSON could not be decoded as SelectionAnswer.
	SelectionFailureDecode
	// SelectionFailureCountMismatch means the answer length did not match the number of queries sent.
	SelectionFailureCountMismatch
)

// SelectionQueryError reports why QuerySelectedBatch refused to answer.
// Callers inspect Kind (or errors.Is(err, context.DeadlineExceeded)) to choose
// the right operator fix (re-run the command on timeout, `ze doctor` when
// bgp-rib is stopped or unavailable) and MUST NOT default rows to false.
type SelectionQueryError struct {
	Kind   SelectionFailureKind
	Status string
	Wanted int
	Got    int
	Cause  error
}

// Error returns a plain description naming bgp-rib and the failure cause.
func (e *SelectionQueryError) Error() string {
	var tb textbuf.Buffer
	switch e.Kind {
	case SelectionFailureDispatch:
		tb.Str("bgp-rib did not answer ").Str(CommandQuerySelected)
	case SelectionFailureTimeout:
		tb.Str("bgp-rib timed out answering ").Str(CommandQuerySelected)
	case SelectionFailureStatus:
		tb.Str("bgp-rib answered ").Str(CommandQuerySelected).
			Str(" with status ").Quoted(e.Status).Str(", want ").Quoted(selectionStatusDone)
	case SelectionFailureDecode:
		tb.Str("bgp-rib returned an unreadable ").Str(CommandQuerySelected).Str(" response")
	case SelectionFailureCountMismatch:
		tb.Str("bgp-rib answered ").Int(int64(e.Got)).
			Str(" selection verdicts for ").Int(int64(e.Wanted)).Str(" queries")
	case SelectionFailureUnspecified:
		tb.Str("bgp-rib selection query failed")
	default:
		tb.Str("bgp-rib selection query failed")
	}
	if e.Cause != nil {
		tb.Str(": ").Str(e.Cause.Error())
	}
	return tb.String()
}

// Unwrap returns the underlying failure cause.
func (e *SelectionQueryError) Unwrap() error { return e.Cause }

// QuerySelectedBatch asks bgp-rib (via dispatch of CommandQuerySelected)
// whether each path in queries is currently in BGP's selection, sending at
// most SelectionBatchMax queries per dispatch and bounding each chunk by
// ribevents.GateLookupTimeout.
//
// When len(queries) == 0, QuerySelectedBatch returns nil, nil without calling
// dispatch. On any failure (nil context or dispatch, dispatch error, timeout,
// non-"done" status, decode error, or answer count mismatch), it returns a nil
// slice and a *SelectionQueryError immediately without dispatching further
// chunks — never false and never partial answers.
func QuerySelectedBatch(ctx context.Context, dispatch DispatchArgs, queries []SelectionQuery) ([]bool, error) {
	return querySelectedBatch(ctx, dispatch, ribevents.GateLookupTimeout, queries)
}

// querySelectedBatch is QuerySelectedBatch with an explicit per-chunk timeout
// so unit tests prove timeout enforcement without waiting GateLookupTimeout.
func querySelectedBatch(ctx context.Context, dispatch DispatchArgs, timeout time.Duration, queries []SelectionQuery) ([]bool, error) {
	if len(queries) == 0 {
		return nil, nil
	}
	if ctx == nil {
		return nil, &SelectionQueryError{
			Kind:  SelectionFailureDispatch,
			Cause: errors.New("selection query context is nil"),
		}
	}
	if dispatch == nil {
		return nil, &SelectionQueryError{
			Kind:  SelectionFailureDispatch,
			Cause: errors.New("command dispatcher is nil"),
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, classifyDispatchError(ctx, err)
	}
	out := make([]bool, len(queries))
	for start := 0; start < len(queries); start += SelectionBatchMax {
		end := min(start+SelectionBatchMax, len(queries))
		if err := querySelectedChunk(ctx, dispatch, timeout, queries[start:end], out[start:end]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// querySelectedChunk sends one bounded chunk of queries under timeout and
// writes verdicts into dst only after validating status, JSON shape, and count.
func querySelectedChunk(ctx context.Context, dispatch DispatchArgs, timeout time.Duration, queries []SelectionQuery, dst []bool) error {
	payload, err := json.Marshal(selectionRequest{Queries: queries})
	if err != nil {
		return &SelectionQueryError{
			Kind:  SelectionFailureDispatch,
			Cause: err,
		}
	}
	chunkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, data, err := dispatch(chunkCtx, CommandQuerySelected, string(payload))
	if err != nil {
		return classifyDispatchError(chunkCtx, err)
	}
	if status != selectionStatusDone {
		return &SelectionQueryError{
			Kind:   SelectionFailureStatus,
			Status: status,
		}
	}
	var answer SelectionAnswer
	if err := json.Unmarshal(data, &answer); err != nil {
		return &SelectionQueryError{
			Kind:  SelectionFailureDecode,
			Cause: err,
		}
	}
	if len(answer.Selected) != len(queries) {
		return &SelectionQueryError{
			Kind:   SelectionFailureCountMismatch,
			Wanted: len(queries),
			Got:    len(answer.Selected),
		}
	}
	copy(dst, answer.Selected)
	return nil
}

// classifyDispatchError distinguishes a timeout (DeadlineExceeded on the
// returned error or chunk context) from other dispatch failures.
func classifyDispatchError(ctx context.Context, err error) *SelectionQueryError {
	if errors.Is(err, context.DeadlineExceeded) {
		return &SelectionQueryError{
			Kind:  SelectionFailureTimeout,
			Cause: err,
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &SelectionQueryError{
			Kind:  SelectionFailureTimeout,
			Cause: ctx.Err(),
		}
	}
	return &SelectionQueryError{
		Kind:  SelectionFailureDispatch,
		Cause: err,
	}
}

// decodeSelectionRequest decodes one JSON argument passed to
// CommandQuerySelected, enforcing the SelectionBatchMax bound and checking
// that every non-empty NLRIHex is valid hex.
func decodeSelectionRequest(raw string) (selectionRequest, error) {
	var req selectionRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		return selectionRequest{}, fmt.Errorf("decode %s request: %w", CommandQuerySelected, err)
	}
	if len(req.Queries) > SelectionBatchMax {
		return selectionRequest{}, fmt.Errorf("%s request carries %d queries, exceeding SelectionBatchMax (%d)",
			CommandQuerySelected, len(req.Queries), SelectionBatchMax)
	}
	for i := range req.Queries {
		if req.Queries[i].NLRIHex == "" {
			continue
		}
		if _, err := hex.DecodeString(req.Queries[i].NLRIHex); err != nil {
			return selectionRequest{}, fmt.Errorf("%s query %d has invalid nlri-hex: %w", CommandQuerySelected, i, err)
		}
	}
	return req, nil
}

// AnswerSelection decodes raw as a selectionRequest, evaluates lookup for each
// query in order, and returns the matching SelectionAnswer.
func AnswerSelection(raw string, lookup func(SelectionQuery) bool) (SelectionAnswer, error) {
	if lookup == nil {
		return SelectionAnswer{}, errors.New("selection lookup is nil")
	}
	req, err := decodeSelectionRequest(raw)
	if err != nil {
		return SelectionAnswer{}, err
	}
	selected := make([]bool, len(req.Queries))
	for i := range req.Queries {
		selected[i] = lookup(req.Queries[i])
	}
	return SelectionAnswer{Selected: selected}, nil
}
