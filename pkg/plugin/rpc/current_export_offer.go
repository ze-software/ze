// Design: docs/architecture/api/process-protocol.md -- current export-offer callback.
// Related: current_selection.go -- independent read-only selection callback stays separate.
package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"time"
)

// MethodCurrentExportOffer asks the original exporting connection for renewed
// current owner authority for one native key after a destination cut gap.
// It runs on its own independent worker lane and leaves CurrentSelection
// untouched and read-only.
const MethodCurrentExportOffer = "ze-plugin-callback:current-export-offer"

const (
	currentExportOfferStatusTokenOffered    = "offered"
	currentExportOfferStatusTokenAbsent     = "absent"
	currentExportOfferStatusTokenUnresolved = "unresolved"
	currentExportOfferExcludedOwnerMax      = 256
	currentExportOfferStaleLevelMax         = 3
)

// CurrentExportOfferStatus is the exporter's explicit outcome for one native
// key on the captured destination session. Zero is unspecified and refused.
type CurrentExportOfferStatus uint8

const (
	CurrentExportOfferUnspecified CurrentExportOfferStatus = iota
	CurrentExportOfferOffered
	CurrentExportOfferAbsent
	CurrentExportOfferUnresolved
)

// CurrentExportOfferInput identifies one destination session, transaction T,
// candidate cut, and native key whose current owner authority is requested.
// Callers borrow their input until the call returns.
type CurrentExportOfferInput struct {
	NetworkInstance    string `json:"network-instance,omitempty"`
	Destination        string `json:"destination"`
	DestinationOwner   uint64 `json:"destination-owner"`
	DestinationSession uint64 `json:"destination-session"`
	TxID               uint64 `json:"tx-id"`
	Cut                uint64 `json:"cut"`
	Family             string `json:"family"`
	KeyNLRI            []byte `json:"key-nlri"`
	StaleLevel         uint8  `json:"stale-level"`
	ExcludedOwner      string `json:"excluded-owner,omitempty"`
	DeadlineMS         int64  `json:"deadline-ms"`
}

// CurrentExportOfferPayload carries the self-contained source and route offer
// returned when CurrentExportOfferOutput.Status is CurrentExportOfferOffered.
// Descriptive route facts never grant peer send permission on their own.
type CurrentExportOfferPayload struct {
	SourceReceipt uint64      `json:"source-receipt,omitempty"`
	OriginReceipt uint64      `json:"origin-receipt,omitempty"`
	SourceAddPath bool        `json:"source-add-path,omitempty"`
	Retained      bool        `json:"retained,omitempty"`
	StaleLevel    uint8       `json:"stale-level,omitempty"`
	ExpiresMS     int64       `json:"expires-ms,omitempty"`
	Route         StoredRoute `json:"route"`
}

// CurrentExportOfferOutput is the exporter's explicit answer for one request.
// Every scope and identity field MUST echo the request. Nil output is invalid.
type CurrentExportOfferOutput struct {
	NetworkInstance    string                     `json:"network-instance,omitempty"`
	Destination        string                     `json:"destination"`
	DestinationOwner   uint64                     `json:"destination-owner"`
	DestinationSession uint64                     `json:"destination-session"`
	TxID               uint64                     `json:"tx-id"`
	Cut                uint64                     `json:"cut"`
	Family             string                     `json:"family"`
	KeyNLRI            []byte                     `json:"key-nlri"`
	Status             CurrentExportOfferStatus   `json:"status"`
	Revision           uint64                     `json:"revision"`
	Offer              *CurrentExportOfferPayload `json:"offer,omitempty"`
}

// String returns the wire spelling of status for diagnostics. Code MUST compare
// the typed CurrentExportOfferStatus value, never this string.
func (status CurrentExportOfferStatus) String() string {
	switch status {
	case CurrentExportOfferOffered:
		return currentExportOfferStatusTokenOffered
	case CurrentExportOfferAbsent:
		return currentExportOfferStatusTokenAbsent
	case CurrentExportOfferUnresolved:
		return currentExportOfferStatusTokenUnresolved
	case CurrentExportOfferUnspecified:
		return ""
	default:
		// Open wire enum: unknown values have no valid wire spelling.
		return ""
	}
}

// MarshalText encodes a known offer status and refuses unspecified or unknown values.
func (status CurrentExportOfferStatus) MarshalText() ([]byte, error) {
	switch status {
	case CurrentExportOfferOffered:
		return []byte(currentExportOfferStatusTokenOffered), nil
	case CurrentExportOfferAbsent:
		return []byte(currentExportOfferStatusTokenAbsent), nil
	case CurrentExportOfferUnresolved:
		return []byte(currentExportOfferStatusTokenUnresolved), nil
	case CurrentExportOfferUnspecified:
		return nil, errors.New("current-export-offer status is unspecified")
	default:
		// Open wire enum: refuse unknown numeric values rather than emitting garbage.
		return nil, fmt.Errorf("current-export-offer status %d is unknown", status)
	}
}

// UnmarshalText decodes an offer status wire token and refuses unknown tokens.
func (status *CurrentExportOfferStatus) UnmarshalText(text []byte) error {
	switch string(text) {
	case currentExportOfferStatusTokenOffered:
		*status = CurrentExportOfferOffered
	case currentExportOfferStatusTokenAbsent:
		*status = CurrentExportOfferAbsent
	case currentExportOfferStatusTokenUnresolved:
		*status = CurrentExportOfferUnresolved
	default:
		return fmt.Errorf("current-export-offer status %q is unknown", text)
	}
	return nil
}

func currentExportOfferFields(data []byte, names ...string) error {
	if len(data) > MaxMessageSize {
		return errors.New("current-export-offer value exceeds the frame limit")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, name := range names {
		field, ok := fields[name]
		if !ok {
			return fmt.Errorf("current-export-offer requires %s; send the complete callback shape", name)
		}
		if bytes.Equal(field, []byte("null")) {
			return fmt.Errorf("current-export-offer %s is null; send an explicit value", name)
		}
	}
	if offerField, ok := fields["offer"]; ok {
		if bytes.Equal(offerField, []byte("null")) {
			return errors.New("current-export-offer offer is null; omit offer when status is not offered")
		}
	}
	return nil
}

// UnmarshalJSON distinguishes required explicit zeros from omitted or null fields.
func (input *CurrentExportOfferInput) UnmarshalJSON(data []byte) error {
	if err := currentExportOfferFields(data, "destination", "destination-owner", "destination-session", "tx-id", "cut", "family", "key-nlri", "stale-level", "deadline-ms"); err != nil {
		return err
	}
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw CurrentExportOfferInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = CurrentExportOfferInput(decoded)
	return nil
}

// UnmarshalJSON requires every echoed identity field and explicit status/revision.
func (out *CurrentExportOfferOutput) UnmarshalJSON(data []byte) error {
	if err := currentExportOfferFields(data, "destination", "destination-owner", "destination-session", "tx-id", "cut", "family", "key-nlri", "status", "revision"); err != nil {
		return err
	}
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw CurrentExportOfferOutput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*out = CurrentExportOfferOutput(decoded)
	return nil
}

// Validate checks raw input at either transport's admission boundary.
func (input CurrentExportOfferInput) Validate(now time.Time) error {
	if err := ValidateNetworkInstance(input.NetworkInstance); err != nil {
		return err
	}
	if _, err := netip.ParseAddr(input.Destination); err != nil {
		return fmt.Errorf("current-export-offer destination %q is not an address; use the destination peer address: %w", input.Destination, err)
	}
	if input.DestinationOwner == 0 {
		return errors.New("current-export-offer destination owner is zero; use the captured configured Peer owner")
	}
	if input.DestinationSession == 0 {
		return errors.New("current-export-offer destination session is zero; use the exact destination UP token")
	}
	if input.TxID == 0 {
		return errors.New("current-export-offer tx-id is zero; bind the request to one replay transaction")
	}
	if input.Family == "" {
		return errors.New("current-export-offer family is empty; supply the native key's registered family")
	}
	if len(input.KeyNLRI) == 0 {
		return errors.New("current-export-offer native key is empty; supply advertisement framing")
	}
	if input.StaleLevel > currentExportOfferStaleLevelMax {
		return errors.New("current-export-offer stale-level is out of range; use 0..3")
	}
	if len(input.ExcludedOwner) > currentExportOfferExcludedOwnerMax {
		return errors.New("current-export-offer excluded-owner exceeds maximum length")
	}
	if input.DeadlineMS <= now.UnixMilli() {
		return errors.New("current-export-offer deadline expired; retry with a live deadline")
	}
	if input.DeadlineMS > now.Add(CancellableRequestTimeout).UnixMilli() {
		return errors.New("current-export-offer deadline exceeds thirty seconds; use a bounded offer deadline")
	}
	size, err := CurrentExportOfferExchangeSize(input)
	if err != nil {
		return err
	}
	if size > MaxMessageSize {
		return errors.New("current-export-offer request exceeds the frame limit")
	}
	return nil
}

// Validate refuses mismatched scope, unknown status, missing offer payload, or
// oversized replies on both transports.
func (out *CurrentExportOfferOutput) Validate(input CurrentExportOfferInput) error {
	if out == nil {
		return errors.New("current-export-offer reply is missing; return an explicit offered, absent or unresolved outcome")
	}
	if out.NetworkInstance != input.NetworkInstance {
		return errors.New("current-export-offer reply network-instance differs; echo the requested network-instance")
	}
	if out.Destination != input.Destination {
		return errors.New("current-export-offer reply destination differs; echo the requested destination")
	}
	if out.DestinationOwner != input.DestinationOwner {
		return errors.New("current-export-offer reply destination owner differs; echo the requested destination owner")
	}
	if out.DestinationSession != input.DestinationSession {
		return errors.New("current-export-offer reply session differs; echo the requested destination session")
	}
	if out.TxID != input.TxID {
		return errors.New("current-export-offer reply tx-id differs; echo the requested transaction id")
	}
	if out.Cut != input.Cut {
		return errors.New("current-export-offer reply cut differs; echo the requested cut")
	}
	if out.Family != input.Family {
		return errors.New("current-export-offer reply family differs; echo the requested family")
	}
	if !bytes.Equal(out.KeyNLRI, input.KeyNLRI) {
		return errors.New("current-export-offer reply key differs; echo the requested native key")
	}
	// Open wire enum: unknown status values fail closed.
	switch out.Status {
	case CurrentExportOfferOffered:
		if out.Revision == 0 {
			return errors.New("current-export-offer offered reply has revision zero; return its published revision")
		}
		if err := out.Offer.validate(input.Family); err != nil {
			return err
		}
	case CurrentExportOfferAbsent, CurrentExportOfferUnresolved:
		if out.Revision != 0 {
			return errors.New("current-export-offer non-offered reply carries a revision; return zero")
		}
		if out.Offer != nil {
			return errors.New("current-export-offer non-offered reply carries an offer payload; omit offer")
		}
	case CurrentExportOfferUnspecified:
		return errors.New("current-export-offer status is unspecified; return offered, absent or unresolved")
	default:
		return errors.New("current-export-offer status is unknown; return offered, absent or unresolved")
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if idPrefixMax+len("ok ")+len(encoded) > MaxMessageSize {
		return errors.New("current-export-offer reply exceeds the frame limit")
	}
	return nil
}

func (payload *CurrentExportOfferPayload) validate(family string) error {
	if payload == nil {
		return errors.New("current-export-offer offered reply is missing offer payload")
	}
	if payload.SourceReceipt == 0 {
		if payload.OriginReceipt == 0 {
			return errors.New("current-export-offer offer requires source-receipt or origin-receipt")
		}
	}
	if payload.SourceReceipt != 0 {
		if payload.OriginReceipt != 0 {
			return errors.New("current-export-offer offer cannot carry both source-receipt and origin-receipt")
		}
	}
	if payload.StaleLevel > currentExportOfferStaleLevelMax {
		return errors.New("current-export-offer offer stale-level is out of range; use 0..3")
	}
	if payload.ExpiresMS < 0 {
		return errors.New("current-export-offer offer expires-ms is negative")
	}
	if payload.Route.Family == "" {
		return errors.New("current-export-offer offer route family is missing")
	}
	if payload.Route.Family != family {
		return errors.New("current-export-offer offer route family differs from requested family")
	}
	if payload.Route.NLRIHex == "" {
		return errors.New("current-export-offer offer route nlri-hex is missing")
	}
	return nil
}

// CurrentExportOfferExchangeSize bounds the request frame size before either
// transport admits it.
func CurrentExportOfferExchangeSize(input CurrentExportOfferInput) (int, error) {
	input.DeadlineMS = math.MaxInt64
	encoded, err := json.Marshal(input)
	if err != nil {
		return 0, err
	}
	return idPrefixMax + len(MethodCurrentExportOffer) + 1 + len(encoded), nil
}

// CurrentExportOfferCallContext bounds the callback and stamps its wire
// deadline. The returned cancel MUST be called.
func CurrentExportOfferCallContext(ctx context.Context, input *CurrentExportOfferInput) (context.Context, context.CancelFunc) {
	work, cancel := context.WithTimeout(ctx, CancellableRequestTimeout)
	if input.DeadlineMS > 0 {
		deadline, _ := work.Deadline()
		if time.UnixMilli(input.DeadlineMS).Before(deadline) {
			cancel()
			work, cancel = context.WithDeadline(ctx, time.UnixMilli(input.DeadlineMS))
		}
	}
	deadline, _ := work.Deadline()
	input.DeadlineMS = deadline.UnixMilli()
	return work, cancel
}

// CurrentExportOffer queries this exact connection on its independent ingress
// lane, separate from both ordinary callbacks and CurrentSelection.
func (m *MuxConn) CurrentExportOffer(ctx context.Context, input CurrentExportOfferInput) (*CurrentExportOfferOutput, error) {
	ctx, cancel := CurrentExportOfferCallContext(ctx, &input)
	defer cancel()
	if err := input.Validate(time.Now()); err != nil {
		return nil, err
	}
	data, err := m.CallRPC(ctx, MethodCurrentExportOffer, input)
	if err != nil {
		return nil, err
	}
	var output CurrentExportOfferOutput
	if err := json.Unmarshal(data, &output); err != nil {
		return nil, fmt.Errorf("current-export-offer reply: %w", err)
	}
	if err := output.Validate(input); err != nil {
		return nil, err
	}
	return &output, nil
}
