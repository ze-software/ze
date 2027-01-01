// Design: docs/research/vpp-deployment-reference.md -- VPP FIB route programming
// Detail: backend.go -- GoVPP backend and mock for testing
// Detail: batcher.go -- coalescing and bounded-chunk IP route batcher
// Detail: tables.go -- the VPP table of each route table
// Detail: doctor_refused.go -- reports the routes refused for the table they name
// Detail: route_failure.go -- the record of the routes VPP does not hold as Ze wants them
// Detail: drift.go -- compares VPP with what it acknowledged
// Related: ../../../component/sysrib/stalesweep/schedule.go -- when the stale routes of each network instance are swept
//
// fib-vpp subscribes to (system-rib, best-change) on the EventBus and programs
// VPP's FIB directly via GoVPP binary API. Mirrors the fib-p4/fib-kernel pattern
// with a GoVPP backend instead of noop/netlink.
package fibvpp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/config/segmentrouting"
	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/component/sysrib/stalesweep"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errFibVppConfigSectionMissingFib  = errors.New("fib-vpp: config section missing 'fib' root")
	errFibVppConfigSectionMissingFib2 = errors.New("fib-vpp: config section missing 'fib/vpp' subtree")
	errFibVppConfigSectionMissingSR   = errors.New("fib-vpp: config section missing 'segment-routing' root")
	errFibVppConfigSectionMissingSRv6 = errors.New("fib-vpp: config section missing 'segment-routing/srv6' subtree")
	errFibVPPNotStarted               = errors.New("show fib vpp: the fib-vpp plugin has not finished " +
		"starting, so it has no FIB writer to read installed routes from; retry 'show fib vpp' " +
		"once startup completes")
	errFibVPPNoConnector = errors.New("fib-vpp: the vpp component is not running, so there is no " +
		"GoVPP connection to program routes through; configure 'vpp { }' and run 'ze doctor' " +
		"to see why VPP is not ready")
	errActionUnknown = errors.New("fib-vpp: the change names no action this writer knows")
	errNoMPLSBackend = errors.New("fib-vpp: the writer has no MPLS backend for a labeled route")
	errNoSRv6Backend = errors.New("fib-vpp: the writer has no SRv6 backend for an SRv6 route")
)

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setFibVPPLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// eventBusPtr stores the EventBus instance.
var eventBusPtr atomic.Pointer[ze.EventBus]

func setFibVPPEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

// fibVPPConfig holds parsed fib/vpp and segment-routing/srv6 config values.
type fibVPPConfig struct {
	tableID         uint32
	batchSize       uint16
	batchIntervalMs uint16
	srv6Locator     string
	srv6Locators    segmentrouting.LocatorSet
}

func defaultFibVPPConfig() fibVPPConfig {
	return fibVPPConfig{
		tableID:         0,
		batchSize:       defaultBatchSize,
		batchIntervalMs: defaultBatchIntervalMs,
	}
}

// newFibVPPConfigTx returns fib-vpp's side of the config transaction on the
// SDK's one helper: start, a reload's apply and its rollback each hand apply
// the parsed config. apply MUST be safe beside the restart that reads table-id,
// and MUST NOT wait for that restart: it lasts as long as VPP takes to answer,
// and an apply has one second. table-id reaches VPP when the next writer opens
// (and doctor_table.go reports the difference until then); batch-size and
// batch-interval-ms apply live without restarting VPP.
func newFibVPPConfigTx(apply func(cfg fibVPPConfig)) *sdk.ConfigTx[fibVPPConfig] {
	return sdk.NewConfigTx(defaultFibVPPConfig(), parseFibVPPSections, func(cfg fibVPPConfig) error {
		apply(cfg)
		return nil
	})
}

// parseFibVPPSections reads the fib/vpp and segment-routing/srv6 sections out
// of the ones the engine delivers. It reports present false when none has
// either root: a route producer loads the writer without the blocks, and a
// reload of unrelated roots changes nothing here. Because fib-vpp declares
// ConfigReads: ["segment-routing/srv6"], reloadConfigSections delivers both
// roots whole whenever either changes; a removed block arrives as `{}` and
// restores only that root's defaults without clobbering the other root.
// The config transaction and verifyFibVPPConfig both read through here, so a
// configuration one refuses the other refuses with the same words.
func parseFibVPPSections(sections []sdk.ConfigSection) (fibVPPConfig, bool, error) {
	cfg := defaultFibVPPConfig()
	present := false
	for _, s := range sections {
		switch s.Root {
		case configRoot:
			present = true
			switch s.Data {
			case "", "{}":
				defaults := defaultFibVPPConfig()
				cfg.tableID = defaults.tableID
				cfg.batchSize = defaults.batchSize
				cfg.batchIntervalMs = defaults.batchIntervalMs
				cfg.srv6Locator = ""
				continue
			}
			parsed, err := parseFibVPPConfigSection(s.Data)
			if err != nil {
				return fibVPPConfig{}, false, err
			}
			cfg.tableID = parsed.tableID
			cfg.batchSize = parsed.batchSize
			cfg.batchIntervalMs = parsed.batchIntervalMs
			cfg.srv6Locator = parsed.srv6Locator
		case segmentrouting.SRv6SectionPath:
			present = true
			switch s.Data {
			case "", "{}":
				cfg.srv6Locators = segmentrouting.LocatorSet{}
				continue
			}
			locators, err := parseSRv6ConfigSection(s.Data)
			if err != nil {
				return fibVPPConfig{}, false, err
			}
			cfg.srv6Locators = locators
		}
	}
	return cfg, present, nil
}

// parseSRv6ConfigSection parses a wrapped segment-routing/srv6 ConfigSection
// delivered by the plugin server (`{"segment-routing":{"srv6":{...}}}`) via
// segmentrouting.ParseSRv6Section.
func parseSRv6ConfigSection(data string) (segmentrouting.LocatorSet, error) {
	var outer map[string]any
	if err := json.Unmarshal([]byte(data), &outer); err != nil {
		return segmentrouting.LocatorSet{}, fmt.Errorf("fib-vpp: parse wrapped segment-routing/srv6 config: %w", err)
	}
	if len(outer) == 0 {
		return segmentrouting.LocatorSet{}, nil
	}
	rawSR, ok := outer[segmentrouting.SectionRoot]
	if !ok {
		return segmentrouting.LocatorSet{}, errFibVppConfigSectionMissingSR
	}
	if rawSR == nil {
		return segmentrouting.LocatorSet{}, nil
	}
	srMap, ok := rawSR.(map[string]any)
	if !ok {
		return segmentrouting.LocatorSet{}, fmt.Errorf("fib-vpp: segment-routing container has unexpected type %T", rawSR)
	}
	rawSRv6, ok := srMap[segmentrouting.SRv6Container]
	if !ok {
		return segmentrouting.LocatorSet{}, errFibVppConfigSectionMissingSRv6
	}
	if rawSRv6 == nil {
		return segmentrouting.LocatorSet{}, nil
	}
	srv6Map, ok := rawSRv6.(map[string]any)
	if !ok {
		return segmentrouting.LocatorSet{}, fmt.Errorf("fib-vpp: segment-routing/srv6 container has unexpected type %T", rawSRv6)
	}
	return segmentrouting.ParseSRv6Section(srv6Map)
}

// verifyFibVPPConfig refuses in `ze config validate` the configurations the
// plugin refuses at commit and at start.
func verifyFibVPPConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseFibVPPSections(sections)
	return err
}

// parseFibVPPConfigSection parses a wrapped fib-vpp config section delivered
// by the plugin-server ExtractConfigSubtree helper. For ConfigRoots "fib/vpp"
// the helper wraps the subtree as `{"fib":{"vpp":{...}}}`. This function
// unwraps both levels and delegates to parseFibVPPConfig.
//
// parseFibVPPSections calls it for the plugin callbacks. Use parseFibVPPConfig
// directly from tests or callers that already hold the inner subtree.
func parseFibVPPConfigSection(data string) (*fibVPPConfig, error) {
	var outer map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &outer); err != nil {
		return nil, fmt.Errorf("fib-vpp: parse wrapped config: %w", err)
	}
	fibRaw, ok := outer["fib"]
	if !ok {
		return nil, errFibVppConfigSectionMissingFib
	}
	var fib map[string]json.RawMessage
	if err := json.Unmarshal(fibRaw, &fib); err != nil {
		return nil, fmt.Errorf("fib-vpp: parse fib container: %w", err)
	}
	vppRaw, ok := fib["vpp"]
	if !ok {
		return nil, errFibVppConfigSectionMissingFib2
	}
	return parseFibVPPConfig(string(vppRaw))
}

const (
	leafTableID         = "table-id"
	leafBatchSize       = "batch-size"
	leafBatchIntervalMs = "batch-interval-ms"
	leafSRv6            = "srv6"
	leafSRv6Locator     = "locator"
)

// parseFibVPPConfig extracts fib-vpp settings from config section JSON.
func parseFibVPPConfig(data string) (*fibVPPConfig, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil, fmt.Errorf("fib-vpp config: %w", err)
	}
	known := map[string]bool{
		leafTableID:         true,
		leafBatchSize:       true,
		leafBatchIntervalMs: true,
		leafSRv6:            true,
	}
	for k := range raw {
		if !known[k] {
			return nil, fmt.Errorf("fib-vpp config: unknown key %q", k)
		}
	}

	cfg := defaultFibVPPConfig()
	if v, ok := raw[leafTableID]; ok {
		s := strings.Trim(string(v), `"`)
		n, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("fib-vpp table-id: %w", err)
		}
		cfg.tableID = uint32(n)
		if err := refuseInstanceTable(cfg.tableID); err != nil {
			return nil, err
		}
	}
	if v, ok := raw[leafBatchSize]; ok {
		n, err := parseBoundedLeaf(v, leafBatchSize, minBatchSize, maxBatchSize, defaultBatchSize)
		if err != nil {
			return nil, err
		}
		cfg.batchSize = n
	}
	if v, ok := raw[leafBatchIntervalMs]; ok {
		n, err := parseBoundedLeaf(v, leafBatchIntervalMs, minBatchIntervalMs, maxBatchIntervalMs, defaultBatchIntervalMs)
		if err != nil {
			return nil, err
		}
		cfg.batchIntervalMs = n
	}
	if v, ok := raw[leafSRv6]; ok {
		locator, err := parseFibVPPSRv6Config(v)
		if err != nil {
			return nil, err
		}
		cfg.srv6Locator = locator
	}
	return &cfg, nil
}

// parseFibVPPSRv6Config extracts the optional fib/vpp/srv6 container, accepting
// only the locator selector leaf.
func parseFibVPPSRv6Config(data json.RawMessage) (string, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", fmt.Errorf("fib-vpp srv6 config: %w", err)
	}
	for k := range raw {
		if k != leafSRv6Locator {
			return "", fmt.Errorf("fib-vpp srv6 config: unknown key %q", k)
		}
	}
	v, ok := raw[leafSRv6Locator]
	// refuse-by-default: guards parseFibVPPConfig -- an absent locator leaf leaves the explicit VPP locator selector unset
	if !ok {
		return "", nil
	}
	var locator string
	if err := json.Unmarshal(v, &locator); err != nil {
		return "", fmt.Errorf("fib-vpp srv6 locator: %w", err)
	}
	locator = strings.TrimSpace(locator)
	if locator == "" {
		return "", opererr.New(
			"fib vpp srv6 locator is empty",
			"fib vpp srv6 locator must name a configured locator under segment-routing srv6 locator",
			"set fib vpp srv6 locator <name>",
		)
	}
	return locator, nil
}

// parseBoundedLeaf parses a JSON string or number into a uint16 within
// [minVal, maxVal], refusing out-of-range or non-numeric values with an
// operator error naming the leaf, allowed range, and fix command.
func parseBoundedLeaf(raw json.RawMessage, leaf string, minVal, maxVal, example uint16) (uint16, error) {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, `"`) {
		var unquoted string
		if err := json.Unmarshal(raw, &unquoted); err != nil {
			return 0, batchLeafRangeError(leaf, s, minVal, maxVal, example)
		}
		s = strings.TrimSpace(unquoted)
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, batchLeafRangeError(leaf, s, minVal, maxVal, example)
	}
	if n < uint64(minVal) {
		return 0, batchLeafRangeError(leaf, s, minVal, maxVal, example)
	}
	if n > uint64(maxVal) {
		return 0, batchLeafRangeError(leaf, s, minVal, maxVal, example)
	}
	return uint16(n), nil
}

func batchLeafRangeError(leaf, got string, minVal, maxVal, example uint16) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("fib vpp ").Str(leaf).Str(" ").Str(got).Str(" is outside ").
		Uint32(uint32(minVal)).Str("..").Uint32(uint32(maxVal))
	why.Str("fib vpp ").Str(leaf).Str(" must be an integer between ").
		Uint32(uint32(minVal)).Str(" and ").Uint32(uint32(maxVal))
	fix.Str("set fib vpp ").Str(leaf).Byte(' ').Uint32(uint32(example))
	return opererr.New(problem.String(), why.String(), fix.String())
}

// incomingBatch aliases the (system-rib, best-change) payload type.
type incomingBatch = sysribevents.BestChangeBatch

// incomingChange aliases a single entry in an incoming batch.
type incomingChange = sysribevents.BestChangeEntry

// installedRoute tracks a route installed in VPP for correct flush/delete.
type installedRoute struct {
	nextHop string
}

// srv6Refusal records why one SRv6 service route was not programmed into VPP.
type srv6Refusal struct {
	sid netip.Addr
	err error
	// former is true when err is a failed removal of what the main table left
	// in a former VPP table (removeFormerMain), and no route was refused.
	former bool
}

// fibVPP manages VPP FIB route programming. Every table number it keeps or
// passes on is a VPP table (vppChangeOf).
type fibVPP struct {
	installed     map[srv6RouteKey]installedRoute // (prefix, table) -> ordinary state
	mplsInstalled map[srv6RouteKey]bool           // (prefix, table) -> owned labeled route
	srv6Installed map[srv6RouteKey]bool           // (prefix, table) -> owned SRv6 steering
	// srv6TableID is fib.vpp.table-id, the VPP table of the main route table:
	// where its routes go, and where the outer IPv6 header of every SRv6
	// policy is looked up.
	srv6TableID    uint32
	srv6RestoreErr error
	srv6Refusals   map[srv6RouteKey]srv6Refusal
	// tableRefusals holds each route vppChangeOf refused, for the
	// fib-vpp-refused-routes doctor check (doctor_refused.go).
	tableRefusals map[routeTableKey]tableRefusal
	// routeFailures holds each route VPP does not hold as Ze wants it, until a
	// later change of the route succeeds (route_failure.go).
	routeFailures map[srv6RouteKey]routeFailure
	// labelOwners maps each swap/pop in-label this writer installed to the
	// source that owns it.
	labelOwners map[uint32]uint16
	// labelTableReady records that MPLS table 0 exists on this connection.
	labelTableReady bool
	// labelStale holds the label routes MPLS table 0 carried when this
	// writer opened, before it asked for the replay: what a previous writer
	// left behind. sweepStaleLabels removes the ones no source re-claimed.
	// labelSweepFailures keeps each one VPP would not remove, and
	// labelDumpErr why table 0 could not be read, for the doctor check.
	labelStale         []labelPosition
	labelSweepFailures map[labelPosition]error
	labelDumpErr       error
	// labelReplayToken is the targeted (mpls-fib, replay-request) token this
	// writer minted when it opened; a replay batch carrying another token is
	// another writer's. Set before the writer is published, then read only.
	labelReplayToken uint64
	// sysribReplayToken is the token of the (system-rib, replay-request) this
	// writer sends as it starts. Its answer ends the wait of recoveryPending.
	sysribReplayToken uint64
	// adoptedMark, when non-nil, carries the retired writer's IP/push/label
	// ownership records so form (1) adoption sweeps without dumping VPP (D-7).
	adoptedMark *adoptedMarks
	// replayCompleted is true once that request was answered and every route
	// that came before the answer was sent to VPP. replayActivity records that a
	// part of a replay came since the retry last looked.
	replayCompleted atomic.Bool
	replayActivity  atomic.Bool
	resolveVPPIndex func(string) (uint32, error)
	// ipTableID is the fib.vpp.table-id this writer opened with, which the
	// fib-vpp-table-id doctor check compares with the committed one.
	ipTableID     uint32
	pathMTUWarned bool
	// replayOver is true once every network instance was swept, so no protocol
	// has a route left to announce again (finishReplayWindow).
	replayOver bool
	retired    bool // prevents an old subscription racing reconnect reconciliation
	// routes is the VPP FIB source this writer's IP routes and labeled pushes
	// are installed under, and the record of what a previous writer left
	// under it (routesource.go). nil for a writer over a mock backend, which
	// holds no VPP to sweep.
	routes *routeSource
	// openCheckChannel opens a channel for one drift check, which MUST close it,
	// and beginLongRead declares that check to the alive test of the connection.
	// Both are set before the writer is published, and nil for a writer that holds
	// no connector.
	openCheckChannel func() (*writerChannel, error)
	beginLongRead    func(name string) (end func())

	batcher     *routeBatcher
	backend     vppBackend
	mplsBackend mplsBackend
	srv6Backend srv6Backend
	now         func() time.Time
	mu          sync.RWMutex
}

func (f *fibVPP) nowTime() time.Time {
	if f != nil {
		if f.now != nil {
			return f.now()
		}
	}
	return time.Now()
}

// adoptedMarks holds the retired writer's in-memory forwarding ownership so an
// adopting writer can mark stale routes and labels without issuing dumps (D-7).
type adoptedMarks struct {
	ipKeys []ipRouteKey
	// hidden is the prefixes another source forwarded when the retired writer read
	// VPP and that it had not swept yet. Nobody knows of a leftover there.
	hidden []ipRouteKey
	labels []labelPosition
}

func newFibVPP(backend vppBackend) *fibVPP {
	return &fibVPP{
		installed:         make(map[srv6RouteKey]installedRoute),
		mplsInstalled:     make(map[srv6RouteKey]bool),
		srv6Installed:     make(map[srv6RouteKey]bool),
		srv6Refusals:      make(map[srv6RouteKey]srv6Refusal),
		labelOwners:       make(map[uint32]uint16),
		sysribReplayToken: sysribevents.NewReplayToken(),
		resolveVPPIndex:   iface.ResolveVPPIndex,
		backend:           backend,
		now:               time.Now,
	}
}

// snapshotAdoptedMarks copies the writer's owned IP routes, labeled pushes,
// uncertain held failures, un-swept IP stale and hidden keys, and MPLS label entries so
// an adopting writer can sweep what left while fenced without dumping VPP (D-7).
func (f *fibVPP) snapshotAdoptedMarks() adoptedMarks {
	f.mu.RLock()
	defer f.mu.RUnlock()

	ipSeen := make(map[ipRouteKey]struct{}, len(f.installed)+len(f.mplsInstalled))
	addIP := func(table uint32, prefix netip.Prefix) {
		ipSeen[ipRouteKey{table: table, prefix: prefix}] = struct{}{}
	}
	for k := range f.installed {
		addIP(k.table, k.prefix)
	}
	for k := range f.mplsInstalled {
		addIP(k.table, k.prefix)
	}
	for k, failure := range f.routeFailures {
		if failure.mayHold {
			addIP(k.table, k.prefix)
		}
	}
	var hidden []ipRouteKey
	if f.routes != nil {
		hidden = f.routes.hiddenKeys(func(uint32) bool { return true })
		f.routes.mu.Lock()
		for k := range f.routes.stale {
			ipSeen[k] = struct{}{}
		}
		for k := range f.routes.failures {
			ipSeen[k] = struct{}{}
		}
		f.routes.mu.Unlock()
	}
	ipKeys := make([]ipRouteKey, 0, len(ipSeen))
	for k := range ipSeen {
		ipKeys = append(ipKeys, k)
	}
	slices.SortFunc(ipKeys, ipRouteKey.compare)

	labelSeen := make(map[labelPosition]struct{}, len(f.labelOwners)*2+len(f.labelStale))
	for inLabel := range f.labelOwners {
		labelSeen[labelPosition{inLabel: inLabel, eos: 1}] = struct{}{}
		labelSeen[labelPosition{inLabel: inLabel, eos: 0}] = struct{}{}
	}
	for _, p := range f.labelStale {
		labelSeen[p] = struct{}{}
	}
	for p := range f.labelSweepFailures {
		labelSeen[p] = struct{}{}
	}
	labels := make([]labelPosition, 0, len(labelSeen))
	for p := range labelSeen {
		labels = append(labels, p)
	}
	slices.SortFunc(labels, func(a, b labelPosition) int {
		if c := cmp.Compare(a.inLabel, b.inLabel); c != 0 {
			return c
		}
		return cmp.Compare(a.eos, b.eos)
	})
	return adoptedMarks{ipKeys: ipKeys, hidden: hidden, labels: labels}
}

// recoveryPending implements vpp.RecoveryCondition for fib-vpp (D-4): returns
// pending=true while replay-complete + batcher drain have not finished or while
// any route has failureUnanswered or failureNotCarriedOut with its interface
// present in VPP; failureRefused is an answer and holds nothing open.
func (f *fibVPP) recoveryPending() (bool, string) {
	if f == nil {
		return true, "fib-vpp writer not open"
	}
	if !f.replayCompleted.Load() {
		return true, "waiting for system-rib/replay-complete"
	}
	resolveIdx := f.resolveVPPIndex
	if resolveIdx == nil {
		resolveIdx = iface.ResolveVPPIndex
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, failure := range f.routeFailures {
		if failure.reason == failureUnanswered {
			return true, "route installation unanswered by VPP"
		}
		if failure.reason == failureNotCarriedOut {
			if len(failure.interfaces) == 0 {
				return true, "route installation was not carried out"
			}
			allPresent := true
			for _, name := range failure.interfaces {
				if _, err := resolveIdx(name); err != nil {
					allPresent = false
					break
				}
			}
			if allPresent {
				return true, "route awaiting application on present interface"
			}
		}
	}
	return false, ""
}

// recordSRv6RefusalLocked records why the route at key was refused.
// Caller MUST hold f.mu.
func (f *fibVPP) recordSRv6RefusalLocked(key srv6RouteKey, sid netip.Addr, err error) {
	f.storeSRv6RefusalLocked(key, srv6Refusal{sid: sid, err: err})
}

// storeSRv6RefusalLocked stores refusal for (prefix, table) so fib-vpp-srv6
// reports it until a later install, replace, or withdrawal clears it.
// Caller MUST hold f.mu.
func (f *fibVPP) storeSRv6RefusalLocked(key srv6RouteKey, refusal srv6Refusal) {
	if f.srv6Refusals == nil {
		f.srv6Refusals = make(map[srv6RouteKey]srv6Refusal)
	}
	f.srv6Refusals[key] = refusal
}

// handleSRv6WithoutStoreLocked handles an SRv6 change when no persistent daemon
// store is configured, before processSRv6Change can touch b.store. It reports
// whether the change is fully handled, so the caller applies nothing for it, and
// then the error of a change that was not applied. Caller MUST hold f.mu.
func (f *fibVPP) handleSRv6WithoutStoreLocked(c *vppChange, storeErr error) (bool, error) {
	key := c.key()
	switch c.Action.Verb() {
	case routeaction.VerbInstall, routeaction.VerbReplace:
		f.recordSRv6RefusalLocked(key, c.SRv6SID, storeErr)
		logger().Error("fib-vpp: SRv6 service route refused because durable daemon state is unavailable; run 'ze init', then restart ze",
			"prefix", key.prefix, "table", key.table, "sid", c.SRv6SID, "error", storeErr, "code", codeSRv6Refused)
		return true, storeErr
	case routeaction.VerbRemove:
		delete(f.srv6Refusals, key)
		if _, installed := f.installed[key]; installed {
			return false, nil
		}
		return !f.mplsInstalled[key], nil
	case routeaction.VerbSkip:
		// Unspecified and unknown actions do not change SRv6 forwarding.
		return true, errActionUnknown
	default:
		panic("BUG: invalid normalized route verb")
	}
}

// hasRichFields reports whether a change carries attributes beyond prefix+next-hop.
func (f *fibVPP) hasRichFields(c *vppChange) bool {
	// The plain backend writes the main table and looks the gateway up there.
	if c.TableID != f.srv6TableID {
		return true
	}
	if c.NextHopTableID != f.srv6TableID {
		return true
	}
	if !c.NextHop.IsValid() {
		return true
	}
	// The outgoing device counts: the plain backend takes an address alone and
	// has nowhere to put a device, so a route named by a device would reach VPP
	// with no path at all.
	return c.RouteType != 0 || c.Metric != 0 ||
		c.Interface != "" || c.Weight != 0 || len(c.ECMPPaths) > 0 || len(c.Backup) > 0
}

func changeToRichRoute(c *vppChange) vppRichRoute {
	return vppRichRoute{
		Prefix:         c.Prefix,
		NextHop:        c.NextHop,
		Interface:      c.Interface,
		Weight:         c.Weight,
		Labels:         c.Labels,
		RouteType:      c.RouteType,
		Metric:         c.Metric,
		TableID:        c.TableID,
		NextHopTableID: c.NextHopTableID,
		ECMPPaths:      c.ECMPPaths,
		Backup:         c.Backup,
	}
}

func changeToLabeledPush(c *vppChange) mplsPush {
	return mplsPush{
		prefix:         c.Prefix,
		nextHop:        c.NextHop,
		device:         c.Interface,
		labels:         c.Labels,
		tableID:        c.TableID,
		nextHopTableID: c.NextHopTableID,
	}
}

// singlePathPush reports whether c is one labeled path, which the MPLS push
// handler programs. An entry carrying ECMPPaths or Backup always takes the
// rich path so every member keeps its own next hop, preference, and label stack.
func (c *vppChange) singlePathPush() bool {
	if len(c.ECMPPaths) > 0 {
		return false
	}
	if len(c.Backup) > 0 {
		return false
	}
	return len(c.Labels) > 0
}

// isSinglePathMPLS reports whether c belongs to the single-path MPLS push
// handler rather than the IP route path. An announcement goes by what it asks
// for, so a route that lost its label becomes an IP route: the add replaces the
// labeled path in VPP. A withdrawal names no path, so it goes by what this
// writer holds.
func (f *fibVPP) isSinglePathMPLS(c *vppChange) bool {
	if c.Action.Verb() == routeaction.VerbRemove {
		return f.mplsInstalled[c.key()]
	}
	return c.singlePathPush()
}

// addVPPRoute dispatches to rich, multi-path, or single-path based on fields present.
func (f *fibVPP) addVPPRoute(c *vppChange) error {
	if f.hasRichFields(c) {
		return f.backend.addRichRoute(changeToRichRoute(c))
	}
	return f.backend.addRoute(c.Prefix, c.NextHop)
}

// replaceVPPRoute dispatches to rich, multi-path, or single-path replace.
func (f *fibVPP) replaceVPPRoute(c *vppChange) error {
	if f.hasRichFields(c) {
		return f.backend.replaceRichRoute(changeToRichRoute(c))
	}
	return f.backend.replaceRoute(c.Prefix, c.NextHop)
}

// delOrdinaryRoute removes the route at key from the VPP table key names.
func (f *fibVPP) delOrdinaryRoute(key srv6RouteKey) error {
	if key.table == f.srv6TableID {
		return f.backend.delRoute(key.prefix)
	}
	return f.backend.delRichRoute(key.prefix, key.table)
}

// delVPPRoute removes the route a withdrawal is for, from the table it names.
func (f *fibVPP) delVPPRoute(c *vppChange) error {
	key := c.key()
	if err := f.delOrdinaryRoute(key); err != nil {
		if !isNoSuchFIB(err) {
			return err
		}
		logger().Info("fib-vpp: ignoring NO_SUCH_FIB on route withdrawal; table already removed",
			"prefix", key.prefix, "table", key.table)
		delete(f.installed, key)
		delete(f.srv6Refusals, key)
		if key.table == f.srv6TableID {
			f.routes.claim(ipRouteKey{table: key.table, prefix: key.prefix})
		} else {
			f.purgeTableLocked(key.table)
		}
		return nil
	}
	delete(f.installed, key)
	delete(f.srv6Refusals, key)
	return nil
}

func isNoSuchFIB(err error) bool {
	return errors.Is(err, api.NO_SUCH_FIB)
}

// retireTables removes all VPP routes and tracked failures for each retired
// non-main route table before Zone 2 deletes its VPP IP table, and drops any
// queued batcher slots targeting those route tables.
func (f *fibVPP) retireTables(routeTables []uint32) {
	if f == nil {
		return
	}
	if len(routeTables) == 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retired {
		return
	}
	for _, rt := range routeTables {
		if rt == 0 {
			continue
		}
		if rt == mainRouteTable {
			continue
		}
		f.batcher.purgeTable(rt)
		vppTable, err := vppTableOf(rt, f.srv6TableID)
		if err != nil {
			continue
		}
		if vppTable == f.srv6TableID {
			continue
		}
		f.retireVPPTableLocked(vppTable)
	}
	if m := fibVPPMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(float64(len(f.installed)))
	}
}

// retireVPPTableLocked removes every VPP entry owned in vppTable and clears all
// tracking state for that table. Caller MUST hold f.mu.
func (f *fibVPP) retireVPPTableLocked(vppTable uint32) {
	for key := range f.installed {
		if key.table != vppTable {
			continue
		}
		if backend, ok := f.srv6Backend.(*govppSRv6Backend); ok && backend.fallbacks[key] != nil {
			if err := f.removeSRv6Fallback(key); err != nil && !isNoSuchFIB(err) {
				logger().Warn("fib-vpp: retire fallback failed",
					"code", codeRouteFailed, "prefix", key.prefix, "table", key.table, "error", err)
			}
			continue
		}
		if err := f.delOrdinaryRoute(key); err != nil && !isNoSuchFIB(err) {
			logger().Warn("fib-vpp: retire del failed",
				"code", codeRouteFailed, "prefix", key.prefix, "table", key.table, "error", err)
		}
	}
	if f.mplsBackend != nil {
		for key := range f.mplsInstalled {
			if key.table != vppTable {
				continue
			}
			if err := f.removeSRv6Fallback(key); err != nil && !isNoSuchFIB(err) {
				logger().Warn("fib-vpp: retire MPLS del failed",
					"code", codeRouteFailed, "prefix", key.prefix, "table", key.table, "error", err)
			}
		}
	}
	if f.srv6Backend != nil {
		for key := range f.srv6Installed {
			if key.table != vppTable {
				continue
			}
			if err := f.srv6Backend.delSRv6Steer(key.prefix, key.table); err != nil && !isNoSuchFIB(err) {
				logger().Warn("fib-vpp: retire SRv6 del failed",
					"code", codeSRv6Refused, "prefix", key.prefix, "table", key.table, "error", err)
			}
		}
	}
	f.purgeTableLocked(vppTable)
}

// purgeTableLocked removes every installed, failure, refusal, and stale record
// belonging to vppTable. Caller MUST hold f.mu.
func (f *fibVPP) purgeTableLocked(vppTable uint32) {
	for key := range f.installed {
		if key.table == vppTable {
			delete(f.installed, key)
		}
	}
	for key := range f.mplsInstalled {
		if key.table == vppTable {
			delete(f.mplsInstalled, key)
		}
	}
	for key := range f.srv6Installed {
		if key.table == vppTable {
			delete(f.srv6Installed, key)
		}
	}
	for key := range f.srv6Refusals {
		if key.table == vppTable {
			delete(f.srv6Refusals, key)
		}
	}
	for key := range f.routeFailures {
		if key.table == vppTable {
			delete(f.routeFailures, key)
		}
	}
	rt := routeTableOf(vppTable, f.srv6TableID)
	for key := range f.tableRefusals {
		if key.table == rt {
			delete(f.tableRefusals, key)
		}
	}
	f.routes.purgeTable(vppTable)
	if m := fibVPPMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(float64(len(f.installed)))
	}
}

// enqueueEvent delivers batch to the writer's batcher when active, or
// dispatches synchronously when no batcher loop is attached (direct unit
// tests) or when batch-size is 1 and nothing is queued or in flight.
func (f *fibVPP) enqueueEvent(batch *incomingBatch) {
	if batch == nil {
		return
	}
	if replay.IsReplay(batch.ReplayID) {
		f.replayActivity.Store(true)
	}
	if len(batch.Changes) == 0 {
		return
	}
	if f.batcher == nil {
		f.processEvent(batch)
		return
	}
	if !f.batcher.enqueueOrDirect(batch.Changes) {
		return
	}
	for i := range batch.Changes {
		f.processEvent(&incomingBatch{
			Family:   batch.Family,
			ReplayID: batch.ReplayID,
			Changes:  batch.Changes[i : i+1],
		})
	}
}

func (f *fibVPP) isRetired() bool {
	f.mu.RLock()
	retired := f.retired
	f.mu.RUnlock()
	return retired
}

// processEvent handles a single (system-rib, best-change) payload received
// via the typed BestChange handle.
func (f *fibVPP) processEvent(batch *incomingBatch) {
	if batch == nil {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retired {
		return
	}

	var restoreErr error
	storeUnavailable := false
	for i := range batch.Changes {
		c, ok := f.acceptChangeLocked(&batch.Changes[i])
		if !ok {
			continue
		}
		if !storeUnavailable {
			restoreErr = f.restoreSRv6()
			storeUnavailable = isSRv6StoreUnavailable(restoreErr)
			if restoreErr != nil {
				if !storeUnavailable {
					f.reconciliationFailedLocked(batch.Changes[i:], restoreErr)
					return
				}
			}
			f.srv6RestoreErr = nil
		}
		// applyChange logged every other error where it happened.
		err := f.applyChange(&c, restoreErr)
		f.noteOutcomeLocked(&c, err)
		if errors.Is(err, errActionUnknown) {
			logger().Warn("fib-vpp: skipping change with unspecified action", "prefix", c.Prefix, "code", codeRouteRefused)
		}
		if errors.Is(err, errConnectionLost) {
			f.connectionLostLocked(batch.Changes[i+1:])
			return
		}
		if c.routeTable != mainRouteTable {
			continue
		}
		// A withdrawn route leaves its former table too, whatever VPP answered
		// for the current one.
		applied := err == nil
		if c.Action.Verb() == routeaction.VerbRemove {
			applied = true
		}
		if applied {
			f.removeFormerMain(c.Prefix)
		}
	}
}

// acceptChangeLocked turns change into the one the writer carries out, or logs
// why it names no route VPP has a table for. Caller MUST hold f.mu.
func (f *fibVPP) acceptChangeLocked(change *incomingChange) (vppChange, bool) {
	if !change.Prefix.IsValid() {
		logger().Warn("fib-vpp: skipping change with empty prefix", "code", codeRouteRefused)
		return vppChange{}, false
	}
	c, err := f.vppChangeOf(change)
	f.noteTableVerdictLocked(change, err)
	if err != nil {
		logger().Error("fib-vpp: route refused", "prefix", change.Prefix,
			"table", change.TableID, "error", err, "code", codeRouteRefused)
		return vppChange{}, false
	}
	return c, true
}

// applyChange programs one change into VPP. A nil error means VPP now holds what
// the change asks for. It logs each error it returns, apart from
// errActionUnknown, which processEvent logs. storeErr is nil, or says why no
// durable daemon state is available, and then only SRv6 routes are refused.
// Caller MUST hold f.mu.
func (f *fibVPP) applyChange(c *vppChange, storeErr error) error {
	if storeErr != nil {
		if c.SRv6SID.IsValid() {
			handled, err := f.handleSRv6WithoutStoreLocked(c, storeErr)
			if handled {
				return err
			}
		}
	} else {
		if c.SRv6SID.IsValid() {
			return f.processSRv6Change(c)
		}
		if f.hasSRv6Route(c) {
			return f.processSRv6Change(c)
		}
	}
	if f.isSinglePathMPLS(c) {
		return f.processMPLSChange(c)
	}
	key := c.key()
	switch c.Action.Verb() {
	case routeaction.VerbInstall:
		if err := f.addVPPRoute(c); err != nil {
			logger().Error("fib-vpp: add route failed", "prefix", c.Prefix, "table", key.table, "error", err,
				"code", codeRouteFailed)
			return err
		}
		f.installed[key] = installedRoute{nextHop: c.NextHop.String()}
		delete(f.mplsInstalled, key)
		delete(f.srv6Refusals, key)
		f.warnPathMTULocked(c.PathMTU, 0, c.Prefix)
		if m := fibVPPMetricsPtr.Load(); m != nil {
			m.routeInstalls.Inc()
			m.routesInstalled.Set(float64(len(f.installed)))
		}
		return nil
	case routeaction.VerbReplace:
		if err := f.replaceVPPRoute(c); err != nil {
			logger().Error("fib-vpp: replace route failed", "prefix", c.Prefix, "table", key.table, "error", err,
				"code", codeRouteFailed)
			return err
		}
		f.installed[key] = installedRoute{nextHop: c.NextHop.String()}
		delete(f.mplsInstalled, key)
		delete(f.srv6Refusals, key)
		f.warnPathMTULocked(c.PathMTU, 0, c.Prefix)
		if m := fibVPPMetricsPtr.Load(); m != nil {
			m.routeUpdates.Inc()
			// A route that was labeled until now joins the IP routes.
			m.routesInstalled.Set(float64(len(f.installed)))
		}
		return nil
	case routeaction.VerbRemove:
		if err := f.delVPPRoute(c); err != nil {
			logger().Error("fib-vpp: del route failed", "prefix", c.Prefix, "table", key.table, "error", err,
				"code", codeRouteFailed)
			return err
		}
		if m := fibVPPMetricsPtr.Load(); m != nil {
			m.routeRemovals.Inc()
			m.routesInstalled.Set(float64(len(f.installed)))
		}
		return nil
	case routeaction.VerbSkip:
		return errActionUnknown
	default:
		panic("BUG: invalid normalized route verb")
	}
}

// processMPLSChange handles a single best-change entry with MPLS labels, under
// the contract of applyChange. Caller must hold f.mu.
func (f *fibVPP) processMPLSChange(c *vppChange) error {
	if f.mplsBackend == nil {
		logger().Warn("fib-vpp: MPLS change but no MPLS backend configured", "prefix", c.Prefix, "code", codeRouteFailed)
		return errNoMPLSBackend
	}
	key := c.key()
	switch c.Action.Verb() {
	case routeaction.VerbInstall, routeaction.VerbReplace:
		if err := f.mplsBackend.addMPLSRoute(changeToLabeledPush(c)); err != nil {
			logger().Error("fib-vpp: MPLS add failed", "prefix", c.Prefix, "table", key.table, "error", err,
				"code", codeRouteFailed)
			return err
		}
		f.mplsInstalled[key] = true
		delete(f.installed, key)
		delete(f.srv6Refusals, key)
		f.warnPathMTULocked(c.PathMTU, 0, c.Prefix)
		if m := fibVPPMetricsPtr.Load(); m != nil {
			m.routeInstalls.Inc()
			// A route that was an IP route until now leaves that count.
			m.routesInstalled.Set(float64(len(f.installed)))
		}
		return nil
	case routeaction.VerbRemove:
		err := f.mplsBackend.delMPLSRoute(key.prefix, key.table)
		if isNoSuchFIB(err) {
			logger().Info("fib-vpp: ignoring NO_SUCH_FIB on MPLS withdrawal; table already removed",
				"prefix", key.prefix, "table", key.table)
			delete(f.mplsInstalled, key)
			delete(f.srv6Refusals, key)
			if key.table == f.srv6TableID {
				f.routes.claim(ipRouteKey{table: key.table, prefix: key.prefix})
			} else {
				f.purgeTableLocked(key.table)
			}
			if m := fibVPPMetricsPtr.Load(); m != nil {
				m.routeRemovals.Inc()
			}
			return nil
		}
		if err != nil {
			logger().Error("fib-vpp: MPLS del failed", "prefix", c.Prefix, "table", key.table, "error", err,
				"code", codeRouteFailed)
			return err
		}
		delete(f.mplsInstalled, key)
		delete(f.srv6Refusals, key)
		if m := fibVPPMetricsPtr.Load(); m != nil {
			m.routeRemovals.Inc()
		}
		return nil
	case routeaction.VerbSkip:
		// Unspecified and unknown actions do not change MPLS forwarding.
		return errActionUnknown
	default:
		panic("BUG: invalid normalized route verb")
	}
}

// flushRoutes removes all installed entries from VPP FIB.
func (f *fibVPP) flushRoutes() {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := f.restoreSRv6(); err != nil {
		if !isSRv6StoreUnavailable(err) {
			f.srv6RestoreErr = err
			logger().Warn("fib-vpp: flush ownership reconciliation failed; preserving forwarding; run 'ze show doctor' for the fix",
				"error", err, "code", codeSRv6Refused)
			return
		}
	}
	f.srv6RestoreErr = nil
	for key := range f.installed {
		if backend, ok := f.srv6Backend.(*govppSRv6Backend); ok && backend.fallbacks[key] != nil {
			if err := f.removeSRv6Fallback(key); err != nil {
				logger().Warn("fib-vpp: flush fallback failed", "prefix", key.prefix, "table", key.table, "error", err, "code", codeRouteFailed)
			}
			continue
		}
		if err := f.delOrdinaryRoute(key); err != nil {
			logger().Warn("fib-vpp: flush del failed", "prefix", key.prefix, "table", key.table, "error", err, "code", codeRouteFailed)
			continue
		}
		delete(f.installed, key)
	}

	if f.mplsBackend != nil {
		for key := range f.mplsInstalled {
			if err := f.removeSRv6Fallback(key); err != nil {
				logger().Warn("fib-vpp: flush MPLS del failed", "prefix", key.prefix, "table", key.table, "error", err, "code", codeRouteFailed)
			}
		}
	}

	f.flushLabelRoutesLocked()

	if f.srv6Backend != nil {
		for key := range f.srv6Installed {
			if _, remains := f.installed[key]; remains {
				continue
			}
			if f.mplsInstalled[key] {
				continue
			}
			if err := f.srv6Backend.delSRv6Steer(key.prefix, key.table); err != nil {
				logger().Warn("fib-vpp: flush SRv6 del failed", "prefix", key.prefix, "table", key.table, "error", err, "code", codeSRv6Refused)
				continue
			}
			delete(f.srv6Installed, key)
		}
	}

	if m := fibVPPMetricsPtr.Load(); m != nil {
		m.routesInstalled.Set(float64(len(f.installed)))
	}
}

// unknownCommand is the answer to a command fib-vpp does not serve.
func unknownCommand(command string) error {
	return opererr.New("unknown command: "+command,
		"the fib-vpp plugin serves "+cmdShowVPP+" alone", "ze "+cmdShowVPP)
}

// showInstalled returns, as JSON, the routes this writer installed and the ones
// that failed. Every row names its VPP table, 0 included: one prefix can be in
// several. A failed route is marked skipped with the reason. It has one row: the
// installed version when VPP holds one, else what the failed change asked for.
func (f *fibVPP) showInstalled() any {
	f.mu.RLock()
	defer f.mu.RUnlock()

	type entry struct {
		Prefix     string `json:"prefix"`
		NextHop    string `json:"next-hop,omitempty"`
		MPLS       bool   `json:"mpls,omitempty"`
		TableID    uint32 `json:"table-id"`
		Skipped    bool   `json:"skipped,omitempty"`
		SkipReason string `json:"skip-reason,omitempty"`
	}

	entries := make([]entry, 0, len(f.installed)+len(f.mplsInstalled)+len(f.routeFailures))
	add := func(key srv6RouteKey, e entry) {
		e.Prefix, e.TableID = key.prefix.String(), key.table
		if failure, failed := f.routeFailures[key]; failed {
			e.Skipped, e.SkipReason = true, failure.text()
		}
		entries = append(entries, e)
	}
	for key, ir := range f.installed {
		add(key, entry{NextHop: ir.nextHop})
	}
	for key := range f.mplsInstalled {
		add(key, entry{MPLS: true})
	}
	for key, failure := range f.routeFailures {
		if _, listed := f.installed[key]; listed {
			continue
		}
		if f.mplsInstalled[key] {
			continue
		}
		add(key, entry{NextHop: failure.nextHop, MPLS: failure.mpls})
	}

	return entries
}

// requestLabelReplay creates MPLS table 0, records the label routes a previous
// writer left there (markStaleLabelsLocked), and then asks every label producer
// to re-apply the entries it wants installed, tagged with this writer's token:
// a writer that opens after the producers started, or after VPP restarted and
// lost its FIB, holds none of them. The answer arrives on the (mpls-fib,
// entry) subscription, which the lifecycle lock orders after this writer is
// published.
func (f *fibVPP) requestLabelReplay(eb ze.EventBus) {
	f.mu.Lock()
	var err error
	if f.mplsBackend != nil {
		err = f.ensureMPLSTableLocked()
	}
	if err == nil && f.mplsBackend != nil {
		// Read what table 0 holds before any source answers the replay, unless
		// form (1) adoption supplied the retired writer's own records.
		if f.adoptedMark != nil {
			f.markStaleLabelsFromRetiredLocked(f.adoptedMark.labels)
		} else {
			f.markStaleLabelsLocked()
		}
	}
	f.mu.Unlock()
	if err != nil {
		logger().Warn("fib-vpp: MPLS table 0 could not be created, so no label entry is programmed "+
			"until it is; run 'ze show doctor' to see which label entries are missing", "error", err,
			"code", mplsfib.CodeDoctorNoWriter)
		return
	}
	if _, err := mplsfib.ReplayRequest.Emit(eb, &replay.Request{ReplayID: f.labelReplayToken}); err != nil {
		logger().Warn("fib-vpp: mpls-fib replay-request emit failed", "error", err,
			"code", mplsfib.CodeDoctorNoWriter)
	}
}

// run asks for a replay after the plugin has subscribed and restored ownership,
// then programs what arrives and removes what a previous run left. A schedule
// (stalesweep) says when: each network instance is swept labelSweepDelay after
// the start, or later when BGP still selects its routes there or the system RIB
// has not answered yet, and the label routes go after the last instance. The caller MUST cancel ctx when retiring
// this worker.
func (f *fibVPP) run(ctx context.Context, flushOnStop bool) {
	eb := getEventBus()
	if eb == nil {
		logger().Warn("fib-vpp: no event bus configured", "code", codeNoWriter)
		return
	}

	schedule := f.newSweepSchedule(ctx, eb)
	defer schedule.Close()
	schedule.Step() // asks the system RIB for the first replay

	f.requestLabelReplay(eb)

	logger().Info("fib-vpp: running")
	if f.batcher == nil {
		runSweepOnly(ctx, schedule)
	} else {
		f.runBatchLoop(ctx, schedule)
	}

	if flushOnStop {
		f.flushRoutes()
	}
	logger().Info("fib-vpp: stopped")
}

// newSweepSchedule plans the sweeps of this writer, and the replay requests it
// sends to the system RIB. The first request is the writer's own: VPP's recovery
// waits for its answer (recoveryPending), however late. An instance of which BGP
// says nothing is not swept before that answer either. This writer can start long
// after BGP selected its routes, for example after a restart of the plugin or when
// VPP connects late, and then only the answer says that they have reached it.
//
// RFC 4724 Section 4.1: "When the Restarting Speaker restarts, it MUST retain,
// if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST
// mark them as stale."
func (f *fibVPP) newSweepSchedule(ctx context.Context, eb ze.EventBus) *stalesweep.Schedule {
	var schedule *stalesweep.Schedule
	schedule = stalesweep.New(&stalesweep.Config{
		Clock:      clock.RealClock{},
		Bus:        eb,
		Instances:  networkinstance.GetRegistry(),
		SweepDelay: labelSweepDelay,
		Opening: stalesweep.Opening{
			Token:    f.sysribReplayToken,
			Answered: func() { f.replayCompleted.Store(true) },
		},
		Ask:      func(token uint64) { f.askReplay(eb, token) },
		Arriving: func() bool { return f.replayActivity.Swap(false) },
		Settle:   func() bool { return f.settleRoutes(ctx) },
		Sweep: func(due stalesweep.Due) {
			if due.Unanswered {
				logger().Warn("fib-vpp: the system RIB did not answer a replay request, so the stale routes are removed without its answer",
					"network-instance", due.Instance, "waited", stalesweep.ReplayWait,
					"why", "a selected route that the system RIB did not pass on yet stops forwarding until it is installed",
					"fix", "ze doctor", "code", codeRouteFailed)
			}
			inDue := func(routeTable uint32) bool { return schedule.InstanceOf(routeTable) == due.Instance }
			f.sweepInstanceRoutes(inDue)
			f.sweepHiddenRoutes(ctx, inDue)
		},
		// A label route names no instance and can carry traffic into one that
		// still waits, so the labels go after the last instance.
		SweepShared: func() {
			f.sweepStaleLabels()
			f.finishReplayWindow()
		},
	})
	return schedule
}

// askReplay asks the system RIB to pass every selected route on, and then to
// answer token. The schedule sends a request that failed again. A replay that
// arrived before this request is not its answer, so it does not hold a retry back.
func (f *fibVPP) askReplay(eb ze.EventBus, token uint64) {
	f.replayActivity.Store(false)
	if _, err := sysribevents.ReplayRequest.Emit(eb, &replay.Request{ReplayID: token}); err != nil {
		logger().Warn("fib-vpp: the system RIB was not asked for its routes, so VPP can miss a route and keep a stale one until the next try",
			"next-try", stalesweep.ReplayRetry, "error", err, "fix", "ze doctor", "code", codeRouteFailed)
	}
}

// settleRoutes sends VPP every route still queued, so that none of them is swept
// as a leftover. It answers false when the writer ends first.
func (f *fibVPP) settleRoutes(ctx context.Context) bool {
	if f.batcher == nil {
		return ctx.Err() == nil
	}
	return f.drainAllQueued(ctx)
}

// runSweepOnly drives the schedule of a writer without a batcher, whose routes
// go to VPP as they arrive.
func runSweepOnly(ctx context.Context, schedule *stalesweep.Schedule) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-schedule.Wake():
			schedule.Step()
		}
	}
}

// runBatchLoop drives the coalescing IP route batcher and the sweep schedule
// from fibVPP.run's single goroutine, so no sweep runs beside a chunk. The
// schedule drains the queue before it acts (settleRoutes). Pending entries are
// discarded immediately on cancellation or retirement.
func (f *fibVPP) runBatchLoop(ctx context.Context, schedule *stalesweep.Schedule) {
	batchTimer := time.NewTimer(time.Hour)
	batchTimer.Stop()
	defer batchTimer.Stop()
	defer f.batcher.discard()

	var timerC <-chan time.Time
	var armedDeadline time.Time
	disarm := func() {
		batchTimer.Stop()
		timerC = nil
		armedDeadline = time.Time{}
	}

	flushReady := func(timerFired bool) bool {
		for {
			if ctx.Err() != nil {
				return false
			}
			if f.isRetired() {
				return false
			}
			cfg := f.batcher.config()
			pending, firstAt := f.batcher.state()
			if pending == 0 {
				disarm()
				return true
			}
			deadline := firstAt.Add(time.Duration(cfg.intervalMs) * time.Millisecond)
			due := timerFired
			if !due {
				due = pending >= int(cfg.size)
			}
			if !due {
				due = !time.Now().Before(deadline)
			}
			if !due {
				rearm := timerC == nil
				if !rearm {
					rearm = !deadline.Equal(armedDeadline)
				}
				if rearm {
					batchTimer.Stop()
					batchTimer.Reset(time.Until(deadline))
					timerC = batchTimer.C
					armedDeadline = deadline
				}
				return true
			}
			timerFired = false
			chunk := f.batcher.drainChunk(int(cfg.size))
			if len(chunk) == 0 {
				disarm()
				return true
			}
			f.processEvent(&incomingBatch{Changes: chunk})
			f.batcher.finishChunk()
		}
	}

	if !flushReady(false) {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-f.batcher.wakeup:
			if !flushReady(false) {
				return
			}
		case <-timerC:
			timerC = nil
			armedDeadline = time.Time{}
			if !flushReady(true) {
				return
			}
		case <-schedule.Wake():
			schedule.Step()
			if !flushReady(false) {
				return
			}
		}
	}
}

// drainAllQueued flushes every queued coalesced route in bounded batch-size
// chunks ahead of stale-route sweeping, stopping early on ctx cancel or
// writer retirement.
func (f *fibVPP) drainAllQueued(ctx context.Context) bool {
	for {
		if ctx.Err() != nil {
			return false
		}
		if f.isRetired() {
			return false
		}
		chunk := f.batcher.drainChunk(int(f.batcher.config().size))
		if len(chunk) == 0 {
			return true
		}
		f.processEvent(&incomingBatch{Changes: chunk})
		f.batcher.finishChunk()
	}
}
