// Design: docs/architecture/api/process-protocol.md -- transactional refresh denial withdrawal, output cut fence, and restoration.
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: session_write.go -- ordinary refresh denial withdrawal on the originate rail
// Related: reactor_api_forward.go -- forward-rail policy denial and replay planning
// Related: adj_rib_out.go -- per-Session monotonic outputCut fence
package reactor

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	replayDenialCertVersion     = "v1"
	replayDenialCertDomain      = "ze-bgp-replay-denial-v1\x00"
	replayDigestDomain          = "ze-bgp-replay-digest-v1\x00"
	replayCancelledDigestDomain = "ze-bgp-replay-canceled-v1\x00"
	sessionReplayRegisterSlots  = 8
)

const (
	replaySourceKindUnspecified uint8 = iota
	replaySourceKindConfigured
	replaySourceKindReceived
	replaySourceKindOriginReceipt
	replaySourceKindDirectOrigin
	replaySourceKindLocalOther
)

var (
	errReplayRequiresBoundSession = errors.New("replay-action requires a bound destination session")
	errReplayDenialCertInvalid    = errors.New("replay denial certificate is invalid or tampered")
	errReplayCutMismatch          = errors.New("replay output cut changed before admission; prepare again from current state")
	errReplayPolicyChanged        = errors.New("export policy generation changed before commit; prepare again")
	errReplayDigestMismatch       = errors.New("replay commit digest or candidate body does not match prepared transaction")
	errReplayTxStale              = errors.New("replay transaction id is already consumed or superseded")
	errReplayTxConflict           = errors.New("replay settlement register holds an unresolved transaction for this caller; settle or ack it first")
	errReplayTxUnknown            = errors.New("replay transaction is unknown or no longer prepared")
	errReplaySourceRevoked        = routeSourceEnded("replay source, recipe, or origin authority is no longer current")
	errReplayPreconditionChanged  = routeUnsettled("replay destination slot precondition changed before commit")
	errReplayRegisterFull         = errors.New("replay settlement register is full; acknowledge settled transactions")
	errReplayRenewUnresolved      = errors.New("replay renew could not obtain current export authority")
	errReplayWriteWithheld        = errors.New("replay commit candidate was withheld by the destination writer")
)

type replayConsumedFloor struct {
	owner plugin.SelectedOwner
	floor uint64
}

// sessionReplayRegister is the fixed-size per-Session settlement register.
// It stores only scalar transaction outcomes and fixed-size hashes -- never
// candidate wire bytes, route keys, attributes, or source leases. Guarded by
// Session.writeMu and cleared on session retirement.
type sessionReplayRegister struct {
	slots         [sessionReplayRegisterSlots]replaySlotState
	consumedFloor map[string]replayConsumedFloor
}

type replaySlotOutcome uint8

const (
	replaySlotOutcomeHeld replaySlotOutcome = iota
	replaySlotOutcomeDenied
	replaySlotOutcomeRestored
	// replaySlotOutcomeLeftToElection is a canceled transaction whose route an
	// election decides.
	replaySlotOutcomeLeftToElection
)

type replaySlotState struct {
	owner            plugin.SelectedOwner
	ownerKey         string
	txID             uint64
	phase            rpc.ReplayPhase
	cut              uint64
	exportGeneration uint64
	scopeGeneration  uint64
	digest           string
	candidateHash    [sha256.Size]byte
	finalMessageID   uint64
	denialReceipt    string
	outcome          replaySlotOutcome
	// owesElection: the commit that writes the candidate owes the prefix to an
	// election too (resendElectionOwed).
	owesElection bool
	// staleLevel is the level that the offer stated, zero for a fresh route.
	staleLevel        uint8
	configuredKey     bool
	family            family.Family
	addPath           bool
	pathID            uint32
	keyNLRIHash       [sha256.Size]byte
	priorReceipt      uint64
	sourceKind        uint8
	sourceOwner       uint64
	sourceConnID      uint64
	sourceReceipt     uint64
	sourceMessageID   uint64
	sourcePolicyEpoch uint64
	sourcePathID      uint32
	sourceAddPath     bool
	originReceipt     uint64
	directSeq         uint64
	recipeEpoch       uint64
	forwardRail       bool
	receivedPeer      *Peer
	receivedGen       uint64
	renewOwner        plugin.SelectedOwner
	renewRevision     uint64
}

// replayDenialProof is the authenticated payload covered by a session's local
// HMAC-SHA256 W certificate.
type replayDenialProof struct {
	SessionID         uint64 `json:"s"`
	DestinationOwner  uint64 `json:"d"`
	FamilyAFI         uint16 `json:"a"`
	FamilySAFI        uint8  `json:"f"`
	KeyNLRIHex        string `json:"k"`
	AddPath           bool   `json:"p,omitempty"`
	PriorReceipt      uint64 `json:"r"`
	DenialCut         uint64 `json:"c"`
	SourceKind        uint8  `json:"sk"`
	SourceOwner       uint64 `json:"so,omitempty"`
	SourceConnID      uint64 `json:"sc,omitempty"`
	SourceReceipt     uint64 `json:"sr,omitempty"`
	SourceMessageID   uint64 `json:"sm,omitempty"`
	SourcePolicyEpoch uint64 `json:"se,omitempty"`
	SourcePathID      uint32 `json:"sp,omitempty"`
	SourceAddPath     bool   `json:"sa,omitempty"`
	OriginReceipt     uint64 `json:"or,omitempty"`
	DirectSeq         uint64 `json:"ds,omitempty"`
	RecipeEpoch       uint64 `json:"re,omitempty"`
}

// replayForwardPlan collects the effective post-policy wire body produced by
// forwardUpdateSection during a transactional offer/renew without performing
// any TCP write, Adj-RIB-Out mutation, or SENT event emission.
type replayForwardPlan struct {
	// session is the destination whose AS boundary each captured body passes.
	session            *Session
	bodies             [][]byte
	denied             bool
	exportGeneration   uint64
	scopeGeneration    uint64
	receivedPeer       *Peer
	receivedGeneration uint64
	sourcePolicyEpoch  uint64
	sourceReceipt      uint64
	sourceMessageID    uint64
}

func (p *replayForwardPlan) capture(item *fwdItem) {
	if p == nil {
		return
	}
	if item == nil {
		return
	}
	if item.replayTransition == bgptypes.ReplayTransitionPolicyWithdrawn {
		p.denied = true
	}
	p.exportGeneration = item.exportGeneration
	p.scopeGeneration = item.scopeGeneration
	p.receivedPeer = item.receivedPeer
	p.receivedGeneration = item.receivedGeneration
	p.sourcePolicyEpoch = item.sourcePolicyEpoch
	p.sourceReceipt = item.sourceReceipt
	p.sourceMessageID = item.sourceMessageID
	keep := func(body []byte) {
		// The item's export input borrows the received section, so the AS boundary
		// is judged here, on the private copy, before the item is released.
		p.bodies = append(p.bodies, p.session.settleReplayBoundary(bytes.Clone(body), item.receivedPeer, item.prePolicy.input))
	}
	for _, body := range item.rawBodies {
		if len(body) > 0 {
			keep(body)
		}
	}
	if len(item.updates) > 0 {
		handle := getBuildBuf()
		defer putBuildBuf(handle)
		for _, upd := range item.updates {
			if body, ok := updateBody(handle.Buf, upd); ok && len(body) > 0 {
				keep(body)
			}
		}
	}
}

func (s *Session) activeReplayTransition() string {
	if s.sentReplayTransition != "" {
		return s.sentReplayTransition
	}
	if s.sentForward != nil {
		return s.sentForward.replayTransition
	}
	return ""
}

func (s *Session) activeReplayPriorReceipt() uint64 {
	if s.sentReplayTransition != "" {
		return s.sentReplayPriorReceipt
	}
	if s.sentForward != nil && s.sentForward.replayTransition != "" {
		return s.sentForward.replayPriorReceipt
	}
	return 0
}

func (s *Session) isPolicyDenialWithdrawal() bool {
	return s.activeReplayTransition() == bgptypes.ReplayTransitionPolicyWithdrawn
}

func (s *Session) isHeldReplay() bool {
	return s.sentForward != nil &&
		s.sentForward.authority == adjOutExpected &&
		s.sentForward.expectedMessage != 0
}

// writeHeldReplayDenialWithdrawal synthesizes and emits one bare withdrawal
// for a held route whose ordinary refresh was denied by current export policy.
// Caller MUST hold writeMu with s.sentForward carrying adjOutExpected and S.
// Unheld, foreign-owned, replaced, or already-withdrawn keys write nothing.
func (s *Session) writeHeldReplayDenialWithdrawal(update *message.Update) error {
	if update == nil {
		return nil
	}
	if !s.isHeldReplay() {
		return nil
	}
	handle := getBuildBuf()
	defer putBuildBuf(handle)

	body, ok := updateBody(handle.Buf, update)
	if !ok {
		return message.ErrAttributesTooLarge
	}
	if len(body) == 0 {
		return nil
	}
	withdrawals := message.SynthesizeWithdrawFamilies(body, nil, s.mpAddPathSendWire)
	if len(withdrawals) == 0 {
		return nil
	}
	prevTransition, prevPrior := s.sentReplayTransition, s.sentReplayPriorReceipt
	s.sentReplayTransition = bgptypes.ReplayTransitionPolicyWithdrawn
	s.sentReplayPriorReceipt = s.sentForward.expectedMessage
	defer func() {
		s.sentReplayTransition = prevTransition
		s.sentReplayPriorReceipt = prevPrior
	}()
	for _, withdrawal := range withdrawals {
		if err := s.writeRawUpdateBody(withdrawal); err != nil {
			return err
		}
	}
	return nil
}

func (s *Session) isConfiguredReconcile() bool {
	return s.sentForward != nil &&
		s.sentForward.reconcileConfigured &&
		s.sentForward.ownRouteWithdrawal
}

// writeConfiguredReconcileDenialWithdrawal synthesizes and emits one bare
// withdrawal for a peer-configured local route whose post-commit export policy
// reconciliation produced a genuine policy denial. Caller MUST hold writeMu
// with s.sentForward carrying reconcileConfigured and ownRouteWithdrawal.
// adjOutWrite.allow spares never-advertised routes, received routes, and
// RIB-selected local outputs.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
func (s *Session) writeConfiguredReconcileDenialWithdrawal(update *message.Update) error {
	if update == nil {
		return nil
	}
	if !s.isConfiguredReconcile() {
		return nil
	}
	handle := getBuildBuf()
	defer putBuildBuf(handle)

	body, ok := updateBody(handle.Buf, update)
	if !ok {
		return message.ErrAttributesTooLarge
	}
	if len(body) == 0 {
		return nil
	}
	withdrawals := message.SynthesizeWithdrawFamilies(body, nil, s.mpAddPathSendWire)
	if len(withdrawals) == 0 {
		return nil
	}
	for _, withdrawal := range withdrawals {
		if err := s.writeRawUpdateBody(withdrawal); err != nil {
			return err
		}
	}
	return nil
}

// ensureReplayMACKeyLocked lazily initializes this Session's random 32-byte
// HMAC-SHA256 key. Caller MUST hold writeMu.
func (s *Session) ensureReplayMACKeyLocked() error {
	if s.replayMACKeyValid {
		return nil
	}
	if _, err := rand.Read(s.replayMACKey[:]); err != nil {
		return fmt.Errorf("replay mac key: %w", err)
	}
	s.replayMACKeyValid = true
	return nil
}

// clearReplayStateLocked wipes the Session's HMAC secret and fixed settlement
// register upon session retirement. Caller MUST hold writeMu.
func (s *Session) clearReplayStateLocked() {
	clear(s.replayMACKey[:])
	s.replayMACKeyValid = false
	s.replayRegister.clear()
	s.sentReplayTransition = ""
	s.sentReplayPriorReceipt = 0
}

func (s *Session) mintDenialReceiptLocked(proof replayDenialProof) (string, error) {
	if err := s.ensureReplayMACKeyLocked(); err != nil {
		return "", err
	}
	payload, err := json.Marshal(proof)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.replayMACKey[:])
	_, _ = mac.Write([]byte(replayDenialCertDomain))
	_, _ = mac.Write([]byte(encoded))
	tag := hex.EncodeToString(mac.Sum(nil))
	return replayDenialCertVersion + ":" + encoded + ":" + tag, nil
}

func (s *Session) verifyDenialReceiptLocked(token string, destOwner, currentCut uint64) (replayDenialProof, error) {
	if !s.replayMACKeyValid {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	parts := strings.Split(token, ":")
	if len(parts) != 3 {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	if parts[0] != replayDenialCertVersion {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	if parts[1] == "" {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	if len(parts[2]) != sha256.Size*2 {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	providedMAC, err := hex.DecodeString(parts[2])
	if err != nil {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	if len(providedMAC) != sha256.Size {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	mac := hmac.New(sha256.New, s.replayMACKey[:])
	_, _ = mac.Write([]byte(replayDenialCertDomain))
	_, _ = mac.Write([]byte(parts[1]))
	if !hmac.Equal(mac.Sum(nil), providedMAC) {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	var proof replayDenialProof
	if err := json.Unmarshal(raw, &proof); err != nil {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	if proof.SessionID != s.initialReplay.Load() {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	if proof.DestinationOwner != destOwner {
		return replayDenialProof{}, errReplayDenialCertInvalid
	}
	if proof.DenialCut != currentCut {
		return replayDenialProof{}, errReplayCutMismatch
	}
	return proof, nil
}

func (s *Session) replaySessionLive(peer *Peer) bool {
	if s == nil {
		return false
	}
	if s.writeFailed != nil {
		return false
	}
	if s.tearingDown.Load() {
		return false
	}
	if peer != nil && peer.currentSession() != s {
		return false
	}
	return true
}

func (r *sessionReplayRegister) clear() {
	clear(r.slots[:])
	r.consumedFloor = nil
}

func (r *sessionReplayRegister) consumed(callerKey string, owner plugin.SelectedOwner) uint64 {
	if r.consumedFloor == nil {
		return 0
	}
	entry := r.consumedFloor[callerKey]
	if entry.floor == 0 {
		return 0
	}
	if !replayOwnersMatchIncarnation(entry.owner, owner) {
		return 0
	}
	return entry.floor
}

func replayOwnersMatchIncarnation(recorded, caller plugin.SelectedOwner) bool {
	if recorded.Done() != nil {
		return caller.Done() != nil && recorded.SameIncarnation(caller)
	}
	return caller.Done() == nil
}

func replaySlotOwnerDead(slot *replaySlotState) bool {
	return slot.owner.Done() != nil && slot.owner.Current() != nil
}

func (r *sessionReplayRegister) findSlot(callerKey string, owner plugin.SelectedOwner, txID uint64) *replaySlotState {
	for i := range r.slots {
		slot := &r.slots[i]
		if slot.phase == rpc.ReplayPhaseUnspecified {
			continue
		}
		if slot.txID != txID {
			continue
		}
		if replaySlotMatchesCaller(slot, callerKey, owner) {
			return slot
		}
	}
	return nil
}

func (r *sessionReplayRegister) hasUnresolvedOther(callerKey string, owner plugin.SelectedOwner, txID uint64) bool {
	for i := range r.slots {
		slot := &r.slots[i]
		if slot.phase == rpc.ReplayPhaseUnspecified {
			continue
		}
		if slot.txID == txID {
			continue
		}
		if slot.phase == rpc.ReplayPhaseCancelled {
			continue
		}
		if replaySlotMatchesCaller(slot, callerKey, owner) {
			return true
		}
	}
	return false
}

func (r *sessionReplayRegister) allocSlot(callerKey string, owner plugin.SelectedOwner, txID uint64) (*replaySlotState, error) {
	if existing := r.findSlot(callerKey, owner, txID); existing != nil {
		return existing, nil
	}
	for i := range r.slots {
		if r.slots[i].phase == rpc.ReplayPhaseUnspecified {
			r.slots[i] = replaySlotState{owner: owner, ownerKey: callerKey, txID: txID, phase: rpc.ReplayPhaseCancelled}
			return &r.slots[i], nil
		}
	}
	// Reclaim any slot whose owning plugin incarnation has already exited so
	// plugin restarts never leak slots from the fixed-size register.
	for i := range r.slots {
		if replaySlotOwnerDead(&r.slots[i]) {
			r.slots[i] = replaySlotState{owner: owner, ownerKey: callerKey, txID: txID, phase: rpc.ReplayPhaseCancelled}
			return &r.slots[i], nil
		}
	}
	// Reclaim a canceled slot if the fixed table is otherwise full.
	for i := range r.slots {
		if r.slots[i].phase == rpc.ReplayPhaseCancelled {
			r.slots[i] = replaySlotState{owner: owner, ownerKey: callerKey, txID: txID, phase: rpc.ReplayPhaseCancelled}
			return &r.slots[i], nil
		}
	}
	return nil, errReplayRegisterFull
}

func (r *sessionReplayRegister) ackSlot(callerKey string, owner plugin.SelectedOwner, txID uint64) {
	if slot := r.findSlot(callerKey, owner, txID); slot != nil {
		*slot = replaySlotState{}
	}
	if owner.Done() != nil && owner.Current() != nil {
		return
	}
	if r.consumedFloor == nil {
		r.consumedFloor = make(map[string]replayConsumedFloor)
	}
	entry, ok := r.consumedFloor[callerKey]
	if !ok {
		r.consumedFloor[callerKey] = replayConsumedFloor{owner: owner, floor: txID}
		return
	}
	if !replayOwnersMatchIncarnation(entry.owner, owner) {
		r.consumedFloor[callerKey] = replayConsumedFloor{owner: owner, floor: txID}
		return
	}
	if txID > entry.floor {
		entry.floor = txID
		r.consumedFloor[callerKey] = entry
	}
}

func replaySlotMatchesCaller(slot *replaySlotState, callerKey string, owner plugin.SelectedOwner) bool {
	if slot.owner.Done() != nil {
		return owner.Done() != nil && slot.owner.SameIncarnation(owner)
	}
	if owner.Done() != nil {
		return false
	}
	return slot.ownerKey == callerKey
}

func computeReplayCancelledDigest(sessionID, destOwner, txID, cut uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(replayCancelledDigestDomain))
	var buf [8]byte
	writeU64 := func(v uint64) {
		binary.BigEndian.PutUint64(buf[:], v)
		_, _ = h.Write(buf[:])
	}
	writeU64(sessionID)
	writeU64(destOwner)
	writeU64(txID)
	writeU64(cut)
	return hex.EncodeToString(h.Sum(nil))
}

func (slot *replaySlotState) markCancelled(sessionID, destOwner, cut uint64) {
	slot.phase = rpc.ReplayPhaseCancelled
	slot.cut = cut
	slot.outcome = replaySlotOutcomeHeld
	slot.finalMessageID = 0
	slot.denialReceipt = ""
	slot.renewOwner = plugin.SelectedOwner{}
	slot.renewRevision = 0
	if slot.digest == "" {
		slot.digest = computeReplayCancelledDigest(sessionID, destOwner, slot.txID, cut)
	}
}

func cancelledReplayResult(peer *Peer, session *Session, txID, cut uint64, digest string, statusOnly bool) *rpc.ReplayResult {
	destSession := session.initialReplay.Load()
	if digest == "" {
		digest = computeReplayCancelledDigest(destSession, peer.sourceOwner, txID, cut)
	}
	return &rpc.ReplayResult{
		TxID:               txID,
		Phase:              rpc.ReplayPhaseCancelled,
		Destination:        peer.addrString,
		DestinationSession: destSession,
		Cut:                cut,
		Digest:             digest,
		StatusOnly:         statusOnly,
	}
}

func (slot *replaySlotState) toReplayResult(peer *Peer, session *Session, statusOnly bool, candidate []byte) *rpc.ReplayResult {
	destSession := session.initialReplay.Load()
	digest := slot.digest
	if digest == "" {
		digest = computeReplayCancelledDigest(destSession, peer.sourceOwner, slot.txID, slot.cut)
	}
	res := &rpc.ReplayResult{
		TxID:               slot.txID,
		Phase:              slot.phase,
		Destination:        peer.addrString,
		DestinationSession: destSession,
		Cut:                slot.cut,
		Digest:             digest,
	}
	// Open wire enum: unknown phase values carry no phase-specific fields.
	switch slot.phase {
	case rpc.ReplayPhasePrepared:
		if statusOnly {
			res.StatusOnly = true
		} else {
			res.Candidate = candidate
		}
		res.Denied = slot.outcome == replaySlotOutcomeDenied
		res.Restored = slot.outcome == replaySlotOutcomeRestored
	case rpc.ReplayPhaseCommitted:
		res.FinalMessageID = slot.finalMessageID
		res.DenialReceipt = slot.denialReceipt
		res.Denied = slot.outcome == replaySlotOutcomeDenied
		res.Restored = slot.outcome == replaySlotOutcomeRestored
	case rpc.ReplayPhaseCancelled:
		if statusOnly {
			res.StatusOnly = true
		}
		res.LeftToElection = slot.outcome == replaySlotOutcomeLeftToElection
	case rpc.ReplayPhaseUnspecified:
	default:
	}
	return res
}

// replayCallerLocal identifies an operator/local replay caller with no process sender.
const replayCallerLocal = "local"

// replayCallerIdentity is the key of the caller in the replay register of a
// session.
func replayCallerIdentity(ctx context.Context, sender plugin.Sender) (string, plugin.SelectedOwner) {
	owner, err := plugin.OriginProducerFromContext(ctx)
	if err == nil && owner.Done() != nil {
		if name, named := owner.Sender().Issuer(); named {
			return "proc:" + name, owner
		}
		return "owner", owner
	}
	if name, named := sender.Issuer(); named {
		return "sender:" + name, plugin.SelectedOwner{}
	}
	return replayCallerLocal, plugin.SelectedOwner{}
}

func computeReplayDigest(
	sessionID, destOwner, txID, cut, exportGen uint64,
	denied, restored bool,
	priorReceipt uint64,
	fam family.Family,
	addPath bool,
	keyNLRIHash [sha256.Size]byte,
	candidateHash [sha256.Size]byte,
	sourceKind uint8,
	sourceOwner, sourceConnID, sourceReceipt, sourceMsgID, originReceipt, directSeq, recipeEpoch, renewRev uint64,
) string {
	h := sha256.New()
	_, _ = h.Write([]byte(replayDigestDomain))
	var buf [8]byte
	writeU64 := func(v uint64) {
		binary.BigEndian.PutUint64(buf[:], v)
		_, _ = h.Write(buf[:])
	}
	writeU64(sessionID)
	writeU64(destOwner)
	writeU64(txID)
	writeU64(cut)
	writeU64(exportGen)
	var flags byte
	if denied {
		flags |= 1
	}
	if restored {
		flags |= 2
	}
	if addPath {
		flags |= 4
	}
	_, _ = h.Write([]byte{flags, sourceKind, byte(fam.AFI >> 8), byte(fam.AFI), byte(fam.SAFI)})
	writeU64(priorReceipt)
	_, _ = h.Write(keyNLRIHash[:])
	_, _ = h.Write(candidateHash[:])
	writeU64(sourceOwner)
	writeU64(sourceConnID)
	writeU64(sourceReceipt)
	writeU64(sourceMsgID)
	writeU64(originReceipt)
	writeU64(directSeq)
	writeU64(recipeEpoch)
	writeU64(renewRev)
	return hex.EncodeToString(h.Sum(nil))
}

// handleReplayControl dispatches session-bound replay-action commands
// (renew, offer, commit, status, cancel, ack) before ordinary announce paths.
func (a *reactorAPIAdapter) handleReplayControl(ctx context.Context, sel *selector.Selector, batch *bgptypes.NLRIBatch, sender plugin.Sender, output *rpc.UpdateRouteOutput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	destOwner, destSession := sender.Destination()
	if destOwner == 0 {
		destOwner = batch.DestinationOwner
	}
	if destSession == 0 {
		return errReplayRequiresBoundSession
	}
	peer, session, err := a.resolveReplayTarget(ctx, sel, destOwner, destSession, sender)
	if err != nil {
		return err
	}
	callerKey, callerOwner := replayCallerIdentity(ctx, sender)
	switch batch.ReplayControl.Action {
	case bgptypes.ReplayActionStatus:
		return a.handleReplayStatus(ctx, peer, session, batch.ReplayControl.TxID, callerKey, callerOwner, output)
	case bgptypes.ReplayActionCancel:
		return a.handleReplayCancel(ctx, peer, session, batch.ReplayControl.TxID, callerKey, callerOwner, output)
	case bgptypes.ReplayActionAck:
		return a.handleReplayAck(ctx, peer, session, batch.ReplayControl.TxID, callerKey, callerOwner, output)
	case bgptypes.ReplayActionOffer:
		return a.handleReplayOffer(ctx, sel, peer, session, batch, sender, callerKey, callerOwner, output)
	case bgptypes.ReplayActionCommit:
		return a.handleReplayCommit(ctx, peer, session, batch, callerKey, callerOwner, output)
	case bgptypes.ReplayActionRenew:
		return a.handleReplayRenew(ctx, sel, peer, session, batch, sender, callerKey, callerOwner, output)
	case bgptypes.ReplayActionNone:
		return nil
	default:
		return errors.New("unknown replay-action")
	}
}

func (a *reactorAPIAdapter) resolveReplayTarget(ctx context.Context, sel *selector.Selector, destOwner, destSession uint64, sender plugin.Sender) (*Peer, *Session, error) {
	inst := canonicalInstance(command.InstanceFromContext(ctx))
	a.r.mu.RLock()
	peers, permErr := a.getMatchingPeersSelInInstance(inst, sel, announceOrigin(sender))
	if destOwner != 0 {
		peers = slices.DeleteFunc(peers, func(peer *Peer) bool { return peer.sourceOwner != destOwner })
	}
	a.r.mu.RUnlock()
	if permErr != nil {
		return nil, nil, permErr
	}
	if len(peers) == 0 {
		if destOwner != 0 {
			return nil, nil, rpc.ErrTargetSessionRetired
		}
		if destSession != 0 {
			return nil, nil, rpc.ErrTargetSessionRetired
		}
		return nil, nil, route.ErrNoPeersMatch
	}
	if len(peers) != 1 {
		return nil, nil, errors.New("replay-action must match exactly one bound destination peer")
	}
	peer := peers[0]
	if peer.stopping.Load() {
		return nil, nil, rpc.ErrTargetSessionRetired
	}
	if peer.State() != PeerStateEstablished {
		return nil, nil, rpc.ErrTargetSessionRetired
	}
	session := peer.currentSession()
	if session == nil {
		return nil, nil, rpc.ErrTargetSessionRetired
	}
	if session.initialReplay.Load() != destSession {
		return nil, nil, rpc.ErrTargetSessionRetired
	}
	if session.tearingDown.Load() {
		return nil, nil, rpc.ErrTargetSessionRetired
	}
	return peer, session, nil
}

func (a *reactorAPIAdapter) handleReplayStatus(ctx context.Context, peer *Peer, session *Session, txID uint64, callerKey string, callerOwner plugin.SelectedOwner, output *rpc.UpdateRouteOutput) error {
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer session.releaseWrites()
	if !session.replaySessionLive(peer) {
		return rpc.ErrTargetSessionRetired
	}
	slot := session.replayRegister.findSlot(callerKey, callerOwner, txID)
	if slot == nil {
		currentCut, _ := peer.adjOut.currentOutputCut(session)
		output.ReplayResult = cancelledReplayResult(peer, session, txID, currentCut, "", true)
		return nil
	}
	output.ReplayResult = slot.toReplayResult(peer, session, true, nil)
	return nil
}

func (a *reactorAPIAdapter) handleReplayCancel(ctx context.Context, peer *Peer, session *Session, txID uint64, callerKey string, callerOwner plugin.SelectedOwner, output *rpc.UpdateRouteOutput) error {
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer session.releaseWrites()
	if !session.replaySessionLive(peer) {
		return rpc.ErrTargetSessionRetired
	}
	slot := session.replayRegister.findSlot(callerKey, callerOwner, txID)
	if slot == nil {
		currentCut, _ := peer.adjOut.currentOutputCut(session)
		output.ReplayResult = cancelledReplayResult(peer, session, txID, currentCut, "", true)
		return nil
	}
	if slot.phase == rpc.ReplayPhaseCommitted {
		// Linearize cancel with commit: return the already-committed receipt.
		output.ReplayResult = slot.toReplayResult(peer, session, false, nil)
		return nil
	}
	currentCut, _ := peer.adjOut.currentOutputCut(session)
	slot.markCancelled(session.initialReplay.Load(), peer.sourceOwner, currentCut)
	output.ReplayResult = slot.toReplayResult(peer, session, true, nil)
	return nil
}

func (a *reactorAPIAdapter) handleReplayAck(ctx context.Context, peer *Peer, session *Session, txID uint64, callerKey string, callerOwner plugin.SelectedOwner, output *rpc.UpdateRouteOutput) error {
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer session.releaseWrites()
	if !session.replaySessionLive(peer) {
		return rpc.ErrTargetSessionRetired
	}
	cut, _ := peer.adjOut.currentOutputCut(session)
	var digest string
	if slot := session.replayRegister.findSlot(callerKey, callerOwner, txID); slot != nil {
		cut = slot.cut
		digest = slot.digest
	}
	session.replayRegister.ackSlot(callerKey, callerOwner, txID)
	output.ReplayResult = cancelledReplayResult(peer, session, txID, cut, digest, true)
	return nil
}

func replayKeyNLRIBytes(item nlri.NLRI, addPath bool) ([]byte, uint32) {
	if item == nil {
		return nil, 0
	}
	var pathID uint32
	if addPath {
		pathID = item.PathID()
	}
	n := item.Len()
	if addPath {
		buf := make([]byte, 4+n)
		binary.BigEndian.PutUint32(buf[:4], pathID)
		written := item.WriteTo(buf[4:], 0)
		return buf[:4+written], pathID
	}
	buf := make([]byte, n)
	written := item.WriteTo(buf, 0)
	return buf[:written], 0
}

func (s *Session) adjOutKeyFor(fam family.Family, rawNLRI []byte, addPath, withdraw bool) (adjOutKey, error) {
	var path fwdPathKey
	var pathID uint32
	if addPath {
		if len(rawNLRI) < 4 {
			return adjOutKey{}, wire.ErrUpdateTruncated
		}
		pathID = binary.BigEndian.Uint32(rawNLRI[:4])
		rawNLRI = rawNLRI[4:]
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	if err := fwdPathKeyFor(&path, fam, pathID, rawNLRI, withdraw, scratch[:]); err != nil {
		return adjOutKey{}, err
	}
	return adjOutKey{path: path, addPath: addPath}, nil
}

func canonicalReplayKey(key adjOutKey) []byte {
	var body []byte
	if key.path.overflow == "" {
		body = key.path.nlri[:key.path.length]
	} else {
		body = []byte(key.path.overflow)
	}
	if !key.addPath {
		return bytes.Clone(body)
	}
	out := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(out[:4], key.path.received)
	copy(out[4:], body)
	return out
}

func (s *Session) replayRenewKeyFor(fam family.Family, rawNLRI []byte, addPath bool) (adjOutKey, []byte, error) {
	adjKey, err := s.adjOutKeyFor(fam, rawNLRI, addPath, false)
	if err == nil {
		return adjKey, canonicalReplayKey(adjKey), nil
	}
	if !nlrisplit.CarriesCompatibility(fam) {
		return adjOutKey{}, nil, err
	}
	// For RFC 8277 labeled families, callers of renew may supply either a
	// withdrawal-framed labeled NLRI or the stripped canonical prefix key.
	if adjKey, wErr := s.adjOutKeyFor(fam, rawNLRI, addPath, true); wErr == nil {
		return adjKey, canonicalReplayKey(adjKey), nil
	}
	head := 0
	if addPath {
		if len(rawNLRI) < 4 {
			return adjOutKey{}, nil, wire.ErrUpdateTruncated
		}
		head = 4
	}
	buf := make([]byte, len(rawNLRI)+3)
	copy(buf[:head], rawNLRI[:head])
	n, kErr := nlrisplit.WithdrawalNLRIFromKey(fam, rawNLRI[head:], buf[head:])
	if kErr != nil {
		return adjOutKey{}, nil, err
	}
	adjKey, wErr := s.adjOutKeyFor(fam, buf[:head+n], addPath, true)
	if wErr != nil {
		return adjOutKey{}, nil, err
	}
	return adjKey, canonicalReplayKey(adjKey), nil
}

func replayRetainedBoundRequest(ctx context.Context, peer *Peer, session *Session, sourceReceipt, sourceOwner uint64, owner plugin.SelectedOwner) *boundForwardRequest {
	if owner.Done() == nil {
		return nil
	}
	src := sourceReceipts.recoverySource(sourceReceipt, sourceOwner)
	if !src.ok {
		return nil
	}
	if forwardSourceCurrent(src.info.peer, src.generation) {
		return nil
	}
	boundSender, err := owner.Sender().WithDestination(peer.sourceOwner, session.initialReplay.Load())
	if err != nil {
		return nil
	}
	req, err := newBoundForwardRequest(ctx, boundSender, owner)
	if err != nil {
		return nil
	}
	return req
}

func (a *reactorAPIAdapter) handleReplayOffer(
	ctx context.Context,
	sel *selector.Selector,
	peer *Peer,
	session *Session,
	batch *bgptypes.NLRIBatch,
	sender plugin.Sender,
	callerKey string,
	callerOwner plugin.SelectedOwner,
	output *rpc.UpdateRouteOutput,
) error {
	ctrl := &batch.ReplayControl
	if len(batch.NLRIs) != 1 {
		return errors.New("replay-action offer requires exactly one NLRI")
	}
	if batch.NLRIs[0] == nil {
		return errors.New("replay-action offer requires exactly one NLRI")
	}
	fam := batch.Family
	addPath := peer.addPathFor(fam)
	keyNLRI, pathID := replayKeyNLRIBytes(batch.NLRIs[0], addPath)
	if len(ctrl.KeyNLRI) > 0 {
		keyNLRI = ctrl.KeyNLRI
		if addPath && len(keyNLRI) >= 4 {
			pathID = binary.BigEndian.Uint32(keyNLRI[:4])
		}
	}
	adjKey, err := session.adjOutKeyFor(fam, keyNLRI, addPath, false)
	if err != nil {
		return err
	}
	canonKey := canonicalReplayKey(adjKey)
	keyHash := sha256.Sum256(canonKey)

	var (
		currentCut          uint64
		exportGen           uint64
		priorReceipt        uint64
		isRestore           bool
		existedPrepared     bool
		priorPreparedDigest string
		sourceKind          uint8
		sourceOwner         uint64
		sourceConnID        uint64
		sourceReceipt       uint64
		sourceMessageID     uint64
		sourcePolicyEpoch   uint64
		sourcePathID        uint32
		sourceAddPath       bool
		originReceipt       uint64
		directSeq           uint64
		recipeEpoch         uint64
		receivedPeer        *Peer
		receivedGen         uint64
		election            resendElection
	)

	// Step 1: validate cut, register slot, and held S / authenticated W under writeMu.
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	if !session.replaySessionLive(peer) {
		session.releaseWrites()
		return rpc.ErrTargetSessionRetired
	}
	if existing := session.replayRegister.findSlot(callerKey, callerOwner, ctrl.TxID); existing != nil {
		if existing.phase != rpc.ReplayPhasePrepared {
			res := existing.toReplayResult(peer, session, false, nil)
			session.releaseWrites()
			output.ReplayResult = res
			return nil
		}
		existedPrepared = true
		priorPreparedDigest = existing.digest
	}
	if ctrl.TxID <= session.replayRegister.consumed(callerKey, callerOwner) {
		session.releaseWrites()
		return errReplayTxStale
	}
	if session.replayRegister.hasUnresolvedOther(callerKey, callerOwner, ctrl.TxID) {
		session.releaseWrites()
		return errReplayTxConflict
	}
	cut, ok := peer.adjOut.currentOutputCut(session)
	if !ok {
		session.releaseWrites()
		return rpc.ErrTargetSessionRetired
	}
	currentCut = cut
	exportGen = peer.exportGeneration.Load()
	scopeGen := peer.scopeGeneration.Load()
	sizeLimit := len(session.writeBuf.Buffer())

	if batch.SentOwnerMessage == 0 {
		isRestore = true
		if ctrl.Cut != currentCut {
			session.releaseWrites()
			return errReplayCutMismatch
		}
		proof, verifyErr := session.verifyDenialReceiptLocked(ctrl.DenialReceipt, peer.sourceOwner, currentCut)
		if verifyErr != nil {
			session.releaseWrites()
			return verifyErr
		}
		if proof.FamilyAFI != uint16(fam.AFI) {
			session.releaseWrites()
			return errReplayDenialCertInvalid
		}
		if proof.FamilySAFI != uint8(fam.SAFI) {
			session.releaseWrites()
			return errReplayDenialCertInvalid
		}
		if proof.AddPath != addPath {
			session.releaseWrites()
			return errReplayDenialCertInvalid
		}
		if proof.KeyNLRIHex != hex.EncodeToString(canonKey) {
			session.releaseWrites()
			return errReplayDenialCertInvalid
		}
		peer.adjOut.mu.Lock()
		occupied := peer.adjOut.routes[adjKey] != nil
		peer.adjOut.mu.Unlock()
		if occupied {
			session.releaseWrites()
			return errReplayPreconditionChanged
		}
		priorReceipt = proof.PriorReceipt
		sourceKind = proof.SourceKind
		sourceOwner = proof.SourceOwner
		sourceConnID = proof.SourceConnID
		sourceReceipt = proof.SourceReceipt
		sourceMessageID = proof.SourceMessageID
		sourcePolicyEpoch = proof.SourcePolicyEpoch
		sourcePathID = proof.SourcePathID
		sourceAddPath = proof.SourceAddPath
		originReceipt = proof.OriginReceipt
		directSeq = proof.DirectSeq
		recipeEpoch = proof.RecipeEpoch
	} else {
		priorReceipt = batch.SentOwnerMessage
		peer.adjOut.mu.Lock()
		entry := peer.adjOut.routes[adjKey]
		matched := entry != nil && entry.revision == batch.SentOwnerMessage
		if matched && entry.owner.source != nil {
			sourceKind = replaySourceKindReceived
			receivedPeer = entry.owner.source
			receivedGen = entry.owner.generation
			sourceOwner = entry.owner.source.sourceOwner
			sourceConnID = entry.owner.connectionID
			sourceReceipt = entry.owner.sourceReceipt
			sourceMessageID = entry.owner.message
			sourcePolicyEpoch = entry.owner.policyEpoch
			sourcePathID = entry.owner.received
			sourceAddPath = entry.owner.addPath
		}
		owed := peer.adjOut.owed[adjKey] != nil
		peer.adjOut.mu.Unlock()
		if matched {
			election = session.resendElectionFor(batch, adjKey, receivedPeer, sourceReceipt, owed)
		}
		if election == resendElectionLeft {
			err := session.leaveResend(peer, batch, keyNLRI, callerKey, callerOwner, currentCut, output)
			session.releaseWrites()
			return err
		}
		if matched && owed {
			// The final writer would keep the route off the wire (adjOutWrite.allow).
			// Refused here, no export filter is asked for it each second.
			session.releaseWrites()
			return errReplayKeyOwed
		}
		if !matched {
			destSession := session.initialReplay.Load()
			var res *rpc.ReplayResult
			if slot, allocErr := session.replayRegister.allocSlot(callerKey, callerOwner, ctrl.TxID); allocErr == nil {
				slot.markCancelled(destSession, peer.sourceOwner, currentCut)
				res = slot.toReplayResult(peer, session, false, nil)
			} else {
				res = cancelledReplayResult(peer, session, ctrl.TxID, currentCut, "", false)
			}
			session.releaseWrites()
			output.ReplayResult = res
			return nil
		}
		if sourceKind == replaySourceKindUnspecified {
			sourceKind, originReceipt, directSeq, recipeEpoch = a.classifyLocalReplaySource(peer, session, fam, keyNLRI, pathID, addPath, batch)
		}
	}
	session.releaseWrites()

	// Step 2: verify live source/recipe/origin lifetime outside writeMu.
	if isRestore {
		if _, err := a.verifyReplaySourceLive(peer, session, fam, keyNLRI, pathID, addPath, sourceKind, sourceOwner, sourceConnID, sourceReceipt, sourcePolicyEpoch, originReceipt, directSeq, recipeEpoch, callerOwner); err != nil {
			return err
		}
		// Stale-rail W-to-S2 restore skips planForwardReplay, so resolve the
		// received source peer/generation here from the verified live receipt.
		if sourceKind == replaySourceKindReceived && receivedPeer == nil {
			src := sourceReceipts.recoverySource(sourceReceipt, sourceOwner)
			if !src.ok {
				return errReplaySourceRevoked
			}
			if src.info.peer == nil {
				return errReplaySourceRevoked
			}
			receivedPeer = src.info.peer
			receivedGen = src.generation
		}
	}

	// Step 3: run current export policy ONCE outside writeMu to build effective wire candidate.
	staleLevel := ctrl.StaleLevel
	if staleLevel == 0 {
		staleLevel = batch.Stale
	}
	var (
		candidate   []byte
		denied      bool
		forwardRail bool
		// forwardPlanned says plan capture already judged the AS boundary.
		forwardPlanned bool
	)
	if batch.PrePolicy.Rail == wireu.PrePolicyRailForward {
		useForwardPlan := staleLevel == 0
		useStaleForwardWhole := false
		var staleChainSnap staleChain
		if staleLevel > 0 {
			staleChainSnap = staleChainFor(peer, batch.SentOwnerMessage)
			staleChainSnap.allowance = refreshAllowance(batch.ReplayFilters)
			if isRestore {
				// W names an absent policy-withdrawn route with no prior
				// passing judgment: always evaluate the whole chain even when
				// exportPolicyFrom is zero or exportGeneration has not moved.
				staleChainSnap.judgeAll = true
				staleChainSnap.pendingRestore = true
			}
			if !a.r.readvertises(staleChainSnap) {
				useForwardPlan = true
			} else if staleChainSnap.judgeAll {
				useStaleForwardWhole = true
			}
		}
		switch {
		case useForwardPlan:
			forwardRail = true
			forwardPlanned = true
			plan, planErr := a.planForwardReplay(ctx, sel, peer, session, batch, sender, callerOwner, sourceReceipt, sourceOwner, sourceConnID, sourcePolicyEpoch, sourceMessageID, sourcePathID, sourceAddPath)
			if planErr != nil {
				return planErr
			}
			denied = plan.denied
			if plan.receivedPeer != nil {
				receivedPeer = plan.receivedPeer
				receivedGen = plan.receivedGeneration
				sourceReceipt = plan.sourceReceipt
				sourcePolicyEpoch = plan.sourcePolicyEpoch
				sourceMessageID = plan.sourceMessageID
			}
			if len(plan.bodies) == 1 {
				candidate = plan.bodies[0]
			} else if len(plan.bodies) > 1 {
				return errors.New("replay-action offer must produce one bounded UPDATE")
			}
		case useStaleForwardWhole:
			forwardRail = true
			working := *batch
			if !working.ReplaySource.Named() && sourceOwner != 0 && sourceConnID != 0 {
				working.ReplaySource.Owner = sourceOwner
				working.ReplaySource.ConnectionID = sourceConnID
				working.ReplaySource.Message = sourceMessageID
				working.ReplaySource.Path = sourcePathID
				working.ReplaySource.AddPath = sourceAddPath
			}
			if working.ReplaySource.Peer == "" && sourceReceipt != 0 && sourceOwner != 0 {
				if src := sourceReceipts.recoverySource(sourceReceipt, sourceOwner); src.ok {
					working.ReplaySource.Peer = src.strAdr
				}
			}
			if working.SourcePolicyEpoch == 0 {
				working.SourcePolicyEpoch = sourcePolicyEpoch
			}
			outcome, finalBody, _, evalErr := a.evaluateStaleForwardWholeChain(peer, staleChainSnap, &working, sender, staleLevel, true)
			if evalErr != nil && outcome != staleBuildFailed {
				return evalErr
			}
			exportGen = staleChainSnap.generation
			switch outcome {
			case staleFilterFailed:
				return errors.New("stale export policy evaluation failed")
			case staleBuildFailed:
				if evalErr == nil {
					evalErr = errStaleReadvertiseBuildFailed
				}
				denied = peer.settleReplayRefusal(fam, &replayRouteRefused{cause: evalErr})
			case staleWithdraw, staleSuppress:
				denied = true
			case staleModify, staleKeep:
				candidate = finalBody
			case staleDivided:
				// The offer names one route, and one route is never divided
				// (staleLossOf).
				return errStaleBatchDivided
			default:
				return errors.New("stale export policy evaluation failed")
			}
		default:
			body, policyDenied, generation, planErr := a.planOriginatedReplay(peer, session, batch, staleLevel, false, addPath)
			switch {
			case planErr == nil:
				candidate, denied, exportGen = body, policyDenied, generation
			case peer.settleReplayRefusal(fam, planErr):
				denied = true
			default:
				return planErr
			}
		}
		if denied && !isRestore && len(candidate) == 0 {
			var synthErr error
			candidate, synthErr = synthesizeSingleKeyWithdrawal(fam, keyNLRI, addPath)
			if synthErr != nil {
				return synthErr
			}
		}
		if addPath && len(candidate) > 0 {
			patchSingleKeyPathID(candidate, fam, denied, pathID)
		}
	} else {
		body, policyDenied, generation, planErr := a.planOriginatedReplay(peer, session, batch, staleLevel, isRestore, addPath)
		switch {
		case planErr == nil:
			candidate, denied, exportGen = body, policyDenied, generation
		case peer.settleReplayRefusal(fam, planErr):
			denied = true
		default:
			return planErr
		}
		if denied && !isRestore && len(candidate) == 0 {
			var synthErr error
			candidate, synthErr = synthesizeSingleKeyWithdrawal(fam, keyNLRI, addPath)
			if synthErr != nil {
				return synthErr
			}
		}
		if addPath && len(candidate) > 0 {
			patchSingleKeyPathID(candidate, fam, denied, pathID)
		}
	}

	// RFC 4360 Section 6: judge the AS boundary while the export input is at
	// hand. A forward plan was judged when it was captured. A route Ze originates
	// keeps every community its operator wrote, so only a received one is judged.
	replaysReceived := sourceKind == replaySourceKindReceived || batch.PrePolicy.Rail == wireu.PrePolicyRailForward
	if replaysReceived && !forwardPlanned {
		candidate = session.settleReplayBoundary(candidate, receivedPeer, announceExportInput(batch.PrePolicy))
	}
	if !denied && replayBodyTooLarge(candidate, sizeLimit) {
		denied = peer.settleReplayRefusal(fam, &replayRouteRefused{cause: message.ErrAttributesTooLarge})
		candidate = nil
		if !isRestore {
			candidate, err = synthesizeSingleKeyWithdrawal(fam, keyNLRI, addPath)
			if err != nil {
				return err
			}
			if addPath {
				patchSingleKeyPathID(candidate, fam, denied, pathID)
			}
		}
	}

	// Step 4: re-acquire writeMu, verify register/cut/policy, and settle/prepare in fixed register.
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer session.releaseWrites()
	if !session.replaySessionLive(peer) {
		return rpc.ErrTargetSessionRetired
	}
	if existing := session.replayRegister.findSlot(callerKey, callerOwner, ctrl.TxID); existing != nil {
		if existing.phase != rpc.ReplayPhasePrepared {
			output.ReplayResult = existing.toReplayResult(peer, session, false, nil)
			return nil
		}
		if !existedPrepared {
			return errReplayTxConflict
		}
		if existing.digest != priorPreparedDigest {
			return errReplayTxConflict
		}
	}
	if ctrl.TxID <= session.replayRegister.consumed(callerKey, callerOwner) {
		return errReplayTxStale
	}
	if session.replayRegister.hasUnresolvedOther(callerKey, callerOwner, ctrl.TxID) {
		return errReplayTxConflict
	}
	nowCut, ok := peer.adjOut.currentOutputCut(session)
	if !ok {
		return rpc.ErrTargetSessionRetired
	}
	if nowCut != currentCut {
		return errReplayCutMismatch
	}
	if peer.exportGeneration.Load() != exportGen {
		return errReplayPolicyChanged
	}

	if denied && election == resendElectionOwed && !addPath {
		return session.leaveResend(peer, batch, keyNLRI, callerKey, callerOwner, nowCut, output)
	}

	destSession := session.initialReplay.Load()

	// Continued denial on an already-absent key writes nothing on the wire and
	// immediately commits with an authenticated W at the unchanged outputCut.
	if denied && isRestore {
		proof := replayDenialProof{
			SessionID: destSession, DestinationOwner: peer.sourceOwner,
			FamilyAFI: uint16(fam.AFI), FamilySAFI: uint8(fam.SAFI),
			KeyNLRIHex: hex.EncodeToString(canonKey), AddPath: addPath,
			PriorReceipt: priorReceipt, DenialCut: nowCut,
			SourceKind: sourceKind, SourceOwner: sourceOwner, SourceConnID: sourceConnID,
			SourceReceipt: sourceReceipt, SourceMessageID: sourceMessageID,
			SourcePolicyEpoch: sourcePolicyEpoch, SourcePathID: sourcePathID,
			SourceAddPath: sourceAddPath, OriginReceipt: originReceipt,
			DirectSeq: directSeq, RecipeEpoch: recipeEpoch,
		}
		cert, mintErr := session.mintDenialReceiptLocked(proof)
		if mintErr != nil {
			return mintErr
		}
		slot, err := session.replayRegister.allocSlot(callerKey, callerOwner, ctrl.TxID)
		if err != nil {
			return err
		}
		digest := computeReplayDigest(
			destSession, peer.sourceOwner, ctrl.TxID, nowCut, exportGen,
			true, true, priorReceipt, fam, addPath, keyHash, [sha256.Size]byte{},
			sourceKind, sourceOwner, sourceConnID, sourceReceipt, sourceMessageID,
			originReceipt, directSeq, recipeEpoch, 0,
		)
		*slot = replaySlotState{
			owner: callerOwner, ownerKey: callerKey, txID: ctrl.TxID,
			phase: rpc.ReplayPhaseCommitted, cut: nowCut, exportGeneration: exportGen,
			digest: digest, denialReceipt: cert, outcome: replaySlotOutcomeDenied,
			configuredKey: ctrl.ConfiguredKey,
		}
		output.ReplayResult = slot.toReplayResult(peer, session, false, nil)
		return nil
	}

	if len(candidate) == 0 {
		return errors.New("replay-action offer produced an empty wire candidate")
	}
	if replayBodyTooLarge(candidate, len(session.writeBuf.Buffer())) {
		return message.ErrAttributesTooLarge
	}

	slot, err := session.replayRegister.allocSlot(callerKey, callerOwner, ctrl.TxID)
	if err != nil {
		return err
	}

	candHash := sha256.Sum256(candidate)
	digest := computeReplayDigest(
		destSession, peer.sourceOwner, ctrl.TxID, nowCut, exportGen,
		denied, isRestore, priorReceipt, fam, addPath, keyHash, candHash,
		sourceKind, sourceOwner, sourceConnID, sourceReceipt, sourceMessageID,
		originReceipt, directSeq, recipeEpoch, 0,
	)
	outcome := replaySlotOutcomeHeld
	if denied {
		outcome = replaySlotOutcomeDenied
	} else if isRestore {
		outcome = replaySlotOutcomeRestored
	}
	*slot = replaySlotState{
		owner: callerOwner, ownerKey: callerKey, txID: ctrl.TxID,
		phase: rpc.ReplayPhasePrepared, cut: nowCut, exportGeneration: exportGen, scopeGeneration: scopeGen,
		digest: digest, candidateHash: candHash, outcome: outcome,
		configuredKey: ctrl.ConfiguredKey, family: fam, addPath: addPath, pathID: pathID,
		keyNLRIHash: keyHash, priorReceipt: priorReceipt, sourceKind: sourceKind,
		sourceOwner: sourceOwner, sourceConnID: sourceConnID, sourceReceipt: sourceReceipt,
		sourceMessageID: sourceMessageID, sourcePolicyEpoch: sourcePolicyEpoch,
		sourcePathID: sourcePathID, sourceAddPath: sourceAddPath, originReceipt: originReceipt,
		directSeq: directSeq, recipeEpoch: recipeEpoch, forwardRail: forwardRail,
		receivedPeer: receivedPeer, receivedGen: receivedGen,
		owesElection: election == resendElectionOwed, staleLevel: staleLevel,
	}
	output.ReplayResult = slot.toReplayResult(peer, session, false, candidate)
	return nil
}

func (a *reactorAPIAdapter) handleReplayCommit(
	ctx context.Context,
	peer *Peer,
	session *Session,
	batch *bgptypes.NLRIBatch,
	callerKey string,
	callerOwner plugin.SelectedOwner,
	output *rpc.UpdateRouteOutput,
) error {
	ctrl := &batch.ReplayControl
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer session.releaseWrites()
	if !session.replaySessionLive(peer) {
		return rpc.ErrTargetSessionRetired
	}
	slot := session.replayRegister.findSlot(callerKey, callerOwner, ctrl.TxID)
	if slot == nil {
		return errReplayTxUnknown
	}
	if slot.phase == rpc.ReplayPhaseCommitted {
		output.ReplayResult = slot.toReplayResult(peer, session, false, nil)
		return nil
	}
	if slot.phase != rpc.ReplayPhasePrepared {
		return errReplayTxUnknown
	}
	if ctrl.Cut != slot.cut {
		return errReplayCutMismatch
	}
	if ctrl.Digest != slot.digest {
		return errReplayDigestMismatch
	}
	if sha256.Sum256(ctrl.Candidate) != slot.candidateHash {
		return errReplayDigestMismatch
	}
	currentCut, ok := peer.adjOut.currentOutputCut(session)
	if !ok {
		return rpc.ErrTargetSessionRetired
	}
	if currentCut != slot.cut {
		return errReplayCutMismatch
	}
	if peer.exportGeneration.Load() != slot.exportGeneration {
		return errReplayPolicyChanged
	}

	// Extract native key from the verified candidate body to recheck adjOut and
	// live source/recipe/origin authorization (never stored on the register).
	isDenied := slot.outcome == replaySlotOutcomeDenied
	isRestored := slot.outcome == replaySlotOutcomeRestored
	rawKeyNLRI, err := extractSingleKeyNLRI(ctrl.Candidate, slot.family, slot.addPath, isDenied)
	if err != nil {
		return err
	}
	adjKey, err := session.adjOutKeyFor(slot.family, rawKeyNLRI, slot.addPath, isDenied)
	if err != nil {
		return err
	}
	canonKey := canonicalReplayKey(adjKey)
	if sha256.Sum256(canonKey) != slot.keyNLRIHash {
		return errReplayDigestMismatch
	}
	destSession := session.initialReplay.Load()

	var owe resendOwe
	if slot.owesElection {
		if owe, err = newResendOwe(slot.family, rawKeyNLRI, slot.addPath, isDenied); err != nil {
			return err
		}
	}

	var recipe configuredRecipe
	if isRestored {
		sourceVerifyOwner := callerOwner
		if slot.renewOwner.Done() != nil {
			if err := slot.renewOwner.Current(); err != nil {
				slot.markCancelled(destSession, peer.sourceOwner, currentCut)
				return errReplaySourceRevoked
			}
			sourceVerifyOwner = slot.renewOwner
		}
		recipe, err = a.verifyReplaySourceLive(peer, session, slot.family, rawKeyNLRI, slot.pathID, slot.addPath,
			slot.sourceKind, slot.sourceOwner, slot.sourceConnID, slot.sourceReceipt, slot.sourcePolicyEpoch,
			slot.originReceipt, slot.directSeq, slot.recipeEpoch, sourceVerifyOwner)
		if err != nil {
			if recipe.defaultFamily != "" && recipe.update == nil {
				session.recordDefaultOriginate(recipe.defaultFamily, recipe.refusal)
			}
			slot.markCancelled(destSession, peer.sourceOwner, currentCut)
			return err
		}
	}

	// Verify Adj-RIB-Out slot precondition right before final write.
	peer.adjOut.mu.Lock()
	entry := peer.adjOut.routes[adjKey]
	peer.adjOut.mu.Unlock()
	if isRestored {
		if entry != nil {
			return errReplayPreconditionChanged
		}
	} else {
		if entry == nil {
			return errReplayPreconditionChanged
		}
		if entry.revision != slot.priorReceipt {
			return errReplayPreconditionChanged
		}
	}

	// Build final writer ownership item and write verified candidate ONCE.
	owner := fwdItem{
		peer:               peer,
		session:            session,
		destinationOwner:   peer.sourceOwner,
		destinationSession: destSession,
		exportGeneration:   slot.exportGeneration,
		scopeGeneration:    slot.scopeGeneration,
		sourceMessageID:    slot.sourceMessageID,
		receivedPeer:       slot.receivedPeer,
		receivedGeneration: slot.receivedGen,
		sourcePolicyEpoch:  slot.sourcePolicyEpoch,
		sourceReceipt:      slot.sourceReceipt,
		// A received candidate passed the AS boundary before its hash was taken.
		// An originated one keeps every community.
		boundaryJudged: true,
	}
	switch {
	case isDenied:
		owner.authority = adjOutExpected
		owner.expectedMessage = slot.priorReceipt
		owner.replayTransition = bgptypes.ReplayTransitionPolicyWithdrawn
		owner.replayPriorReceipt = slot.priorReceipt
		owner.givesBack = true
	case isRestored:
		owner.replayTransition = bgptypes.ReplayTransitionPolicyRestored
		owner.replayPriorReceipt = slot.priorReceipt
		if slot.sourceKind == replaySourceKindReceived {
			if slot.receivedPeer == nil {
				return errReplaySourceRevoked
			}
			owner.authority = adjOutForwarded
			owner.replayRestore = true
			owner.sourcePeerStr = slot.receivedPeer.addrString
		} else {
			owner.originated = true
			owner.slotOrigin = restoredSlotOrigin(slot.sourceKind, recipe.defaultFamily != "")
		}
	default:
		owner.authority = adjOutExpected
		owner.expectedMessage = slot.priorReceipt
		if !slot.forwardRail {
			owner.originated = true
		}
	}

	prevFwd := session.sentForward
	prevMeta := session.sentMeta
	prevTrans, prevPrior := session.sentReplayTransition, session.sentReplayPriorReceipt
	prevSrcPeer, prevSrcMsg := session.sentSourcePeerStr, session.sentSourceMessageID
	session.sentForward = &owner
	session.sentMeta = map[string]any{metaKeyReplay: true}
	if slot.staleLevel != 0 {
		// The digest of the copy holds the level (readReceivedDigest). Without it an
		// election that chooses this route again would write it a second time. No
		// filter reads the level here. bgp-rib takes no level from this event either:
		// the row of a restored route gets it from the stage of its replay.
		session.sentMeta[metaStaleKey] = slot.staleLevel
	}
	session.sentReplayTransition = owner.replayTransition
	session.sentReplayPriorReceipt = owner.replayPriorReceipt
	session.sentSourcePeerStr = owner.sourcePeerStr
	session.sentSourceMessageID = owner.sourceMessageID
	defer func() {
		session.sentForward = prevFwd
		session.sentMeta = prevMeta
		session.sentReplayTransition = prevTrans
		session.sentReplayPriorReceipt = prevPrior
		session.sentSourcePeerStr = prevSrcPeer
		session.sentSourceMessageID = prevSrcMsg
	}()

	updatesBefore := session.updateSendTotals.updates
	announcedBefore := session.updateSendTotals.announcedRoutes
	if err := session.writeRawUpdateBody(ctrl.Candidate); err != nil {
		if recipe.defaultFamily != "" {
			session.recordDefaultOriginate(recipe.defaultFamily, defaultOriginateRefusal(peer.settings, recipe.defaultFamily, "", err.Error()))
		}
		if !session.replaySessionLive(peer) {
			return rpc.ErrTargetSessionRetired
		}
		return err
	}
	if session.updateSendTotals.updates == updatesBefore {
		// Nothing reached the wire (withheld by final policy, ownership
		// admission, or PATHS-LIMIT). Never mark Committed, mint a denial
		// certificate, or claim Announced/Withdrawn counts.
		if recipe.defaultFamily != "" {
			session.recordDefaultOriginate(recipe.defaultFamily, defaultOriginateRefusal(peer.settings, recipe.defaultFamily, "", errReplayWriteWithheld.Error()))
		}
		postCut, _ := peer.adjOut.currentOutputCut(session)
		slot.markCancelled(destSession, peer.sourceOwner, postCut)
		// The writer staged why it left the key alone. Final policy and PATHS-LIMIT
		// stage nothing, and their refusal has no cause.
		left := keysLeftAlone{unsettled: owner.expectedSkipped, sourceEnded: owner.sourceEnded}
		if cause := left.err(); cause != nil {
			return fmt.Errorf("%w: %w", errReplayWriteWithheld, cause)
		}
		return errReplayWriteWithheld
	}
	if err := session.flushWrites(); err != nil {
		if recipe.defaultFamily != "" {
			session.recordDefaultOriginate(recipe.defaultFamily, defaultOriginateRefusal(peer.settings, recipe.defaultFamily, "", err.Error()))
		}
		return rpc.ErrTargetSessionRetired
	}
	// The single-key candidate can still be withheld or become a withdrawal
	// at the session writer. Only an actual announcement clears a failure.
	if recipe.defaultFamily != "" && session.updateSendTotals.announcedRoutes > announcedBefore {
		session.recordDefaultOriginate(recipe.defaultFamily, ConfigFinding{})
	}

	finalMsgID := session.sentReceipt.MessageID()
	if slot.owesElection {
		session.oweResend(peer, owe)
	}
	postCut, _ := peer.adjOut.currentOutputCut(session)

	var denialCert string
	if isDenied {
		proof := replayDenialProof{
			SessionID: destSession, DestinationOwner: peer.sourceOwner,
			FamilyAFI: uint16(slot.family.AFI), FamilySAFI: uint8(slot.family.SAFI),
			KeyNLRIHex: hex.EncodeToString(canonKey), AddPath: slot.addPath,
			PriorReceipt: slot.priorReceipt, DenialCut: postCut,
			SourceKind: slot.sourceKind, SourceOwner: slot.sourceOwner, SourceConnID: slot.sourceConnID,
			SourceReceipt: slot.sourceReceipt, SourceMessageID: slot.sourceMessageID,
			SourcePolicyEpoch: slot.sourcePolicyEpoch, SourcePathID: slot.sourcePathID,
			SourceAddPath: slot.sourceAddPath, OriginReceipt: slot.originReceipt,
			DirectSeq: slot.directSeq, RecipeEpoch: slot.recipeEpoch,
		}
		denialCert, err = session.mintDenialReceiptLocked(proof)
		if err != nil {
			return err
		}
	}

	slot.phase = rpc.ReplayPhaseCommitted
	slot.cut = postCut
	slot.finalMessageID = finalMsgID
	slot.denialReceipt = denialCert

	output.ReplayResult = slot.toReplayResult(peer, session, false, nil)
	if slot.configuredKey {
		if isDenied {
			output.Withdrawn = 1
		} else {
			output.Announced = 1
		}
	}
	return nil
}

func (a *reactorAPIAdapter) handleReplayRenew(
	ctx context.Context,
	sel *selector.Selector,
	peer *Peer,
	session *Session,
	batch *bgptypes.NLRIBatch,
	sender plugin.Sender,
	callerKey string,
	callerOwner plugin.SelectedOwner,
	output *rpc.UpdateRouteOutput,
) error {
	ctrl := &batch.ReplayControl
	fam := ctrl.Family
	addPath := peer.addPathFor(fam)
	keyNLRI := ctrl.KeyNLRI
	_, canonKey, keyErr := session.replayRenewKeyFor(fam, keyNLRI, addPath)
	if keyErr != nil {
		return keyErr
	}
	keyHash := sha256.Sum256(canonKey)
	var pathID uint32
	if addPath && len(keyNLRI) >= 4 {
		pathID = binary.BigEndian.Uint32(keyNLRI[:4])
	}

	var (
		existedPrepared     bool
		priorPreparedDigest string
	)

	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	if !session.replaySessionLive(peer) {
		session.releaseWrites()
		return rpc.ErrTargetSessionRetired
	}
	if existing := session.replayRegister.findSlot(callerKey, callerOwner, ctrl.TxID); existing != nil {
		if existing.phase != rpc.ReplayPhasePrepared {
			res := existing.toReplayResult(peer, session, false, nil)
			session.releaseWrites()
			output.ReplayResult = res
			return nil
		}
		existedPrepared = true
		priorPreparedDigest = existing.digest
	}
	if ctrl.TxID <= session.replayRegister.consumed(callerKey, callerOwner) {
		session.releaseWrites()
		return errReplayTxStale
	}
	if session.replayRegister.hasUnresolvedOther(callerKey, callerOwner, ctrl.TxID) {
		session.releaseWrites()
		return errReplayTxConflict
	}
	currentCut, ok := peer.adjOut.currentOutputCut(session)
	if !ok {
		session.releaseWrites()
		return rpc.ErrTargetSessionRetired
	}
	exportGen := peer.exportGeneration.Load()
	scopeGen := peer.scopeGeneration.Load()
	destSession := session.initialReplay.Load()
	session.releaseWrites()

	// Path A: local configured recipe renewal (static / default-originate).
	if ctrl.ConfiguredKey {
		recipe := peer.configuredRecipeForKey(session, fam, keyNLRI, addPath)
		if recipe.update == nil {
			err := a.recordReplayCancelled(ctx, peer, session, callerKey, callerOwner, ctrl.TxID, currentCut, output)
			if err == nil && recipe.defaultFamily != "" {
				session.recordDefaultOriginate(recipe.defaultFamily, recipe.refusal)
			}
			return err
		}
		if recipe.scopeGeneration != 0 {
			scopeGen = recipe.scopeGeneration
		}
		candidate, denied, evalGen, evalErr := a.evaluateOriginatedUpdatePlan(peer, session, recipe.update, ctrl.StaleLevel, 0, true, nil,
			refreshAllowance(batch.ReplayFilters))
		if evalErr != nil {
			if !peer.settleReplayRefusal(fam, evalErr) {
				return evalErr
			}
			denied, evalGen = true, exportGen
		}
		return a.finishRenewPrepare(ctx, peer, session, callerKey, callerOwner, ctrl, fam, addPath, pathID, canonKey, keyHash,
			currentCut, evalGen, scopeGen, existedPrepared, priorPreparedDigest, candidate, denied, replaySourceKindConfigured, 0, 0, 0, 0, 0, 0, false, 0, 0, recipe.epoch,
			false, nil, 0, plugin.SelectedOwner{}, 0, output)
	}

	// Path B: separate exporting role process via CurrentExportOffer outside all locks.
	exportOwner, ownerErr := a.resolveExportOfferOwner(peer, ctrl.ExcludedOwner)
	if ownerErr != nil {
		return ownerErr
	}
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		clk := a.r.clock
		if clk == nil {
			clk = clock.RealClock{}
		}
		deadline = clk.Now().Add(rpc.CancellableRequestTimeout)
	}
	offerInput := rpc.CurrentExportOfferInput{
		NetworkInstance:    peer.networkInstance(),
		Destination:        peer.addrString,
		DestinationOwner:   peer.sourceOwner,
		DestinationSession: destSession,
		TxID:               ctrl.TxID,
		Cut:                currentCut,
		Family:             fam.String(),
		KeyNLRI:            bytes.Clone(keyNLRI),
		StaleLevel:         ctrl.StaleLevel,
		ExcludedOwner:      ctrl.ExcludedOwner,
		DeadlineMS:         deadline.UnixMilli(),
	}
	var (
		offerOut *rpc.CurrentExportOfferOutput
		callErr  error
	)
	switch {
	case exportOwner.HasCurrentExportOffer():
		offerOut, callErr = exportOwner.CurrentExportOffer(ctx, offerInput)
	case a.r.api != nil:
		offerOut, callErr = a.r.api.CurrentExportOffer(ctx, exportOwner, offerInput)
	default:
		return errors.New("current-export-offer: exporting owner has no callback connection")
	}
	if callErr != nil {
		return callErr
	}
	if err := exportOwner.Current(); err != nil {
		return err
	}

	switch offerOut.Status {
	case rpc.CurrentExportOfferAbsent:
		return a.recordReplayCancelled(ctx, peer, session, callerKey, callerOwner, ctrl.TxID, currentCut, output)
	case rpc.CurrentExportOfferUnresolved:
		return errReplayRenewUnresolved
	case rpc.CurrentExportOfferOffered:
	case rpc.CurrentExportOfferUnspecified:
		return errReplayRenewUnresolved
	default:
		return errReplayRenewUnresolved
	}

	payload := offerOut.Offer
	if payload.SourceReceipt != 0 {
		srcRoute := payload.Route
		srcRoute.SourceReceipt = payload.SourceReceipt
		if err := sourceReceipts.verifyLiveSource(payload.SourceReceipt, srcRoute.SourceOwner, srcRoute.SourceConnectionID, srcRoute.SourcePolicyEpoch, exportOwner); err != nil {
			return err
		}
		plan := replayForwardPlan{session: session}
		metadata := map[string]any{filterapi.MetaKeyRebuilt: true, metaKeyReplay: true}
		if ctrl.StaleLevel > 0 {
			// The exporting process's copy of the route holds no level bgp-rib
			// gave it, so the export chain reads the level of the request.
			// RFC 9494 Section 4.3
			metadata[metaStaleKey] = ctrl.StaleLevel
		}
		relay := relayReplay{metadata: metadata, plan: &plan, refresh: refreshAllowance(batch.ReplayFilters)}
		bound := replayRetainedBoundRequest(ctx, peer, session, payload.SourceReceipt, srcRoute.SourceOwner, exportOwner)
		if err := a.relayRoutesToPeersInInstance(ctx, peer.networkInstance(), sel, []*Peer{peer}, []rpc.StoredRoute{srcRoute}, sender, bound, relay); err != nil {
			if !errors.Is(err, errAllDestinationsSuppressed) {
				return err
			}
			plan.denied = true
		}
		var candidate []byte
		if len(plan.bodies) == 1 {
			candidate = plan.bodies[0]
		} else if len(plan.bodies) > 1 {
			return errors.New("replay renew produced more than one UPDATE")
		}
		if plan.exportGeneration != 0 {
			exportGen = plan.exportGeneration
		}
		if plan.scopeGeneration != 0 {
			scopeGen = plan.scopeGeneration
		}
		return a.finishRenewPrepare(ctx, peer, session, callerKey, callerOwner, ctrl, fam, addPath, pathID, canonKey, keyHash,
			currentCut, exportGen, scopeGen, existedPrepared, priorPreparedDigest, candidate, plan.denied, replaySourceKindReceived,
			srcRoute.SourceOwner, srcRoute.SourceConnectionID, payload.SourceReceipt, srcRoute.MsgID, srcRoute.SourcePolicyEpoch,
			srcRoute.PathID, payload.SourceAddPath, 0, 0, 0, true, plan.receivedPeer, plan.receivedGeneration,
			exportOwner, offerOut.Revision, output)
	}

	// Origin-receipt offer from separate process.
	if err := a.r.originReceipts.isReceiptCurrent(payload.OriginReceipt, peer.sourceOwner, fam, keyNLRI, pathID, addPath); err != nil {
		return err
	}
	offerScopeGen := peer.scopeGeneration.Load()
	upd, buildErr := a.buildUpdateFromStoredOffer(peer, session, &payload.Route, fam, addPath)
	if buildErr != nil {
		return buildErr
	}
	candidate, denied, evalGen, evalErr := a.evaluateOriginatedUpdatePlan(peer, session, upd, ctrl.StaleLevel, 0, true, nil,
		refreshAllowance(batch.ReplayFilters))
	if evalErr != nil {
		if !peer.settleReplayRefusal(fam, evalErr) {
			return evalErr
		}
		denied, evalGen = true, exportGen
	}
	return a.finishRenewPrepare(ctx, peer, session, callerKey, callerOwner, ctrl, fam, addPath, pathID, canonKey, keyHash,
		currentCut, evalGen, offerScopeGen, existedPrepared, priorPreparedDigest, candidate, denied, replaySourceKindOriginReceipt,
		0, 0, 0, 0, 0, 0, false, payload.OriginReceipt, 0, 0, false, nil, 0,
		exportOwner, offerOut.Revision, output)
}

func (a *reactorAPIAdapter) finishRenewPrepare(
	ctx context.Context,
	peer *Peer,
	session *Session,
	callerKey string,
	callerOwner plugin.SelectedOwner,
	ctrl *bgptypes.ReplayControl,
	fam family.Family,
	addPath bool,
	pathID uint32,
	canonKey []byte,
	keyHash [sha256.Size]byte,
	currentCut, exportGen, scopeGen uint64,
	existedPrepared bool,
	priorPreparedDigest string,
	candidate []byte,
	denied bool,
	sourceKind uint8,
	sourceOwner, sourceConnID, sourceReceipt, sourceMessageID, sourcePolicyEpoch uint64,
	sourcePathID uint32,
	sourceAddPath bool,
	originReceipt, directSeq, recipeEpoch uint64,
	forwardRail bool,
	receivedPeer *Peer,
	receivedGen uint64,
	renewOwner plugin.SelectedOwner,
	renewRevision uint64,
	output *rpc.UpdateRouteOutput,
) error {
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer session.releaseWrites()
	if !session.replaySessionLive(peer) {
		return rpc.ErrTargetSessionRetired
	}
	if existing := session.replayRegister.findSlot(callerKey, callerOwner, ctrl.TxID); existing != nil {
		if existing.phase != rpc.ReplayPhasePrepared {
			output.ReplayResult = existing.toReplayResult(peer, session, false, nil)
			return nil
		}
		if !existedPrepared {
			return errReplayTxConflict
		}
		if existing.digest != priorPreparedDigest {
			return errReplayTxConflict
		}
	}
	if ctrl.TxID <= session.replayRegister.consumed(callerKey, callerOwner) {
		return errReplayTxStale
	}
	if session.replayRegister.hasUnresolvedOther(callerKey, callerOwner, ctrl.TxID) {
		return errReplayTxConflict
	}
	nowCut, ok := peer.adjOut.currentOutputCut(session)
	if !ok {
		return rpc.ErrTargetSessionRetired
	}
	if nowCut != currentCut {
		return errReplayCutMismatch
	}
	if peer.exportGeneration.Load() != exportGen {
		return errReplayPolicyChanged
	}
	if renewOwner.Done() != nil {
		if err := renewOwner.Current(); err != nil {
			return errReplaySourceRevoked
		}
	}
	destSession := session.initialReplay.Load()
	// A renewal restores a route the peer does not hold, so a refused one writes
	// nothing and stays pending, as a denied one does.
	if !denied && replayBodyTooLarge(candidate, len(session.writeBuf.Buffer())) {
		denied = peer.settleReplayRefusal(fam, &replayRouteRefused{cause: message.ErrAttributesTooLarge})
	}
	if denied {
		proof := replayDenialProof{
			SessionID: destSession, DestinationOwner: peer.sourceOwner,
			FamilyAFI: uint16(fam.AFI), FamilySAFI: uint8(fam.SAFI),
			KeyNLRIHex: hex.EncodeToString(canonKey), AddPath: addPath,
			DenialCut: nowCut, SourceKind: sourceKind, SourceOwner: sourceOwner,
			SourceConnID: sourceConnID, SourceReceipt: sourceReceipt,
			SourceMessageID: sourceMessageID, SourcePolicyEpoch: sourcePolicyEpoch,
			SourcePathID: sourcePathID, SourceAddPath: sourceAddPath,
			OriginReceipt: originReceipt, DirectSeq: directSeq, RecipeEpoch: recipeEpoch,
		}
		cert, mintErr := session.mintDenialReceiptLocked(proof)
		if mintErr != nil {
			return mintErr
		}
		slot, err := session.replayRegister.allocSlot(callerKey, callerOwner, ctrl.TxID)
		if err != nil {
			return err
		}
		digest := computeReplayDigest(
			destSession, peer.sourceOwner, ctrl.TxID, nowCut, exportGen,
			true, false, 0, fam, addPath, keyHash, [sha256.Size]byte{},
			sourceKind, sourceOwner, sourceConnID, sourceReceipt, sourceMessageID,
			originReceipt, directSeq, recipeEpoch, renewRevision,
		)
		*slot = replaySlotState{
			owner: callerOwner, ownerKey: callerKey, txID: ctrl.TxID,
			phase: rpc.ReplayPhaseCommitted, cut: nowCut, exportGeneration: exportGen,
			digest: digest, denialReceipt: cert, outcome: replaySlotOutcomeDenied,
			configuredKey: ctrl.ConfiguredKey,
		}
		output.ReplayResult = slot.toReplayResult(peer, session, false, nil)
		return nil
	}
	if len(candidate) == 0 {
		return errors.New("replay renew produced an empty wire candidate")
	}
	if replayBodyTooLarge(candidate, len(session.writeBuf.Buffer())) {
		return message.ErrAttributesTooLarge
	}
	slot, err := session.replayRegister.allocSlot(callerKey, callerOwner, ctrl.TxID)
	if err != nil {
		return err
	}
	candHash := sha256.Sum256(candidate)
	digest := computeReplayDigest(
		destSession, peer.sourceOwner, ctrl.TxID, nowCut, exportGen,
		false, true, 0, fam, addPath, keyHash, candHash,
		sourceKind, sourceOwner, sourceConnID, sourceReceipt, sourceMessageID,
		originReceipt, directSeq, recipeEpoch, renewRevision,
	)
	*slot = replaySlotState{
		owner: callerOwner, ownerKey: callerKey, txID: ctrl.TxID,
		phase: rpc.ReplayPhasePrepared, cut: nowCut, exportGeneration: exportGen, scopeGeneration: scopeGen,
		digest: digest, candidateHash: candHash, outcome: replaySlotOutcomeRestored,
		configuredKey: ctrl.ConfiguredKey, family: fam, addPath: addPath, pathID: pathID,
		keyNLRIHash: keyHash, sourceKind: sourceKind, sourceOwner: sourceOwner,
		sourceConnID: sourceConnID, sourceReceipt: sourceReceipt,
		sourceMessageID: sourceMessageID, sourcePolicyEpoch: sourcePolicyEpoch,
		sourcePathID: sourcePathID, sourceAddPath: sourceAddPath, originReceipt: originReceipt,
		directSeq: directSeq, recipeEpoch: recipeEpoch, forwardRail: forwardRail,
		receivedPeer: receivedPeer, receivedGen: receivedGen,
		renewOwner: renewOwner, renewRevision: renewRevision, staleLevel: ctrl.StaleLevel,
	}
	output.ReplayResult = slot.toReplayResult(peer, session, false, candidate)
	return nil
}

func (a *reactorAPIAdapter) recordReplayCancelled(
	ctx context.Context,
	peer *Peer,
	session *Session,
	callerKey string,
	callerOwner plugin.SelectedOwner,
	txID, currentCut uint64,
	output *rpc.UpdateRouteOutput,
) error {
	if err := session.acquireWriteContext(ctx, fwdWriteDeadline()); err != nil {
		return err
	}
	defer session.releaseWrites()
	if !session.replaySessionLive(peer) {
		return rpc.ErrTargetSessionRetired
	}
	if existing := session.replayRegister.findSlot(callerKey, callerOwner, txID); existing != nil {
		if existing.phase != rpc.ReplayPhasePrepared {
			output.ReplayResult = existing.toReplayResult(peer, session, false, nil)
			return nil
		}
		return errReplayTxConflict
	}
	if txID <= session.replayRegister.consumed(callerKey, callerOwner) {
		return errReplayTxStale
	}
	if session.replayRegister.hasUnresolvedOther(callerKey, callerOwner, txID) {
		return errReplayTxConflict
	}
	destSession := session.initialReplay.Load()
	if slot, err := session.replayRegister.allocSlot(callerKey, callerOwner, txID); err == nil {
		slot.markCancelled(destSession, peer.sourceOwner, currentCut)
		output.ReplayResult = slot.toReplayResult(peer, session, false, nil)
		return nil
	}
	output.ReplayResult = cancelledReplayResult(peer, session, txID, currentCut, "", false)
	return nil
}

func (a *reactorAPIAdapter) resolveExportOfferOwner(peer *Peer, excludedOwner string) (plugin.SelectedOwner, error) {
	if a.r.exportOfferOwnerSeam != nil {
		return a.r.exportOfferOwnerSeam(peer, excludedOwner)
	}
	snapshot := peer.selectedOwnerSnapshot()
	if snapshot == nil {
		return plugin.SelectedOwner{}, errors.New("current-export-offer: destination has no configured exporting owner")
	}
	if snapshot.err != nil {
		return plugin.SelectedOwner{}, errors.New("current-export-offer: destination has no configured exporting owner")
	}
	if !snapshot.owner.IsSet() {
		return plugin.SelectedOwner{}, errors.New("current-export-offer: destination has no configured exporting owner")
	}
	ownerName := snapshot.owner.Name()
	if excludedOwner != "" && ownerName == excludedOwner {
		return plugin.SelectedOwner{}, errors.New("current-export-offer: configured exporting owner is excluded")
	}
	if a.r.api == nil {
		return plugin.SelectedOwner{}, errors.New("current-export-offer: plugin server is unavailable")
	}
	owner, declared, err := a.r.api.CurrentExportOfferOwnerOf(ownerName)
	if err != nil {
		return plugin.SelectedOwner{}, err
	}
	if !declared {
		return plugin.SelectedOwner{}, fmt.Errorf("current-export-offer: exporting process %q did not declare current-export-offer", ownerName)
	}
	return owner, nil
}

// restoredSlotOrigin returns the origin that the slot of a restored route names,
// so that a later withdrawal by that origin finds its own route
// (fwdItem.sparesSlotOf). Zero leaves it to itemOriginSlot.
func restoredSlotOrigin(sourceKind uint8, defaultOriginate bool) originSlotKind {
	switch sourceKind {
	case replaySourceKindConfigured:
		if defaultOriginate {
			return originSlotDefault
		}
		return originSlotStatic
	case replaySourceKindDirectOrigin:
		return originSlotParticipant
	}
	return originSlotOther
}

func (a *reactorAPIAdapter) classifyLocalReplaySource(
	peer *Peer,
	session *Session,
	fam family.Family,
	keyNLRI []byte,
	pathID uint32,
	addPath bool,
	batch *bgptypes.NLRIBatch,
) (sourceKind uint8, originReceipt, directSeq, recipeEpoch uint64) {
	if batch.ReplayControl.ConfiguredKey {
		if recipe := peer.configuredRecipeForKey(session, fam, keyNLRI, addPath); recipe.update != nil {
			return replaySourceKindConfigured, 0, 0, recipe.epoch
		}
		return replaySourceKindConfigured, 0, 0, peer.configuredRecipeEpoch.Load()
	}
	if batch.OriginAdmissionID != 0 && a.r.originReceipts != nil {
		if err := a.r.originReceipts.isReceiptCurrent(batch.OriginAdmissionID, peer.sourceOwner, fam, keyNLRI, pathID, addPath); err == nil {
			return replaySourceKindOriginReceipt, batch.OriginAdmissionID, 0, 0
		}
	}
	if seq, ok := a.r.directOrigins.isContributionCurrent(peer, fam, keyNLRI, pathID, addPath, 0); ok {
		return replaySourceKindDirectOrigin, 0, seq, 0
	}
	if recipe := peer.configuredRecipeForKey(session, fam, keyNLRI, addPath); recipe.update != nil {
		return replaySourceKindConfigured, 0, 0, recipe.epoch
	}
	return replaySourceKindLocalOther, 0, 0, 0
}

func (a *reactorAPIAdapter) verifyReplaySourceLive(
	peer *Peer,
	session *Session,
	fam family.Family,
	keyNLRI []byte,
	pathID uint32,
	addPath bool,
	sourceKind uint8,
	sourceOwner, sourceConnID, sourceReceipt, sourcePolicyEpoch uint64,
	originReceipt, directSeq, recipeEpoch uint64,
	callerOwner plugin.SelectedOwner,
) (configuredRecipe, error) {
	switch sourceKind {
	case replaySourceKindConfigured:
		recipe := peer.configuredRecipeForKey(session, fam, keyNLRI, addPath)
		if recipe.update == nil {
			return recipe, errReplaySourceRevoked
		}
		if recipe.epoch != recipeEpoch {
			return recipe, errReplaySourceRevoked
		}
		return recipe, nil
	case replaySourceKindReceived:
		if err := sourceReceipts.verifyLiveSource(sourceReceipt, sourceOwner, sourceConnID, sourcePolicyEpoch, callerOwner); err != nil {
			return configuredRecipe{}, fmt.Errorf("%w: %w", errReplaySourceRevoked, err)
		}
		return configuredRecipe{}, nil
	case replaySourceKindOriginReceipt:
		if err := a.r.originReceipts.isReceiptCurrent(originReceipt, peer.sourceOwner, fam, keyNLRI, pathID, addPath); err != nil {
			return configuredRecipe{}, fmt.Errorf("%w: %w", errReplaySourceRevoked, err)
		}
		return configuredRecipe{}, nil
	case replaySourceKindDirectOrigin:
		if _, ok := a.r.directOrigins.isContributionCurrent(peer, fam, keyNLRI, pathID, addPath, directSeq); !ok {
			return configuredRecipe{}, errReplaySourceRevoked
		}
		return configuredRecipe{}, nil
	case replaySourceKindLocalOther:
		return configuredRecipe{}, nil
	default:
		return configuredRecipe{}, errReplaySourceRevoked
	}
}

func (a *reactorAPIAdapter) planForwardReplay(
	ctx context.Context,
	sel *selector.Selector,
	peer *Peer,
	session *Session,
	batch *bgptypes.NLRIBatch,
	sender plugin.Sender,
	callerOwner plugin.SelectedOwner,
	sourceReceipt, sourceOwner, sourceConnID, sourcePolicyEpoch, sourceMessageID uint64,
	sourcePathID uint32,
	sourceAddPath bool,
) (replayForwardPlan, error) {
	working := *batch
	if !working.ReplaySource.Named() && sourceOwner != 0 && sourceConnID != 0 {
		working.ReplaySource.Owner = sourceOwner
		working.ReplaySource.ConnectionID = sourceConnID
		working.ReplaySource.Message = sourceMessageID
		working.ReplaySource.Path = sourcePathID
		working.ReplaySource.AddPath = sourceAddPath
	}
	if working.SourcePolicyEpoch == 0 {
		working.SourcePolicyEpoch = sourcePolicyEpoch
	}
	receipt := sourceReceipt
	if receipt == 0 {
		if !working.ReplaySource.Named() {
			return replayForwardPlan{}, errRelayOriginalSource
		}
		var err error
		receipt, err = sourceReceipts.originalReceipt(working.ReplaySource.Owner, working.ReplaySource.ConnectionID)
		if err != nil {
			return replayForwardPlan{}, err
		}
	}
	if working.ReplaySource.Peer == "" && receipt != 0 && working.ReplaySource.Owner != 0 {
		if src := sourceReceipts.recoverySource(receipt, working.ReplaySource.Owner); src.ok {
			working.ReplaySource.Peer = src.strAdr
		}
	}
	metadata, err := replayPolicyMetadata(working.PrePolicyMeta)
	if err != nil {
		return replayForwardPlan{}, err
	}
	routes, err := replayStoredRoutes(&working, receipt)
	if err != nil {
		return replayForwardPlan{}, err
	}
	plan := replayForwardPlan{session: session}
	relay := relayReplay{heldReceipt: working.SentOwnerMessage, metadata: metadata, plan: &plan,
		refresh: refreshAllowance(batch.ReplayFilters)}
	bound := replayRetainedBoundRequest(ctx, peer, session, receipt, working.ReplaySource.Owner, callerOwner)
	if err := a.relayRoutesToPeersInInstance(ctx, peer.networkInstance(), sel, []*Peer{peer}, routes, sender, bound, relay); err != nil {
		if errors.Is(err, errAllDestinationsSuppressed) {
			plan.denied = true
			return plan, nil
		}
		return replayForwardPlan{}, err
	}
	return plan, nil
}

func (a *reactorAPIAdapter) planOriginatedReplay(
	peer *Peer,
	session *Session,
	batch *bgptypes.NLRIBatch,
	staleLevel uint8,
	forceJudgeAll, addPath bool,
) ([]byte, bool, uint64, error) {
	if staleLevel == 0 {
		staleLevel = batch.Stale
	}
	// Decide whether to evaluate over pre-policy input or sent view:
	// - Fresh (staleLevel == 0): always pre-policy input.
	// - Pending W (forceJudgeAll): always pre-policy input even at unchanged generation.
	// - Held S stale (staleLevel > 0, !forceJudgeAll): opted-only rail with
	//   unchanged policy uses sent view; no-opted-rail or whole-chain (judgeAll)
	//   uses pre-policy input.
	usePrePolicy := true
	if staleLevel > 0 && !forceJudgeAll {
		chain := staleChainFor(peer, batch.SentOwnerMessage)
		opted := a.r.readvertises(chain)
		if opted && !chain.judgeAll {
			usePrePolicy = false
		}
	}

	working := *batch
	hasRawMP := false
	if usePrePolicy {
		// Clear Stale on the working copy so replayInput* read PrePolicy fields
		// while staleLevel remains intact for evaluateOriginatedUpdatePlan.
		working.Stale = 0
		var mpErr error
		_, hasRawMP, mpErr = replayInputMPNextHop(&working)
		if mpErr != nil {
			return nil, false, 0, mpErr
		}
		working.NextHop = replayInputNextHop(&working)
		working.Wire = replayInputWire(&working)
	}

	nc := peer.negotiated.Load()
	if nc == nil {
		return nil, false, 0, rpc.ErrTargetSessionRetired
	}
	isIBGP := peer.IsIBGP()
	var nh netip.Addr
	if !hasRawMP {
		var nhErr error
		nh, nhErr = peer.resolveNextHop(session, working.NextHop, working.Family)
		if nhErr != nil && working.Family.NeedsNextHop() {
			return nil, false, 0, &replayRouteRefused{cause: nhErr}
		}
	}
	facts := announceFactsFor(peer, working.Family, nh, isIBGP, nc)
	facts.addPath = addPath

	attrHandle := getBuildBuf()
	nlriHandle := getBuildBuf()
	defer putBuildBuf(attrHandle)
	defer putBuildBuf(nlriHandle)

	upd, skippedPrepend, buildErr := a.buildBatchAnnounceOutcome(attrHandle.Buf, nlriHandle.Buf, working, facts)
	if skippedPrepend {
		peer.recordRefusal(prependSkipped, len(working.NLRIs), refusalDetail{})
	}
	if buildErr != nil {
		return nil, false, 0, &replayRouteRefused{cause: buildErr}
	}
	if upd == nil {
		return nil, false, 0, &replayRouteRefused{cause: errBuildRejected}
	}
	return a.evaluateOriginatedUpdatePlan(peer, session, upd, staleLevel, batch.SentOwnerMessage, forceJudgeAll, working.PrePolicyMeta,
		refreshAllowance(batch.ReplayFilters))
}

func (a *reactorAPIAdapter) evaluateOriginatedUpdatePlan(
	peer *Peer,
	session *Session,
	update *message.Update,
	staleLevel uint8,
	sentReceipt uint64,
	forceJudgeAll bool,
	prePolicyMeta map[string]any,
	allowance *filterAllowance,
) ([]byte, bool, uint64, error) {
	handle := getBuildBuf()
	defer putBuildBuf(handle)

	body, ok := updateBody(handle.Buf, update)
	if !ok {
		return nil, false, 0, &replayRouteRefused{cause: message.ErrAttributesTooLarge}
	}
	if len(body) == 0 {
		return nil, false, 0, &replayRouteRefused{cause: errBuildRejected}
	}
	body = bytes.Clone(body)

	// Stale rail evaluation when staleLevel > 0 and an opted-in chain exists.
	if staleLevel > 0 {
		chain := staleChainFor(peer, sentReceipt)
		chain.allowance = allowance
		if forceJudgeAll {
			chain.judgeAll = true
			chain.pendingRestore = true
		}
		if a.r.readvertises(chain) {
			facts, _ := peer.exportGateFacts()
			var meta map[string]any
			if chain.judgeAll && len(prePolicyMeta) != 0 {
				var metaErr error
				meta, metaErr = staleExportMetadata(prePolicyMeta, staleLevel, false)
				if metaErr != nil {
					return nil, false, 0, metaErr
				}
			} else {
				meta = map[string]any{metaStaleKey: staleLevel}
			}
			res, ran := a.r.runStaleChainWithMeta(chain, facts.filterInfo, body, meta)
			if ran {
				if res.outcome.Failed {
					return nil, false, 0, errors.New("stale export policy evaluation failed")
				}
				if res.outcome.Action != policychain.OutcomeAccept {
					return nil, true, chain.generation, nil
				}
				if res.failed {
					// The filter answered, and the edit it asked for does not build
					// (decideStaleReadvertiseWithMeta, staleBuildFailed).
					return nil, false, 0, &replayRouteRefused{cause: errStaleReadvertiseBuildFailed}
				}
				if res.modifiedPayload != nil {
					body = bytes.Clone(res.modifiedPayload)
				}
				shaped, err := shapeOriginatedReplayBody(session, body, res.modifiedPayload != nil)
				if err != nil {
					return nil, false, chain.generation, err
				}
				// A nil body is a next hop that is the peer's own address: the peer
				// is owed no version of the route, as on the ordinary branch below.
				return shaped, shaped == nil, chain.generation, nil
			}
		}
	}

	facts, pending := peer.exportGateFacts()
	exportGen := facts.exportGeneration
	suppress, failure, override, _ := a.r.exportFilterFromFactsDetailed(peer, facts, pending, body, allowance)
	switch failure {
	case exportGateUnanswered:
		return nil, false, 0, errors.New("export policy evaluation failed")
	case exportGateUnbuilt:
		return nil, false, 0, &replayRouteRefused{cause: errExportRewriteUnbuilt}
	case exportGateDecided: // The policy's own answer, below.
	}
	if suppress {
		return nil, true, exportGen, nil
	}
	overridden := false
	if override != nil {
		body = bytes.Clone(override)
		overridden = true
		if !bodyIsReachable(body) {
			return body, true, exportGen, nil
		}
	}
	shaped, err := shapeOriginatedReplayBody(session, body, overridden)
	if err != nil {
		return nil, false, 0, err
	}
	if shaped == nil {
		return nil, true, exportGen, nil
	}
	return shaped, false, exportGen, nil
}

// replayRouteRefused marks a replay plan that failed because of its one route:
// Ze could not build it for this peer, or it does not fit in a message. Every
// other failure of a plan is an error of the filter, the session or the stored
// record, and says nothing about whether the peer may keep the route.
type replayRouteRefused struct {
	cause error
}

func (e *replayRouteRefused) Error() string { return e.cause.Error() }

func (e *replayRouteRefused) Unwrap() error { return e.cause }

// settleReplayRefusal counts and logs err when it refused the one route of a
// replay, and reports whether it did. The caller then goes on as for a route
// export policy denied: the version the peer holds is withdrawn by the commit,
// and the refresh reaches the next route and its End-of-RIB marker.
//
// RFC 8654 Section 4: "if the NLRI was previously advertised to that peer, it
// must be withdrawn from service ([RFC4271], Section 9.1.3)."
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the
// entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
func (p *Peer) settleReplayRefusal(fam family.Family, err error) bool {
	var refused *replayRouteRefused
	if !errors.As(err, &refused) {
		return false
	}
	p.recordOriginRefusal(refused.cause, 1, routeBuildFailed)
	routesLogger().Warn("route not replayed: it could not be built for this peer or does not fit in a message",
		"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "error", refused.cause)
	return true
}

// replayBodyTooLarge reports whether body does not fit in one message of limit
// octets, the write buffer the session sized for what it negotiated.
func replayBodyTooLarge(body []byte, limit int) bool {
	return len(body)+message.HeaderLen > limit
}

func shapeOriginatedReplayBody(s *Session, body []byte, overridden bool) ([]byte, error) {
	nextHop := payloadNextHop(body)
	profile := attribute.MPNextHopProfile(attribute.AFI(nextHop.mpFamily.AFI), attribute.SAFI(nextHop.mpFamily.SAFI))
	err := message.ValidateMPNextHop(profile, int(nextHop.mpWireLen), nextHop.mp, nextHop.mpLL)
	extended := false
	if s.negotiated != nil {
		extended = s.negotiated.ExtendedNextHopAFI(capability.Family{
			AFI: nextHop.mpFamily.AFI, SAFI: nextHop.mpFamily.SAFI,
		}) == capability.AFIIPv6
	}
	if profile.ExtendedIPv6 && nextHop.mpIPv6 && !extended {
		err = message.ErrUnicastNextHopUnusable
	}
	if nextHop.linkLocalOnly() && (profile.IPv6Roles || profile.ExtendedIPv6) {
		if !attribute.LinkLocalOnlyNextHopPermitted(profile.ExtendedIPv6,
			s.negotiated != nil && s.negotiated.LinkLocalNextHop, extended) {
			err = message.ErrUnicastNextHopUnusable
		}
	}
	if err != nil {
		return nil, &replayRouteRefused{cause: err}
	}
	if nextHop.has(s.settings.Address) {
		return nil, nil
	}
	stripAIGP := aigpPresent(body) && (!s.settings.AIGPEnabled() || !s.aigpOriginAllowed(body))
	sections, parseErr := wire.ParseUpdateSections(body)
	if parseErr != nil {
		return nil, parseErr
	}
	attrs := sections.Attrs(body)
	if !stripAIGP && (!overridden || !message.MPAttributesTrail(attrs)) {
		return body, nil
	}
	upd := message.Update{
		WithdrawnRoutes: sections.Withdrawn(body),
		PathAttributes:  attrs,
		NLRI:            sections.NLRI(body),
	}
	if overridden && message.MPAttributesTrail(upd.PathAttributes) {
		ordered := make([]byte, len(upd.PathAttributes))
		message.WriteMPAttributesFirst(ordered, upd.PathAttributes)
		upd.PathAttributes = ordered
	}
	if stripAIGP {
		stripped := make([]byte, len(upd.PathAttributes))
		upd.PathAttributes = stripAIGPAttributes(stripped, upd.PathAttributes)
	}
	handle := getBuildBuf()
	defer putBuildBuf(handle)
	out, ok := updateBody(handle.Buf, &upd)
	if !ok {
		return nil, &replayRouteRefused{cause: message.ErrAttributesTooLarge}
	}
	return bytes.Clone(out), nil
}

func (a *reactorAPIAdapter) buildUpdateFromStoredOffer(peer *Peer, _ *Session, stored *rpc.StoredRoute, fam family.Family, addPath bool) (*message.Update, error) {
	rawNLRI, err := hex.DecodeString(stored.NLRIHex)
	if err != nil {
		return nil, errRelayHex
	}
	rawAttrs, err := hex.DecodeString(stored.AttrHex)
	if err != nil {
		return nil, errRelayHex
	}
	if addPath && stored.NLRIFraming == rpc.NLRIFramingPrefixOnly {
		prefixed := make([]byte, 4+len(rawNLRI))
		binary.BigEndian.PutUint32(prefixed[:4], stored.PathID)
		copy(prefixed[4:], rawNLRI)
		rawNLRI = prefixed
	}
	if fam == family.IPv4Unicast && stored.NextHopHex == "" {
		return &message.Update{PathAttributes: rawAttrs, NLRI: rawNLRI}, nil
	}
	rawNH, err := hex.DecodeString(stored.NextHopHex)
	if err != nil {
		return nil, errRelayHex
	}
	if fam == family.IPv4Unicast && len(rawNH) == 4 {
		return &message.Update{PathAttributes: rawAttrs, NLRI: rawNLRI}, nil
	}
	// Construct MP_REACH_NLRI attribute wrapping (fam, rawNH, rawNLRI) ahead of non-MP attrs.
	mpVal := make([]byte, 0, 5+len(rawNH)+len(rawNLRI))
	mpVal = append(mpVal, byte(fam.AFI>>8), byte(fam.AFI), byte(fam.SAFI), byte(len(rawNH)))
	mpVal = append(mpVal, rawNH...)
	mpVal = append(mpVal, 0)
	mpVal = append(mpVal, rawNLRI...)
	flags := attribute.FlagOptional
	var mpAttr []byte
	if len(mpVal) > 255 {
		flags |= attribute.FlagExtLength
		mpAttr = make([]byte, 4+len(mpVal))
		mpAttr[0], mpAttr[1] = byte(flags), byte(attribute.AttrMPReachNLRI)
		binary.BigEndian.PutUint16(mpAttr[2:4], uint16(len(mpVal))) //nolint:gosec // bounded UPDATE size
		copy(mpAttr[4:], mpVal)
	} else {
		mpAttr = make([]byte, 3+len(mpVal))
		mpAttr[0], mpAttr[1], mpAttr[2] = byte(flags), byte(attribute.AttrMPReachNLRI), byte(len(mpVal))
		copy(mpAttr[3:], mpVal)
	}
	combined := make([]byte, 0, len(mpAttr)+len(rawAttrs))
	combined = append(combined, mpAttr...)
	combined = append(combined, rawAttrs...)
	_ = peer
	return &message.Update{PathAttributes: combined}, nil
}

func synthesizeSingleKeyWithdrawal(fam family.Family, keyNLRI []byte, addPath bool) ([]byte, error) {
	if fam == family.IPv4Unicast {
		out := make([]byte, 4+len(keyNLRI))
		binary.BigEndian.PutUint16(out[0:2], uint16(len(keyNLRI))) //nolint:gosec // bounded key NLRI
		copy(out[2:2+len(keyNLRI)], keyNLRI)
		return out, nil
	}
	withdrawnNLRI := keyNLRI
	if writer := nlrisplit.GetWithdrawalWriter(fam); writer != nil {
		// RFC 8277 Section 2.4: labeled families replace the label stack with
		// the three-octet Compatibility field 0x800000 in MP_UNREACH_NLRI.
		dst := make([]byte, len(keyNLRI)+3)
		n, err := writer(dst, keyNLRI, addPath, false)
		if err != nil {
			n, err = writer(dst, keyNLRI, addPath, true)
			if err != nil {
				head := 0
				if addPath {
					if len(keyNLRI) < 4 {
						return nil, wire.ErrUpdateTruncated
					}
					head = 4
					copy(dst[:4], keyNLRI[:4])
				}
				kn, kErr := nlrisplit.WithdrawalNLRIFromKey(fam, keyNLRI[head:], dst[head:])
				if kErr != nil {
					return nil, kErr
				}
				n = head + kn
			}
		}
		withdrawnNLRI = dst[:n]
	}
	return message.BuildMPUnreachBody(uint16(fam.AFI), uint8(fam.SAFI), withdrawnNLRI), nil
}

func extractSingleKeyNLRI(body []byte, fam family.Family, _, withdraw bool) ([]byte, error) {
	sec, err := wire.ParseUpdateSections(body)
	if err != nil {
		return nil, err
	}
	if withdraw {
		if w := sec.Withdrawn(body); len(w) > 0 && fam == family.IPv4Unicast {
			return w, nil
		}
		_, _, val, found := attribute.AttrFind(sec.Attrs(body), attribute.AttrMPUnreachNLRI)
		if !found {
			return nil, wire.ErrUpdateTruncated
		}
		if len(val) < 3 {
			return nil, wire.ErrUpdateTruncated
		}
		mpFam, off, err := pathsLimitMP(val, false)
		if err != nil {
			return nil, errAdjOutProvenance
		}
		if mpFam != fam {
			return nil, errAdjOutProvenance
		}
		return val[off:], nil
	}
	if n := sec.NLRI(body); len(n) > 0 && fam == family.IPv4Unicast {
		return n, nil
	}
	_, _, val, found := attribute.AttrFind(sec.Attrs(body), attribute.AttrMPReachNLRI)
	if !found {
		return nil, wire.ErrUpdateTruncated
	}
	if len(val) < 5 {
		return nil, wire.ErrUpdateTruncated
	}
	mpFam, off, err := pathsLimitMP(val, true)
	if err != nil {
		return nil, errAdjOutProvenance
	}
	if mpFam != fam {
		return nil, errAdjOutProvenance
	}
	return val[off:], nil
}

func patchSingleKeyPathID(body []byte, fam family.Family, withdraw bool, pathID uint32) {
	sec, err := wire.ParseUpdateSections(body)
	if err != nil {
		return
	}
	if withdraw {
		if w := sec.Withdrawn(body); len(w) >= 4 && fam == family.IPv4Unicast {
			binary.BigEndian.PutUint32(w[:4], pathID)
			return
		}
		_, _, val, found := attribute.AttrFind(sec.Attrs(body), attribute.AttrMPUnreachNLRI)
		if !found {
			return
		}
		if len(val) < 7 {
			return
		}
		mpFam, off, err := pathsLimitMP(val, false)
		if err != nil {
			return
		}
		if mpFam != fam {
			return
		}
		if len(val[off:]) < 4 {
			return
		}
		binary.BigEndian.PutUint32(val[off:off+4], pathID)
		return
	}
	if n := sec.NLRI(body); len(n) >= 4 && fam == family.IPv4Unicast {
		binary.BigEndian.PutUint32(n[:4], pathID)
		return
	}
	_, _, val, found := attribute.AttrFind(sec.Attrs(body), attribute.AttrMPReachNLRI)
	if !found {
		return
	}
	if len(val) < 9 {
		return
	}
	mpFam, off, err := pathsLimitMP(val, true)
	if err != nil {
		return
	}
	if mpFam != fam {
		return
	}
	if len(val[off:]) < 4 {
		return
	}
	binary.BigEndian.PutUint32(val[off:off+4], pathID)
}
