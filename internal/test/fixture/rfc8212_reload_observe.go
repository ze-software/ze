// Design: docs/functional-tests.md -- real wire and session observations for RFC 8212 drafts.
// Related: rfc8212_reload.go -- parsed-config reload scenarios, without product lifecycle substitutes.
package fixture

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// rfc8212ReloadWire is safe for concurrent event delivery and scenario reads.
// The constructor supplies its maps. It retains observations, not eligible routes.
type rfc8212ReloadWire struct {
	mu      sync.Mutex
	routes  map[string]string
	adds    map[string]int
	downs   int
	failure error
	// The diagnostic clock is local callback receive time, not event production
	// time. Sequence counts every callback, including events outside the sink.
	diagnosticSequence   uint64
	diagnosticPhase      string
	diagnosticTranscript []string
	// snapshot, when set, names the file each change of routes is written
	// to, one prefix per line in sorted order, so a process whose own event
	// loop is blocked can still read the downstream (rfc8212DownstreamSettled).
	snapshot string
}

// rfc8212DownstreamFile is the reload observer's downstream snapshot. The
// fault participant reads it from inside its operation apply, where the SDK
// event loop delivers that process no event until the apply returns
// (pkg/plugin/sdk/sdk_dispatch.go eventLoop runs the callback inline).
const rfc8212DownstreamFile = "rfc8212.downstream"

// writeSnapshotLocked writes routes' prefixes to the snapshot file, through a
// rename so a reader never sees a partial write. Caller MUST hold s.mu.
func (s *rfc8212ReloadWire) writeSnapshotLocked() {
	if s.snapshot == "" {
		return
	}
	prefixes := make([]string, 0, len(s.routes))
	for prefix := range s.routes {
		prefixes = append(prefixes, prefix)
	}
	slices.Sort(prefixes)
	if err := os.WriteFile(s.snapshot+".tmp", []byte(strings.Join(prefixes, "\n")), 0o600); err != nil {
		s.failure = err
		return
	}
	if err := os.Rename(s.snapshot+".tmp", s.snapshot); err != nil {
		s.failure = err
	}
}

// rfc8212DownstreamSettled polls the reload observer's snapshot until the
// downstream holds exactly prefixes.
func rfc8212DownstreamSettled(ctx context.Context, prefixes ...string) error {
	want := slices.Clone(prefixes)
	slices.Sort(want)
	expected := strings.Join(want, "\n")
	var got string
	if Poll(ctx, 80, liveStagesPollDelay, func() bool {
		data, err := os.ReadFile(rfc8212DownstreamFile)
		if err != nil {
			got = err.Error()
			return false
		}
		got = string(data)
		return got == expected
	}) {
		return nil
	}
	return fmt.Errorf("downstream routes=%q, want exactly %v", got, want)
}

func newRFC8212ReloadWire() *rfc8212ReloadWire {
	return &rfc8212ReloadWire{routes: make(map[string]string), adds: make(map[string]int), diagnosticPhase: "startup"}
}

const (
	rfc8212DiagnosticRecords    = 32
	rfc8212DiagnosticEventBytes = 4096
)

// markDiagnosticPhase records a boundary and its lifetime DOWN count under
// the same lock, without discarding earlier events. The scenario records a
// drained boundary only after request quiesce succeeds.
func (s *rfc8212ReloadWire) markDiagnosticPhase(phase string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.diagnosticPhase = phase
	s.recordDiagnosticLocked(time.Now().UTC(), "phase", "")
	return s.downs
}

// checkDiagnosticDownWindow checks only the successful drained scenario
// boundaries. Startup removals remain in the lifetime counter and transcript.
func (s *rfc8212ReloadWire) checkDiagnosticDownWindow(start, end int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if end != start {
		return fmt.Errorf("policy reload observed %d DOWN events between drained scenario boundaries (before=%d after=%d absolute=%d)", end-start, start, end, s.downs)
	}
	return s.failure
}

// recordDiagnosticLocked retains phase markers and raw fixture state events.
// UP and DOWN retain the original connection tokens for exact correlation.
// Native state JSON has no timestamp; receivedAt is the callback's local time.
func (s *rfc8212ReloadWire) recordDiagnosticLocked(receivedAt time.Time, kind, event string) {
	if len(s.diagnosticTranscript) >= rfc8212DiagnosticRecords || len(event) > rfc8212DiagnosticEventBytes {
		if s.failure == nil {
			s.failure = fmt.Errorf("RFC8212 state diagnostic bound exceeded: records=%d event-bytes=%d", len(s.diagnosticTranscript), len(event))
		}
		return
	}
	s.diagnosticTranscript = append(s.diagnosticTranscript, fmt.Sprintf("sequence=%d local-receive-time=%s phase=%s kind=%s raw=%q",
		s.diagnosticSequence, receivedAt.Format(time.RFC3339Nano), s.diagnosticPhase, kind, event))
}

func (s *rfc8212ReloadWire) reportDiagnostics() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = fmt.Fprintf(os.Stderr, "RFC8212 state diagnostic: callbacks=%d absolute-downs=%d records=%q\n",
		s.diagnosticSequence, s.downs, s.diagnosticTranscript)
}

func (s *rfc8212ReloadWire) receive(event string) error {
	receivedAt := time.Now().UTC()
	var e struct {
		BGP struct {
			Message struct {
				Type      string `json:"type"`
				Direction string `json:"direction"`
			} `json:"message"`
			Peer struct {
				Remote struct {
					Address string `json:"address"`
				} `json:"remote"`
			} `json:"peer"`
			State string `json:"state"`
			Raw   struct {
				Attributes string `json:"attributes"`
			} `json:"raw"`
			Update struct {
				NLRI map[string][]struct {
					Action string   `json:"action"`
					NLRI   []string `json:"nlri"`
				} `json:"nlri"`
			} `json:"update"`
		} `json:"bgp"`
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.diagnosticSequence++
	if err := json.Unmarshal([]byte(event), &e); err != nil {
		s.failure = err
		return nil
	}
	if e.BGP.State == "down" {
		s.downs++
	}
	if e.BGP.Message.Type == eventState {
		s.recordDiagnosticLocked(receivedAt, "state", event)
	}
	if e.BGP.Peer.Remote.Address != addrLoopbackSecond {
		return nil
	}
	if e.BGP.Message.Type != eventUpdate {
		return nil
	}
	if e.BGP.Message.Direction != directionReceived {
		return nil
	}
	for family, operations := range e.BGP.Update.NLRI {
		if family != rfc8212FamilyIPv4Unicast {
			s.failure = fmt.Errorf("unexpected echoed family %q", family)
			return nil
		}
		for _, operation := range operations {
			for _, prefix := range operation.NLRI {
				switch operation.Action {
				case eventActionAdd:
					if len(s.adds) == 256 {
						s.failure = errors.New("RFC8212 wire observation limit exceeded")
						return nil
					}
					s.routes[prefix] = e.BGP.Raw.Attributes
					s.adds[prefix]++
				case eventActionDel:
					delete(s.routes, prefix)
				default:
					s.failure = fmt.Errorf("unexpected echoed action %q", operation.Action)
				}
			}
		}
	}
	s.writeSnapshotLocked()
	return nil
}

func (s *rfc8212ReloadWire) wait(ctx context.Context, prefixes ...string) error {
	if Poll(ctx, 80, liveStagesPollDelay, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.failure != nil {
			return true
		}
		if len(s.routes) != len(prefixes) {
			return false
		}
		for _, prefix := range prefixes {
			if _, ok := s.routes[prefix]; !ok {
				return false
			}
		}
		return true
	}) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.failure
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Errorf("wire routes=%v, want exactly %v", s.routes, prefixes)
}

func (s *rfc8212ReloadWire) path(ctx context.Context, prefix string, alternate bool) error {
	var lastErr error
	if Poll(ctx, 80, liveStagesPollDelay, func() bool {
		s.mu.Lock()
		encoded, exists := s.routes[prefix]
		s.mu.Unlock()
		if !exists {
			lastErr = fmt.Errorf("wire prefix %s absent", prefix)
			return false
		}
		attrs, err := hex.DecodeString(encoded)
		if err != nil {
			lastErr = err
			return false
		}
		attributeCase := prefix72First
		if alternate {
			attributeCase = policyFinalAlternatePrefix
		}
		lastErr = policyFinalWireAttributes(attributeCase, attrs)
		return lastErr == nil
	}) {
		return nil
	}
	return fmt.Errorf("wire path %s alternate=%t: %w", prefix, alternate, lastErr)
}

func rfc8212ReloadSessions(ctx context.Context, p *sdk.Plugin, before map[string]map[string]any, refreshDelta int64) error {
	if err := policyFinalSessions(ctx, p, 3); err != nil {
		return err
	}
	after, err := peerRows03(ctx, p, "*")
	if err != nil {
		return err
	}
	for address, prior := range before {
		current := after[address]
		for _, field := range []string{fieldLocalIP, "local-port", "remote-port", fieldConnectionsEstablished, "connections-dropped"} {
			if _, ok := prior[field]; !ok {
				return fmt.Errorf("%s omitted session identity %s", address, field)
			}
			if !reflect.DeepEqual(prior[field], current[field]) {
				return fmt.Errorf("%s changed %s: %v -> %v", address, field, prior[field], current[field])
			}
		}
	}
	oldRefresh, err := rfc8212ReloadCounter(before, "sent", "route-refresh")
	if err != nil {
		return err
	}
	newRefresh, err := rfc8212ReloadCounter(after, "sent", "route-refresh")
	if err != nil {
		return err
	}
	if newRefresh-oldRefresh != refreshDelta {
		return fmt.Errorf("source refresh requests %d -> %d, want delta %d", oldRefresh, newRefresh, refreshDelta)
	}
	return nil
}

func rfc8212ReloadInputDelta(ctx context.Context, p *sdk.Plugin, before map[string]map[string]any, delta int64) error {
	prior, err := rfc8212ReloadCounter(before, directionReceived, "updates")
	if err != nil {
		return err
	}
	return rfc8212ReloadWaitInput(ctx, p, prior, delta)
}

// rfc8212ReloadCounter reads the JSON counter produced by handleBgpPeerDetail
// for the observed peer, 127.0.0.1. Zero is a valid count, never a substitute
// for a missing peer, field or number.
func rfc8212ReloadCounter(rows map[string]map[string]any, direction, kind string) (int64, error) {
	peer := addrLoopback
	row, ok := rows[peer]
	if !ok {
		return 0, fmt.Errorf("counter peer %s absent from detail", peer)
	}
	messages, ok := row["messages"].(map[string]any)
	if !ok {
		return 0, fmt.Errorf("%s omitted messages object: %v", peer, row)
	}
	counters, ok := messages[direction].(map[string]any)
	if !ok {
		return 0, fmt.Errorf("%s omitted messages.%s object: %v", peer, direction, messages)
	}
	raw, ok := counters[kind]
	if !ok {
		return 0, fmt.Errorf("%s omitted messages.%s.%s counter", peer, direction, kind)
	}
	// peerRows03 decodes JSON into interface values, so numbers are float64.
	// The producer's counter is uint32: reject fractional and out-of-range data.
	number, ok := raw.(float64)
	if !ok {
		return 0, fmt.Errorf("%s messages.%s.%s is %T (%v), want uint32", peer, direction, kind, raw, raw)
	}
	if number < 0 {
		return 0, fmt.Errorf("%s messages.%s.%s is negative: %v", peer, direction, kind, number)
	}
	if number > float64(^uint32(0)) {
		return 0, fmt.Errorf("%s messages.%s.%s exceeds uint32: %v", peer, direction, kind, number)
	}
	count := uint32(number)
	if number != float64(count) {
		return 0, fmt.Errorf("%s messages.%s.%s is not an integer: %v", peer, direction, kind, number)
	}
	return int64(count), nil
}

func rfc8212ReloadInput(ctx context.Context, p *sdk.Plugin) (int64, error) {
	rows, err := peerRows03(ctx, p, addrLoopback)
	if err != nil {
		return 0, err
	}
	return rfc8212ReloadCounter(rows, directionReceived, "updates")
}

func rfc8212ReloadWaitInput(ctx context.Context, p *sdk.Plugin, prior, delta int64) error {
	want := prior + delta
	var after int64
	var queryErr error
	reached := Poll(ctx, 80, 250*time.Millisecond, func() bool {
		after, queryErr = rfc8212ReloadInput(ctx, p)
		if queryErr != nil {
			return true
		}
		return after >= want
	})
	if queryErr != nil {
		return fmt.Errorf("source UPDATE count after %d: %w", prior, queryErr)
	}
	if !reached {
		return fmt.Errorf("source UPDATE count %d -> %d, never reached exact delta %d", prior, after, delta)
	}
	if after != want {
		return fmt.Errorf("source UPDATE count %d -> %d, want exact delta %d", prior, after, delta)
	}
	return nil
}

func rfc8212ReloadBest(ctx context.Context, p *sdk.Plugin, prefix, owner string) error {
	var last any
	var queryErr error
	if Poll(ctx, 60, liveStagesPollDelay, func() bool {
		var answer struct {
			Routes []struct {
				Prefix     string `json:"prefix"`
				Attributes struct {
					Peer string `json:"peer"`
				} `json:"attributes"`
			} `json:"routes"`
		}
		var status string
		status, queryErr = Dispatch(ctx, p, "show rib | limit protocol bgp | limit prefix "+prefix+" | best", &answer)
		last = answer
		if queryErr != nil {
			return false
		}
		if status != statusDone {
			return false
		}
		if owner == "" {
			return len(answer.Routes) == 0
		}
		if len(answer.Routes) != 1 {
			return false
		}
		return answer.Routes[0].Prefix == prefix && answer.Routes[0].Attributes.Peer == owner
	}) {
		return nil
	}
	if queryErr == nil {
		return fmt.Errorf("eligible %s owner want %q: last=%v", prefix, owner, last)
	}
	return fmt.Errorf("eligible %s owner want %q: last=%v: %w", prefix, owner, last, queryErr)
}
