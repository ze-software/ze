// Design: docs/research/l2tpv2-ze-integration.md -- confirmed CoA shaping changes
// Related: shaper.go -- serialized shaper state and backend application
// Related: doctor.go -- applyRate raises and clears a session's not-applied warning

package l2tpshaper

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/opererr"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

const rateCommand = "request l2tp shaper rate"

const rateTransactionLifetime = time.Minute

// rateAnswerTokenKey is the JSON key under which every transaction answer
// carries the owner token; it matches rateRequest.Token's tag.
const rateAnswerTokenKey = "token"

// rateRequest is the command's raw boundary value. Only prepare consumes the
// subscriber identity and the requested rate; every later operation consumes
// the peer-bound owner token. SubscriberID is the canonical subscriber ID that
// selects the shaped session; TunnelID and SessionID are diagnostic labels
// only, zero for a PPPoE session.
type rateRequest struct {
	SubscriberID string `json:"subscriber-id,omitempty"`
	Operation    string `json:"operation"`
	Token        string `json:"token,omitempty"`
	TunnelID     uint16 `json:"tunnel-id,omitempty"`
	SessionID    uint16 `json:"session-id,omitempty"`
	Interface    string `json:"interface,omitempty"`
	Mode         string `json:"mode,omitempty"`
	DownloadRate uint64 `json:"download-rate,omitempty"`
	UploadRate   uint64 `json:"upload-rate,omitempty"`
}

// rateChange holds a prepared change, a refused or applied write, or its
// terminal outcome. nil is the absent owner transaction.
type rateChange interface {
	transaction() *rateTransaction
	restoreRequired() bool
}

// rateTransaction holds a validated prepared change. Its zero is uninitialized
// and is never admitted into the owner's transaction slots.
// A shaper retains at most one pending transaction and one last outcome. The
// snapshot before is the complete input whose backend Apply last succeeded, or the
// limit the shaper owes a session that has none in the dataplane. Neither is a
// claim that arbitrary changes made outside the owner were read from the kernel.
type rateTransaction struct {
	request rateRequest
	token   string
	peer    netip.Addr
	target  traffic.UnitTarget
	before  traffic.InterfaceQoS
	after   traffic.InterfaceQoS
	expires time.Time
}

func (tx *rateTransaction) transaction() *rateTransaction { return tx }
func (*rateTransaction) restoreRequired() bool            { return false }

// rateAttemptedChange is a change whose apply the backend refused. applyRate restores
// it at once, so it is never the pending one.
type rateAttemptedChange struct{ *rateTransaction }

func (*rateAttemptedChange) restoreRequired() bool { return true }

type rateAppliedChange struct{ *rateTransaction }

func (*rateAppliedChange) restoreRequired() bool { return true }

type rateRolledBackChange struct{ *rateTransaction }

func (*rateRolledBackChange) restoreRequired() bool { return false }

type rateCommittedChange struct{ *rateTransaction }

func (*rateCommittedChange) restoreRequired() bool { return true }

func (s *shaperPlugin) executeRate(args []string, peer string) (any, error) {
	data, err := s.rateOperation(args, peer)
	if err != nil {
		fix, cause := sessionFailure(err, "show l2tp shaper")
		return nil, opererr.Wrap(cause, "Subscriber rate change failed", "The requested change was not confirmed by the traffic backend", fix)
	}
	return data, nil
}

// rateOperation serializes commands with all other shaper writes. The caller
// MUST retain a prepare token until commit or a successful rollback; those
// operations MUST name the same source peer that prepared the change.
// RFC 5176 Section 2.3: "State changes resulting from a CoA-Request MUST be
// atomic: if the CoA-Request is successful for all matching sessions, the NAS
// MUST send a CoA-ACK in reply, and all requested authorization changes MUST be
// made."
func (s *shaperPlugin) rateOperation(args []string, peer string) (any, error) {
	if len(args) != 2 {
		return nil, errors.New("rate transaction requires the transaction keyword and one JSON value")
	}
	if args[0] != "transaction" {
		return nil, errors.New("rate transaction requires the transaction keyword")
	}
	if len(args[1]) > 8192 {
		return nil, errors.New("rate transaction exceeds 8192 bytes")
	}
	if peer == "" {
		return nil, errors.New("rate transaction has no authenticated source peer")
	}
	source, err := netip.ParseAddr(peer)
	if err != nil {
		return nil, fmt.Errorf("invalid authorization source address: %w", err)
	}
	var request rateRequest
	decoder := json.NewDecoder(strings.NewReader(args[1]))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("rate transaction must contain exactly one JSON object")
	}
	if request.Operation == "prepare" {
		if request.Token != "" {
			return nil, errors.New("prepare must not carry an existing transaction token")
		}
	} else {
		followup := rateRequest{Operation: request.Operation, Token: request.Token}
		if request != followup {
			return nil, errors.New("only prepare may carry subscriber identity and rates")
		}
	}
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	operations := map[string]func(rateRequest, netip.Addr) (any, error){
		"prepare":  s.prepareRate,
		"apply":    s.applyRate,
		"rollback": s.rollbackRate,
		"commit":   s.commitRate,
	}
	operation, found := operations[request.Operation]
	if !found {
		return nil, fmt.Errorf("unknown rate transaction operation %q", request.Operation)
	}
	if s.ratePending != nil {
		if !s.rateTime().Before(s.ratePending.transaction().expires) {
			if _, err := s.restoreRate(s.ratePending); err != nil {
				return nil, fmt.Errorf("recover expired rate transaction: %w", err)
			}
		}
	}
	return operation(request, source.Unmap())
}

// rateTime selects the owner's private clock. Its nil clock is the production
// system clock; a test may supply a deterministic clock without worker timers.
func (s *shaperPlugin) rateTime() time.Time {
	if s.rateNow != nil {
		return s.rateNow()
	}
	return time.Now()
}

func (s *shaperPlugin) prepareRate(request rateRequest, peer netip.Addr) (any, error) {
	if s.ratePending != nil {
		tx := s.ratePending.transaction()
		if tx.peer == peer && tx.request == request {
			return map[string]string{rateAnswerTokenKey: tx.token}, nil
		}
		return nil, errors.New("another subscriber rate transaction is pending")
	}
	if traffic.GetBackend() == nil {
		return nil, errNoTrafficBackendLoadedConfigureTraffic
	}
	if err := subscriber.RequireID(logger(), request.SubscriberID); err != nil {
		return nil, err
	}
	// RFC 5176 Section 2.3: "If one or more authorization changes specified in
	// a CoA-Request cannot be carried out, the NAS MUST send a CoA-NAK." A
	// session the shaper does not know has no state to change or to restore.
	value, found := s.sessions.Load(request.SubscriberID)
	if !found {
		return nil, fmt.Errorf("subscriber %q has no shaping state", request.SubscriberID)
	}
	state, valid := value.(sessionState)
	if !valid {
		return nil, errors.New("subscriber shaping state is unavailable")
	}
	if state.iface != request.Interface {
		return nil, errors.New("subscriber identity does not own the requested shaping interface")
	}
	// A session whose limit the backend does not hold can still get a new one. Its
	// rollback then applies the limit the shaper owes it.
	before, held := s.heldQoS(request.SubscriberID)
	if !held {
		mode := state.mode
		if !mode.Valid() {
			mode = coreshaper.ModeTBF
		}
		owed, err := subscriberQoS(state.iface, mode, state.downloadRate, state.uploadRate)
		if err != nil {
			return nil, err
		}
		before = owed
	}
	mode := modeOfQoS(before, state.mode)
	if request.Mode != "" {
		parsedMode, ok := coreshaper.ParseMode(request.Mode)
		if !ok {
			return nil, fmt.Errorf("subscriber shaper mode %q is unsupported", request.Mode)
		}
		mode = parsedMode
	}
	download := request.DownloadRate
	if download == 0 {
		download = qosDownloadRate(before)
	}
	if download == 0 {
		download = state.downloadRate
	}
	upload := request.UploadRate
	if upload == 0 {
		upload = before.Ingress.RateBps
	}
	if upload == 0 {
		upload = state.uploadRate
	}
	if download == 0 {
		if upload == 0 {
			return nil, errors.New("subscriber download or upload rate must be positive")
		}
	}
	if download > 0 {
		if err := traffic.ValidateRate(download); err != nil {
			return nil, err
		}
		if download%8 != 0 {
			return nil, errors.New("subscriber download rate must be a whole number of bytes per second")
		}
	}
	if upload > 0 {
		if err := traffic.ValidateRate(upload); err != nil {
			return nil, err
		}
		if upload%8 != 0 {
			return nil, errors.New("subscriber upload rate must be a whole number of bytes per second")
		}
	}
	after, err := subscriberQoS(request.Interface, mode, download, upload)
	if err != nil {
		return nil, err
	}
	before.Qdisc.Classes = slices.Clone(before.Qdisc.Classes)
	tx := &rateTransaction{request: request, token: rand.Text(), peer: peer, target: state.unitTarget(), before: before, after: after,
		expires: s.rateTime().Add(rateTransactionLifetime)}
	s.ratePending = tx
	return map[string]string{rateAnswerTokenKey: tx.token}, nil
}

func (s *shaperPlugin) rateToken(request rateRequest, peer netip.Addr) (rateChange, error) {
	transactions := []rateChange{s.ratePending}
	if s.ratePending == nil {
		transactions = append(transactions, s.rateLast)
	}
	for _, change := range transactions {
		if change == nil {
			continue
		}
		tx := change.transaction()
		if tx.token == request.Token && tx.peer == peer {
			return change, nil
		}
	}
	return nil, errors.New("rate transaction token does not belong to this source peer")
}

func (s *shaperPlugin) applyRate(request rateRequest, peer netip.Addr) (any, error) {
	change, err := s.rateToken(request, peer)
	if err != nil {
		return nil, err
	}
	tx := change.transaction()
	if _, applied := change.(*rateAppliedChange); applied {
		return map[string]string{rateAnswerTokenKey: tx.token}, nil
	}
	if _, prepared := change.(*rateTransaction); !prepared {
		return nil, errors.New("rate transaction is no longer prepared")
	}
	if err := s.programQoS(tx.request.SubscriberID, tx.target, tx.after); err != nil {
		// The refused apply can have changed one direction, or removed both limits.
		if _, restoreErr := s.restoreRate(&rateAttemptedChange{tx}); restoreErr != nil {
			err = fmt.Errorf("%w; %w", err, restoreErr)
			reportNotApplied(tx.request.SubscriberID, tx.after.Interface, notAppliedAtRate, notAppliedOwedWhy, err)
		}
		return nil, err
	}
	s.publishRate(tx, tx.after)
	// The session now runs at the rate the CoA asked for, which settles an
	// earlier refused apply of it. A restore of a rate that was in force does
	// not (restoreRate): that rate is not the one a refused change owed.
	clearNotApplied(tx.request.SubscriberID)
	s.ratePending = &rateAppliedChange{tx}
	return map[string]string{rateAnswerTokenKey: tx.token}, nil
}

func (s *shaperPlugin) rollbackRate(request rateRequest, peer netip.Addr) (any, error) {
	change, err := s.rateToken(request, peer)
	if err != nil {
		return nil, err
	}
	if _, restored := change.(*rateRolledBackChange); restored {
		return map[string]string{rateAnswerTokenKey: change.transaction().token}, nil
	}
	return s.restoreRate(change)
}

// restoreRate puts back the limit from before change. When the backend refuses that
// and holds the changed limit, the change stays, so that a later operation tries
// again. Any other change ends, and its session is owed the limit from before.
func (s *shaperPlugin) restoreRate(change rateChange) (any, error) {
	tx := change.transaction()
	if change.restoreRequired() {
		_, held := s.heldQoS(tx.request.SubscriberID)
		if err := s.programQoS(tx.request.SubscriberID, tx.target, tx.before); err != nil {
			// The backend refused the new limit, and can have removed the earlier one.
			if _, attempted := change.(*rateAttemptedChange); attempted {
				held = false
			}
			// With no limit in the backend, a retry has none to replace. The slot MUST
			// NOT stay taken, because that refuses the change of every other subscriber.
			if !held {
				delete(s.confirmed, tx.request.SubscriberID)
				s.publishRate(tx, tx.before)
				s.rateLast, s.ratePending = &rateRolledBackChange{tx}, nil
			}
			return nil, fmt.Errorf("restore previous subscriber shaping: %w", err)
		}
		s.publishRate(tx, tx.before)
		if !held {
			clearNotApplied(tx.request.SubscriberID)
		}
	}
	s.rateLast, s.ratePending = &rateRolledBackChange{tx}, nil
	return map[string]string{rateAnswerTokenKey: tx.token}, nil
}

func (s *shaperPlugin) commitRate(request rateRequest, peer netip.Addr) (any, error) {
	change, err := s.rateToken(request, peer)
	if err != nil {
		return nil, err
	}
	tx := change.transaction()
	if _, committed := change.(*rateCommittedChange); committed {
		return map[string]string{rateAnswerTokenKey: tx.token}, nil
	}
	if _, applied := change.(*rateAppliedChange); !applied {
		return nil, errors.New("rate transaction has not been applied")
	}
	// Traffic control can have loaded a backend since the apply. That backend can have
	// refused the new rate, or not have been asked yet (applyOwnedRate).
	// RFC 5176 Section 2.3: "If one or more authorization changes specified in a
	// CoA-Request cannot be carried out, the NAS MUST send a CoA-NAK."
	if _, held := s.heldQoS(tx.request.SubscriberID); !held {
		return nil, errors.New("traffic control changed its backend, which does not hold the new rate")
	}
	s.rateLast, s.ratePending = &rateCommittedChange{tx}, nil
	return map[string]string{rateAnswerTokenKey: tx.token}, nil
}

func (s *shaperPlugin) publishRate(tx *rateTransaction, qos traffic.InterfaceQoS) {
	value, found := s.sessions.Load(tx.request.SubscriberID)
	if !found {
		return
	}
	state, valid := value.(sessionState)
	if !valid {
		return
	}
	state.mode = modeOfQoS(qos, state.mode)
	state.downloadRate = qosDownloadRate(qos)
	state.uploadRate = qos.Ingress.RateBps
	state.appliedAt = time.Now()
	s.sessions.Store(tx.request.SubscriberID, state)
}

func qosDownloadRate(qos traffic.InterfaceQoS) uint64 {
	if qos.Egress.Set() {
		return qos.Egress.RateBps
	}
	if qos.Qdisc.Type == traffic.QdiscTBF {
		return qos.Qdisc.RateBps
	}
	if qos.Qdisc.Type == traffic.QdiscHTB && len(qos.Qdisc.Classes) == 1 {
		return qos.Qdisc.Classes[0].Rate
	}
	return 0
}

func modeOfQoS(qos traffic.InterfaceQoS, fallback coreshaper.Mode) coreshaper.Mode {
	if qos.Egress.Set() {
		return coreshaper.ModePolicer
	}
	if qos.Qdisc.Type == traffic.QdiscHTB {
		return coreshaper.ModeHTB
	}
	if qos.Qdisc.Type == traffic.QdiscTBF {
		return coreshaper.ModeTBF
	}
	if fallback.Valid() {
		return fallback
	}
	return coreshaper.ModeTBF
}

// invalidateRateSession prevents a late coordinator reply from restoring a
// departed subscriber's shaping even if another session reuses the same pppN
// interface name. Callers MUST hold mutationMu across the session lifetime transition.
func (s *shaperPlugin) invalidateRateSession(subscriberID string) {
	if s.ratePending != nil && s.ratePending.transaction().request.SubscriberID == subscriberID {
		s.ratePending = nil
	}
	if s.rateLast != nil && s.rateLast.transaction().request.SubscriberID == subscriberID {
		s.rateLast = nil
	}
}
