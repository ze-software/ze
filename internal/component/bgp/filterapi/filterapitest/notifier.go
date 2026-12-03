// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: ../definition_notice.go -- filterapi.DefinitionNotifier, the call this double answers

// Package filterapitest holds the test double of filterapi.DefinitionNotifier,
// which the filter plugins' config transaction tests share.
package filterapitest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
)

// ErrNoticeRefused is the error a Notifier answers for an emit FailNext
// refuses.
var ErrNoticeRefused = errors.New("filterapitest: the definition notice was refused")

// Notifier records each bgp:filter-definition-changed it accepts, and refuses
// as many emits as FailNext asked for. An emit of any other event, with a
// direction or a peer, or with a payload that does not decode strictly, is
// answered with an error and recorded nowhere, so a test sees only notices the
// reactor's subscriber would read. The zero value accepts everything. Safe for
// concurrent use.
type Notifier struct {
	mu       sync.Mutex
	accepted []bgpevents.FilterDefinitionChanged
	refused  int
	failNext int
}

// FailNext makes the next count emits fail with ErrNoticeRefused.
func (n *Notifier) FailNext(count int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failNext = count
}

// EmitEvent answers the plugin's emit as the engine would: one delivery.
func (n *Notifier) EmitEvent(_ context.Context, namespace, eventType, direction, peerAddress, event string) (int, error) {
	if namespace != bgpevents.Namespace {
		return 0, fmt.Errorf("filterapitest: namespace %q, want %q", namespace, bgpevents.Namespace)
	}
	if eventType != bgpevents.EventFilterDefinitionChanged {
		return 0, fmt.Errorf("filterapitest: event %q, want %q", eventType, bgpevents.EventFilterDefinitionChanged)
	}
	if direction != "" {
		return 0, fmt.Errorf("filterapitest: direction %q on a tagless notice", direction)
	}
	if peerAddress != "" {
		return 0, fmt.Errorf("filterapitest: peer %q on a tagless notice", peerAddress)
	}
	var notice bgpevents.FilterDefinitionChanged
	decoder := json.NewDecoder(bytes.NewReader([]byte(event)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&notice); err != nil {
		return 0, fmt.Errorf("filterapitest: payload %q: %w", event, err)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.failNext > 0 {
		n.failNext--
		n.refused++
		return 0, ErrNoticeRefused
	}
	n.accepted = append(n.accepted, bgpevents.FilterDefinitionChanged{
		Refs:   append([]string(nil), notice.Refs...),
		Phase:  notice.Phase,
		Peers:  append([]string(nil), notice.Peers...),
		Groups: append([]string(nil), notice.Groups...),
	})
	return 1, nil
}

// Notices answers the refs of every accepted notice, oldest first.
func (n *Notifier) Notices() [][]string {
	n.mu.Lock()
	defer n.mu.Unlock()
	notices := make([][]string, len(n.accepted))
	for i, notice := range n.accepted {
		notices[i] = append([]string(nil), notice.Refs...)
	}
	return notices
}

// Events answers every accepted FilterDefinitionChanged payload, oldest first.
func (n *Notifier) Events() []bgpevents.FilterDefinitionChanged {
	n.mu.Lock()
	defer n.mu.Unlock()
	events := make([]bgpevents.FilterDefinitionChanged, len(n.accepted))
	for i, notice := range n.accepted {
		events[i] = bgpevents.FilterDefinitionChanged{
			Refs:   append([]string(nil), notice.Refs...),
			Phase:  notice.Phase,
			Peers:  append([]string(nil), notice.Peers...),
			Groups: append([]string(nil), notice.Groups...),
		}
	}
	return events
}

// Refused answers how many emits FailNext refused.
func (n *Notifier) Refused() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.refused
}
