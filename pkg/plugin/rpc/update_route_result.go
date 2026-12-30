// Design: docs/architecture/api/process-protocol.md -- origin admission results.
// Related: types.go -- UpdateRouteOutput; selected.go -- separate final receipts.
package rpc

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
)

// RouteAdmissionOutcome is an engine's admission answer, never output authority.
// Zero and unknown values are invalid on both transports.
type RouteAdmissionOutcome uint8

const (
	RouteAdmissionUnspecified RouteAdmissionOutcome = iota
	RouteAdmissionRetained
	RouteAdmissionRefused
	RouteAdmissionFailed
)

// RouteAdmissionDisposition describes the election/export answer, not a socket
// write. Zero is valid only for a refused or failed admission.
type RouteAdmissionDisposition uint8

const (
	RouteAdmissionDispositionUnspecified RouteAdmissionDisposition = iota
	RouteAdmissionSelected
	RouteAdmissionSuppressedSelection
	RouteAdmissionSuppressedExport
)

// UpdateRouteFailureCause classifies an update-route Failure the caller can act
// on without reading its text. Zero says nothing about delivery: the failure
// stays an unknown outcome to every caller that tracks one.
type UpdateRouteFailureCause uint8

const (
	UpdateRouteFailureUnspecified UpdateRouteFailureCause = iota
	// UpdateRouteFailureTargetRetired is set only on a request bound to one
	// destination session (DestinationSession), when the engine refused the
	// work because that session had retired. Nothing of it reached the session,
	// and the session's Adj-RIB-Out ended with it: a definite non-delivery.
	UpdateRouteFailureTargetRetired
	// UpdateRouteFailureEndOfRIBNotSent is set only on a request bound to one
	// destination session, when the engine refused a BoRR because the
	// End-of-RIB of that family has not been sent on that session. The session
	// lives and nothing was sent: the caller asks again later.
	UpdateRouteFailureEndOfRIBNotSent
	// UpdateRouteFailureFilterUnanswered is set only on a request bound to one
	// destination session, when an export filter whose on-error is reject gave no
	// answer about its routes. They were neither sent nor withdrawn, so the peer
	// keeps the version it holds. The failure text names the filter.
	UpdateRouteFailureFilterUnanswered
	// UpdateRouteFailureUnsettled is set only on a request bound to one
	// destination session, when it offered a held route again and the engine left
	// it alone: an election owes the route, or a newer write overtook it. The
	// route can be offered again. A request with several routes is answered as a
	// whole: some of them may have been sent, and the counts do not say which.
	UpdateRouteFailureUnsettled
	// UpdateRouteFailureSourceEnded is set only on a request bound to one
	// destination session, when it offered a received route whose source can no
	// longer send it: the source session ended with nobody retaining it, or its
	// import policy changed. The RIB replaces or removes the route. It speaks for
	// a request with several routes as UpdateRouteFailureUnsettled does.
	UpdateRouteFailureSourceEnded
)

// ReplayPhase is the lifecycle phase of one session-bound replay transaction.
// Zero is unspecified and refused on both transports.
type ReplayPhase uint8

const (
	ReplayPhaseUnspecified ReplayPhase = iota
	ReplayPhasePrepared
	ReplayPhaseCommitted
	ReplayPhaseCancelled
)

const (
	replayPhaseTokenPrepared  = "prepared"
	replayPhaseTokenCommitted = "committed"
	//nolint:misspell // wire enum token matches spec and ze-plugin-engine.yang
	replayPhaseTokenCancelled = "cancelled"
	replayDigestMaxLen        = 128
	replayDenialReceiptMaxLen = 1024
)

// ReplayResult carries self-contained replay transaction phase and settlement
// facts for one session-bound update-route control. Ownership of Candidate
// passes to the caller; no borrowed pointer crosses the process boundary.
type ReplayResult struct {
	Phase              ReplayPhase `json:"phase"`
	TxID               uint64      `json:"tx-id"`
	Destination        string      `json:"destination"`
	DestinationSession uint64      `json:"destination-session"`
	Cut                uint64      `json:"cut"`
	Digest             string      `json:"digest"`
	Candidate          []byte      `json:"candidate,omitempty"`
	FinalMessageID     uint64      `json:"final-message-id,omitempty"`
	DenialReceipt      string      `json:"denial-receipt,omitempty"`
	Denied             bool        `json:"denied,omitempty"`
	Restored           bool        `json:"restored,omitempty"`
	// StatusOnly marks a settlement-register probe answer (status, cancel, or ack)
	// where the writer holds no candidate wire bytes; prepared status probes MUST
	// omit Candidate while offer-prepared answers MUST carry it.
	StatusOnly bool `json:"status-only,omitempty"`
	// LeftToElection says why a canceled transaction wrote nothing: an election
	// decides what the destination gets for the route. The route is settled, and
	// the caller MUST NOT offer it again. Only an offer that permitted it gets this
	// answer.
	LeftToElection bool `json:"left-to-election,omitempty"`
}

// String returns the wire spelling of phase for diagnostics. Code MUST compare
// the typed ReplayPhase value, never this string.
func (phase ReplayPhase) String() string {
	switch phase {
	case ReplayPhasePrepared:
		return replayPhaseTokenPrepared
	case ReplayPhaseCommitted:
		return replayPhaseTokenCommitted
	case ReplayPhaseCancelled:
		return replayPhaseTokenCancelled
	case ReplayPhaseUnspecified:
		return ""
	default:
		// Open wire enum: unknown values have no valid wire spelling.
		return ""
	}
}

// MarshalText encodes a known replay phase and refuses unspecified or unknown values.
func (phase ReplayPhase) MarshalText() ([]byte, error) {
	switch phase {
	case ReplayPhasePrepared:
		return []byte(replayPhaseTokenPrepared), nil
	case ReplayPhaseCommitted:
		return []byte(replayPhaseTokenCommitted), nil
	case ReplayPhaseCancelled:
		return []byte(replayPhaseTokenCancelled), nil
	case ReplayPhaseUnspecified:
		return nil, errors.New("update-route replay-result phase is unspecified")
	default:
		// Open wire enum: refuse unknown numeric values rather than emitting garbage.
		return nil, fmt.Errorf("update-route replay-result phase %d is unknown", phase)
	}
}

// UnmarshalText decodes a replay phase wire token and refuses unknown tokens.
func (phase *ReplayPhase) UnmarshalText(text []byte) error {
	switch string(text) {
	case replayPhaseTokenPrepared:
		*phase = ReplayPhasePrepared
	case replayPhaseTokenCommitted:
		*phase = ReplayPhaseCommitted
	case replayPhaseTokenCancelled:
		*phase = ReplayPhaseCancelled
	default:
		return fmt.Errorf("update-route replay-result phase %q is unknown", text)
	}
	return nil
}

// Validate checks a raw replay-result value before a caller reads its phase.
func (result *ReplayResult) Validate() error {
	if result == nil {
		return errors.New("update-route replay-result is missing")
	}
	if result.TxID == 0 {
		return errors.New("update-route replay-result tx-id is zero")
	}
	if _, err := netip.ParseAddr(result.Destination); err != nil {
		return fmt.Errorf("update-route replay-result destination: %w", err)
	}
	if result.DestinationSession == 0 {
		return errors.New("update-route replay-result destination-session is zero")
	}
	if err := validateReplayDigest(result.Digest); err != nil {
		return err
	}
	if result.Denied {
		if result.Restored {
			return errors.New("update-route replay-result cannot be both denied and restored")
		}
	}
	if result.LeftToElection && result.Phase != ReplayPhaseCancelled {
		return errors.New("update-route replay-result left to an election is not canceled")
	}
	if len(result.DenialReceipt) > replayDenialReceiptMaxLen {
		return errors.New("update-route replay-result denial-receipt exceeds maximum length")
	}
	if err := result.validatePhase(); err != nil {
		return err
	}
	if len(result.Candidate) > MaxMessageSize {
		return errors.New("update-route replay-result exceeds the frame limit")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if idPrefixMax+len("ok ")+len(encoded) > MaxMessageSize {
		return errors.New("update-route replay-result exceeds the frame limit")
	}
	return nil
}

func (result *ReplayResult) validatePhase() error {
	// Open wire enum: unknown engine/plugin values fail closed.
	switch result.Phase {
	case ReplayPhasePrepared:
		if result.StatusOnly {
			if len(result.Candidate) != 0 {
				return errors.New("update-route status-only prepared replay-result carries candidate bytes")
			}
		} else {
			if len(result.Candidate) == 0 {
				return errors.New("update-route prepared replay-result candidate is missing")
			}
		}
		if result.FinalMessageID != 0 {
			return errors.New("update-route prepared replay-result carries a final-message-id")
		}
		if result.DenialReceipt != "" {
			return errors.New("update-route prepared replay-result carries a denial-receipt")
		}
		return nil
	case ReplayPhaseCommitted:
		if len(result.Candidate) != 0 {
			return errors.New("update-route committed replay-result carries candidate bytes")
		}
		if result.Denied {
			if result.DenialReceipt == "" {
				return errors.New("update-route committed denial replay-result is missing denial-receipt")
			}
			return nil
		}
		if result.DenialReceipt != "" {
			return errors.New("update-route committed non-denial replay-result carries a denial-receipt")
		}
		if result.FinalMessageID == 0 {
			return errors.New("update-route committed replay-result is missing final-message-id")
		}
		return nil
	case ReplayPhaseCancelled:
		if len(result.Candidate) != 0 {
			return errors.New("update-route canceled replay-result carries candidate bytes")
		}
		if result.FinalMessageID != 0 {
			return errors.New("update-route canceled replay-result carries a final-message-id")
		}
		if result.DenialReceipt != "" {
			return errors.New("update-route canceled replay-result carries a denial-receipt")
		}
		if result.Denied {
			return errors.New("update-route canceled replay-result carries a denied outcome")
		}
		if result.Restored {
			return errors.New("update-route canceled replay-result carries a restored outcome")
		}
		return nil
	case ReplayPhaseUnspecified:
		return errors.New("update-route replay-result phase is unspecified")
	default:
		return errors.New("update-route replay-result phase is unknown")
	}
}

func validateReplayDigest(digest string) error {
	if digest == "" {
		return errors.New("update-route replay-result digest is missing")
	}
	if len(digest) > replayDigestMaxLen {
		return errors.New("update-route replay-result digest exceeds maximum length")
	}
	if len(digest)%2 != 0 {
		return errors.New("update-route replay-result digest must be even-length hex")
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return fmt.Errorf("update-route replay-result digest: %w", err)
	}
	return nil
}

// ErrTargetSessionRetired is the engine's refusal of outbound work whose
// destination session retired. It is declared once here, so the reactor that
// refuses, the engine op that classifies the refusal, and a plugin on either
// transport that reads it name the same value. Test it with errors.Is.
var ErrTargetSessionRetired = errors.New("outbound work belongs to a retired session")

// targetRetiredFailure keeps the engine's whole failure text while answering
// errors.Is(err, ErrTargetSessionRetired), on the framed and direct transports.
type targetRetiredFailure struct{ reason string }

func (failure *targetRetiredFailure) Error() string { return failure.reason }
func (failure *targetRetiredFailure) Unwrap() error { return ErrTargetSessionRetired }

// ErrEndOfRIBNotSent is the engine's refusal of a BoRR that comes before the
// End-of-RIB of its family on that session. The refresh is owed and can be
// answered later, so this names neither an ended session nor a marker the peer
// is not owed. Test it with errors.Is.
//
// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
var ErrEndOfRIBNotSent = errors.New("bgp: cannot send BoRR because EOR has not reached this session's wire for this family when Graceful Restart is supported")

// endOfRIBNotSentFailure keeps the engine's whole failure text while answering
// errors.Is(err, ErrEndOfRIBNotSent), on the framed and direct transports.
type endOfRIBNotSentFailure struct{ reason string }

func (failure *endOfRIBNotSentFailure) Error() string { return failure.reason }
func (failure *endOfRIBNotSentFailure) Unwrap() error { return ErrEndOfRIBNotSent }

// ErrExportFilterUnanswered is the engine's report that an export filter gave no
// answer about the routes of a request, and that its on-error is reject. Nothing
// decided about those routes, so they were neither sent nor withdrawn. A filter
// that answered with a rejection never gives it. Test it with errors.Is.
var ErrExportFilterUnanswered = errors.New("an export filter did not answer")

// filterUnansweredFailure keeps the engine's whole failure text, which names the
// filter, while answering errors.Is(err, ErrExportFilterUnanswered), on the
// framed and direct transports.
type filterUnansweredFailure struct{ reason string }

func (failure *filterUnansweredFailure) Error() string { return failure.reason }
func (failure *filterUnansweredFailure) Unwrap() error { return ErrExportFilterUnanswered }

// ErrRouteUnsettled is the engine's report that it left a held route alone when it
// was offered again: an election owes the route, or a newer write overtook it. The
// offer can be repeated. Test it with errors.Is.
var ErrRouteUnsettled = errors.New("an election owes the route, or a newer write overtook it")

// ErrRouteSourceEnded is the engine's report that the source of an offered route
// can no longer send it. The RIB replaces or removes that route. Provenance that
// is malformed never gives it. Test it with errors.Is.
var ErrRouteSourceEnded = errors.New("the source of the route can no longer send it")

// routeUnsettledFailure keeps the engine's whole failure text while answering
// errors.Is(err, ErrRouteUnsettled), on the framed and direct transports.
type routeUnsettledFailure struct{ reason string }

func (failure *routeUnsettledFailure) Error() string { return failure.reason }
func (failure *routeUnsettledFailure) Unwrap() error { return ErrRouteUnsettled }

// routeSourceEndedFailure keeps the engine's whole failure text while answering
// errors.Is(err, ErrRouteSourceEnded), on the framed and direct transports.
type routeSourceEndedFailure struct{ reason string }

func (failure *routeSourceEndedFailure) Error() string { return failure.reason }
func (failure *routeSourceEndedFailure) Unwrap() error { return ErrRouteSourceEnded }

// RouteAdmission is raw result input at the SDK boundary. One value describes
// one native key in one concrete authorized Peer scope. Generation identifies
// the retained contribution; it is not an OriginReceipt or a writer revision.
// No field in this result grants permission to select or export a route.
type RouteAdmission struct {
	Family      string                    `json:"family"`
	KeyNLRI     []byte                    `json:"key-nlri"`
	Destination string                    `json:"destination"`
	PeerOwner   uint64                    `json:"peer-owner"`
	Generation  uint64                    `json:"generation"`
	Outcome     RouteAdmissionOutcome     `json:"outcome"`
	Disposition RouteAdmissionDisposition `json:"disposition"`
	Reason      string                    `json:"reason,omitempty"`
}

// Validate checks a raw receipt before a consumer uses its admission facts.
func (admission *RouteAdmission) Validate() error {
	if admission == nil {
		return errors.New("update-route admission is missing")
	}
	if admission.Family == "" {
		return errors.New("update-route admission family is missing")
	}
	if len(admission.KeyNLRI) == 0 {
		return errors.New("update-route admission native key is missing")
	}
	if _, err := netip.ParseAddr(admission.Destination); err != nil {
		return fmt.Errorf("update-route admission destination: %w", err)
	}
	if admission.PeerOwner == 0 {
		return errors.New("update-route admission Peer scope is missing")
	}
	// Open wire enum: unknown plugin/engine values fail closed.
	switch admission.Outcome {
	case RouteAdmissionRetained:
		if admission.Generation == 0 {
			return errors.New("update-route retained admission generation is missing")
		}
		return admission.validateDisposition()
	case RouteAdmissionRefused, RouteAdmissionFailed:
		if admission.Generation != 0 {
			return errors.New("update-route unsuccessful admission carries a retained generation")
		}
		if admission.Disposition != RouteAdmissionDispositionUnspecified {
			return errors.New("update-route unsuccessful admission carries a selection disposition")
		}
		if admission.Reason == "" {
			return errors.New("update-route unsuccessful admission reason is missing")
		}
		return nil
	case RouteAdmissionUnspecified:
		return errors.New("update-route admission outcome is unspecified")
	default:
		return errors.New("update-route admission outcome is unknown")
	}
}

func (admission *RouteAdmission) validateDisposition() error {
	// Open wire enum: an unknown disposition cannot imply retained success.
	switch admission.Disposition {
	case RouteAdmissionSelected, RouteAdmissionSuppressedSelection, RouteAdmissionSuppressedExport:
		return nil
	case RouteAdmissionDispositionUnspecified:
		return errors.New("update-route retained admission disposition is unspecified")
	default:
		return errors.New("update-route retained admission disposition is unknown")
	}
}

// Validate checks result shape. An explicit count-only result remains valid for
// direct origination and control commands; it never establishes admission.
// A nil whole result is missing, unlike an explicit result with zero counts.
func (output *UpdateRouteOutput) Validate() error {
	if output == nil {
		return errors.New("update-route result is missing")
	}
	if err := output.validateFailureCause(); err != nil {
		return err
	}
	for i := range output.Admissions {
		if err := output.Admissions[i].Validate(); err != nil {
			return fmt.Errorf("update-route admission %d: %w", i, err)
		}
	}
	if output.ReplayResult != nil {
		if err := output.ReplayResult.Validate(); err != nil {
			return err
		}
	}
	// The typed adapter cannot accept a result the framed adapter cannot carry.
	// Ordinary count-only direct/control answers keep their allocation-free check.
	if len(output.Admissions) == 0 {
		if len(output.Warnings) == 0 {
			if output.Failure == "" {
				if output.ReplayResult == nil {
					return nil
				}
			}
		}
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return err
	}
	if idPrefixMax+len("ok ")+len(encoded) > MaxMessageSize {
		return errors.New("update-route result exceeds the frame limit; split the route command or authorized scope")
	}
	return nil
}

// validateFailureCause refuses a cause no Failure carries, a cause this SDK
// does not know, and every known cause beside a replay-result: the settlement
// register ended with a retired Session, a refused BoRR is no transaction, a route
// no filter judged was never prepared, and an offer or a commit that left the
// route alone reports no phase.
func (output *UpdateRouteOutput) validateFailureCause() error {
	// Open wire enum: a newer or foreign engine can send any value.
	switch output.FailureCause {
	case UpdateRouteFailureUnspecified:
		return nil
	case UpdateRouteFailureTargetRetired:
		if output.Failure == "" {
			return errors.New("update-route failure cause has no failure; return the failure the engine refused the work with")
		}
		if output.ReplayResult != nil {
			return errors.New("update-route retired-session failure cause carries a replay-result; the settlement register ended with that session and no phase can be true of it")
		}
		return nil
	case UpdateRouteFailureEndOfRIBNotSent:
		if output.Failure == "" {
			return errors.New("update-route failure cause has no failure; return the failure the engine refused the work with")
		}
		if output.ReplayResult != nil {
			return errors.New("update-route End-of-RIB failure cause carries a replay-result; a refused BoRR is no replay transaction")
		}
		return nil
	case UpdateRouteFailureFilterUnanswered:
		if output.Failure == "" {
			return errors.New("update-route failure cause has no failure; return the failure the engine refused the work with")
		}
		if output.ReplayResult != nil {
			return errors.New("update-route filter failure cause carries a replay-result; a route no filter judged was never prepared")
		}
		return nil
	case UpdateRouteFailureUnsettled, UpdateRouteFailureSourceEnded:
		if output.Failure == "" {
			return errors.New("update-route failure cause has no failure; return the failure the engine refused the work with")
		}
		if output.ReplayResult != nil {
			return errors.New("update-route failure cause of a route left alone carries a replay-result; ask the phase of its transaction with a status request")
		}
		return nil
	default:
		return errors.New("update-route failure cause is unknown; the outcome stays unknown to the caller")
	}
}

// Err preserves a real command failure while leaving partial counts, receipts
// and warnings available to the caller. Intentional suppression is success.
// A retired-session failure answers errors.Is(err, ErrTargetSessionRetired), a
// BoRR refused before the End-of-RIB errors.Is(err, ErrEndOfRIBNotSent), and a
// route whose export filter gave no answer errors.Is(err, ErrExportFilterUnanswered).
// A held route left alone answers ErrRouteUnsettled or ErrRouteSourceEnded.
func (output *UpdateRouteOutput) Err() error {
	if err := output.Validate(); err != nil {
		return err
	}
	if output.Failure != "" {
		if output.FailureCause == UpdateRouteFailureTargetRetired {
			return &targetRetiredFailure{reason: output.Failure}
		}
		if output.FailureCause == UpdateRouteFailureEndOfRIBNotSent {
			return &endOfRIBNotSentFailure{reason: output.Failure}
		}
		if output.FailureCause == UpdateRouteFailureFilterUnanswered {
			return &filterUnansweredFailure{reason: output.Failure}
		}
		if output.FailureCause == UpdateRouteFailureUnsettled {
			return &routeUnsettledFailure{reason: output.Failure}
		}
		if output.FailureCause == UpdateRouteFailureSourceEnded {
			return &routeSourceEndedFailure{reason: output.Failure}
		}
		return errors.New(output.Failure)
	}
	for _, admission := range output.Admissions {
		// Only valid retained admissions succeeded. Validate checked the enum.
		if admission.Outcome != RouteAdmissionRetained {
			return errors.New(admission.Reason)
		}
	}
	return nil
}

// Retained answers only an explicit successful admission. Counts and warning
// text cannot substitute for it. Safe for concurrent reads of an immutable result.
func (output *UpdateRouteOutput) Retained() bool {
	if err := output.Err(); err != nil {
		return false
	}
	for _, admission := range output.Admissions {
		if admission.Outcome == RouteAdmissionRetained {
			return true
		}
	}
	return false
}
