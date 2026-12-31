// Design: docs/architecture/fleet-config.md -- the wire of the command relay between a hub and a device
// Related: envelope.go -- ConfigFetchRequest and PingRequest, which carry the advertisement

package fleet

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// The verbs of the command relay. A peer that does not know one answers it with
// an unknown-method error.
const (
	// VerbRelayCommand is sent by a hub to run one command on a device
	// (RelayCommandRequest).
	VerbRelayCommand = "relay-command"
	// VerbRelayCancel is sent by a hub to end one operation it started
	// (RelayCancelRequest).
	VerbRelayCancel = "relay-cancel"
	// VerbRelayEvent is sent by a device to carry the output of a running
	// monitor, and its end (RelayEvent).
	VerbRelayEvent = "relay-event"
)

// Bounds of the command relay. Each side checks them on what it receives.
const (
	// RelayVersion is the version of the relay this build states in its
	// advertisement.
	RelayVersion = 1
	// RelayOutputBytesMax is the encoded output one operation may carry.
	RelayOutputBytesMax = 4 << 20
	// RelayFrameBytesMax is the size of one line of the relay on the session.
	RelayFrameBytesMax = 1 << 20
	// RelayCommandBytesMax is the size of the command line of one request. JSON
	// writes a byte as six at most, so the request stays below
	// RelayFrameBytesMax.
	RelayCommandBytesMax = 64 << 10
	// RelayEventTextMax is the text one RelayEvent carries, in bytes.
	RelayEventTextMax = 16 << 10
	// RelayEventDetailMax is the detail of the last RelayEvent, in bytes.
	RelayEventDetailMax = 1024
	// RelayActorMax is the name of the hub's user in a request, in bytes.
	RelayActorMax = 128
	// RelayProfileNameMax is the profile name in an advertisement, in bytes.
	RelayProfileNameMax = 256
	// RelayDurationMax is the longest time one operation may take. A device
	// uses it for a request that asks for more.
	RelayDurationMax = 5 * time.Minute
)

// relayWordUnknown is the value of a word this build does not know. It is not
// the zero value, which is a word that is absent. The decoder keeps such a word
// instead of failing, for two reasons: a newer device keeps its config-fetch
// and its ping, and a device can still read the identifier of a request and
// answer it. Each Validate refuses the value.
const relayWordUnknown = 255

// RelayGrantState says whether a device lets its hub run commands.
type RelayGrantState uint8

const (
	// RelayGrantUnspecified is the invalid zero value.
	RelayGrantUnspecified RelayGrantState = iota
	// RelayGrantGranted is a device that names a profile for its hub.
	RelayGrantGranted
	// RelayGrantNone is a device that lets its hub run nothing.
	RelayGrantNone
)

var relayGrantWords = []string{"", "granted", "none"}

// MarshalText encodes the word of a known state, and refuses any other.
func (s RelayGrantState) MarshalText() ([]byte, error) {
	return marshalRelayWord(relayGrantWords, uint8(s), "relay grant state")
}

// UnmarshalText decodes a state. A word this build does not know decodes as a
// value Validate refuses.
func (s *RelayGrantState) UnmarshalText(text []byte) error {
	*s = RelayGrantState(parseRelayWord(relayGrantWords, text))
	return nil
}

// RelayAdvertisement is what a device states of the command relay on each
// config-fetch and each ping. A device whose software does not know the relay
// sends none. It informs the hub and authorizes nothing: the device judges each
// command by the grant of the configuration it runs.
type RelayAdvertisement struct {
	Version uint32          `json:"version"`
	Grant   RelayGrantState `json:"grant"`
	// Profile is the authorization profile the commands run under. It is
	// present only with RelayGrantGranted.
	Profile string `json:"profile,omitempty"`
}

// Validate refuses a version of zero, a grant this build does not know, and a
// profile that does not fit the grant.
func (a RelayAdvertisement) Validate() error {
	if a.Version == 0 {
		return errors.New("fleet: relay version must be positive")
	}
	if a.Grant == RelayGrantGranted {
		if !ValidRelayProfileName(a.Profile) {
			return errors.New("fleet: a granted relay must name a printable profile within 256 bytes")
		}
		return nil
	}
	if a.Grant != RelayGrantNone {
		return errors.New("fleet: relay grant is absent or unknown")
	}
	if a.Profile != "" {
		return errors.New("fleet: a relay that is not granted names no profile")
	}
	return nil
}

// ValidRelayProfileName reports whether an advertisement can carry name: UTF-8
// that prints, not empty, and at most RelayProfileNameMax bytes.
func ValidRelayProfileName(name string) bool {
	return validBoundedPrintable(name, RelayProfileNameMax)
}

// RelayKind is what a hub asks a device to do with a command line.
type RelayKind uint8

const (
	// RelayKindUnspecified is the invalid zero value.
	RelayKindUnspecified RelayKind = iota
	// RelayKindRun runs the command and answers its data.
	RelayKindRun
	// RelayKindMonitor starts a monitor, whose output arrives as RelayEvent.
	RelayKindMonitor
	// RelayKindComplete answers what can follow the line.
	RelayKindComplete
	// RelayKindHelp answers the help for the line.
	RelayKindHelp
)

var relayKindWords = []string{"", "run", "monitor", "complete", "help"}

// MarshalText encodes the word of a known kind, and refuses any other.
func (k RelayKind) MarshalText() ([]byte, error) {
	return marshalRelayWord(relayKindWords, uint8(k), "relay kind")
}

// UnmarshalText decodes a kind. A word this build does not know decodes as a
// value Validate refuses.
func (k *RelayKind) UnmarshalText(text []byte) error {
	*k = RelayKind(parseRelayWord(relayKindWords, text))
	return nil
}

// RelayClass is the limit the hub's operator stated for a command. A device
// applies it before the profile it grants.
type RelayClass uint8

const (
	// RelayClassUnspecified is the invalid zero value.
	RelayClassUnspecified RelayClass = iota
	// RelayClassRead admits only a command that reads.
	RelayClassRead
	// RelayClassOperate admits each command the granted profile allows.
	RelayClassOperate
)

var relayClassWords = []string{"", "read", "operate"}

// MarshalText encodes the word of a known class, and refuses any other.
func (c RelayClass) MarshalText() ([]byte, error) {
	return marshalRelayWord(relayClassWords, uint8(c), "relay class")
}

// UnmarshalText decodes a class. A word this build does not know decodes as a
// value Validate refuses.
func (c *RelayClass) UnmarshalText(text []byte) error {
	*c = RelayClass(parseRelayWord(relayClassWords, text))
	return nil
}

// RelayCommandRequest is the payload of relay-command.
type RelayCommandRequest struct {
	// ID names the operation. The hub allocates it, and never uses one twice on
	// a session.
	ID    uint64     `json:"id"`
	Kind  RelayKind  `json:"kind"`
	Class RelayClass `json:"class"`
	// Actor is the hub's user, for the audit log of the device. It is never an
	// identity the device authorizes.
	Actor string `json:"actor"`
	// Command is the line as typed. It is empty only for RelayKindComplete and
	// RelayKindHelp, which can ask for the first word.
	Command string `json:"command"`
	// Monitor asks RelayKindComplete to offer streaming-only monitor commands
	// in place of finite commands.
	Monitor bool `json:"monitor,omitempty"`
	// RemainingMilliseconds is how long the hub still waits. A duration needs no
	// common clock.
	RemainingMilliseconds uint64 `json:"remaining-milliseconds"`
}

// Validate refuses a request a device cannot run: no identifier, a kind or a
// class this build does not know, an actor or a command outside its bound, or
// no time left.
func (r *RelayCommandRequest) Validate() error {
	if r.ID == 0 {
		return errors.New("fleet: relay operation id must be positive")
	}
	if !relayWordKnown(relayKindWords, uint8(r.Kind)) {
		return errors.New("fleet: relay kind is absent or unknown")
	}
	if r.Monitor && r.Kind != RelayKindComplete {
		return errors.New("fleet: monitor completion flag requires relay kind complete")
	}
	if !relayWordKnown(relayClassWords, uint8(r.Class)) {
		return errors.New("fleet: relay class is absent or unknown")
	}
	if !validBoundedPrintable(r.Actor, RelayActorMax) {
		return errors.New("fleet: relay actor must be non-empty printable UTF-8 within 128 bytes")
	}
	if len(r.Command) > RelayCommandBytesMax {
		return fmt.Errorf("fleet: relay command exceeds %d bytes (%d)", RelayCommandBytesMax, len(r.Command))
	}
	if !utf8.ValidString(r.Command) {
		return errors.New("fleet: relay command is not valid UTF-8")
	}
	if r.Command == "" && r.runsCommand() {
		return errors.New("fleet: relay command is empty")
	}
	if r.RemainingMilliseconds == 0 {
		return errors.New("fleet: relay request has no time left")
	}
	return nil
}

// runsCommand reports whether the kind starts the command itself.
func (r *RelayCommandRequest) runsCommand() bool {
	return r.Kind == RelayKindRun || r.Kind == RelayKindMonitor
}

// Remaining is how long the operation may take: what the hub still waits, and
// at most RelayDurationMax.
func (r *RelayCommandRequest) Remaining() time.Duration {
	if r.RemainingMilliseconds >= uint64(RelayDurationMax/time.Millisecond) {
		return RelayDurationMax
	}
	return time.Duration(r.RemainingMilliseconds) * time.Millisecond
}

// RelayCancelRequest is the payload of relay-cancel. A device answers ok also
// for an operation that already ended.
type RelayCancelRequest struct {
	ID uint64 `json:"id"`
}

// Validate refuses a request that names no operation.
func (r RelayCancelRequest) Validate() error {
	if r.ID == 0 {
		return errors.New("fleet: relay operation id must be positive")
	}
	return nil
}

// RelayEnd says how a monitor ended.
type RelayEnd uint8

const (
	// RelayEndUnspecified is an event that ends nothing.
	RelayEndUnspecified RelayEnd = iota
	// RelayEndCompleted is a monitor that returned on its own.
	RelayEndCompleted
	// RelayEndTruncated is a monitor that a bound of size or time ended.
	RelayEndTruncated
	// RelayEndFailed is a monitor that returned an error.
	RelayEndFailed
	// RelayEndCanceled is a monitor its hub or its grant ended.
	RelayEndCanceled
)

var relayEndWords = []string{"", "completed", "truncated", "failed", "canceled"}

// MarshalText encodes the word of a known end, and refuses any other.
func (e RelayEnd) MarshalText() ([]byte, error) {
	return marshalRelayWord(relayEndWords, uint8(e), "relay end")
}

// UnmarshalText decodes an end. A word this build does not know decodes as a
// value Validate refuses.
func (e *RelayEnd) UnmarshalText(text []byte) error {
	*e = RelayEnd(parseRelayWord(relayEndWords, text))
	return nil
}

// RelayEvent is the payload of relay-event: one piece of the output of a
// monitor, or its end. The hub acknowledges each one before the device sends the
// next.
type RelayEvent struct {
	ID uint64 `json:"id"`
	// Ordinal counts the events of the operation from 1.
	Ordinal uint64 `json:"ordinal"`
	// Text is a piece of output, cut between two characters. An end carries none.
	Text string `json:"text,omitempty"`
	// End is set on the last event only.
	End RelayEnd `json:"end,omitzero"`
	// Detail says why the monitor ended, with End only.
	Detail string `json:"detail,omitempty"`
}

// Validate refuses an event without an operation or an ordinal, one outside its
// bounds, and one that is neither a piece of output nor an end.
func (e *RelayEvent) Validate() error {
	if e.ID == 0 {
		return errors.New("fleet: relay operation id must be positive")
	}
	if e.Ordinal == 0 {
		return errors.New("fleet: relay event ordinal must be positive")
	}
	if !utf8.ValidString(e.Text) {
		return errors.New("fleet: relay event text is not valid UTF-8")
	}
	if !utf8.ValidString(e.Detail) {
		return errors.New("fleet: relay event detail is not valid UTF-8")
	}
	if e.End == RelayEndUnspecified {
		return e.validateOutput()
	}
	if !relayWordKnown(relayEndWords, uint8(e.End)) {
		return errors.New("fleet: relay event end is unknown")
	}
	if e.Text != "" {
		return errors.New("fleet: the last relay event carries no text")
	}
	if len(e.Detail) > RelayEventDetailMax {
		return fmt.Errorf("fleet: relay event detail exceeds %d bytes (%d)", RelayEventDetailMax, len(e.Detail))
	}
	return nil
}

// validateOutput judges an event that does not end the monitor.
func (e *RelayEvent) validateOutput() error {
	if e.Text == "" {
		return errors.New("fleet: relay event carries no text and no end")
	}
	if len(e.Text) > RelayEventTextMax {
		return fmt.Errorf("fleet: relay event text exceeds %d bytes (%d)", RelayEventTextMax, len(e.Text))
	}
	if e.Detail != "" {
		return errors.New("fleet: only the last relay event carries a detail")
	}
	return nil
}

// relayWordKnown reports whether value is the index of a word of words. Index 0
// is the absent word.
func relayWordKnown(words []string, value uint8) bool {
	if value == 0 {
		return false
	}
	return int(value) < len(words)
}

// marshalRelayWord answers the word of value, so a sender never writes a word
// the other side cannot read. what names the value in the error.
func marshalRelayWord(words []string, value uint8, what string) ([]byte, error) {
	if !relayWordKnown(words, value) {
		return nil, fmt.Errorf("fleet: invalid %s %d", what, value)
	}
	return []byte(words[value]), nil
}

// parseRelayWord answers the index of text in words, or relayWordUnknown.
func parseRelayWord(words []string, text []byte) uint8 {
	for value := 1; value < len(words); value++ {
		if words[value] == string(text) {
			return uint8(value)
		}
	}
	return relayWordUnknown
}
