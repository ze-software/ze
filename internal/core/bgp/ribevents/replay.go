// Design: docs/architecture/api/architecture.md -- the send half of an attach block, owner-relayed peer-up replay
// Related: ../../../component/bgp/plugins/adj_rib_in/replay_page.go -- replayRoutesCommand, the store that answers pages
// Related: ../../../component/bgp/plugins/rr/rr.go -- replayForPeer, an owner that relays them
// Related: ../../../component/bgp/plugins/rs/server_handlers.go -- replayForPeer, the other owner
// Related: ../../../component/bgp/plugins/adj_rib_in/rib_replay_path.go -- replayPathCommand, the store that answers one path
// Related: ../../../component/bgp/plugins/rib/rib_reconcile_local.go -- reconcileExportLocalCommand, local Adj-RIB-Out export reconciliation
// Related: ../../../component/bgp/plugins/rib/rib_commands.go -- refeedLocalCommand and refreshSelectedCommand, condition-flip local rebuild and selected refresh
// Related: ../../../component/bgp/plugins/rib/rib_query_retained.go -- queryRetainedCommand, what Graceful Restart retains of one address

package ribevents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ReplayRoutesCommand asks the receive store (bgp-adj-rib-in) for the stored
// routes a replay owes one destination, as one bounded page per call.
//
// The store ANSWERS the routes and relays nothing. The replay owner (bgp-rr,
// bgp-rs) relays each page itself, under its own name, because the
// destination's `send [ update ]` grant is the owner's: the engine keeps an
// owner's `bgp-peer-up-replay` claim for a peer only while the owner holds that
// grant, and the operator gives the store none. A relay sent by the store is
// judged on the store's own grant and refused.
//
// Legacy sequence-paged form: "<destination> <from-index> [<max-msg-id>]", the
// same cursor and cut as `request bgp adj-rib-in replay peer`. The projection-only
// form is "<destination> 0 source-progress <json>", which answers
// ReplaySourceProgress. The family-scoped form is
// "<destination> 0 [<max-msg-id>] family <afi/safi>" for the first page and
// "<destination> <msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>"
// to resume.
const ReplayRoutesCommand = "request bgp adj-rib-in replay routes"

// ReplayFamilyArgument introduces the optional trailing address-family selector
// on route-page forms of ReplayRoutesCommand.
const ReplayFamilyArgument = "family"

// ReplayPathCommand asks the receive store for the current state of one source
// path after its validation changed, for one destination: the stored path
// (ineligible ones included, which the engine's gate turns into a withdrawal),
// or an explicit withdrawal when the store holds none.
//
// Like ReplayRoutesCommand, the store ANSWERS a ReplayPage, here with at most
// one route and More false, and relays nothing: the caller (bgp-rr, bgp-rs)
// relays it under its own send grant, for the reason ReplayRoutesCommand gives.
// The page is empty when the destination is the source itself.
//
// Arguments: "<destination> <source> <family> <prefix> <path-id> <peer-owner> <connection-id>".
// The final values are the immutable originals carried by ValidationRoute.
const ReplayPathCommand = "request bgp adj-rib-in replay path"

// ReconcileExportLocalCommand asks bgp-rib to replay non-selected,
// non-config-static locally originated Adj-RIB-Out entries for one destination
// peer session after a committed export-policy change.
//
// Arguments: "<destination> <peer-owner> <session-id>", where <destination> is
// a valid IP address, <peer-owner> is a nonzero unsigned integer identifying
// the configured peer owner, and <session-id> is an unsigned integer (nonzero
// restricts replay to entries stamped with that live DestinationSession and
// binds every update-route request to that session; zero runs unbound when no
// captured session exists).
//
// Answer: JSON map {"replayed": N, "refused": R, "skipped_unrecorded": M}.
// Entries whose export input was not recorded (ribOutInputUnrecorded) fail
// closed under doctor-bgp-selected-output and are counted in skipped_unrecorded
// rather than replaying post-policy attributes.
const ReconcileExportLocalCommand = "request bgp rib reconcile-export-local"

// RefeedLocalCommand asks bgp-rib to rebuild direct locally originated
// Adj-RIB-Out rows (LocalOrigin && !ConfigStatic && !Selected) for one
// captured destination session and address family without BoRR/EoRR or EoR
// markers.
//
// Arguments: "<peer> owner <peer-owner> session <destination-session> family <afi/safi>",
// where <peer> is a valid IP address, <peer-owner> and <destination-session>
// are nonzero unsigned integers, and <afi/safi> is a registered address family.
//
// Each direct row is sent as one bound Expected update-route write that is not
// a replay (preserving NextHopSelf as "nhop set self" and explicit next hops
// as themselves) so the reactor resolves the current next hop and the row's
// receipt advances with its sent event.
const RefeedLocalCommand = "request bgp rib refeed-local"

// RefreshSelectedCommand asks an ordinary selecting owner (bgp-rib) to run its
// selected refresh rail for one captured destination session and address family
// and answer only after that destination settles.
//
// Full-family form (condition-flip / whole-family refresh, with BoRR/EoRR):
//
//	<peer> owner <peer-owner> session <destination-session> family <afi/safi>
//
// Prefix-restricted form (direct-withdrawal hand-back of displaced RIB slots,
// with NO BoRR and NO EoRR):
//
//	<peer> owner <peer-owner> session <destination-session> family <afi/safi> prefix <key> [<key> ...]
//
// Each <key> is either a canonical CIDR prefix for CIDR-keyed families (such as
// "10.0.0.0/24") or hex-encoded native advertisement-framed NLRI bytes (the
// same bytes carried in rpc.SelectedRoute.KeyNLRI, valid for every family).
// When prefix arguments are supplied, only those keys are re-offered to the
// destination's selection worker as fresh selected writes without BoRR/EoRR;
// any named key for which the RIB currently holds no winner is left unwritten.
const RefreshSelectedCommand = "request bgp rib refresh-selected"

// RefreshSelectedPrefixArgument introduces the optional trailing prefix key
// list on RefreshSelectedCommand for direct-withdrawal hand-back.
const RefreshSelectedPrefixArgument = "prefix"

// QueryRetainedCommand asks bgp-rib what Graceful Restart retains of the paths
// received from one peer address. It changes nothing, and its answer,
// RetainedAnswer, holds a count and no route.
//
// Argument: "<peer>", a valid IP address, with its zone when it is link-local.
const QueryRetainedCommand = "request bgp rib query-retained"

// PurgeRetainedCommand has bgp-rib delete the stale received paths of one peer
// address, whose retention the engine ended. It also ends the restart cycle that
// held them: bgp-gr was told of the end first, and releases no cycle afterwards.
// An operator types `request bgp rib purge-stale` instead, which leaves the cycle
// to bgp-gr.
//
// Arguments: "<peer> [<family> [<level>]]", as purge-stale takes them. With a
// family, the retention of that family alone is over, and the cycle ends with the
// last family it holds.
const PurgeRetainedCommand = "request bgp rib purge-retained"

// RetainedAnswer is the answer to QueryRetainedCommand, over every peer owner at
// the address. An unknown address answers zero. A missing count means the
// answer is unusable, so the reader must keep the member.
type RetainedAnswer struct {
	// StaleRoutes counts the received routes that are marked stale.
	StaleRoutes *uint64 `json:"stale-routes"`
}

// ReplayPage is one answer to ReplayRoutesCommand or ReplayPathCommand.
//
// For legacy sequence-paged reads, Routes are in ascending store sequence,
// LastIndex is the sequence of the last route in this page (or 0 when empty),
// and Family and LastCursor are omitted. For family-scoped reads, Family echoes
// the requested canonical "<afi>/<safi>" even on an empty final page, Routes
// are in ascending (MsgID, store sequence) order, LastCursor holds the last
// emitted "<msg-id>:<store-sequence>" tuple when Routes is non-empty, and
// LastIndex stays 0 so legacy sequence callers and scoped callers never share
// cursor fields.
//
// More is true when the store held routes past the page cursor that this page
// left out to stay inside ReplayPageBudget: the caller asks again from
// LastIndex (sequence mode) or LastCursor (family mode). More can be true with
// nothing left to send when the omitted routes are deleted before the next
// read; the caller then reads one empty page with More false, which costs one
// round trip and loses nothing.
//
// IngestedMsgID is the store's ingest position, a pointer so "untracked"
// (omitted) stays distinct from the real position 0. bgp-rs waits on it before
// it trusts an empty answer (rs/server_handlers.go, replayProgress.coversCut).
type ReplayPage struct {
	NetworkInstance string            `json:"network-instance,omitempty"`
	Routes          []rpc.StoredRoute `json:"routes"`
	LastIndex       uint64            `json:"last-index"`
	More            bool              `json:"more"`
	IngestedMsgID   *uint64           `json:"ingested-msg-id,omitempty"`
	Family          string            `json:"family,omitempty"`
	LastCursor      string            `json:"last-cursor,omitempty"`

	// Undecided names a source whose import policy is being changed, when the page
	// leaves out routes of it that an abort of the change would bring back. Empty
	// stands for none. Such a page is not the table: nothing else sends those routes
	// to a client that came up during the change. RelayReplay, RelayReplayFloor and
	// RelayReplayFamily read the page again until the change is decided.
	// RelayReplayInTransaction relays it and names the source to its caller.
	Undecided string `json:"undecided,omitempty"`
}

// ReplayTupleCursor is the (MsgID, Sequence) resume position of a family-scoped
// ReplayRoutesCommand walk. Its zero value starts a walk before any route and
// formats as "0". A resume cursor carries a nonzero MsgID and nonzero Sequence
// and formats as "<msg-id>:<store-sequence>".
type ReplayTupleCursor struct {
	MsgID    uint64
	Sequence uint64
}

// IsZero reports whether the cursor is the start-of-walk position (0, 0).
func (c ReplayTupleCursor) IsZero() bool {
	if c.MsgID != 0 {
		return false
	}
	return c.Sequence == 0
}

// Compare orders two tuple cursors lexicographically by MsgID, then Sequence.
func (c ReplayTupleCursor) Compare(other ReplayTupleCursor) int {
	if c.MsgID != other.MsgID {
		return cmp.Compare(c.MsgID, other.MsgID)
	}
	return cmp.Compare(c.Sequence, other.Sequence)
}

// Format encodes the cursor for the ReplayRoutesCommand wire argument and
// ReplayPage.LastCursor: "0" for the zero start cursor, or
// "<msg-id>:<store-sequence>" otherwise.
func (c ReplayTupleCursor) Format() string {
	if c.IsZero() {
		return "0"
	}
	var tb textbuf.Buffer
	return tb.Uint(c.MsgID).Byte(':').Uint(c.Sequence).String()
}

// ParseReplayTupleCursor parses a family-scoped ReplayRoutesCommand cursor
// argument: "0" for the first page, or "<msg-id>:<store-sequence>" with both
// components nonzero to resume.
func ParseReplayTupleCursor(raw string) (ReplayTupleCursor, error) {
	if raw == "0" {
		return ReplayTupleCursor{}, nil
	}
	return ParseReplayResumeCursor(raw)
}

// ParseReplayResumeCursor parses a non-zero family-scoped resume tuple cursor
// of the form "<msg-id>:<store-sequence>" where both components are positive
// decimal uint64 values.
func ParseReplayResumeCursor(raw string) (ReplayTupleCursor, error) {
	msgRaw, seqRaw, ok := strings.Cut(raw, ":")
	if !ok {
		return ReplayTupleCursor{}, fmt.Errorf("invalid family replay cursor %q (expected 0 or <msg-id>:<store-sequence>)", raw)
	}
	msgID, err := strconv.ParseUint(msgRaw, 10, 64)
	if err != nil {
		return ReplayTupleCursor{}, fmt.Errorf("invalid family replay cursor msg-id %q: %w", msgRaw, err)
	}
	if msgID == 0 {
		return ReplayTupleCursor{}, fmt.Errorf("invalid family replay cursor %q: msg-id must be nonzero", raw)
	}
	seq, err := strconv.ParseUint(seqRaw, 10, 64)
	if err != nil {
		return ReplayTupleCursor{}, fmt.Errorf("invalid family replay cursor sequence %q: %w", seqRaw, err)
	}
	if seq == 0 {
		return ReplayTupleCursor{}, fmt.Errorf("invalid family replay cursor %q: sequence must be nonzero", raw)
	}
	return ReplayTupleCursor{MsgID: msgID, Sequence: seq}, nil
}

// ReplayPageBudget bounds the serialized size of the routes one ReplayPage
// carries. Half the frame ceiling, for two reasons. The page crosses the
// transport twice (store to engine as an answer, engine to owner inside a
// dispatch result), so its envelope is paid twice. And the owner relays the
// page in ONE RelayStoredRoute call, whose frame must also stay under
// rpc.MaxMessageSize, so the page fits that call with room to spare.
const ReplayPageBudget = rpc.MaxMessageSize / 2

// ReplayDispatch sends one command to the engine and returns its status and
// data: the shape of sdk.Plugin.DispatchCommandArgs without the peer argument.
type ReplayDispatch func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error)

// ReplayRelay hands routes to the engine for relay to destination: the shape of
// sdk.Plugin.RelayStoredRoute. The engine judges the CALLER's send grant.
type ReplayRelay func(ctx context.Context, destination string, routes []rpc.StoredRoute) error

// ReplayProgress is what one RelayReplay call delivered.
type ReplayProgress struct {
	// LastIndex is the highest store sequence relayed, or 0 when nothing was.
	LastIndex uint64
	// Replayed counts the routes relayed, across every page.
	Replayed int
	// IngestedMsgID is the store's ingest position from the last page, or nil
	// when the store tracks none.
	IngestedMsgID *uint64
	// Undecided names a source that a page left out (ReplayPage.Undecided), and empty
	// stands for none. Only RelayReplayInTransaction sets it: the other walks wait.
	Undecided string
}

// ReplayFamilyProgress is what one RelayReplayFamily call delivered.
type ReplayFamilyProgress struct {
	// LastCursor is the highest (MsgID, Sequence) tuple relayed, or zero when
	// nothing was relayed.
	LastCursor ReplayTupleCursor
	// Replayed counts the routes relayed, across every page.
	Replayed int
	// IngestedMsgID is the store's ingest position from the last page, or nil
	// when the store tracks none (normal for a forked store).
	IngestedMsgID *uint64
}

// errReplayPageStalled reports a page that claims more routes but does not move
// the cursor, which would ask for the same page forever.
var errReplayPageStalled = errors.New("request bgp adj-rib-in replay routes: the store answered more routes without advancing " +
	"last-index, so the replay stopped rather than ask for the same page again")

var (
	// errReplayFamilyMissing refuses a scoped reply that omits the echoed family,
	// so an older store that ignores the family suffix cannot supply unfiltered
	// routes silently.
	errReplayFamilyMissing = errors.New("request bgp adj-rib-in replay routes: family-scoped answer omitted echoed family")
	// errReplayFamilyMismatch refuses a scoped reply whose echoed family or route
	// family disagrees with the requested family.
	errReplayFamilyMismatch = errors.New("request bgp adj-rib-in replay routes: family-scoped answer family mismatch")
	// errReplayCursorInvalid refuses a non-empty scoped page whose last-cursor is
	// missing or malformed.
	errReplayCursorInvalid = errors.New("request bgp adj-rib-in replay routes: family-scoped answer returned invalid last-cursor")
	// errReplayTupleStalled refuses a scoped page that fails to advance its
	// (MsgID, sequence) tuple cursor strictly past the previous page.
	errReplayTupleStalled = errors.New("request bgp adj-rib-in replay routes: the store did not advance its family replay tuple cursor")
)

// RelayReplayFamily walks the store's family-scoped replay for destination and
// fam, page by page, and relays every page through relay before it asks for the
// next one. cut is the max-msg-id argument, or "" for an unbounded replay.
//
// The first page sends "<destination> 0 [<cut>] family <afi/safi>" and every
// subsequent page resumes at "<destination> <msg-id>:<seq> [<cut>] family <afi/safi>".
// Every page (including an empty final page) MUST echo fam before any route is
// relayed, and every non-empty page MUST carry a strictly advancing
// (MsgID, sequence) tuple cursor.
//
// Safe for concurrent use when dispatch and relay are.
func RelayReplayFamily(ctx context.Context, dispatch ReplayDispatch, relay ReplayRelay,
	destination string, fam family.Family, cut string) (ReplayFamilyProgress, error) {
	var progress ReplayFamilyProgress
	famName := fam.String()
	resolved, ok := family.LookupFamily(famName)
	if !ok {
		return progress, fmt.Errorf("request bgp adj-rib-in replay routes: unregistered family %q", famName)
	}
	if resolved != fam {
		return progress, fmt.Errorf("request bgp adj-rib-in replay routes: unregistered family %q", famName)
	}
	if cut != "" {
		if _, err := strconv.ParseUint(cut, 10, 64); err != nil {
			return progress, fmt.Errorf("request bgp adj-rib-in replay routes: invalid max-msg-id %q: %w", cut, err)
		}
	}

	var cursor ReplayTupleCursor
	for {
		args := []string{destination, cursor.Format()}
		if cut != "" {
			args = append(args, cut)
		}
		args = append(args, ReplayFamilyArgument, famName)

		page, err := readDecidedPage(ctx, dispatch, args...)
		if err != nil {
			return progress, err
		}
		if err := validateScopedReplayFamily(&page, fam, famName); err != nil {
			return progress, err
		}
		progress.IngestedMsgID = page.IngestedMsgID

		if len(page.Routes) == 0 {
			if page.More {
				return progress, errReplayTupleStalled
			}
			return progress, nil
		}

		nextCursor, err := ParseReplayResumeCursor(page.LastCursor)
		if err != nil {
			return progress, fmt.Errorf("%w: %w", errReplayCursorInvalid, err)
		}
		if nextCursor.Compare(cursor) <= 0 {
			return progress, errReplayTupleStalled
		}

		if err := relay(ctx, destination, page.Routes); err != nil {
			return progress, fmt.Errorf("relay of %d replayed %s routes to %s: %w", len(page.Routes), famName, destination, err)
		}
		progress.Replayed += len(page.Routes)
		progress.LastCursor = nextCursor
		cursor = nextCursor

		if !page.More {
			return progress, nil
		}
	}
}

// validateScopedReplayFamily checks that a family-scoped ReplayPage echoed the
// requested family and that every route in the page belongs to that family.
func validateScopedReplayFamily(page *ReplayPage, want family.Family, wantName string) error {
	if page.Family == "" {
		return errReplayFamilyMissing
	}
	echoFam, ok := family.LookupFamily(page.Family)
	if !ok {
		return fmt.Errorf("%w: got %q, want %s", errReplayFamilyMismatch, page.Family, wantName)
	}
	if echoFam != want {
		return fmt.Errorf("%w: got %q, want %s", errReplayFamilyMismatch, page.Family, wantName)
	}
	for i := range page.Routes {
		rtFam, rtOK := family.LookupFamily(page.Routes[i].Family)
		if !rtOK {
			return fmt.Errorf("%w: route %d carried %q, want %s", errReplayFamilyMismatch, i, page.Routes[i].Family, wantName)
		}
		if rtFam != want {
			return fmt.Errorf("%w: route %d carried %q, want %s", errReplayFamilyMismatch, i, page.Routes[i].Family, wantName)
		}
	}
	return nil
}

// RelayReplay walks the store's replay for destination from fromIndex, page by
// page, and relays every page through relay before it asks for the next one.
// cut is the max-msg-id argument, or "" for an unbounded replay.
//
// The loop is bounded: each page past the first starts strictly after the last
// one ended (errReplayPageStalled refuses a page that does not), and the store's
// sequence counter is finite, so the walk ends when the store says More is
// false. An error from the store, from decoding, or from a relay ends the walk;
// the progress returned covers the pages relayed before it.
//
// Safe for concurrent use when dispatch and relay are.
func RelayReplay(ctx context.Context, dispatch ReplayDispatch, relay ReplayRelay,
	destination string, fromIndex uint64, cut string) (ReplayProgress, error) {
	return relayReplayPages(ctx, dispatch, relay, readDecidedPage, destination, fromIndex, cut, nil)
}

// RelayReplayInTransaction is RelayReplay for a caller that runs inside a configuration
// transaction. A change of an import policy is decided only when that transaction ends,
// so a caller that waited for the decision would wait for itself. A page that leaves a
// source out is therefore relayed as it is, and ReplayProgress.Undecided names the
// source. The caller MUST then have the store read again for destination after the
// transaction, because an abort brings the routes of the source back.
//
// Safe for concurrent use when dispatch and relay are.
func RelayReplayInTransaction(ctx context.Context, dispatch ReplayDispatch, relay ReplayRelay,
	destination string, fromIndex uint64, cut string) (ReplayProgress, error) {
	return relayReplayPages(ctx, dispatch, relay, readRoutesPage, destination, fromIndex, cut, nil)
}

// ReplayCut is the last UPDATE a replay carries, as a reactor MessageID. Later
// ones reach the client on the live path. The zero value is no cut, which is not
// the cut 0: a forked store reports no position to take one from.
type ReplayCut struct {
	MsgID uint64
	Known bool
}

// Argument is the max-msg-id argument of the cut, or "" for no cut.
func (c ReplayCut) Argument() string {
	if !c.Known {
		return ""
	}
	return textbuf.StringUint(c.MsgID)
}

// CoveredBy reports whether a store at position holds everything the cut covers.
// No cut and no position both read as covered: a store that reports no position
// gives nothing to wait for.
func (c ReplayCut) CoveredBy(position *uint64) bool {
	if !c.Known {
		return true
	}
	if position == nil {
		return true
	}
	return *position >= c.MsgID
}

// RelayReplayFloor is RelayReplay for an owner that has no cut yet. The first
// page is read without one, and says which position the store has reached. The
// cut is the higher of that position and floor, the last UPDATE the owner itself
// had processed when the client came up, and it bounds every later page. The
// position alone is too low for a source that ended, whose last UPDATE the store
// may lack. floor alone is too low for routes from before the owner ran.
//
// The cut returned is the zero ReplayCut when no page was read, or when the store
// reports no position. It is valid beside the error of a later page.
//
// Safe for concurrent use when dispatch and relay are.
func RelayReplayFloor(ctx context.Context, dispatch ReplayDispatch, relay ReplayRelay,
	destination string, fromIndex, floor uint64) (ReplayProgress, ReplayCut, error) {
	var cut ReplayCut
	progress, err := relayReplayPages(ctx, dispatch, relay, readDecidedPage, destination, fromIndex, "", func(position *uint64) string {
		if position != nil {
			cut = ReplayCut{MsgID: max(floor, *position), Known: true}
		}
		return cut.Argument()
	})
	return progress, cut, err
}

// replayPageRead reads one page of ReplayRoutesCommand: readDecidedPage or readRoutesPage.
type replayPageRead func(ctx context.Context, dispatch ReplayDispatch, args ...string) (ReplayPage, error)

// relayReplayPages is the loop of RelayReplay, RelayReplayInTransaction and
// RelayReplayFloor. takeCut, when set, is called once with the position of the first
// page read, and its answer is the cut of every page after that one.
func relayReplayPages(ctx context.Context, dispatch ReplayDispatch, relay ReplayRelay, read replayPageRead,
	destination string, fromIndex uint64, cut string, takeCut func(position *uint64) string) (ReplayProgress, error) {
	var progress ReplayProgress
	cursor := fromIndex
	for {
		args := []string{destination, textbuf.StringUint(cursor)}
		if cut != "" {
			args = append(args, cut)
		}
		page, err := read(ctx, dispatch, args...)
		if err != nil {
			return progress, err
		}
		progress.IngestedMsgID = page.IngestedMsgID
		if page.Undecided != "" {
			progress.Undecided = page.Undecided
		}
		if takeCut != nil {
			cut = takeCut(page.IngestedMsgID)
			takeCut = nil
		}
		if len(page.Routes) > 0 {
			if err := relay(ctx, destination, page.Routes); err != nil {
				return progress, fmt.Errorf("relay of %d replayed routes to %s: %w", len(page.Routes), destination, err)
			}
			progress.Replayed += len(page.Routes)
			progress.LastIndex = page.LastIndex
		}
		if !page.More {
			return progress, nil
		}
		if page.LastIndex <= cursor {
			return progress, errReplayPageStalled
		}
		cursor = page.LastIndex
	}
}

// RelayReplayPath reads one source path's current state from the store
// (ReplayPathCommand) and relays it to destination through relay, under the
// caller's own name. It reports how many routes it relayed: 0 when the
// destination is the source, otherwise 1.
//
// The relay leaves StoredRoute.InitialUpdate false: a validation change is a
// live change, so the engine holds it behind a peer-up replay still running
// toward destination, like a forwarded UPDATE. It sets
// StoredRoute.ValidationChange, so the engine does not send the path again when
// that replay carried it already.
//
// Safe for concurrent use when dispatch and relay are.
func RelayReplayPath(ctx context.Context, dispatch ReplayDispatch, relay ReplayRelay,
	destination, source, family, prefix, pathID string, owner, connection uint64) (int, error) {
	page, err := readReplayPage(ctx, dispatch, ReplayPathCommand, destination, source, family, prefix, pathID, textbuf.StringUint(owner), textbuf.StringUint(connection))
	if err != nil {
		return 0, err
	}
	if len(page.Routes) == 0 {
		return 0, nil
	}
	for i := range page.Routes {
		page.Routes[i].ValidationChange = true
	}
	if err := relay(ctx, destination, page.Routes); err != nil {
		return 0, fmt.Errorf("relay of revalidated path %s from %s to %s: %w", prefix, source, destination, err)
	}
	return len(page.Routes), nil
}

// SupersededPolicy reports whether the engine refused a relay because it names an import
// policy that is no longer current. It ends the withdrawal of a removed path: the engine
// took the routes of the earlier policy from the clients when it replaced that policy.
// The text is that of the reactor (errAdjOutPolicy): the answer of the engine carries no
// other mark. A nil err is no refusal.
func SupersededPolicy(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "under an import policy that is no longer current")
}

// ReplayUndecidedError is a replay that ended while the import policy of Source was
// being changed. The client was sent no page that lacks the routes of Source, so the
// replay is still owed. The zero value is invalid.
type ReplayUndecidedError struct {
	Source string
	cause  error
}

func (e *ReplayUndecidedError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("the import policy of peer ").Str(e.Source).
		Str(" is being changed, and its stored routes cannot be sent before that ends: ").Err(e.cause).String()
}

// Unwrap gives the error that ended the wait.
func (e *ReplayUndecidedError) Unwrap() error { return e.cause }

// readDecidedPage reads one page of ReplayRoutesCommand. A page that leaves out a
// source whose import policy is being changed (ReplayPage.Undecided) is read again
// until the change is accepted or aborted. The wait ends with ctx, or with the first
// read that dispatch refuses, so the budget of the replay bounds it. Its error is
// then a *ReplayUndecidedError.
func readDecidedPage(ctx context.Context, dispatch ReplayDispatch, args ...string) (ReplayPage, error) {
	undecided := ""
	delay := replayWaitInitial
	for {
		page, err := readRoutesPage(ctx, dispatch, args...)
		if err != nil {
			if undecided == "" {
				return page, err
			}
			return page, &ReplayUndecidedError{Source: undecided, cause: err}
		}
		if page.Undecided == "" {
			return page, nil
		}
		undecided = page.Undecided
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ReplayPage{}, &ReplayUndecidedError{Source: undecided, cause: ctx.Err()}
		}
		delay = min(2*delay, replayWaitMax)
	}
}

// readRoutesPage reads one page of ReplayRoutesCommand as the store answers it, also when
// the page leaves out a source whose import policy is being changed.
func readRoutesPage(ctx context.Context, dispatch ReplayDispatch, args ...string) (ReplayPage, error) {
	return readReplayPage(ctx, dispatch, ReplayRoutesCommand, args...)
}

// readReplayPage sends command to the store and decodes its ReplayPage. args[0]
// MUST be the destination, which the errors name. A refusal that says that no
// running plugin serves ReplayRoutesCommand wraps ErrReplayStoreAbsent beside the
// refusal itself.
func readReplayPage(ctx context.Context, dispatch ReplayDispatch, command string, args ...string) (ReplayPage, error) {
	var page ReplayPage
	status, data, err := dispatch(ctx, command, args...)
	if err != nil {
		if replayStoreUnserved(err) {
			return page, fmt.Errorf("%w: %w", ErrReplayStoreAbsent, err)
		}
		return page, err
	}
	if status != "done" {
		return page, fmt.Errorf("%s for %s answered status %q, want done", command, args[0], status)
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return page, fmt.Errorf("%s for %s: undecodable answer: %w", command, args[0], err)
	}
	return page, nil
}
