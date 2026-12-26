// Design: docs/architecture/api/process-protocol.md -- Peer readiness
// Related: types.go -- FilterDecl.PeersWait, the declaration that asks for the question
// Related: protocol_providers.go -- controlCharacterAt, the one-line text check

package rpc

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// MethodPeerReady is the callback that asks a filter plugin whether a peer may
// start. The engine sends it only to a plugin whose filter declared
// FilterDecl.PeersWait.
const MethodPeerReady = "ze-plugin-callback:peer-ready"

// PeerReadyTimeout bounds one plugin's answer to MethodPeerReady. When it
// expires the peer waits, so a plugin MUST answer from what it already holds
// and MUST NOT fetch the data inside the callback.
const PeerReadyTimeout = 5 * time.Second

// PeerReadyTextLenMax bounds PeerReadyOutput.Reason and PeerReadyOutput.Fix, in
// bytes: each is one line an operator reads in `show bgp peer`.
const PeerReadyTextLenMax = 512

// PeerReadyAnswer is the typed answer of a filter plugin about one peer.
// Wire form: "ready", "wait", "needs-as". The zero value is no answer, and the
// engine reads it as wait.
type PeerReadyAnswer uint8

const (
	PeerReadyUnspecified PeerReadyAnswer = 0
	// PeerReadyStart says the filter holds everything it needs for the peer.
	PeerReadyStart PeerReadyAnswer = 1
	// PeerReadyWait says the peer MUST NOT start yet. PeerReadyOutput carries
	// the reason and the fix.
	PeerReadyWait PeerReadyAnswer = 2
	// PeerReadyNeedsAS says the answer depends on the peer's AS number, which
	// the question did not carry. It is not an answer to a question that did.
	PeerReadyNeedsAS PeerReadyAnswer = 3
)

const (
	wirePeerReadyStart   = "ready"
	wirePeerReadyWait    = "wait"
	wirePeerReadyNeedsAS = "needs-as"
)

func (a PeerReadyAnswer) String() string {
	switch a {
	case PeerReadyStart:
		return wirePeerReadyStart
	case PeerReadyWait:
		return wirePeerReadyWait
	case PeerReadyNeedsAS:
		return wirePeerReadyNeedsAS
	case PeerReadyUnspecified:
		return wireUnspecified
	default:
		// Plugin API values are open; unknown answers retain the unspecified spelling.
		return wireUnspecified
	}
}

// AppendTo appends the wire form to buf.
func (a PeerReadyAnswer) AppendTo(buf []byte) []byte { return append(buf, a.String()...) }

// MarshalText refuses an answer that has no wire form, so a handler that set
// none sends an error rather than a word the engine has to guess at.
func (a PeerReadyAnswer) MarshalText() ([]byte, error) {
	text := a.String()
	if text == wireUnspecified {
		return nil, errors.New("rpc: a peer-ready answer must be ready, wait or needs-as")
	}
	return []byte(text), nil
}

// UnmarshalText refuses every word but the three answers.
func (a *PeerReadyAnswer) UnmarshalText(data []byte) error {
	switch string(data) {
	case wirePeerReadyStart:
		*a = PeerReadyStart
	case wirePeerReadyWait:
		*a = PeerReadyWait
	case wirePeerReadyNeedsAS:
		*a = PeerReadyNeedsAS
	default:
		return fmt.Errorf("rpc: unknown peer-ready answer %q", string(data))
	}
	return nil
}

// PeerReadyInput is the input for ze-plugin-callback:peer-ready: may this peer
// start, as far as the named filters are concerned.
//
// Peer is the peer's name, and the value the plugin puts in the
// bgp:peer-readiness-changed notice once it has the data the peer waits for.
// Group is the second identity: a peer created from a dynamic group's template
// is named "dyn-<addr>", and only Group appears in the config the plugin read.
// It is omitted for a peer that stands alone.
//
// Filters are the names of this plugin's filters on the peer's import chain
// that declared PeersWait, in chain order, each without the plugin prefix, as
// FilterUpdateInput.Filter names a filter.
//
// RemoteAS is the peer's AS number. Zero, omitted on the wire, says the engine
// does not know it yet: no peer has AS 0 (RFC 7607 Section 2).
type PeerReadyInput struct {
	NetworkInstance string   `json:"network-instance,omitempty"`
	Peer            string   `json:"peer"`
	Group           string   `json:"group,omitempty"`
	Address         string   `json:"address"`
	RemoteAS        uint32   `json:"remote-as,omitempty"`
	Filters         []string `json:"filters"`
}

// UnmarshalJSON enforces the wire network-instance contract on decode.
func (input *PeerReadyInput) UnmarshalJSON(data []byte) error {
	instance, err := checkWireNetworkInstance(data)
	if err != nil {
		return err
	}
	type raw PeerReadyInput
	var decoded raw
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.NetworkInstance = instance
	*input = PeerReadyInput(decoded)
	return nil
}

// PeerReadyOutput is the output for ze-plugin-callback:peer-ready. Reason and
// Fix are required with PeerReadyWait: the operator reads them as why the peer
// is down and what to run. Each is one line, at most PeerReadyTextLenMax bytes.
type PeerReadyOutput struct {
	Answer PeerReadyAnswer `json:"answer"`
	Reason string          `json:"reason,omitempty"`
	Fix    string          `json:"fix,omitempty"`
}

// Check reports why out is no answer to input, and nil when it is one. The
// SDK checks what a handler returned, and the engine checks what arrived, since
// a plugin may write its own JSON. An answer that fails makes the peer wait.
func (out *PeerReadyOutput) Check(input *PeerReadyInput) error {
	switch out.Answer {
	case PeerReadyStart:
		return nil
	case PeerReadyWait:
		if err := checkPeerReadyText("reason", out.Reason); err != nil {
			return err
		}
		return checkPeerReadyText("fix", out.Fix)
	case PeerReadyNeedsAS:
		if input.RemoteAS != 0 {
			var tb textbuf.Buffer
			return errors.New(tb.Str("the answer is needs-as, and the question gave AS ").
				Uint(uint64(input.RemoteAS)).String())
		}
		return nil
	case PeerReadyUnspecified:
		return errors.New("the answer is missing; it must be ready, wait or needs-as")
	default:
		// The set is open to a plugin's code: an unknown value is no answer.
		return errors.New("the answer is unknown; it must be ready, wait or needs-as")
	}
}

// checkPeerReadyText judges one text of a wait answer.
func checkPeerReadyText(field, text string) error {
	var tb textbuf.Buffer
	tb.Str("the answer is wait and its ").Str(field)
	if text == "" {
		return errors.New(tb.Str(" is missing").String())
	}
	if len(text) > PeerReadyTextLenMax {
		return errors.New(tb.Str(" holds ").Int(int64(len(text))).Str(" bytes, above the bound of ").
			Int(PeerReadyTextLenMax).String())
	}
	if at, found := controlCharacterAt(text); found {
		return errors.New(tb.Str(" holds a control character at byte ").Int(int64(at)).String())
	}
	return nil
}
