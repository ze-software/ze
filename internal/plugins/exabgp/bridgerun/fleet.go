// Design: docs/architecture/exabgp-bridge.md -- script runtime for an ExaBGP bus endpoint.
// Detail: script.go -- one script's fork, stdout batch reader, stdin writer, and single-run exit.
// Related: ../main_sdk.go -- the external wrapper that owns a Fleet.
//
// Safe for concurrent use.

package bridgerun

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/exabgp/bridge"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	busCmdSendBGP    = events.NamespaceCLI + ":send bgp"
	busMsgNegotiated = bgpevents.Namespace + ":" + bgpevents.EventNegotiated
	rawUpdatePrefix  = "upd "
)

// Dispatcher is the engine surface a Fleet needs: one command in, one answer
// out. *sdk.Plugin implements it, and a test implements it with a recorder.
type Dispatcher interface {
	DispatchCommand(ctx context.Context, command string) (string, json.RawMessage, error)
}

// ExitDispositionSetter is an optional engine surface a Dispatcher may
// implement so the wrapper can state its incarnation's runtime exit disposition
// ("keep" or "withdraw") when its script adopts API 4 or API 6. *sdk.Plugin
// implements it via SetExitDisposition.
type ExitDispositionSetter interface {
	SetExitDisposition(ctx context.Context, disposition string) error
}

// Script is one operator script the ExaBGP wrapper runs.
//
// Argv is the command already split into its executable and its arguments.
// Encoder is the script-side event encoding (`bridge.EncoderText` or
// `bridge.EncoderJSON`); every construction site states it explicitly because
// the zero value names no format. Forms holds any `--form` rendering modifiers.
// APIEndpoints maps ExaBGP process names to Ze bus endpoint names for
// `create neighbor ... api <process>`.
type Script struct {
	Name         string
	Argv         []string
	Encoder      bridge.Encoder
	Forms        FormSpecs
	APIEndpoints map[string]string
}

// Fleet runs the ExaBGP script(s) owned by one wrapper process.
//
// The sequence is New, optional SetOnExit/ApplyFilter, Start, Broadcast for
// each event, then Shutdown when the daemon stops, then Stop. Shutdown MUST
// come before the caller cancels the context it passed to Start, and the caller
// MUST cancel that context before calling Stop.
type Fleet struct {
	log     *slog.Logger
	scripts []*script
	wg      sync.WaitGroup

	// stopping tells each script runner that EOF is a daemon-initiated shutdown
	// rather than an unexpected script exit.
	stopping   bool
	onExit     func(exitCode int)
	capPeers   []string
	capNoPeers bool
	// receiveFilterSet, receiveNone, receiveDefault, and receiveAllowed mirror
	// the receive side of the participant's compiled bus filter so Broadcast
	// distinguishes subscribed unencodable events (Warn once per type) from
	// routine no-message envelopes (Debug).
	receiveFilterSet bool
	receiveNone      bool
	receiveDefault   bool
	receiveAllowed   map[string]bool
	// warnedUnencodable deduplicates unencodable subscribed-event warnings to
	// once per event type for the lifetime of this Fleet.
	warnedUnencodable map[string]bool
	mu                sync.Mutex

	// apiSetting is `exabgp.api.version` as a bridge.APIVersion: what each
	// script starts held to. Start reads it from the env, and a script's
	// `api version <v>` line moves it for this Fleet alone (E-5).
	apiSetting atomic.Uint32

	// sessions holds each peer's negotiated block for its UPDATE lines.
	sessions bridge.Sessions
}

// New builds a Fleet for the given scripts. It forks nothing: Start does.
func New(log *slog.Logger, families []string, scripts []Script) *Fleet {
	f := &Fleet{log: log}
	for _, s := range scripts {
		translator := bridge.Translator{
			Families:        families,
			OwnEndpointName: s.Name,
		}
		translator.SetAPIEndpointMap(s.APIEndpoints)
		f.scripts = append(f.scripts, newScript(log, translator, &f.apiSetting, s))
	}
	return f
}

// SetAPIEndpointMap installs endpoints as the ExaBGP process-name to Ze bus
// endpoint-name map on every script in this Fleet. Safe for concurrent use.
func (f *Fleet) SetAPIEndpointMap(endpoints map[string]string) {
	for _, s := range f.scripts {
		s.setAPIEndpointMap(endpoints)
	}
}

// SetOnExit registers a callback invoked when a script exits on its own (while
// the fleet is not stopping and ctx is not canceled), passing the script's
// process exit status so the wrapper exits with the same code (E-6, AC-45).
func (f *Fleet) SetOnExit(fn func(exitCode int)) {
	f.mu.Lock()
	f.onExit = fn
	f.mu.Unlock()
}

// notifyScriptExit invokes the registered onExit callback, if any.
func (f *Fleet) notifyScriptExit(exitCode int) {
	f.mu.Lock()
	fn := f.onExit
	f.mu.Unlock()
	if fn != nil {
		fn(exitCode)
	}
}

// ApplyFilter updates every script's send peer scope (`Translator.Peers` and
// `Translator.NoPeers`) and `bgp:negotiated` grant set from the participant's
// compiled bus filter. Safe for concurrent calls with Broadcast and script
// command translation.
func (f *Fleet) ApplyFilter(filter *rpc.BusParticipantFilter) {
	peers, noPeers := deriveSendScope(filter)
	negScope, negPeers := deriveNegotiatedGrant(filter)
	receiveNone, receiveDefault, receiveAllowed := deriveReceiveSubscription(filter)

	f.mu.Lock()
	f.capPeers = slices.Clone(peers)
	f.capNoPeers = noPeers
	f.receiveFilterSet = filter != nil
	f.receiveNone = receiveNone
	f.receiveDefault = receiveDefault
	f.receiveAllowed = receiveAllowed
	f.mu.Unlock()

	for _, s := range f.scripts {
		s.setFilter(peers, noPeers, negScope, negPeers)
	}
}

// CapabilityPeers returns a copy of the peer IP addresses scoped by `send > to`
// for Stage 3 capability declarations, or nil when send scope is unscoped
// (`SendToAll`) or empty.
func (f *Fleet) CapabilityPeers() []string {
	peers, _ := f.CapabilityScope()
	return peers
}

// CapabilityScope returns the peer IP addresses scoped by `send > to` for Stage
// 3 capability declarations together with noPeers. When noPeers is true (for
// example `send { to none; }` or `send { allow none; }`), the caller MUST emit
// zero capabilities rather than treating nil peers as global (Q-E9, R5).
func (f *Fleet) CapabilityScope() (peers []string, noPeers bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.capNoPeers {
		return nil, true
	}
	if len(f.capPeers) == 0 {
		return nil, false
	}
	return slices.Clone(f.capPeers), false
}

// TranslatorScope returns the first script's current `(Peers, NoPeers)` send
// scope, for inspection and tests.
func (f *Fleet) TranslatorScope() ([]string, bool) {
	if len(f.scripts) == 0 {
		return nil, false
	}
	tr := f.scripts[0].snapshotTranslator()
	return slices.Clone(tr.Peers), tr.NoPeers
}

// GrantsNegotiated reports whether the first script currently attaches the
// peer's negotiated block for the named peer address.
func (f *Fleet) GrantsNegotiated(peer string) bool {
	if len(f.scripts) == 0 {
		return false
	}
	return f.scripts[0].grantsNegotiated(peer)
}

// Count answers how many scripts this Fleet holds.
func (f *Fleet) Count() int { return len(f.scripts) }

// Start forks every script and starts the goroutines that serve it. It answers
// the first fork error and names the script that produced it, and logs that
// error at ERROR with the run command and the fix (script.logStartFailure).
//
// A script that started before the failing one keeps running, and Stop ends it.
func (f *Fleet) Start(ctx context.Context, d Dispatcher) error {
	setting, err := bridge.APIVersionFromEnv()
	if err != nil {
		return fmt.Errorf("exabgp-bridge: %w", err)
	}
	f.apiSetting.Store(uint32(setting))
	for _, s := range f.scripts {
		if s.api.Encoder() == bridge.EncoderUnspecified {
			return fmt.Errorf("exabgp-bridge: script %s: no encoder was set for it", s.name)
		}
		s.bindExitDisposition(ctx, d)
		if err := s.start(ctx); err != nil {
			s.logStartFailure(err)
			return fmt.Errorf("exabgp-bridge: script %s: %w", s.name, err)
		}
		drained := make(chan struct{})
		reaped := make(chan struct{})
		s.mu.Lock()
		s.drained = drained
		s.reaped = reaped
		s.mu.Unlock()

		f.wg.Add(2)
		go func() {
			defer f.wg.Done()
			s.runOnce(ctx, f, d, reaped)
		}()
		go func() {
			defer f.wg.Done()
			s.writeLoop(drained)
		}()
	}
	return nil
}

// Broadcast translates one ze event delivered by the bus and queues it for each
// script in this Fleet. The bus already filters which peer, message, and
// direction reach this endpoint (Q-E4), so Broadcast translates every BGP
// message it receives, applying each script's `bgp:negotiated` grant and
// `--form` settings.
func (f *Fleet) Broadcast(event string) {
	if strings.HasPrefix(event, rawUpdatePrefix) {
		f.broadcastRawUpdate(event)
		return
	}

	var zebgp map[string]any
	if err := json.Unmarshal([]byte(event), &zebgp); err != nil {
		f.log.Warn("exabgp-bridge: invalid JSON event", "error", err)
		return
	}
	if eventType := unencodableEnvelopeEventType(zebgp); eventType != "" {
		if f.isExplicitlySubscribedEvent(eventType) {
			f.warnUnencodableOnce(eventType)
			return
		}
		f.log.Debug("exabgp-bridge: event carries no BGP message", "event", event)
		return
	}
	read := bridge.ReadEvent(zebgp)
	if read.Kind == "" {
		f.log.Debug("exabgp-bridge: event carries no BGP message", "event", event)
		return
	}
	eventType := bgpevents.Namespace + ":" + read.Kind
	if !isEncodableBGPKind(read.Kind) {
		if f.isSubscribedEvent(eventType) {
			f.warnUnencodableOnce(eventType)
			return
		}
		f.log.Debug("exabgp-bridge: unsubscribed event cannot be encoded", "event_type", eventType)
		return
	}
	f.sessions.Note(&read)

	// Production wrappers always run one script per process; skip the
	// multi-script render cache and redundant slice copy on the common path.
	if len(f.scripts) == 1 {
		s := f.scripts[0]
		format := s.api.Format()
		forms := s.forms.For(read.Peer, read.Direction)
		variant := read.ForGrant(s.grantsNegotiated(read.Peer))
		if line := variant.Lines(format, forms, slogutil.DiscardLogger()); len(line) > 0 {
			s.sendOwned(line)
			return
		}
		if !isSilentTextEvent(format, read.Kind) {
			if f.isSubscribedEvent(eventType) {
				f.warnUnencodableOnce(eventType)
			}
		}
		return
	}

	// rendered[0] holds lines with the session negotiated block attached;
	// rendered[1] holds lines without it (Event.ForGrant).
	var rendered [2][bridge.FormsCount][bridge.FormatCount][]byte
	variants := [2]bridge.Event{read.ForGrant(true), read.ForGrant(false)}
	for _, s := range f.scripts {
		format := s.api.Format()
		forms := s.forms.For(read.Peer, read.Direction)
		grant := 0
		if !s.grantsNegotiated(read.Peer) {
			grant = 1
		}
		variant, cache := variants[grant], &rendered[grant][forms]
		line, ok := f.render(cache, format, forms, variant)
		if !ok {
			if !isSilentTextEvent(format, read.Kind) {
				if f.isSubscribedEvent(eventType) {
					f.warnUnencodableOnce(eventType)
				}
			}
			continue
		}
		s.send(line)
	}
}

// broadcastRawUpdate parses one positional space-delimited `base64` UPDATE line and
// queues the rendered ExaBGP line(s) for each script in this Fleet, caching
// per (grant, forms, format) slot identically to Broadcast.
func (f *Fleet) broadcastRawUpdate(event string) {
	var scratch [4096]byte
	raw, err := bridge.ReadBase64Update(event, scratch[:0])
	if err != nil {
		f.log.Warn("exabgp-bridge: invalid base64 update event", "code", codeDoctorInvalidBase64Update, "error", err)
		return
	}

	if len(f.scripts) == 1 {
		s := f.scripts[0]
		forms := s.forms.For(raw.Peer, raw.Direction())
		if line := f.sessions.RenderRawUpdate(raw, s.api.Format(), forms, s.grantsNegotiated(raw.Peer), f.log); len(line) > 0 {
			s.sendOwned(line)
		}
		return
	}

	var rendered [2][bridge.FormsCount][bridge.FormatCount][]byte
	for _, s := range f.scripts {
		forms := s.forms.For(raw.Peer, raw.Direction())
		grantNegotiated := s.grantsNegotiated(raw.Peer)
		grant := 0
		if !grantNegotiated {
			grant = 1
		}
		cache := &rendered[grant][forms]
		line, ok := f.renderRaw(cache, s.api.Format(), forms, grantNegotiated, raw)
		if !ok {
			continue
		}
		s.send(line)
	}
}

// renderRaw answers one base64 UPDATE in one format, rendering on the first
// script that asks for it and reusing the answer for any sibling script in the
// same (grant, forms, format) slot.
func (f *Fleet) renderRaw(cache *[bridge.FormatCount][]byte, format bridge.Format, forms bridge.Forms, grantNegotiated bool, raw bridge.RawUpdate) ([]byte, bool) {
	slot := format.Slot()
	if cache[slot] != nil {
		return cache[slot], len(cache[slot]) > 0
	}

	line := f.sessions.RenderRawUpdate(raw, format, forms, grantNegotiated, f.log)
	if line == nil {
		line = []byte{}
	}
	cache[slot] = line
	return line, len(line) > 0
}

// render answers the event in one format, rendering it on the first script that
// asks for it and reusing the answer for any sibling script in the same format.
func (f *Fleet) render(cache *[bridge.FormatCount][]byte, format bridge.Format, forms bridge.Forms, event bridge.Event) ([]byte, bool) {
	slot := format.Slot()
	if cache[slot] != nil {
		return cache[slot], len(cache[slot]) > 0
	}

	line := event.Lines(format, forms, slogutil.DiscardLogger())
	if line == nil {
		line = []byte{}
	}
	cache[slot] = line
	return line, len(line) > 0
}

// warnUnencodableOnce logs one warning per unencodable subscribed event type
// for this Fleet so repeated deliveries do not flood the log.
func (f *Fleet) warnUnencodableOnce(eventType string) {
	f.mu.Lock()
	if f.warnedUnencodable == nil {
		f.warnedUnencodable = make(map[string]bool)
	}
	if f.warnedUnencodable[eventType] {
		f.mu.Unlock()
		return
	}
	f.warnedUnencodable[eventType] = true
	f.mu.Unlock()

	f.log.Warn("exabgp-bridge: subscribed event cannot be encoded for ExaBGP scripts",
		"code", codeDoctorUnencodableEvent,
		"event_type", eventType)
}

// isSubscribedEvent reports whether this Fleet's receive filter admits
// eventType. Before ApplyFilter runs (or when given a nil filter), every
// delivered BGP event type is treated as subscribed.
func (f *Fleet) isSubscribedEvent(eventType string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.receiveFilterSet {
		return true
	}
	if f.receiveNone {
		return false
	}
	if allowed, ok := f.receiveAllowed[eventType]; ok {
		return allowed
	}
	if ns, _, hasSep := strings.Cut(eventType, ":"); hasSep {
		if allowed, ok := f.receiveAllowed[ns]; ok {
			return allowed
		}
	}
	return f.receiveDefault
}

// isExplicitlySubscribedEvent reports whether ApplyFilter explicitly admitted
// eventType in ReceiveRules.
func (f *Fleet) isExplicitlySubscribedEvent(eventType string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.receiveFilterSet {
		return false
	}
	if f.receiveNone {
		return false
	}
	if allowed, ok := f.receiveAllowed[eventType]; ok {
		return allowed
	}
	if ns, _, hasSep := strings.Cut(eventType, ":"); hasSep {
		if allowed, ok := f.receiveAllowed[ns]; ok {
			return allowed
		}
	}
	return false
}

// isEncodableBGPKind reports whether kind is one of the BGP event kinds the
// ExaBGP bridge encoders support.
func isEncodableBGPKind(kind string) bool {
	switch kind {
	case bgpevents.EventState,
		bgpevents.EventFSM,
		bgpevents.EventSignal,
		bgpevents.EventUpdate,
		bgpevents.EventOpen,
		bgpevents.EventNotification,
		bgpevents.EventKeepalive,
		bgpevents.EventNegotiated,
		bgpevents.EventRefresh:
		return true
	default:
		return false
	}
}

// isSilentTextEvent reports whether format intentionally emits no line for
// kind. ExaBGP's text encoder writes nothing for negotiated, fsm, and signal.
func isSilentTextEvent(format bridge.Format, kind string) bool {
	if format != bridge.FormatV4Text {
		return false
	}
	switch kind {
	case bgpevents.EventNegotiated, bgpevents.EventFSM, bgpevents.EventSignal:
		return true
	default:
		return false
	}
}

// unencodableEnvelopeEventType extracts a non-BGP bus event type from a JSON
// envelope before bridge.ReadEvent inspects it, so a non-BGP message carrying
// `message.type` is not misclassified under the `bgp:` namespace. Envelopes
// with no `type` or with `type: "bgp"` return "".
func unencodableEnvelopeEventType(zebgp map[string]any) string {
	rootType, _ := zebgp["type"].(string)
	if rootType == "" {
		return ""
	}
	if rootType == bgpevents.Namespace {
		return ""
	}
	if isEncodableBGPKind(rootType) {
		return ""
	}
	if msg, ok := zebgp["message"].(map[string]any); ok {
		if sub, ok := msg["type"].(string); ok {
			if sub != "" {
				return rootType + ":" + sub
			}
		}
	}
	if sub, ok := zebgp["event"].(string); ok {
		if sub != "" {
			return rootType + ":" + sub
		}
	}
	return rootType
}

// deriveReceiveSubscription extracts the receive allow-set from filter for
// unencodable subscribed-event warnings.
func deriveReceiveSubscription(filter *rpc.BusParticipantFilter) (none, allowDefault bool, rules map[string]bool) {
	if filter == nil {
		return false, true, nil
	}
	if filter.ReceiveNone {
		return true, false, nil
	}
	if filter.ReceiveFromNone {
		return true, false, nil
	}
	if len(filter.ReceiveRules) > 0 {
		rules = make(map[string]bool, len(filter.ReceiveRules))
		for _, rule := range filter.ReceiveRules {
			if !rule.Allowed {
				rules[rule.Message] = false
				continue
			}
			if rule.TargetNone {
				rules[rule.Message] = false
				continue
			}
			rules[rule.Message] = true
		}
	}
	allowDefault = filter.ReceiveAll && filter.ReceiveFromAll
	return false, allowDefault, rules
}

// Shutdown writes every script ExaBGP's shutdown line (bridge.ShutdownLine),
// closes each started script's queue, and waits up to shutdownWait for each
// child to read the line and exit on its stdin EOF.
//
// Shutdown MUST be called before Stop, and before the caller cancels the
// context passed to Start.
func (f *Fleet) Shutdown() {
	f.mu.Lock()
	f.stopping = true
	f.mu.Unlock()

	var started []*script
	for _, s := range f.scripts {
		if drained, _ := s.ended(); drained == nil {
			continue
		}
		line, err := bridge.ShutdownLine(s.api.Format())
		if err != nil {
			f.log.Warn("exabgp-bridge: the shutdown line could not be written", "script", s.name, "error", err)
			s.closeQueue()
		} else {
			s.closeWithShutdown(line)
		}
		started = append(started, s)
	}

	bound := time.NewTimer(shutdownWait)
	defer bound.Stop()

	for i, s := range started {
		drained, reaped := s.ended()
		if !untilEnded(bound.C, drained) {
			f.lateAtShutdown(started[i:])
			return
		}
		if !untilEnded(bound.C, reaped) {
			f.lateAtShutdown(started[i:])
			return
		}
	}
}

// shutdownWait bounds how long Fleet.Shutdown waits, for the whole fleet, for
// the scripts to receive the shutdown line and exit on their EOF.
const shutdownWait = time.Second

// untilEnded answers true once ended is closed, and false if the bound fires
// first.
func untilEnded(bound <-chan time.Time, ended <-chan struct{}) bool {
	select {
	case <-ended:
		return true
	default:
	}
	select {
	case <-ended:
		return true
	case <-bound:
		return false
	}
}

// lateAtShutdown logs each script Shutdown stopped waiting for.
func (f *Fleet) lateAtShutdown(late []*script) {
	for _, s := range late {
		f.log.Warn("exabgp-bridge: script still running when the shutdown wait ended; it is killed and may not have read the shutdown line",
			"script", s.name, "bound", shutdownWait)
	}
}

// Stop closes every script's stdin queue and waits for every goroutine this
// Fleet started. It MUST be called after the context passed to Start is
// canceled, and MAY be called when Start failed.
func (f *Fleet) Stop() {
	f.mu.Lock()
	f.stopping = true
	f.mu.Unlock()

	for _, s := range f.scripts {
		s.closeQueue()
	}
	f.wg.Wait()

	for _, s := range f.scripts {
		s.reportDrops()
	}
}

// stopped answers whether Shutdown or Stop has been called.
func (f *Fleet) stopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopping
}

// deriveSendScope extracts the sorted peer IP scope and NoPeers flag from a
// participant's compiled bus filter.
func deriveSendScope(filter *rpc.BusParticipantFilter) (peers []string, noPeers bool) {
	if filter == nil {
		return nil, false
	}
	if filter.SendNone {
		return nil, true
	}
	if filter.SendToNone {
		return nil, true
	}

	// Prefer the explicit `cli:send bgp` rule when present, since route
	// announcements and withdrawals dispatch under that prefix (Q-T5).
	// When `cli:send bgp` is disallowed by `send > allow` (Allowed == false)
	// while target peers remain in scope, preserve those peer addresses so the
	// translator still dispatches `send bgp ...` to the daemon, where the bus
	// send gate refuses it and increments `ze_bus_send_refused_total`.
	for _, rule := range filter.SendRules {
		if rule.Message != busCmdSendBGP {
			continue
		}
		if rule.TargetNone {
			return nil, true
		}
		if rule.TargetAll {
			return nil, false
		}
		addrs := collectTargetAddresses(rule.Targets)
		if len(addrs) > 0 {
			return addrs, false
		}
		if rule.Allowed {
			return nil, true
		}
		// Disallowed rule with empty Targets: fall through to filter.SendToAll
		// and remaining send rules' targets so daemon-side send gating still runs.
		break
	}

	if filter.SendToAll {
		return nil, false
	}

	seen := make(map[string]struct{})
	for _, rule := range filter.SendRules {
		if !rule.Allowed {
			continue
		}
		if rule.TargetNone {
			continue
		}
		if rule.TargetAll {
			return nil, false
		}
		for _, target := range rule.Targets {
			if target.Address != "" {
				seen[target.Address] = struct{}{}
			}
		}
	}
	if len(seen) == 0 {
		return nil, true
	}
	addrs := make([]string, 0, len(seen))
	for addr := range seen {
		addrs = append(addrs, addr)
	}
	slices.Sort(addrs)
	return addrs, false
}

// collectTargetAddresses extracts sorted unique non-empty IP addresses from a
// rule's resolved bus targets.
func collectTargetAddresses(targets []rpc.BusFilterTarget) []string {
	seen := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if target.Address != "" {
			seen[target.Address] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	addrs := make([]string, 0, len(seen))
	for addr := range seen {
		addrs = append(addrs, addr)
	}
	slices.Sort(addrs)
	return addrs
}

// deriveNegotiatedGrant determines which peers grant `bgp:negotiated` to this
// endpoint, controlling Event.ForGrant during Broadcast.
func deriveNegotiatedGrant(filter *rpc.BusParticipantFilter) (negotiatedScope, map[netip.Addr]bool) {
	if filter == nil {
		return negotiatedAll, nil
	}
	if filter.ReceiveNone {
		return negotiatedNone, nil
	}
	if filter.ReceiveFromNone {
		return negotiatedNone, nil
	}
	for _, rule := range filter.ReceiveRules {
		if rule.Message != busMsgNegotiated {
			continue
		}
		if !rule.Allowed {
			return negotiatedNone, nil
		}
		if rule.TargetNone {
			return negotiatedNone, nil
		}
		if rule.TargetAll {
			return negotiatedAll, nil
		}
		peers := make(map[netip.Addr]bool, len(rule.Targets))
		for _, target := range rule.Targets {
			if target.Address == "" {
				continue
			}
			if addr, err := netip.ParseAddr(target.Address); err == nil {
				peers[addr] = true
			}
		}
		if len(peers) == 0 {
			return negotiatedNone, nil
		}
		return negotiatedPeers, peers
	}
	if filter.ReceiveAll && filter.ReceiveFromAll {
		return negotiatedAll, nil
	}
	return negotiatedNone, nil
}
