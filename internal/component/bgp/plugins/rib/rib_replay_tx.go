// Design: docs/architecture/plugin/rib-storage-design.md -- transactional replay worker, RIB staging, and AC-13 retired-session settlement.
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.2, peer deletes routes when a session ends
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, graceful-restart helper bounds stale routes by End-of-RIB or Restart Time
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, long-lived graceful-restart helper bounds stale routes by Long-Lived Stale Time
// Related: rib_replay_pending.go -- pending desired store for policy-withdrawn routes.
// Related: rib_selected_retired.go -- classifyRetiredSession and selectedDispatch retired settlement.
package rib

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// replayMaxAdmissionAttempts caps fresh offer/renew admission attempts per
	// captured key/operation under cut or policy churn.
	replayMaxAdmissionAttempts = 8

	replayControlActionRenew  = "renew"
	replayControlActionOffer  = "offer"
	replayControlActionCommit = "commit"
	replayControlActionStatus = "status"
	replayControlActionCancel = "cancel"
	replayControlActionAck    = "ack"

	replayControlCommand = "update text"
)

var (
	errReplayTransactionsUnsupported = errors.New("replay transaction controls require an engine advertising replay-result-version 1")
	errReplayAdmissionChurn          = errors.New("replay transition did not settle within the bounded admission retry limit")
	errReplayResultMissing           = errors.New("replay control returned no replay-result")
	errReplayResultInvalid           = errors.New("replay control returned a mismatched or invalid replay-result")
	errReplayControlNotBound         = errors.New("replay transaction controls require a bound destination session")
	errReplayReceiptOvertaken        = errors.New("replay transition receipt was overtaken by a newer advertisement or withdrawal")
)

// replaySendFunc sends one bound update-route request and returns the full
// validated output alongside any error (sdk.Plugin.UpdateRouteRequestResult).
type replaySendFunc func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error)

// replayStageKind is the lifecycle phase of one RIB-staged in-flight replay
// transition. Zero is unspecified.
type replayStageKind uint8

const (
	replayStageUnspecified replayStageKind = iota
	replayStagePrepared
	replayStageCommitting
	replayStageCommitted
)

// replayInFlightStage holds the RIB-owned candidate bytes, bindings, and
// pre-policy input of one in-flight transition on a destination session. It
// remains invisible to ribOut, show, route counts, and held maintenance until
// a joined ReplayPhaseCommitted outcome confirms physical flush.
//
// When inputKind is ribOutInputDistinct, this stage owns one pool reference on
// inputHandle that release() drops exactly once.
type replayInFlightStage struct {
	txID               uint64
	destinationOwner   uint64
	destinationSession uint64
	peer               netip.Addr
	family             family.Family
	key                ribOutKey
	addPath            bool
	nativeNLRI         string
	nextHop            string
	staleLevel         uint8
	configStatic       bool
	nextHopSelf        bool
	selected           bool
	directOrigin       bool
	localOrigin        bool

	sourcePeer         string
	sourceOwner        uint64
	sourceConnectionID uint64
	sourceMessageID    uint64
	sourcePolicyEpoch  uint64
	sourceID           uint32
	sourcePath         uint32
	sourceAddPath      bool

	inputKind      ribOutInputKind
	inputRail      wireu.PrePolicyRail
	inputASN4      bool
	inputHandle    attrpool.Handle
	inputMPNextHop string
	inputMeta      map[string]any

	kind          replayStageKind
	priorReceipt  uint64
	isRestore     bool
	isDenied      bool
	preparedCut   uint64
	digest        string
	candidate     []byte
	sourceRetired bool

	observedSentMsgID uint64
	done              chan struct{}
}

// replaySessionTracker holds per-(destinationOwner, destinationSession)
// transactional replay state. sem (capacity 1) serializes at most one eligible
// transition in flight per destination session outside peerMu. All other
// fields are guarded by RIBManager.peerMu.
type replaySessionTracker struct {
	sem            chan struct{}
	nextTxID       uint64
	retired        error
	stage          *replayInFlightStage
	pendingAckTxID uint64
}

// replayTransitionRequest names one single-key transition (either held S or
// pending W) to execute on target.
type replayTransitionRequest struct {
	target        replayDestination
	family        family.Family
	key           ribOutKey
	addPath       bool
	configuredKey bool
	excludedOwner string
	staleLevel    uint8
	route         *Route
	held          *ribOutEntry
	pending       *pendingDesiredEntry
	// offers is the refresh or the resend this offer belongs to, nil for any other
	// replay.
	offers *refreshOffers
	// leaveToElection lets the engine leave the held route to an election
	// (bgptypes.ReplayLeaveToElectionMeta). A refresh MUST NOT set it.
	leaveToElection bool
}

// endsOnHeldBack reports whether err ends the transition at once: the engine held
// the route back, and the refresh that req belongs to offers it again after a
// second. Any other caller has only its own tries, and so has a held row of
// `clear bgp rib out-excluding-owner`.
func (req *replayTransitionRequest) endsOnHeldBack(err error) bool {
	if req.offers == nil {
		return false
	}
	if req.held != nil && req.offers.excludedOwner != "" {
		return false
	}
	return isRouteHeldBack(err)
}

// retiredStageHandle captures the immutable identity of an in-flight stage
// whose source retired under peerMu, so the caller can issue cancel(T),
// withdraw any proven S2, and join stage.done after releasing peerMu.
type retiredStageHandle struct {
	target replayDestination
	txID   uint64
	stage  *replayInFlightStage
	done   chan struct{}
}

func (s *replayInFlightStage) release() {
	if s == nil {
		return
	}
	if s.inputKind == ribOutInputDistinct {
		if s.inputHandle.IsValid() {
			_ = pool.RibOut.Release(s.inputHandle)
			s.inputHandle = attrpool.InvalidHandle
		}
	}
	s.candidate = nil
}

func (s *replayInFlightStage) closeDone() {
	if s == nil {
		return
	}
	if s.done == nil {
		return
	}
	select {
	case <-s.done:
	default:
		close(s.done)
	}
}

func (s *replayInFlightStage) asRibOutEntry() ribOutEntry {
	return ribOutEntry{
		MsgID:              s.priorReceipt,
		DestinationSession: s.destinationSession,
		AttrHandle:         attrpool.InvalidHandle,
		StaleLevel:         s.staleLevel,
		ConfigStatic:       s.configStatic,
		NextHopSelf:        s.nextHopSelf,
		Selected:           s.selected,
		DirectOrigin:       s.directOrigin,
		AddPath:            s.addPath,
		NativeNLRI:         s.nativeNLRI,
		NextHop:            s.nextHop,
		SourcePeer:         s.sourcePeer,
		SourceMessageID:    s.sourceMessageID,
		SourcePolicyEpoch:  s.sourcePolicyEpoch,
		SourceID:           s.sourceID,
		SourceOwner:        s.sourceOwner,
		SourceConnectionID: s.sourceConnectionID,
		SourcePath:         s.sourcePath,
		SourceAddPath:      s.sourceAddPath,
		LocalOrigin:        s.localOrigin,
		InputKind:          s.inputKind,
		InputRail:          s.inputRail,
		InputASN4:          s.inputASN4,
		InputHandle:        s.inputHandle,
		InputMPNextHop:     s.inputMPNextHop,
		InputMeta:          s.inputMeta,
	}
}

// supportsReplayTransactions reports whether the authenticated engine
// connection positively negotiated Stage 1 replay-result-version 1.
func (r *RIBManager) supportsReplayTransactions() bool {
	if r.replayTxSupportOverride != nil {
		return *r.replayTxSupportOverride
	}
	if r.plugin == nil {
		return false
	}
	return r.plugin.SupportsReplayResult()
}

// defaultReplaySend returns the production bound update-route sender when no
// custom sender is supplied.
func (r *RIBManager) defaultReplaySend() replaySendFunc {
	if r.replaySendHook != nil {
		return r.replaySendHook
	}
	if r.plugin == nil {
		return nil
	}
	return r.sendUpdateRouteRequestResult
}

func (r *RIBManager) sendUpdateRouteRequestResult(ctx context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if input.NetworkInstance == "" {
		input.NetworkInstance = r.networkInstance
	}
	return r.plugin.UpdateRouteRequestResult(ctx, input)
}

func (r *RIBManager) replayTrackerLocked(dest replayDestSession) *replaySessionTracker {
	if r.replaySessions == nil {
		r.replaySessions = make(map[replayDestSession]*replaySessionTracker)
	}
	tracker := r.replaySessions[dest]
	if tracker == nil {
		tracker = &replaySessionTracker{sem: make(chan struct{}, 1)}
		r.replaySessions[dest] = tracker
	}
	return tracker
}

func (r *RIBManager) clearTrackerStageLocked(tracker *replaySessionTracker) {
	if tracker == nil {
		return
	}
	if tracker.stage == nil {
		return
	}
	stage := tracker.stage
	tracker.stage = nil
	stage.release()
	stage.closeDone()
	r.replayInFlightCount.Add(-1)
}

func (r *RIBManager) installTrackerStageLocked(tracker *replaySessionTracker, stage *replayInFlightStage) {
	if tracker.stage != nil {
		r.clearTrackerStageLocked(tracker)
	}
	tracker.stage = stage
	r.replayInFlightCount.Add(1)
}

// settleReplaySessionRetired implements AC-13 definite non-delivery settlement
// when any replay control bound to (destOwner, destSession) receives a
// validated failure-cause 1 (rpc.ErrTargetSessionRetired). It issues zero
// status(T) probes, releases any in-flight stage (including an unconfirmed
// commit's retirement obligation and candidate bytes) and every pending
// desired entry / W certificate for that session, installs no S2 or receipt,
// and sends no withdrawal.
func (r *RIBManager) settleReplaySessionRetired(destOwner, destSession uint64, refusal error) {
	if destOwner == 0 {
		return
	}
	if destSession == 0 {
		return
	}
	dest := replayDestSession{owner: destOwner, session: destSession}
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	tracker := r.replayTrackerLocked(dest)
	if tracker.retired == nil {
		tracker.retired = refusal
	}
	r.clearTrackerStageLocked(tracker)
	tracker.pendingAckTxID = 0
	r.retirePendingSessionLocked(destOwner, destSession)
	r.dropPostponedRefreshesLocked(func(ended replayDestSession) bool { return ended == dest })
}

// retireReplaySessionLocked drops replay transaction state and pending desired
// entries for (destOwner, destSession) on session DOWN or retirement. Caller
// MUST hold peerMu.
func (r *RIBManager) retireReplaySessionLocked(destOwner, destSession uint64) {
	if destOwner == 0 {
		return
	}
	if destSession == 0 {
		r.retireReplayDestinationExceptSessionLocked(destOwner, 0)
		return
	}
	dest := replayDestSession{owner: destOwner, session: destSession}
	if tracker := r.replaySessions[dest]; tracker != nil {
		r.clearTrackerStageLocked(tracker)
		tracker.pendingAckTxID = 0
		delete(r.replaySessions, dest)
	}
	r.retirePendingSessionLocked(destOwner, destSession)
	r.dropPostponedRefreshesLocked(func(ended replayDestSession) bool { return ended == dest })
}

// retireReplayDestinationExceptSessionLocked drops replay trackers and pending
// desired entries for every session of destOwner other than keepSession (or
// all sessions when keepSession == 0). Caller MUST hold peerMu.
func (r *RIBManager) retireReplayDestinationExceptSessionLocked(destOwner, keepSession uint64) {
	for dest, tracker := range r.replaySessions {
		if dest.owner != destOwner {
			continue
		}
		if keepSession != 0 && dest.session == keepSession {
			continue
		}
		r.clearTrackerStageLocked(tracker)
		tracker.pendingAckTxID = 0
		delete(r.replaySessions, dest)
	}
	r.retirePendingDestinationExceptSessionLocked(destOwner, keepSession)
	r.dropPostponedRefreshesLocked(func(ended replayDestSession) bool {
		if ended.owner != destOwner {
			return false
		}
		return keepSession == 0 || ended.session != keepSession
	})
}

// retireAllReplayStateLocked releases every pending desired entry and every
// in-flight stage on RIB shutdown. Caller MUST hold peerMu.
func (r *RIBManager) retireAllReplayStateLocked() {
	for dest, tracker := range r.replaySessions {
		r.clearTrackerStageLocked(tracker)
		tracker.pendingAckTxID = 0
		delete(r.replaySessions, dest)
	}
	r.retirePendingAllLocked()
	r.dropPostponedRefreshesLocked(func(replayDestSession) bool { return true })
	r.replayInFlightCount.Store(0)
}

// buildReplayBaseInput constructs the common bound UpdateRouteInput for any of
// the 7 replay controls from the SINGLE captured replayDestination.
func buildReplayBaseInput(ctx context.Context, target replayDestination) (context.Context, context.CancelFunc, rpc.UpdateRouteInput) {
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	deadline, _ := work.Deadline()
	input := rpc.UpdateRouteInput{
		PeerSelector:       target.peer.String(),
		DestinationOwner:   target.owner,
		DestinationSession: target.session,
		DeadlineMS:         deadline.UnixMilli(),
	}
	return work, cancel, input
}

func buildReplayControlInput(ctx context.Context, target replayDestination, action string, txID uint64) (context.Context, context.CancelFunc, rpc.UpdateRouteInput) {
	work, cancel, input := buildReplayBaseInput(ctx, target)
	var tb textbuf.Buffer
	input.Command = replayControlCommand
	input.Meta = map[string]any{
		bgptypes.ReplayActionMeta: action,
		bgptypes.ReplayTxMeta:     tb.Uint(txID).String(),
	}
	return work, cancel, input
}

func buildReplayCommitInput(ctx context.Context, target replayDestination, txID, cut uint64, digest string, candidate []byte) (context.Context, context.CancelFunc, rpc.UpdateRouteInput) {
	work, cancel, input := buildReplayBaseInput(ctx, target)
	var txBuf, cutBuf textbuf.Buffer
	input.Command = replayControlCommand
	input.Meta = map[string]any{
		bgptypes.ReplayActionMeta:    replayControlActionCommit,
		bgptypes.ReplayTxMeta:        txBuf.Uint(txID).String(),
		bgptypes.ReplayCutMeta:       cutBuf.Uint(cut).String(),
		bgptypes.ReplayDigestMeta:    digest,
		bgptypes.ReplayCandidateMeta: hex.EncodeToString(candidate),
	}
	return work, cancel, input
}

func buildReplayRenewInput(ctx context.Context, target replayDestination, txID uint64, fam family.Family, route *Route, configuredKey bool, staleLevel uint8, excludedOwner string) (context.Context, context.CancelFunc, rpc.UpdateRouteInput) {
	work, cancel, input := buildReplayBaseInput(ctx, target)
	var txBuf textbuf.Buffer
	meta := map[string]any{
		bgptypes.ReplayActionMeta:  replayControlActionRenew,
		bgptypes.ReplayTxMeta:      txBuf.Uint(txID).String(),
		bgptypes.ReplayFamilyMeta:  fam.String(),
		bgptypes.ReplayKeyNLRIMeta: bgp.RouteNLRIHex(route),
	}
	if configuredKey {
		meta[bgptypes.ReplayConfiguredKeyMeta] = true
	}
	if staleLevel > 0 {
		meta[bgptypes.ReplayStaleLevelMeta] = staleLevel
	}
	if excludedOwner != "" {
		meta[bgptypes.ReplayExcludedOwnerMeta] = excludedOwner
	}
	input.Command = replayControlCommand
	input.Meta = meta
	return work, cancel, input
}

func buildReplayOfferInput(ctx context.Context, req *replayTransitionRequest, txID uint64) (context.Context, context.CancelFunc, rpc.UpdateRouteInput) {
	work, cancel, input := buildReplayBaseInput(ctx, req.target)
	var txBuf textbuf.Buffer
	if req.held != nil {
		meta := replayRequestMeta(req.route, req.held.MsgID, req.staleLevel)
		meta[bgptypes.ReplayActionMeta] = replayControlActionOffer
		meta[bgptypes.ReplayTxMeta] = txBuf.Uint(txID).String()
		if req.configuredKey {
			meta[bgptypes.ReplayConfiguredKeyMeta] = true
		}
		if req.staleLevel > 0 {
			meta[bgptypes.ReplayStaleLevelMeta] = req.staleLevel
		}
		if req.leaveToElection {
			meta[bgptypes.ReplayLeaveToElectionMeta] = true
		}
		input.Command = formatRouteCommand(req.route)
		input.Meta = meta
		if !req.configuredKey {
			input.SourcePolicyEpoch = req.route.SourcePolicyEpoch
		}
		return work, cancel, input
	}
	meta := replayPendingOfferMeta(req.route, req.pending.denialReceipt, req.pending.denialCut, req.staleLevel)
	meta[bgptypes.ReplayActionMeta] = replayControlActionOffer
	meta[bgptypes.ReplayTxMeta] = txBuf.Uint(txID).String()
	if req.configuredKey {
		meta[bgptypes.ReplayConfiguredKeyMeta] = true
	}
	input.Command = formatPendingOfferCommand(req.route)
	input.Meta = meta
	if !req.configuredKey {
		input.SourcePolicyEpoch = req.route.SourcePolicyEpoch
	}
	return work, cancel, input
}

func validateReplayResultBinding(res *rpc.ReplayResult, target replayDestination, txID uint64) error {
	if res == nil {
		return errReplayResultMissing
	}
	if res.TxID != txID {
		return fmt.Errorf("%w: tx-id %d != expected %d", errReplayResultInvalid, res.TxID, txID)
	}
	if res.DestinationSession != target.session {
		return fmt.Errorf("%w: destination-session %d != expected %d", errReplayResultInvalid, res.DestinationSession, target.session)
	}
	destAddr, err := netip.ParseAddr(res.Destination)
	if err != nil {
		return fmt.Errorf("%w: destination %q: %w", errReplayResultInvalid, res.Destination, err)
	}
	if destAddr != target.peer {
		return fmt.Errorf("%w: destination %s != expected %s", errReplayResultInvalid, destAddr, target.peer)
	}
	return nil
}

// stageFromTransition builds a RIB-owned replayInFlightStage from a prepared
// offer/renew reply, cloning Candidate bytes out of the response and taking an
// owned pool reference on any distinct pre-policy input handle.
func stageFromTransition(req *replayTransitionRequest, txID uint64, res *rpc.ReplayResult) *replayInFlightStage {
	stage := &replayInFlightStage{
		txID:               txID,
		destinationOwner:   req.target.owner,
		destinationSession: req.target.session,
		peer:               req.target.peer,
		family:             req.family,
		key:                req.key,
		addPath:            req.addPath,
		staleLevel:         req.staleLevel,
		configStatic:       req.configuredKey,
		inputHandle:        attrpool.InvalidHandle,
		kind:               replayStagePrepared,
		isRestore:          res.Restored,
		isDenied:           res.Denied,
		preparedCut:        res.Cut,
		digest:             res.Digest,
		candidate:          bytes.Clone(res.Candidate),
		done:               make(chan struct{}),
	}
	if req.held != nil {
		e := req.held
		stage.nativeNLRI = e.NativeNLRI
		stage.nextHop = e.NextHop
		stage.configStatic = e.ConfigStatic
		stage.nextHopSelf = e.NextHopSelf
		stage.selected = e.Selected
		stage.directOrigin = e.DirectOrigin
		stage.localOrigin = e.LocalOrigin
		stage.sourcePeer = e.SourcePeer
		stage.sourceOwner = e.SourceOwner
		stage.sourceConnectionID = e.SourceConnectionID
		stage.sourceMessageID = e.SourceMessageID
		stage.sourcePolicyEpoch = e.SourcePolicyEpoch
		stage.sourceID = e.SourceID
		stage.sourcePath = e.SourcePath
		stage.sourceAddPath = e.SourceAddPath
		stage.priorReceipt = e.MsgID
		stage.inputRail = e.InputRail
		stage.inputASN4 = e.InputASN4
		stage.inputMPNextHop = e.InputMPNextHop
		stage.inputMeta = e.InputMeta
		switch e.InputKind {
		case ribOutInputDistinct:
			if e.InputHandle.IsValid() {
				stage.inputKind = ribOutInputDistinct
				stage.inputHandle = e.InputHandle
				_ = pool.RibOut.AddRef(stage.inputHandle)
			}
		case ribOutInputSharesSent:
			if e.AttrHandle.IsValid() {
				stage.inputKind = ribOutInputDistinct
				stage.inputHandle = e.AttrHandle
				_ = pool.RibOut.AddRef(stage.inputHandle)
			} else {
				stage.inputKind = ribOutInputEmpty
			}
		case ribOutInputEmpty:
			stage.inputKind = ribOutInputEmpty
		case ribOutInputUnrecorded:
		}
		return stage
	}
	if req.pending != nil {
		p := req.pending
		stage.nativeNLRI = p.nativeNLRI
		stage.nextHop = p.nextHop
		stage.configStatic = p.configStatic
		stage.nextHopSelf = p.nextHopSelf
		stage.selected = p.selected
		stage.directOrigin = p.directOrigin
		stage.localOrigin = p.localOrigin
		stage.sourcePeer = p.sourcePeer
		stage.sourceOwner = p.sourceOwner
		stage.sourceConnectionID = p.sourceConnectionID
		stage.sourceMessageID = p.sourceMessageID
		stage.sourcePolicyEpoch = p.sourcePolicyEpoch
		stage.sourceID = p.sourceID
		stage.sourcePath = p.sourcePath
		stage.sourceAddPath = p.sourceAddPath
		stage.priorReceipt = p.priorReceipt
		stage.inputKind = p.inputKind
		stage.inputRail = p.inputRail
		stage.inputASN4 = p.inputASN4
		stage.inputMPNextHop = p.inputMPNextHop
		stage.inputMeta = p.inputMeta
		if p.inputKind == ribOutInputDistinct && p.inputHandle.IsValid() {
			stage.inputHandle = p.inputHandle
			_ = pool.RibOut.AddRef(stage.inputHandle)
		}
	}
	return stage
}

// executeReplayTransition runs one single-key transactional replay
// (offer/renew -> stage -> commit -> status/cancel recovery -> ack) on target,
// honoring ctx deadlines, the 8-attempt admission cap, Stage 1 capability
// negotiation, and AC-13 retired-session settlement.
func (r *RIBManager) executeReplayTransition(ctx context.Context, req *replayTransitionRequest, send replaySendFunc) error {
	if !r.supportsReplayTransactions() {
		return errReplayTransactionsUnsupported
	}
	if req.target.owner == 0 {
		return errReplayControlNotBound
	}
	if req.target.session == 0 {
		return errReplayControlNotBound
	}
	if !req.target.peer.IsValid() {
		return errReplayControlNotBound
	}
	if send == nil {
		return errors.New("replay transaction has no bound update-route sender")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	dest := replayDestSession{owner: req.target.owner, session: req.target.session}
	r.peerMu.Lock()
	tracker := r.replayTrackerLocked(dest)
	if tracker.retired != nil {
		retired := tracker.retired
		r.peerMu.Unlock()
		return retired
	}
	r.peerMu.Unlock()

	select {
	case tracker.sem <- struct{}{}:
		defer func() { <-tracker.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}

	// Re-check retired state and reconcile any unresolved prior stage or lost ack.
	if err := r.drainPriorReplayState(ctx, req.target, tracker, send); err != nil {
		return err
	}

	useRenew := req.held == nil && req.pending != nil && req.pending.denialReceipt == ""

	// lost is why the last attempt of a refresh got no answer, nil when it did.
	var lost error
	for range replayMaxAdmissionAttempts {
		if err := ctx.Err(); err != nil {
			return err
		}

		r.peerMu.Lock()
		if tracker.retired != nil {
			retired := tracker.retired
			r.peerMu.Unlock()
			return retired
		}
		tracker.nextTxID++
		txID := tracker.nextTxID
		r.peerMu.Unlock()

		var (
			work   context.Context
			cancel context.CancelFunc
			input  rpc.UpdateRouteInput
		)
		if useRenew {
			work, cancel, input = buildReplayRenewInput(ctx, req.target, txID, req.family, req.route, req.configuredKey, req.staleLevel, req.excludedOwner)
		} else {
			work, cancel, input = buildReplayOfferInput(ctx, req, txID)
		}
		req.offers.stamp(input.Meta)
		output, err := send(work, input)
		cancel()
		req.offers.learn(work, output, err)
		lost = nil

		if refusal := classifyRetiredSession(req.target.session, output, err); refusal != nil {
			r.settleReplaySessionRetired(req.target.owner, req.target.session, refusal)
			return refusal
		}
		if err != nil {
			if output == nil {
				// Lost prepare response cannot have written wire bytes.
				// Cancel T before attempting a fresh prepare.
				cancelErr := r.cancelLostPrepare(ctx, req.target, tracker, txID, send)
				if cancelErr != nil {
					return cancelErr
				}
				lost = err
				continue
			}
			// Before the text checks: the failure's text can quote another one.
			if errors.Is(err, rpc.ErrExportFilterUnanswered) {
				return err
			}
			if errors.Is(err, rpc.ErrRouteSourceEnded) {
				if req.pending != nil {
					r.peerMu.Lock()
					r.removePendingDesiredLocked(req.pending.pendingKey())
					r.peerMu.Unlock()
				}
				return err
			}
			if isReplayCutMismatchError(err) {
				if req.pending != nil && !useRenew {
					// After any cut gap on W, refuse the old W proof and renew.
					useRenew = true
					continue
				}
				if req.endsOnHeldBack(err) {
					return err
				}
				continue
			}
			if isReplayPolicyChangedError(err) {
				continue
			}
			return err
		}
		if err := validateReplayResultBinding(output.ReplayResult, req.target, txID); err != nil {
			return err
		}
		res := output.ReplayResult

		// Open wire enum: ReplayResult.Validate refused unspecified/unknown phases.
		switch res.Phase {
		case rpc.ReplayPhaseCancelled:
			if req.pending != nil && useRenew {
				r.peerMu.Lock()
				r.removePendingDesiredLocked(req.pending.pendingKey())
				r.peerMu.Unlock()
			}
			if ackErr := r.sendReplayAck(ctx, req.target, tracker, txID, send); ackErr != nil {
				return ackErr
			}
			if res.LeftToElection {
				if !req.leaveToElection {
					return fmt.Errorf("%w: a route was left to an election without permission", errReplayResultInvalid)
				}
				return nil // Settled: the election sends the destination its answer.
			}
			if req.held != nil {
				return errReplayReceiptOvertaken
			}
			return nil

		case rpc.ReplayPhaseCommitted:
			// Continued denial on W (or renew that evaluated to denied): zero
			// wire write, fresh authenticated W certificate and cut.
			if res.Denied && req.pending != nil && res.DenialReceipt != "" {
				r.peerMu.Lock()
				if existing, found := r.lookupPendingDesiredLocked(req.pending.pendingKey()); found {
					existing.denialReceipt = res.DenialReceipt
					existing.denialCut = res.Cut
				}
				r.peerMu.Unlock()
			}
			return r.sendReplayAck(ctx, req.target, tracker, txID, send)

		case rpc.ReplayPhasePrepared:
			if res.StatusOnly {
				return fmt.Errorf("%w: prepared offer cannot be status-only", errReplayResultInvalid)
			}
			if len(res.Candidate) == 0 {
				return fmt.Errorf("%w: prepared offer missing candidate bytes", errReplayResultInvalid)
			}
			stage := stageFromTransition(req, txID, res)
			r.peerMu.Lock()
			if tracker.retired != nil {
				retired := tracker.retired
				r.peerMu.Unlock()
				stage.release()
				stage.closeDone()
				return retired
			}
			// Check whether source retired while offer/renew was in flight.
			if stage.isRestore && !r.stageSourceStillDesiredLocked(stage) {
				stage.sourceRetired = true
			}
			r.installTrackerStageLocked(tracker, stage)
			retiredBeforeCommit := stage.sourceRetired
			r.peerMu.Unlock()

			if retiredBeforeCommit {
				return r.cancelPreparedStage(ctx, req.target, tracker, stage, send)
			}

			retry, withheld, commitErr := r.commitStagedTransition(ctx, req.target, tracker, stage, send)
			if commitErr != nil {
				return commitErr
			}
			if !retry {
				// The source sent the route again after the offer, so nothing was
				// written: the peer still holds the old copy.
				if req.held != nil && !r.replayStageWasCommitted(stage) {
					return errReplayReceiptOvertaken
				}
				return nil
			}
			if req.endsOnHeldBack(withheld) {
				return withheld
			}
			if req.pending != nil {
				useRenew = true
			}
			continue

		case rpc.ReplayPhaseUnspecified:
			return errReplayResultInvalid
		default:
			return errReplayResultInvalid
		}
	}

	// A refresh keeps a family for a route that an election owes, never for an
	// engine that does not answer.
	if lost != nil && req.offers != nil {
		return fmt.Errorf("%w: %w", errReplayAnswerLost, lost)
	}
	if lost != nil {
		// Both, so that `clear bgp rib out-excluding-owner` fails at once too.
		return fmt.Errorf("%w: %w: %w", errReplayAdmissionChurn, errReplayAnswerLost, lost)
	}
	return errReplayAdmissionChurn
}

// drainPriorReplayState reconciles any unresolved in-flight stage or
// unacknowledged prior txID on tracker before a new transaction begins.
// Caller MUST hold tracker.sem and MUST NOT hold peerMu.
func (r *RIBManager) drainPriorReplayState(ctx context.Context, target replayDestination, tracker *replaySessionTracker, send replaySendFunc) error {
	r.peerMu.Lock()
	if tracker.retired != nil {
		retired := tracker.retired
		r.peerMu.Unlock()
		return retired
	}
	stage := tracker.stage
	r.peerMu.Unlock()

	if stage != nil {
		if _, err := r.reconcileInFlightStage(ctx, target, tracker, stage, send); err != nil {
			return err
		}
	}
	r.peerMu.Lock()
	if tracker.retired != nil {
		retired := tracker.retired
		r.peerMu.Unlock()
		return retired
	}
	pendingAck := tracker.pendingAckTxID
	r.peerMu.Unlock()
	if pendingAck != 0 {
		if err := r.sendReplayAck(ctx, target, tracker, pendingAck, send); err != nil {
			return err
		}
	}
	return nil
}

// commitStagedTransition executes commit(T, candidate) for a staged
// Prepared transition, reconciling any non-retired failure via status(T).
// Returns (retry=true, withheld, nil) when the attempt was cleanly canceled
// without writing and the caller may attempt a fresh admission. withheld is then
// the failure that the commit answered, nil when it answered none.
func (r *RIBManager) commitStagedTransition(ctx context.Context, target replayDestination, tracker *replaySessionTracker, stage *replayInFlightStage, send replaySendFunc) (retry bool, withheld, err error) {
	r.peerMu.Lock()
	if tracker.retired != nil {
		retired := tracker.retired
		r.peerMu.Unlock()
		return false, nil, retired
	}
	if stage.sourceRetired {
		r.peerMu.Unlock()
		return false, nil, r.cancelPreparedStage(ctx, target, tracker, stage, send)
	}
	stage.kind = replayStageCommitting
	txID := stage.txID
	cut := stage.preparedCut
	digest := stage.digest
	candidate := stage.candidate
	r.peerMu.Unlock()

	work, cancel, input := buildReplayCommitInput(ctx, target, txID, cut, digest, candidate)
	output, sendErr := send(work, input)
	cancel()

	if refusal := classifyRetiredSession(target.session, output, sendErr); refusal != nil {
		r.settleReplaySessionRetired(target.owner, target.session, refusal)
		return false, nil, refusal
	}
	if sendErr != nil {
		// No non-retired failure names the phase of T, a route that the engine
		// held back included: keep stage and probe status(T) on the same captured
		// destination.
		retry, err = r.reconcileInFlightStage(ctx, target, tracker, stage, send)
		return retry, sendErr, err
	}
	if err := validateReplayResultBinding(output.ReplayResult, target, txID); err != nil {
		// Unvalidated / mismatched result stays unknown: probe status(T).
		retry, err = r.reconcileInFlightStage(ctx, target, tracker, stage, send)
		return retry, nil, err
	}
	res := output.ReplayResult
	if res.Phase == rpc.ReplayPhaseCommitted && res.Digest == digest {
		return false, nil, r.settleCommittedStage(ctx, target, tracker, stage, res, send)
	}
	if res.Phase == rpc.ReplayPhaseCancelled {
		r.peerMu.Lock()
		if tracker.stage == stage {
			r.clearTrackerStageLocked(tracker)
		}
		r.peerMu.Unlock()
		if err := r.sendReplayAck(ctx, target, tracker, txID, send); err != nil {
			return false, nil, err
		}
		return true, nil, nil
	}
	retry, err = r.reconcileInFlightStage(ctx, target, tracker, stage, send)
	return retry, nil, err
}

// reconcileInFlightStage probes status(T) (or cancel(T) if sourceRetired) on
// the captured destination to recover the authoritative writer outcome for an
// unconfirmed commit or unknown reply.
func (r *RIBManager) reconcileInFlightStage(ctx context.Context, target replayDestination, tracker *replaySessionTracker, stage *replayInFlightStage, send replaySendFunc) (retry bool, err error) {
	r.peerMu.Lock()
	if tracker.retired != nil {
		retired := tracker.retired
		r.peerMu.Unlock()
		return false, retired
	}
	txID := stage.txID
	preparedCut := stage.preparedCut
	digest := stage.digest
	sourceRetired := stage.sourceRetired
	r.peerMu.Unlock()

	action := replayControlActionStatus
	if sourceRetired {
		action = replayControlActionCancel
	}
	work, cancel, input := buildReplayControlInput(ctx, target, action, txID)
	output, sendErr := send(work, input)
	cancel()

	if refusal := classifyRetiredSession(target.session, output, sendErr); refusal != nil {
		r.settleReplaySessionRetired(target.owner, target.session, refusal)
		return false, refusal
	}
	if sendErr != nil {
		return false, sendErr
	}
	if err := validateReplayResultBinding(output.ReplayResult, target, txID); err != nil {
		return false, err
	}
	res := output.ReplayResult

	switch res.Phase {
	case rpc.ReplayPhaseCommitted:
		if res.Digest != digest {
			return false, fmt.Errorf("%w: status digest mismatch", errReplayResultInvalid)
		}
		if err := r.settleCommittedStage(ctx, target, tracker, stage, res, send); err != nil {
			return false, err
		}
		return false, nil

	case rpc.ReplayPhasePrepared:
		if res.Cut != preparedCut {
			return false, fmt.Errorf("%w: prepared status cut mismatch", errReplayResultInvalid)
		}
		if res.Digest != digest {
			return false, fmt.Errorf("%w: prepared status digest mismatch", errReplayResultInvalid)
		}
		// Prepared proves no commit wrote wire bytes. Cancel T to free the
		// settlement register, then allow fresh admission (unless retired).
		if err := r.cancelPreparedStage(ctx, target, tracker, stage, send); err != nil {
			return false, err
		}
		return !sourceRetired, nil

	case rpc.ReplayPhaseCancelled:
		r.peerMu.Lock()
		if tracker.stage == stage {
			r.clearTrackerStageLocked(tracker)
		}
		r.peerMu.Unlock()
		if err := r.sendReplayAck(ctx, target, tracker, txID, send); err != nil {
			return false, err
		}
		return !sourceRetired, nil

	case rpc.ReplayPhaseUnspecified:
		return false, errReplayResultInvalid
	default:
		return false, errReplayResultInvalid
	}
}

// settleCommittedStage applies a confirmed ReplayPhaseCommitted result from
// stage's RIB-owned bytes and clears stage, then acknowledges T.
func (r *RIBManager) settleCommittedStage(ctx context.Context, target replayDestination, tracker *replaySessionTracker, stage *replayInFlightStage, res *rpc.ReplayResult, send replaySendFunc) error {
	withdrawWrite := r.applyCommittedStage(stage, res)

	r.peerMu.Lock()
	stage.kind = replayStageCommitted
	if tracker.stage == stage {
		r.clearTrackerStageLocked(tracker)
	}
	tracker.pendingAckTxID = stage.txID
	r.peerMu.Unlock()

	if withdrawWrite != nil {
		// Source retired while restore commit won: withdraw precisely S2 by
		// exact owner/session/receipt before returning.
		if err := r.dispatchBoundSentWithdrawal(ctx, target, *withdrawWrite, send); err != nil {
			if _, retired := errors.AsType[*sessionRetiredRefusal](err); retired {
				return err
			}
			logger().Warn("replay restore retirement withdrawal failed",
				"peer", target.peer, "session", target.session, "receipt", withdrawWrite.message,
				"error", err, "code", codeDoctorBGPForwardRefused, "fix", fixShowRIBStatus)
		}
	}

	return r.sendReplayAck(ctx, target, tracker, stage.txID, send)
}

// replayStageWasCommitted reports whether the engine committed stage, so its write
// left. Caller MUST NOT hold peerMu.
func (r *RIBManager) replayStageWasCommitted(stage *replayInFlightStage) bool {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	return stage.kind == replayStageCommitted
}

// cancelPreparedStage sends cancel(T) for a Prepared stage; if a concurrent
// commit won the race and cancel returns Committed, settles that outcome
// (withdrawing S2 if sourceRetired).
func (r *RIBManager) cancelPreparedStage(ctx context.Context, target replayDestination, tracker *replaySessionTracker, stage *replayInFlightStage, send replaySendFunc) error {
	work, cancel, input := buildReplayControlInput(ctx, target, replayControlActionCancel, stage.txID)
	output, sendErr := send(work, input)
	cancel()

	if refusal := classifyRetiredSession(target.session, output, sendErr); refusal != nil {
		r.settleReplaySessionRetired(target.owner, target.session, refusal)
		return refusal
	}
	if sendErr != nil {
		return sendErr
	}
	if err := validateReplayResultBinding(output.ReplayResult, target, stage.txID); err != nil {
		return err
	}
	res := output.ReplayResult
	if res.Phase == rpc.ReplayPhaseCommitted {
		return r.settleCommittedStage(ctx, target, tracker, stage, res, send)
	}
	r.peerMu.Lock()
	if tracker.stage == stage {
		r.clearTrackerStageLocked(tracker)
	}
	r.peerMu.Unlock()
	return r.sendReplayAck(ctx, target, tracker, stage.txID, send)
}

// cancelLostPrepare sends cancel(T) after a lost offer/renew response (no
// bytes could have been written, no stage was created yet).
func (r *RIBManager) cancelLostPrepare(ctx context.Context, target replayDestination, tracker *replaySessionTracker, txID uint64, send replaySendFunc) error {
	work, cancel, input := buildReplayControlInput(ctx, target, replayControlActionCancel, txID)
	output, sendErr := send(work, input)
	cancel()

	if refusal := classifyRetiredSession(target.session, output, sendErr); refusal != nil {
		r.settleReplaySessionRetired(target.owner, target.session, refusal)
		return refusal
	}
	if isReplayAnswerLost(work, output, sendErr) {
		return fmt.Errorf("%w: %w", errReplayAnswerLost, sendErr)
	}
	if sendErr != nil {
		return sendErr
	}
	if err := validateReplayResultBinding(output.ReplayResult, target, txID); err != nil {
		return err
	}
	return r.sendReplayAck(ctx, target, tracker, txID, send)
}

// sendReplayAck sends ack(T) to clear the writer's fixed settlement register
// slot. On retired-session cause 1, settles as definite non-delivery. On other
// transport failure, preserves pendingAckTxID so the next transition retries
// ack against the exact prior T.
func (r *RIBManager) sendReplayAck(ctx context.Context, target replayDestination, tracker *replaySessionTracker, txID uint64, send replaySendFunc) error {
	work, cancel, input := buildReplayControlInput(ctx, target, replayControlActionAck, txID)
	output, sendErr := send(work, input)
	cancel()

	if refusal := classifyRetiredSession(target.session, output, sendErr); refusal != nil {
		r.settleReplaySessionRetired(target.owner, target.session, refusal)
		return refusal
	}
	if sendErr != nil {
		r.peerMu.Lock()
		if tracker.retired == nil {
			tracker.pendingAckTxID = txID
		}
		r.peerMu.Unlock()
		return sendErr
	}
	if err := validateReplayResultBinding(output.ReplayResult, target, txID); err != nil {
		return err
	}
	r.peerMu.Lock()
	if tracker.pendingAckTxID == txID {
		tracker.pendingAckTxID = 0
	}
	r.peerMu.Unlock()
	return nil
}

// applyCommittedStage applies a confirmed ReplayPhaseCommitted outcome locally
// to ribOut and replayPending. Interns post-policy attributes from
// stage.candidate OUTSIDE peerMu to preserve lock ordering. Returns a non-nil
// sentLifecycleWrite if a restore won after its source retired, so the caller
// withdraws precisely S2 after releasing peerMu.
func (r *RIBManager) applyCommittedStage(stage *replayInFlightStage, res *rpc.ReplayResult) *sentLifecycleWrite {
	if res.Denied {
		r.peerMu.Lock()
		defer r.peerMu.Unlock()
		r.applyCommittedDenialLocked(stage, res)
		return nil
	}
	if !res.Restored {
		// Positive held maintenance keeps S and its existing owner/revision.
		return nil
	}

	// W -> S2 restoration: extract and intern post-policy attributes from the
	// RIB-staged effective wire UPDATE BEFORE taking peerMu.
	postAttrs, nextHop := parseCandidateAttrsAndNextHop(stage.candidate)
	attrHandle := attrpool.InvalidHandle
	if len(postAttrs) > 0 {
		attrHandle, _ = pool.RibOut.Intern(postAttrs)
	}
	defer func() {
		if attrHandle.IsValid() {
			_ = pool.RibOut.Release(attrHandle)
		}
	}()

	r.peerMu.Lock()
	defer r.peerMu.Unlock()

	pk := replayPendingKey{
		dest:   replayDestSession{owner: stage.destinationOwner, session: stage.destinationSession},
		family: stage.family,
		entry:  replayPendingEntryKey{key: stage.key, addPath: stage.addPath},
	}

	// Never resurrect a retired source: if source retired while commit was in
	// flight, drop pending desire and return an exact S2 withdrawal.
	sourceRetired := stage.sourceRetired
	if !sourceRetired {
		sourceRetired = !r.stageSourceStillDesiredLocked(stage)
	}
	if sourceRetired {
		r.removePendingDesiredLocked(pk)
		withdrawEntry := ribOutEntry{
			MsgID:              res.FinalMessageID,
			DestinationSession: stage.destinationSession,
			AddPath:            stage.addPath,
			NativeNLRI:         stage.nativeNLRI,
		}
		write := r.sentRemoval(stage.destinationOwner, stage.family, stage.key, &withdrawEntry)
		if write.peer == "" {
			write.peer = stage.peer.String()
		}
		return &write
	}

	// Never override a later SENT projection or reinstall the same receipt.
	existing, existed := r.ribOut.Get(stage.destinationOwner, stage.family, stage.key)
	if existed {
		if existing.MsgID >= res.FinalMessageID {
			r.removePendingDesiredLocked(pk)
			return nil
		}
	}

	if nextHop == "" {
		nextHop = stage.nextHop
	}
	restored := ribOutEntry{
		MsgID:              res.FinalMessageID,
		DestinationSession: stage.destinationSession,
		AttrHandle:         attrHandle,
		StaleLevel:         stage.staleLevel,
		ConfigStatic:       stage.configStatic,
		NextHopSelf:        stage.nextHopSelf,
		Selected:           stage.selected,
		DirectOrigin:       stage.directOrigin,
		AddPath:            stage.addPath,
		NativeNLRI:         stage.nativeNLRI,
		NextHop:            nextHop,
		SourcePeer:         stage.sourcePeer,
		SourceMessageID:    stage.sourceMessageID,
		SourcePolicyEpoch:  stage.sourcePolicyEpoch,
		SourceID:           stage.sourceID,
		SourceOwner:        stage.sourceOwner,
		SourceConnectionID: stage.sourceConnectionID,
		SourcePath:         stage.sourcePath,
		SourceAddPath:      stage.sourceAddPath,
		LocalOrigin:        stage.localOrigin,
		InputKind:          stage.inputKind,
		InputRail:          stage.inputRail,
		InputASN4:          stage.inputASN4,
		InputHandle:        stage.inputHandle,
		InputMPNextHop:     stage.inputMPNextHop,
		InputMeta:          stage.inputMeta,
	}
	restored.addRefs()
	if prev, hadPrev := r.ribOut.Set(stage.destinationOwner, stage.family, stage.key, restored); hadPrev {
		prev.release()
	}
	r.recordSentDestinationLocked(stage.destinationOwner, stage.peer)
	r.noteSentPathIDLocked(stage.destinationOwner, stage.family, stage.key.PathID)
	r.removePendingDesiredLocked(pk)
	return nil
}

// applyCommittedDenialLocked removes precisely predecessor S from ribOut and,
// if the source is independently live and desires this export, transfers its
// original input + authenticated W certificate + signed cut into replayPending.
// Caller MUST hold peerMu.
func (r *RIBManager) applyCommittedDenialLocked(stage *replayInFlightStage, res *rpc.ReplayResult) {
	destOwner := stage.destinationOwner
	fam := stage.family
	key := stage.key

	if old, exists := r.ribOut.Get(destOwner, fam, key); exists {
		matchesPrior := stage.priorReceipt == 0 || old.MsgID == stage.priorReceipt
		matchesSession := old.DestinationSession == 0 || old.DestinationSession == stage.destinationSession
		if matchesPrior && matchesSession && old.AddPath == stage.addPath {
			r.ribOut.Delete(destOwner, fam, key)
			old.release()
		}
	}

	pk := replayPendingKey{
		dest:   replayDestSession{owner: destOwner, session: stage.destinationSession},
		family: fam,
		entry:  replayPendingEntryKey{key: key, addPath: stage.addPath},
	}

	if stage.sourceRetired {
		r.removePendingDesiredLocked(pk)
		return
	}
	if !r.stageSourceStillDesiredLocked(stage) {
		r.removePendingDesiredLocked(pk)
		return
	}
	if stage.inputKind == ribOutInputUnrecorded {
		r.removePendingDesiredLocked(pk)
		return
	}
	if res.DenialReceipt == "" {
		r.removePendingDesiredLocked(pk)
		return
	}

	pending := &pendingDesiredEntry{
		destinationOwner:   destOwner,
		destinationSession: stage.destinationSession,
		family:             fam,
		key:                key,
		addPath:            stage.addPath,
		nativeNLRI:         stage.nativeNLRI,
		nextHop:            stage.nextHop,
		staleLevel:         stage.staleLevel,
		configStatic:       stage.configStatic,
		nextHopSelf:        stage.nextHopSelf,
		selected:           stage.selected,
		localOrigin:        stage.localOrigin,
		sourcePeer:         stage.sourcePeer,
		sourceOwner:        stage.sourceOwner,
		sourceConnectionID: stage.sourceConnectionID,
		sourceMessageID:    stage.sourceMessageID,
		sourcePolicyEpoch:  stage.sourcePolicyEpoch,
		sourceID:           stage.sourceID,
		sourcePath:         stage.sourcePath,
		sourceAddPath:      stage.sourceAddPath,
		inputKind:          stage.inputKind,
		inputRail:          stage.inputRail,
		inputASN4:          stage.inputASN4,
		inputHandle:        attrpool.InvalidHandle,
		inputMPNextHop:     stage.inputMPNextHop,
		inputMeta:          stage.inputMeta,
		priorReceipt:       stage.priorReceipt,
		denialReceipt:      res.DenialReceipt,
		denialCut:          res.Cut,
	}
	if stage.inputKind == ribOutInputDistinct && stage.inputHandle.IsValid() {
		pending.inputHandle = stage.inputHandle
		_ = pool.RibOut.AddRef(pending.inputHandle)
	}
	r.storePendingDesiredLocked(pending)
}

func (r *RIBManager) stageSourceStillDesiredLocked(stage *replayInFlightStage) bool {
	if stage == nil {
		return false
	}
	if stage.sourceRetired {
		return false
	}
	return r.entryEligibleForPendingLocked(stage.family, stage.key, stage.asRibOutEntry())
}

// handleReplayTransitionSentLocked processes writer-owned ReplayTransition
// ("policy-withdrawn" or "policy-restored") feedback from handleSent and
// handleSentStructured. Ordinary positive replays without a transition remain
// ignored before calling here. Caller MUST hold peerMu.
func (r *RIBManager) handleReplayTransitionSentLocked(destOwner, destSession, msgID, priorReceipt uint64, transition string, fam family.Family, key ribOutKey, addPath bool) {
	if destOwner == 0 {
		return
	}
	// Corroborate destination session against live peer metadata when known so
	// a delayed notice from an ended session never mutates a newer session.
	if destSession != 0 {
		if meta := r.peerMeta[destOwner]; meta != nil && meta.refreshSession != 0 && meta.refreshSession != destSession {
			return
		}
	}

	switch transition {
	case bgptypes.ReplayTransitionPolicyWithdrawn:
		old, exists := r.ribOut.Get(destOwner, fam, key)
		if !exists {
			return
		}
		if priorReceipt != 0 && old.MsgID != priorReceipt {
			// A newer advertisement already replaced predecessor S.
			return
		}
		if destSession != 0 && old.DestinationSession != 0 && old.DestinationSession != destSession {
			return
		}
		if old.AddPath != addPath {
			return
		}

		effectiveSession := destSession
		if effectiveSession == 0 {
			effectiveSession = old.DestinationSession
		}

		// Remove precisely predecessor S from actual SENT.
		r.ribOut.Delete(destOwner, fam, key)

		// If the source is independently live and desires this export (never a
		// consumed one-shot), transfer its original input into replayPending
		// unless a confirmed W entry is already installed for this key.
		if effectiveSession != 0 && r.entryEligibleForPendingLocked(fam, key, old) {
			pk := replayPendingKey{
				dest:   replayDestSession{owner: destOwner, session: effectiveSession},
				family: fam,
				entry:  replayPendingEntryKey{key: key, addPath: addPath},
			}
			existing, found := r.lookupPendingDesiredLocked(pk)
			if !found || existing.denialReceipt == "" {
				if pending := pendingDesiredFromRibOut(destOwner, effectiveSession, fam, key, old, "", 0); pending != nil {
					r.storePendingDesiredLocked(pending)
				}
			}
		}
		old.release()

	case bgptypes.ReplayTransitionPolicyRestored:
		// Buffered SENT alone does not prove physical flush joined: only the
		// joined ReplayPhaseCommitted outcome installs S2 from RIB-staged
		// bytes. Here we corroborate the matching RIB-owned stage and never
		// resurrect a retired source or override a later SENT projection.
		if destSession == 0 {
			return
		}
		tracker := r.replaySessions[replayDestSession{owner: destOwner, session: destSession}]
		if tracker == nil {
			return
		}
		stage := tracker.stage
		if stage == nil {
			return
		}
		if !stage.isRestore {
			return
		}
		if stage.isDenied {
			return
		}
		if stage.sourceRetired {
			return
		}
		if stage.family != fam {
			return
		}
		if stage.key != key {
			return
		}
		if stage.addPath != addPath {
			return
		}
		if priorReceipt != 0 && stage.priorReceipt != 0 && stage.priorReceipt != priorReceipt {
			return
		}
		if stage.observedSentMsgID == 0 {
			stage.observedSentMsgID = msgID
		}
	}
}

// markRetiredStagesLocked scans active replay sessions for stages matching
// match and marks them sourceRetired so concurrent commits withdraw S2 instead
// of installing it. Caller MUST hold peerMu.
func (r *RIBManager) markRetiredStagesLocked(match func(*replayInFlightStage) bool) []retiredStageHandle {
	if r.replayInFlightCount.Load() == 0 {
		return nil
	}
	var handles []retiredStageHandle
	for dest, tracker := range r.replaySessions {
		stage := tracker.stage
		if stage == nil {
			continue
		}
		if !match(stage) {
			continue
		}
		stage.sourceRetired = true
		handles = append(handles, retiredStageHandle{
			target: replayDestination{peer: stage.peer, owner: dest.owner, session: dest.session},
			txID:   stage.txID,
			stage:  stage,
			done:   stage.done,
		})
	}
	return handles
}

func (r *RIBManager) markRetiredStagesForSourceLocked(source uint64) []retiredStageHandle {
	return r.markRetiredStagesLocked(func(stage *replayInFlightStage) bool {
		return stage.sourceOwner == source
	})
}

func (r *RIBManager) markRetiredStagesForSourceFamiliesLocked(source uint64, keep []family.Family) []retiredStageHandle {
	return r.markRetiredStagesLocked(func(stage *replayInFlightStage) bool {
		if stage.sourceOwner != source {
			return false
		}
		return !slices.Contains(keep, stage.family)
	})
}

func (r *RIBManager) markRetiredStagesForRemovedLocked(source uint64, removed removedReceivedOwners) []retiredStageHandle {
	return r.markRetiredStagesLocked(func(stage *replayInFlightStage) bool {
		if stage.sourceOwner != source {
			return false
		}
		owners := removed[stage.family]
		if len(owners) == 0 {
			return false
		}
		asRibOut := stage.asRibOutEntry()
		orig, ok := sentReceivedOwner(stage.family, stage.key, &asRibOut)
		if !ok {
			return false
		}
		return owners.names(orig)
	})
}

func (r *RIBManager) markRetiredStagesForPhysicalRemovedLocked(source ribPhysicalSource, removed removedReceivedOwners) []retiredStageHandle {
	return r.markRetiredStagesLocked(func(stage *replayInFlightStage) bool {
		if stage.sourceOwner != source.owner {
			return false
		}
		if stage.sourceConnectionID != source.connection {
			return false
		}
		owners := removed[stage.family]
		if len(owners) == 0 {
			return false
		}
		asRibOut := stage.asRibOutEntry()
		orig, ok := sentReceivedOwner(stage.family, stage.key, &asRibOut)
		if !ok {
			return false
		}
		return owners.names(orig)
	})
}

func (r *RIBManager) markRetiredStagesForAffectedLocked(source uint64, affected []affectedPrefix) []retiredStageHandle {
	if r.replayInFlightCount.Load() == 0 {
		return nil
	}
	affectedKeys := make(map[family.Family]map[replayPendingEntryKey]struct{})
	for _, ap := range affected {
		key, ok := ribOutRouteKeyForAction(ap.fam, ap.nlriBytes, ap.addPath, ap.withdraw)
		if !ok {
			continue
		}
		byFam := affectedKeys[ap.fam]
		if byFam == nil {
			byFam = make(map[replayPendingEntryKey]struct{})
			affectedKeys[ap.fam] = byFam
		}
		byFam[replayPendingEntryKey{key: key, addPath: ap.addPath}] = struct{}{}
	}
	return r.markRetiredStagesLocked(func(stage *replayInFlightStage) bool {
		if stage.sourceOwner != source {
			return false
		}
		byFam := affectedKeys[stage.family]
		if len(byFam) == 0 {
			return false
		}
		asRibOut := stage.asRibOutEntry()
		orig, ok := sentReceivedOwner(stage.family, stage.key, &asRibOut)
		if !ok {
			return false
		}
		if _, hit := byFam[replayPendingEntryKey{key: orig.key, addPath: orig.addPath}]; hit {
			return true
		}
		current, _ := r.sentSourceState(stage.family, stage.key, asRibOut)
		return !current
	})
}

// cancelAndJoinRetiredStages linearizes source retirement with any in-flight
// replay transition: sends cancel(T), withdraws exact S2 if commit won first,
// and joins stage completion. Caller MUST NOT hold peerMu.
func (r *RIBManager) cancelAndJoinRetiredStages(ctx context.Context, handles []retiredStageHandle, send replaySendFunc) {
	if len(handles) == 0 {
		return
	}
	if send == nil {
		send = r.defaultReplaySend()
	}
	for _, h := range handles {
		if send != nil && r.supportsReplayTransactions() {
			work, cancel, input := buildReplayControlInput(ctx, h.target, replayControlActionCancel, h.txID)
			output, err := send(work, input)
			cancel()
			if refusal := classifyRetiredSession(h.target.session, output, err); refusal != nil {
				r.settleReplaySessionRetired(h.target.owner, h.target.session, refusal)
				continue
			}
			if err == nil && output != nil && output.ReplayResult != nil {
				res := output.ReplayResult
				if res.Phase == rpc.ReplayPhaseCommitted && res.Restored && res.FinalMessageID != 0 {
					r.peerMu.RLock()
					withdrawEntry := ribOutEntry{
						MsgID:              res.FinalMessageID,
						DestinationSession: h.target.session,
						AddPath:            h.stage.addPath,
						NativeNLRI:         h.stage.nativeNLRI,
					}
					write := r.sentRemoval(h.target.owner, h.stage.family, h.stage.key, &withdrawEntry)
					r.peerMu.RUnlock()
					if write.peer == "" {
						write.peer = h.target.peer.String()
					}
					_ = r.dispatchBoundSentWithdrawal(ctx, h.target, write, send)
				}
			}
		}
		if h.done != nil {
			select {
			case <-h.done:
			case <-ctx.Done():
			}
		}
	}
}

// invalidateSourceAffected drops pending desired entries and cancels/joins any
// in-flight stages for routes of source touched by a received UPDATE. Fast
// path is two atomic loads when no pending or in-flight replay state exists.
func (r *RIBManager) invalidateSourceAffected(source uint64, affected []affectedPrefix) {
	if r.replayPendingCount.Load() == 0 && r.replayInFlightCount.Load() == 0 {
		return
	}
	if len(affected) == 0 {
		return
	}
	if source == 0 {
		return
	}
	r.peerMu.Lock()
	r.retirePendingSourceAffectedLocked(source, affected)
	handles := r.markRetiredStagesForAffectedLocked(source, affected)
	r.peerMu.Unlock()
	if len(handles) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		r.cancelAndJoinRetiredStages(ctx, handles, nil)
	}
}

// dispatchBoundSentWithdrawal sends one exact owner/session/receipt-fenced
// withdrawal for a restored S2 whose source retired concurrently.
func (r *RIBManager) dispatchBoundSentWithdrawal(ctx context.Context, target replayDestination, write sentLifecycleWrite, send replaySendFunc) error {
	work, cancel, input := buildReplayBaseInput(ctx, target)
	defer cancel()
	input.Command = write.command
	input.Meta = sentLifecycleMeta(write)
	if send == nil {
		return r.updateRouteRequest(work, input)
	}
	output, err := send(work, input)
	if refusal := classifyRetiredSession(target.session, output, err); refusal != nil {
		r.settleReplaySessionRetired(target.owner, target.session, refusal)
		return refusal
	}
	return err
}

// parseCandidateAttrsAndNextHop extracts the path attribute section and display
// next hop from a committed wire UPDATE body staged at the RIB.
func parseCandidateAttrsAndNextHop(candidate []byte) (attrs []byte, nextHop string) {
	if len(candidate) == 0 {
		return nil, ""
	}
	sections, err := wire.ParseUpdateSections(candidate)
	if err != nil {
		return nil, ""
	}
	rawAttrs := sections.Attrs(candidate)
	if len(rawAttrs) == 0 {
		return nil, ""
	}
	var mpNextHop, legacyNextHop string
	iter := attribute.NewAttrIterator(rawAttrs)
	for code, _, val, ok := iter.Next(); ok; code, _, val, ok = iter.Next() {
		// Only NEXT_HOP and MP_REACH_NLRI carry the display next hop.
		//exhaustive:ignore
		switch code {
		case attribute.AttrNextHop:
			if len(val) == 4 {
				legacyNextHop = net.IP(val).String()
			}
		case attribute.AttrMPReachNLRI:
			if nh := extractNextHopFromMPReach(val); nh != "" {
				mpNextHop = nh
			}
		}
	}
	if mpNextHop == "" {
		nextHop = legacyNextHop
	} else {
		nextHop = mpNextHop
	}
	return bytes.Clone(rawAttrs), nextHop
}

// isReplayCutMismatchError reports whether a fresh offer can succeed where this one
// did not: the engine held the route back, or the state that the offer named has
// changed.
func isReplayCutMismatchError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, rpc.ErrRouteUnsettled) {
		return true
	}
	msg := err.Error()
	if strings.Contains(msg, "output cut changed") {
		return true
	}
	if strings.Contains(msg, "denial certificate") {
		return true
	}
	return strings.Contains(msg, "precondition changed")
}

func isReplayPolicyChangedError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "export policy generation changed")
}

// parseLosslessSourceMessageID reads Event.SourceMessageID directly, falling
// back to exact integer float64 (< 2^53) only for direct-struct unit tests
// that do not pass through bgp.ParseEvent.
func parseLosslessSourceMessageID(event *Event) uint64 {
	if event.SourceMessageID != 0 {
		return event.SourceMessageID
	}
	if event.RouteMeta == nil {
		return 0
	}
	switch raw := event.RouteMeta[bgptypes.ReplaySourceMessageMeta].(type) {
	case uint64:
		return raw
	case float64:
		const maxExactFloat64 = float64(uint64(1) << 53)
		if raw > 0 && raw < maxExactFloat64 && float64(uint64(raw)) == raw {
			return uint64(raw)
		}
	case string:
		if v, err := strconv.ParseUint(raw, 10, 64); err == nil {
			return v
		}
	}
	return 0
}

// ribOutKeyForFamilyRoute builds the exact ribOutKey for route (preserving
// CIDR vs native framing and PathID).
func ribOutKeyForFamilyRoute(route *Route) (ribOutKey, bool) {
	if route == nil {
		return ribOutKey{}, false
	}
	if route.RawNLRI != "" {
		raw, err := hex.DecodeString(route.RawNLRI)
		if err != nil {
			return ribOutKey{}, false
		}
		return ribOutRouteKey(route.Family, raw, route.AddPath)
	}
	pfx, err := netip.ParsePrefix(route.Prefix)
	if err != nil {
		return ribOutKey{}, false
	}
	var pathID uint32
	if route.AddPath {
		pathID = route.PathID
	}
	return ribOutKey{Prefix: pfx.Masked(), PathID: pathID}, true
}

// sentTransitionNLRIKeys decodes raw NLRI wire bytes into ribOutKey slices
// for writer-owned policy-withdrawn / policy-restored transition processing.
func sentTransitionNLRIKeys(fam family.Family, rawBytes []byte, addPath, withdraw bool) []ribOutKey {
	if len(rawBytes) == 0 {
		return nil
	}
	var split nlrisplit.Splitter
	if withdraw {
		split = nlrisplit.GetWithdraw(fam)
	} else {
		split = nlrisplit.Get(fam)
	}
	if split == nil {
		return nil
	}
	var keys []ribOutKey
	_, _ = split(rawBytes, addPath, func(raw []byte) bool {
		if key, ok := ribOutRouteKeyForAction(fam, raw, addPath, withdraw); ok {
			keys = append(keys, key)
		}
		return true
	})
	return keys
}
