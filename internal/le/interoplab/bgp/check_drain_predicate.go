// Design: docs/architecture/testing/interop.md -- pure FRR verdicts for the five drain scenarios.
// Related: check_drain.go -- the lab checkers that query FRR and call these verdicts.
// Related: check_drain_test.go -- positive, negative, and fail-closed unit tests for every verdict.
package bgp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

const (
	// Drain metric values proved against FRR (spec-daemon-drain-before-stop AC-11, AC-12, AC-31..34).
	drainOSPFMaxLinkMetric      = 65535
	drainOSPFExternalType2Cost  = 16777214 // 0xfffffe (LSInfinity - 1)
	drainOSPFExternalType1Cost  = 8388607  // 0x7fffff (LSInfinity / 2)
	drainISISWidePrefixCost     = 2130706432
	drainISISNarrowPrefixCost   = 63
	ospfGRHelperNodesMax        = 4096
	drainFRRMetricPrefix        = "Metric:"
	drainFRRLinkMetricPrefix    = "TOS 0 Metric:"
	drainFRRAdvRouterPrefix     = "Advertising Router:"
	drainFRRSoftwareRestartText = "software restart"
	isisReachV6Prefix           = "IPv6 Reachability:"
)

type frrBGPDrainPath struct {
	Valid    bool   `json:"valid"`
	LocPrf   *int64 `json:"locPrf"`
	BestPath struct {
		Overall bool `json:"overall"`
	} `json:"bestpath"`
	Community struct {
		String string   `json:"string"`
		List   []string `json:"list"`
	} `json:"community"`
	Peer struct {
		ID string `json:"peerId"`
	} `json:"peer"`
}

type frrBGPDrainDocument struct {
	Prefix string            `json:"prefix"`
	Paths  []frrBGPDrainPath `json:"paths"`
}

// pathHasGracefulShutdown reports whether path carries the RFC 8326
// GRACEFUL_SHUTDOWN community (65535:0) in FRR's JSON representation. FRR
// 10.7.1 renders the well-known name as "gracefulShutdown" in community.list
// and "graceful-shutdown" in community.string.
func pathHasGracefulShutdown(path *frrBGPDrainPath) bool {
	if slices.Contains(path.Community.List, "gracefulShutdown") {
		return true
	}
	if slices.Contains(path.Community.List, "graceful-shutdown") {
		return true
	}
	if slices.Contains(path.Community.List, "65535:0") {
		return true
	}
	for token := range strings.FieldsSeq(path.Community.String) {
		if token == "graceful-shutdown" {
			return true
		}
		if token == "65535:0" {
			return true
		}
	}
	return false
}

func decodeFRRBGPDrainPaths(output, zePeer, altPeer string) (zePath, altPath *frrBGPDrainPath, err error) {
	var doc frrBGPDrainDocument
	if unmarshalErr := json.Unmarshal([]byte(output), &doc); unmarshalErr != nil {
		return nil, nil, fmt.Errorf("decode FRR BGP route JSON: %w", unmarshalErr)
	}
	if doc.Prefix != drainBGPPrefix {
		return nil, nil, fmt.Errorf("FRR answered prefix %q, want %s", doc.Prefix, drainBGPPrefix)
	}
	for i := range doc.Paths {
		p := &doc.Paths[i]
		if !p.Valid {
			continue
		}
		switch p.Peer.ID {
		case zePeer:
			zePath = p
		case altPeer:
			altPath = p
		}
	}
	if zePath == nil {
		return nil, nil, fmt.Errorf("FRR holds no valid path for %s from Ze (%s)", drainBGPPrefix, zePeer)
	}
	if altPath == nil {
		return nil, nil, fmt.Errorf("FRR holds no valid alternate path for %s from %s", drainBGPPrefix, altPeer)
	}
	return zePath, altPath, nil
}

// bgpDrainPreStateVerdict verifies that before SIGTERM FRR holds valid paths
// from both Ze and the alternate speaker for drainBGPPrefix, selects Ze as best,
// and sees no GRACEFUL_SHUTDOWN community on Ze's path.
func bgpDrainPreStateVerdict(output, zePeer, altPeer string) error {
	zePath, altPath, err := decodeFRRBGPDrainPaths(output, zePeer, altPeer)
	if err != nil {
		return err
	}
	if !zePath.BestPath.Overall {
		return fmt.Errorf("FRR did not select Ze (%s) as initial best path for %s", zePeer, drainBGPPrefix)
	}
	if altPath.BestPath.Overall {
		return fmt.Errorf("FRR unexpectedly selected alternate (%s) as initial best path for %s", altPeer, drainBGPPrefix)
	}
	if pathHasGracefulShutdown(zePath) {
		return fmt.Errorf("ze path for %s already carries GRACEFUL_SHUTDOWN before drain", drainBGPPrefix)
	}
	return nil
}

// bgpDrainSwitchedBestPathVerdict verifies that during Ze's stop drain FRR
// still holds Ze's valid path for drainBGPPrefix carrying GRACEFUL_SHUTDOWN
// (65535:0) with local-preference lowered to 0 and has shifted bestpath to the
// alternate.
func bgpDrainSwitchedBestPathVerdict(output, zePeer, altPeer string) error {
	zePath, altPath, err := decodeFRRBGPDrainPaths(output, zePeer, altPeer)
	if err != nil {
		return err
	}
	if !pathHasGracefulShutdown(zePath) {
		return fmt.Errorf("ze path for %s does not carry GRACEFUL_SHUTDOWN community", drainBGPPrefix)
	}
	if zePath.LocPrf != nil && *zePath.LocPrf != 0 {
		return fmt.Errorf("ze path for %s has local-preference %d, want 0", drainBGPPrefix, *zePath.LocPrf)
	}
	if zePath.BestPath.Overall {
		return fmt.Errorf("FRR still selects Ze (%s) as best path for %s after GRACEFUL_SHUTDOWN", zePeer, drainBGPPrefix)
	}
	if !altPath.BestPath.Overall {
		return fmt.Errorf("FRR did not switch best path for %s to alternate (%s)", drainBGPPrefix, altPeer)
	}
	return nil
}

// frrNeighborEstablishedNoDropsVerdict verifies from `show bgp neighbor <peer> json`
// that the peer session is still Established with zero drops, proving the best-path
// shift occurred before Cease arrived.
func frrNeighborEstablishedNoDropsVerdict(output, peer string) error {
	var doc map[string]struct {
		BGPState           string `json:"bgpState"`
		ConnectionsDropped *int   `json:"connectionsDropped"`
	}
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		return fmt.Errorf("decode FRR neighbor JSON: %w", err)
	}
	entry, ok := doc[peer]
	if !ok {
		return fmt.Errorf("FRR neighbor JSON has no entry for %s", peer)
	}
	if entry.BGPState != stateEstablished {
		return fmt.Errorf("FRR neighbor %s state is %q, want %s", peer, entry.BGPState, stateEstablished)
	}
	if entry.ConnectionsDropped == nil {
		return fmt.Errorf("FRR neighbor %s JSON omits connectionsDropped", peer)
	}
	if *entry.ConnectionsDropped != 0 {
		return fmt.Errorf("FRR neighbor %s already dropped %d times, want 0", peer, *entry.ConnectionsDropped)
	}
	return nil
}

// ospfv2RouterLSAMetricsVerdict parses FRR's `show ip ospf database router`
// text output and verifies that Ze's Router-LSA holds at least one non-stub link
// and at least one stub link, and that every link carries wantMetric.
func ospfv2RouterLSAMetricsVerdict(output string, wantMetric int) error {
	if strings.TrimSpace(output) == "" {
		return errors.New("FRR returned empty OSPFv2 Router-LSA output")
	}
	inZeLSA := false
	seenZeLSA := false
	currentKind := ""
	nonStubCount := 0
	stubCount := 0
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if after, ok := strings.CutPrefix(line, drainFRRAdvRouterPrefix); ok {
			adv := strings.TrimSpace(after)
			inZeLSA = adv == drainZeRouterID
			if inZeLSA {
				seenZeLSA = true
			}
			currentKind = ""
			continue
		}
		if !inZeLSA {
			continue
		}
		if strings.HasPrefix(line, "Link connected to:") {
			if strings.Contains(line, "Stub Network") {
				currentKind = "stub"
			} else {
				currentKind = "non-stub"
			}
			continue
		}
		if after, ok := strings.CutPrefix(line, drainFRRLinkMetricPrefix); ok {
			if currentKind == "" {
				continue
			}
			metric, err := strconv.Atoi(strings.TrimSpace(after))
			if err != nil {
				return fmt.Errorf("parse OSPFv2 Router-LSA link metric %q: %w", line, err)
			}
			if metric != wantMetric {
				return fmt.Errorf("OSPFv2 %s link in Router-LSA %s has metric %d, want %d", currentKind, drainZeRouterID, metric, wantMetric)
			}
			if currentKind == "stub" {
				stubCount++
			} else {
				nonStubCount++
			}
			currentKind = ""
		}
	}
	if !seenZeLSA {
		return fmt.Errorf("FRR OSPFv2 database has no Router-LSA from %s", drainZeRouterID)
	}
	if nonStubCount == 0 {
		return fmt.Errorf("OSPFv2 Router-LSA from %s has no non-stub link", drainZeRouterID)
	}
	if stubCount == 0 {
		return fmt.Errorf("OSPFv2 Router-LSA from %s has no stub link", drainZeRouterID)
	}
	return nil
}

// ospfRouteTypesVerdict verifies from `show ip ospf route` that
// drainOSPFv2PrefixE1 is present as an E1 route and drainOSPFv2PrefixE2 is
// present as an E2 route.
func ospfRouteTypesVerdict(output string) error {
	seenE1 := false
	seenE2 := false
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.Contains(line, drainOSPFv2PrefixE1) && strings.Contains(line, "E1") {
			seenE1 = true
		}
		if strings.Contains(line, drainOSPFv2PrefixE2) && strings.Contains(line, "E2") {
			seenE2 = true
		}
	}
	if !seenE1 {
		return fmt.Errorf("FRR OSPF route table lacks %s as E1", drainOSPFv2PrefixE1)
	}
	if !seenE2 {
		return fmt.Errorf("FRR OSPF route table lacks %s as E2", drainOSPFv2PrefixE2)
	}
	return nil
}

// ospfv3RouterLSAMetricsVerdict parses FRR's `show ipv6 ospf6 database router detail`
// output and verifies that Ze's Router-LSA has at least one interface link and
// every link carries wantMetric.
func ospfv3RouterLSAMetricsVerdict(output string, wantMetric int) error {
	if strings.TrimSpace(output) == "" {
		return errors.New("FRR returned empty OSPFv3 Router-LSA output")
	}
	inZeLSA := false
	seenZeLSA := false
	linkCount := 0
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if after, ok := strings.CutPrefix(line, drainFRRAdvRouterPrefix); ok {
			adv := strings.TrimSpace(after)
			inZeLSA = adv == drainZeRouterID
			if inZeLSA {
				seenZeLSA = true
			}
			continue
		}
		if !inZeLSA {
			continue
		}
		if metric, ok := parseFRRMetric(line); ok {
			if metric != wantMetric {
				return fmt.Errorf("OSPFv3 Router-LSA %s interface metric is %d, want %d", drainZeRouterID, metric, wantMetric)
			}
			linkCount++
		}
	}
	if !seenZeLSA {
		return fmt.Errorf("FRR OSPFv3 database has no Router-LSA from %s", drainZeRouterID)
	}
	if linkCount == 0 {
		return fmt.Errorf("OSPFv3 Router-LSA from %s has no interface link metric", drainZeRouterID)
	}
	return nil
}

// ospfv3IntraPrefixMetricsVerdict parses FRR's `show ipv6 ospf6 database
// intra-prefix detail` output and verifies that Ze's Router-referencing
// Intra-Area-Prefix-LSA has at least one prefix and every prefix carries
// drainOSPFMaxLinkMetric (65535).
func ospfv3IntraPrefixMetricsVerdict(output string) error {
	if strings.TrimSpace(output) == "" {
		return errors.New("FRR returned empty OSPFv3 Intra-Area-Prefix-LSA output")
	}
	inZeLSA := false
	isRouterRef := false
	seenRouterRef := false
	prefixCount := 0
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Age:") {
			inZeLSA = false
			isRouterRef = false
			continue
		}
		if after, ok := strings.CutPrefix(line, drainFRRAdvRouterPrefix); ok {
			inZeLSA = strings.TrimSpace(after) == drainZeRouterID
			continue
		}
		if !inZeLSA {
			continue
		}
		if strings.Contains(line, "Reference") && strings.Contains(line, "Router") {
			isRouterRef = true
			seenRouterRef = true
			continue
		}
		if !isRouterRef {
			continue
		}
		if metric, ok := parseFRRMetric(line); ok {
			if metric != drainOSPFMaxLinkMetric {
				return fmt.Errorf("OSPFv3 Router-referencing Intra-Area-Prefix-LSA %s has prefix metric %d, want %d", drainZeRouterID, metric, drainOSPFMaxLinkMetric)
			}
			prefixCount++
		}
	}
	if !seenRouterRef {
		return fmt.Errorf("FRR OSPFv3 database has no Router-referencing Intra-Area-Prefix-LSA from %s", drainZeRouterID)
	}
	if prefixCount == 0 {
		return fmt.Errorf("OSPFv3 Router-referencing Intra-Area-Prefix-LSA from %s lists no prefix metric", drainZeRouterID)
	}
	return nil
}

type ospfv3ExternalWant struct {
	prefix string
	metric int
	type2  bool
}

type ospfv3ExternalRecord struct {
	advRouter string
	prefix    string
	metric    int
	hasMetric bool
	type2     bool
	hasBits   bool
}

// ospfv3ExternalLSAsVerdict parses FRR's `show ipv6 ospf6 database as-external detail`
// output and verifies that every want is present from Ze with its exact metric
// and E-bit (type 2 vs type 1).
func ospfv3ExternalLSAsVerdict(output string, wants []ospfv3ExternalWant) error {
	if strings.TrimSpace(output) == "" {
		return errors.New("FRR returned empty OSPFv3 AS-External-LSA output")
	}
	var records []ospfv3ExternalRecord
	var cur ospfv3ExternalRecord
	flush := func() {
		if cur.advRouter != "" && cur.prefix != "" {
			records = append(records, cur)
		}
		cur = ospfv3ExternalRecord{}
	}
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Age:") {
			flush()
			continue
		}
		if after, ok := strings.CutPrefix(line, drainFRRAdvRouterPrefix); ok {
			cur.advRouter = strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(line, "Bits:"); ok {
			bits := strings.TrimSpace(after)
			cur.type2 = strings.Contains(bits, "E")
			cur.hasBits = true
			continue
		}
		if metric, ok := parseFRRMetric(line); ok {
			cur.metric = metric
			cur.hasMetric = true
			continue
		}
		if after, ok := strings.CutPrefix(line, "Prefix:"); ok {
			cur.prefix = strings.TrimSpace(after)
			continue
		}
	}
	flush()

	for _, want := range wants {
		matched := false
		for _, rec := range records {
			if rec.advRouter != drainZeRouterID {
				continue
			}
			if rec.prefix != want.prefix {
				continue
			}
			if !rec.hasMetric {
				return fmt.Errorf("OSPFv3 AS-External-LSA for %s from %s carries no metric", want.prefix, drainZeRouterID)
			}
			if rec.metric != want.metric {
				return fmt.Errorf("OSPFv3 AS-External-LSA for %s from %s has metric %d, want %d", want.prefix, drainZeRouterID, rec.metric, want.metric)
			}
			if !rec.hasBits {
				return fmt.Errorf("OSPFv3 AS-External-LSA for %s from %s carries no Bits field", want.prefix, drainZeRouterID)
			}
			if rec.type2 != want.type2 {
				return fmt.Errorf("OSPFv3 AS-External-LSA for %s from %s has type2=%t, want %t", want.prefix, drainZeRouterID, rec.type2, want.type2)
			}
			matched = true
			break
		}
		if !matched {
			return fmt.Errorf("FRR OSPFv3 database has no AS-External-LSA for %s from %s", want.prefix, drainZeRouterID)
		}
	}
	return nil
}

// parseFRRMetric extracts the first integer token following "Metric:" anywhere
// in line (for example "Metric: 65535", "Type: Point-To-Point Metric: 65535",
// or "Prefix Options: --|--|--|--|-- Metric: 65535").
func parseFRRMetric(line string) (int, bool) {
	_, after, ok := strings.Cut(line, drainFRRMetricPrefix)
	if !ok {
		return 0, false
	}
	fields := strings.Fields(after)
	if len(fields) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, false
	}
	return n, true
}

// walkJSONTokens performs a bounded iterative walk over decoded JSON, invoking
// visit on every map key and string scalar. It returns an error if the document
// exceeds ospfGRHelperNodesMax nodes.
func walkJSONTokens(output string, visit func(key, value string)) error {
	var root any
	if err := json.Unmarshal([]byte(output), &root); err != nil {
		return fmt.Errorf("decode FRR JSON: %w", err)
	}
	stack := []any{root}
	for visited := 0; len(stack) > 0; visited++ {
		if visited >= ospfGRHelperNodesMax {
			return fmt.Errorf("FRR JSON exceeds %d nodes", ospfGRHelperNodesMax)
		}
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch typed := node.(type) {
		case map[string]any:
			for k, v := range typed {
				if s, ok := v.(string); ok {
					visit(k, s)
				} else {
					visit(k, "")
					stack = append(stack, v)
				}
			}
		case []any:
			stack = append(stack, typed...)
		case string:
			visit("", typed)
		}
	}
	return nil
}

// ospfGRHelperPreRestartVerdict verifies that before restart FRR's
// `show ip ospf graceful-restart helper detail json` reports helper support
// enabled and does not already list Ze as an active restarter.
func ospfGRHelperPreRestartVerdict(output string) error {
	helperMentioned := false
	routerPresent := false
	if err := walkJSONTokens(output, func(key, value string) {
		if strings.Contains(strings.ToLower(key), "helper") {
			helperMentioned = true
		}
		if key == drainZeRouterID || value == drainZeRouterID {
			routerPresent = true
		}
	}); err != nil {
		return err
	}
	if !helperMentioned {
		return errors.New("FRR GR helper JSON lacks helper support state")
	}
	if routerPresent {
		return fmt.Errorf("FRR GR helper JSON already lists %s before restart", drainZeRouterID)
	}
	return nil
}

// ospfGRHelperActiveVerdict verifies that after `ze signal --user interop restart`
// FRR's `show ip ospf graceful-restart helper detail json` reports FRR actively
// helping Ze with restart reason Software Restart (RFC 3623 reason 1).
func ospfGRHelperActiveVerdict(output string) error {
	routerPresent := false
	reasonSoftwareRestart := false
	if err := walkJSONTokens(output, func(key, value string) {
		if key == drainZeRouterID || value == drainZeRouterID {
			routerPresent = true
		}
		if strings.Contains(strings.ToLower(value), drainFRRSoftwareRestartText) {
			reasonSoftwareRestart = true
		}
	}); err != nil {
		return err
	}
	if !routerPresent {
		return fmt.Errorf("FRR GR helper JSON does not list %s as an active restarter", drainZeRouterID)
	}
	if !reasonSoftwareRestart {
		return fmt.Errorf("FRR GR helper JSON for %s does not report reason Software Restart", drainZeRouterID)
	}
	return nil
}

type isisReachKind uint8

const (
	isisReachUnspecified isisReachKind = iota
	isisReachWideV4
	isisReachWideV6
	isisReachNarrowV4
)

type isisPrefixExpectation struct {
	kind   isisReachKind
	prefix string
	metric uint64
}

type isisReachEntry struct {
	kind   isisReachKind
	prefix string
	metric uint64
}

// isisLSPDatabaseVerdict parses FRR's `show isis database detail` output for
// Ze's L2 LSP 0 (matched by drainISISZeHostname or drainISISZeSystemID),
// verifies its ATT/P/OL overload bit equals wantOverload, and verifies every
// expected reachability entry carries its exact metric and TLV kind (TLV 135
// wide IPv4, TLV 236 wide IPv6, or TLV 128 narrow IPv4).
func isisLSPDatabaseVerdict(output string, wantOverload bool, wants []isisPrefixExpectation) error {
	if strings.TrimSpace(output) == "" {
		return errors.New("FRR returned empty IS-IS database detail output")
	}
	hostLSP0 := drainISISZeHostname + ".00-00"
	sysLSP0 := drainISISZeSystemID + ".00-00"
	inL2 := false
	inZeLSP := false
	seenZeLSP := false
	gotOverload := false
	var entries []isisReachEntry
	pendingV6Prefix := ""

	for rawLine := range strings.SplitSeq(output, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "IS-IS Level-1") {
			inL2 = false
			inZeLSP = false
			pendingV6Prefix = ""
			continue
		}
		if strings.HasPrefix(trimmed, "IS-IS Level-2") {
			inL2 = true
			inZeLSP = false
			pendingV6Prefix = ""
			continue
		}
		if !inL2 {
			continue
		}
		if !strings.HasPrefix(rawLine, " ") && !strings.HasPrefix(rawLine, "\t") {
			fields := strings.Fields(trimmed)
			if len(fields) >= 5 && strings.Contains(fields[len(fields)-1], "/") {
				lspID := fields[0]
				if lspID == hostLSP0 || lspID == sysLSP0 {
					inZeLSP = true
					seenZeLSP = true
					gotOverload = strings.HasSuffix(fields[len(fields)-1], "/1")
				} else {
					inZeLSP = false
				}
				pendingV6Prefix = ""
				continue
			}
		}
		if !inZeLSP {
			continue
		}
		if pendingV6Prefix != "" {
			if m, ok := parseFRRMetric(trimmed); ok {
				entries = append(entries, isisReachEntry{kind: isisReachWideV6, prefix: pendingV6Prefix, metric: uint64(m)})
				pendingV6Prefix = ""
				continue
			}
			pendingV6Prefix = ""
		}
		if entry, ok := parseISISReachLine(trimmed); ok {
			entries = append(entries, entry)
			continue
		}
		if after, ok := strings.CutPrefix(trimmed, isisReachV6Prefix); ok {
			fields := strings.Fields(after)
			if len(fields) > 0 {
				pendingV6Prefix = fields[0]
			}
		}
	}
	if !seenZeLSP {
		return fmt.Errorf("FRR L2 IS-IS database has no LSP 0 for %s (%s)", drainISISZeHostname, drainISISZeSystemID)
	}
	if gotOverload != wantOverload {
		return fmt.Errorf("ze L2 LSP 0 overload bit is %t, want %t", gotOverload, wantOverload)
	}
	for _, want := range wants {
		found := false
		for _, entry := range entries {
			if entry.kind != want.kind {
				continue
			}
			if entry.prefix != want.prefix {
				continue
			}
			if entry.metric != want.metric {
				return fmt.Errorf("ze L2 LSP prefix %s (kind %d) has metric %d, want %d", want.prefix, want.kind, entry.metric, want.metric)
			}
			found = true
			break
		}
		if !found {
			return fmt.Errorf("ze L2 LSP lacks prefix %s (kind %d, metric %d)", want.prefix, want.kind, want.metric)
		}
	}
	return nil
}

// parseISISReachLine parses one single-line FRR IS-IS IP reachability TLV line.
// Narrow TLV 128 starts with "IP Reachability:", wide TLV 135 starts with
// "Extended IP Reachability:", and wide TLV 236 starts with "IPv6 Reachability:".
func parseISISReachLine(line string) (isisReachEntry, bool) {
	var kind isisReachKind
	var rest string
	switch {
	case strings.HasPrefix(line, "Extended IP Reachability:"):
		kind = isisReachWideV4
		rest = strings.TrimPrefix(line, "Extended IP Reachability:")
	case strings.HasPrefix(line, isisReachV6Prefix):
		kind = isisReachWideV6
		rest = strings.TrimPrefix(line, isisReachV6Prefix)
	case strings.HasPrefix(line, "IP Reachability:"):
		kind = isisReachNarrowV4
		rest = strings.TrimPrefix(line, "IP Reachability:")
	default:
		return isisReachEntry{}, false
	}
	rest = strings.TrimSpace(rest)
	prefix, tail, ok := strings.Cut(rest, " ")
	if !ok {
		return isisReachEntry{}, false
	}
	_, afterMetric, ok := strings.Cut(tail, drainFRRMetricPrefix)
	if !ok {
		return isisReachEntry{}, false
	}
	metricText := strings.TrimSpace(afterMetric)
	end := 0
	for end < len(metricText) && metricText[end] >= '0' && metricText[end] <= '9' {
		end++
	}
	if end == 0 {
		return isisReachEntry{}, false
	}
	metric, err := strconv.ParseUint(metricText[:end], 10, 64)
	if err != nil {
		return isisReachEntry{}, false
	}
	return isisReachEntry{kind: kind, prefix: prefix, metric: metric}, true
}

// requireIPv6RouteInstalledOnInterface verifies from FRR's `show ipv6 route
// <prefix> json` that prefix is selected, installed in the FIB under protocol,
// and routed out containerInterface via a link-local IPv6 next hop.
func requireIPv6RouteInstalledOnInterface(routes, prefix, protocol string) error {
	wantPrefix, err := netip.ParsePrefix(prefix)
	if err != nil {
		return fmt.Errorf("invalid expected IPv6 prefix %q: %w", prefix, err)
	}
	var document map[string][]struct {
		Prefix       string `json:"prefix"`
		Protocol     string `json:"protocol"`
		Selected     bool   `json:"selected"`
		DestSelected bool   `json:"destSelected"`
		Installed    bool   `json:"installed"`
		Nexthops     []struct {
			IP            string `json:"ip"`
			InterfaceName string `json:"interfaceName"`
			Active        bool   `json:"active"`
			FIB           bool   `json:"fib"`
		} `json:"nexthops"`
	}
	if err := json.Unmarshal([]byte(routes), &document); err != nil {
		return fmt.Errorf("decode FRR IPv6 route JSON: %w", err)
	}
	for _, route := range document[prefix] {
		gotPrefix, parseErr := netip.ParsePrefix(route.Prefix)
		if parseErr != nil {
			continue
		}
		if gotPrefix != wantPrefix {
			continue
		}
		if route.Protocol != protocol {
			continue
		}
		if !route.Selected {
			continue
		}
		if !route.DestSelected {
			continue
		}
		if !route.Installed {
			continue
		}
		for _, hop := range route.Nexthops {
			if !hop.Active {
				continue
			}
			if !hop.FIB {
				continue
			}
			if hop.InterfaceName != containerInterface {
				continue
			}
			addr, addrErr := netip.ParseAddr(hop.IP)
			if addrErr != nil {
				continue
			}
			if addr.Is6() && addr.IsLinkLocalUnicast() {
				return nil
			}
		}
	}
	return fmt.Errorf("FRR holds no installed %s IPv6 route for %s on %s", protocol, prefix, containerInterface)
}
