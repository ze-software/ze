// Design: docs/guide/l2tp.md -- qualified original-session reads.
// Related: session_teardown.go -- the shared selector parser and listener inventory.
package cmd

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// captureSessionRead parses cold input through the existing guarded selector
// parser, then captures exactly one original. It grants no additional authority.
// The token count bounds the read-only keyword check; audit keywords are never
// accepted on a read. The caller MUST read through this capture, never an SID.
func captureSessionRead(service l2tp.Service, arguments []string) (l2tp.CapturedSession, uint16, *opererr.Error) {
	for index := 1; index < len(arguments); index += 2 {
		keyword := arguments[index]
		if keyword == argExpectedID {
			continue
		}
		if keyword == argTunnelID {
			continue
		}
		if keyword == argListener {
			continue
		}
		return nil, 0, sessionReadError(nil, fmt.Sprintf("L2TP session read keyword %q is unknown", keyword))
	}
	request, refusal := parseSessionTeardownRequest(arguments)
	if refusal != nil {
		return nil, 0, sessionReadError(refusal, "L2TP session read selector is invalid")
	}
	selector, refusal := request.resolveSelector(service)
	if refusal != nil {
		return nil, 0, refusal
	}
	captured, err := service.CaptureSession(selector)
	if err != nil {
		if errors.Is(err, l2tp.ErrSessionAmbiguous) {
			return nil, 0, opererr.Wrap(err, "L2TP session selector is ambiguous",
				sessionSelectorCandidates(service, selector, "show"), "show l2tp session")
		}
		return nil, 0, sessionReadError(err, "The L2TP session could not be selected")
	}
	return captured, selector.SID, nil
}

func sessionReadError(cause error, problem string) *opererr.Error {
	return opererr.Wrap(cause, problem,
		"Select one current original session using its session ID, tunnel ID and listener",
		"show l2tp session")
}

// sessionSelectorCandidates describes a fresh inventory only after capture refused.
// This snapshot is diagnostic input, never a second selection or authorization.
// Every loop is bounded by the existing live session inventory.
func sessionSelectorCandidates(service l2tp.Service, selector l2tp.SessionSelector, verb string) string {
	var candidates []string
	snapshot := service.Snapshot()
	for tunnelIndex := range snapshot.Tunnels {
		tunnel := &snapshot.Tunnels[tunnelIndex]
		for sessionIndex := range tunnel.Sessions {
			session := &tunnel.Sessions[sessionIndex]
			if session.LocalSID != selector.SID {
				continue
			}
			if selector.TID != 0 {
				if session.TunnelLocalTID != selector.TID {
					continue
				}
			}
			if selector.Listener.IsValid() {
				if session.Listener != selector.Listener {
					continue
				}
			}
			if !session.Listener.IsValid() {
				continue
			}
			candidates = append(candidates, sessionCandidateCommand(verb, session))
		}
	}
	if len(candidates) == 0 {
		return "The readable coordinates match multiple originals; inspect current sessions and listeners before retrying"
	}
	return "Qualify the current original with one of: " + strings.Join(candidates, "; ")
}

// sessionCandidateCommand is the qualified command that selects one listed
// session by ID: its tunnel, its listener when known, and its Birth when valid.
// Display reads narrow through `| limit id <sid>`, while destructive `clear`
// keeps its mandatory path selector.
func sessionCandidateCommand(verb string, session *l2tp.SessionSnapshot) string {
	var tb textbuf.Buffer
	if verb == "show" {
		tb.Str("show l2tp session tunnel-id ").Uint16(session.TunnelLocalTID)
		if session.Listener.IsValid() {
			tb.Str(" listener ").Str(session.Listener.String())
		}
		if session.Birth.IsValid() {
			tb.Str(" expected-id ").Str(session.Birth.String())
		}
		tb.Str(" | limit id ").Uint16(session.LocalSID)
		return tb.String()
	}
	tb.Str(verb).Str(" l2tp session id ").Uint16(session.LocalSID).
		Str(" tunnel-id ").Uint16(session.TunnelLocalTID)
	if session.Listener.IsValid() {
		tb.Str(" listener ").Str(session.Listener.String())
	}
	if session.Birth.IsValid() {
		tb.Str(" expected-id ").Str(session.Birth.String())
	}
	return tb.String()
}

// completeSessionRead offers only cold read qualifiers, using the same original
// listener inventory as guarded clear. No completion selects a target.
// Walks are bounded by completed tokens and the existing inventory.
func completeSessionRead(server plugindispatch.Runtime, completed []string) []plugindispatch.Completion {
	// Each complete qualifier consumes one keyword/value pair (`tunnel-id <tid>`,
	// `listener <name>`, `expected-id <birth>`). An odd count ends at a keyword
	// waiting for its value, regardless of whether an earlier listener value
	// happens to spell another keyword.
	if len(completed)%2 == 1 {
		if completed[len(completed)-1] == argListener {
			return completeSessionTeardown(server, []string{"0", argListener})
		}
		return nil
	}
	candidates := completeSessionTeardown(server, []string{"0"})
	seen := make(map[string]bool, len(completed)/2)
	for index := 0; index < len(completed); index += 2 {
		seen[completed[index]] = true
	}
	selected := candidates[:0]
	for _, candidate := range candidates {
		if isDisconnectAuditKeyword(candidate.Value) {
			continue
		}
		if seen[candidate.Value] {
			continue
		}
		selected = append(selected, candidate)
	}
	return selected
}

// A diagnostic counter's zero value is Unknown. JSON preserves that absence
// as null; a measured zero remains a number. Value has only this known refusal.
func sessionCounterJSON(reading ppp.CounterReading) any {
	value, err := reading.Value()
	if err != nil {
		return nil
	}
	return value
}

// An absent original endpoint remains Unknown at the JSON boundary; it must
// never become the text of netip's invalid zero value.
func originalReadListener(listener netip.AddrPort) any {
	if !listener.IsValid() {
		return nil
	}
	return listener.String()
}

// Observer events retain the captured Birth's original wire labels. An empty
// history has no measured label to publish; do not invent a tunnel from an SID.
func observerReadTunnel(events []l2tp.ObserverEvent) any {
	if len(events) == 0 {
		return nil
	}
	return int(events[0].TunnelID)
}
