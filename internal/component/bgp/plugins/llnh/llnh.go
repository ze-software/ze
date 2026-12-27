// Design: docs/architecture/core-design.md — link-local next-hop plugin
// RFC: standards/rfc/short/rfc5549.md
//
// Package llnh implements a link-local next-hop capability plugin for ze.
// It declares capability code 77 (draft-ietf-idr-linklocal-capability) for peers
// that have link-local-nexthop enabled in their config.
//
// Capability 77 has no payload — it is a simple flag signaling willingness
// to receive IPv6 link-local addresses as BGP next-hops (RFC 2545 Section 3).
package llnh

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/plugins/llnh/yang"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// llnhCapCode is the capability code for link-local next-hop.
// draft-ietf-idr-linklocal-capability: code 77, empty payload.
const llnhCapCode = 77

// llnhCapabilityLeaf is the capability leaf that sets code 77.
const llnhCapabilityLeaf = "link-local-nexthop"

// modeEnable and modeDisable are the two values of the link-local-nexthop
// leaf (ze-link-local-nexthop.yang): advertise capability 77, or do not.
const (
	modeEnable  = "enable"
	modeDisable = "disable"
)

// loggerPtr is the package-level logger, disabled by default.
// Stored as atomic.Pointer to avoid data races when tests start
// multiple in-process plugin instances concurrently.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// setLLNHLogger sets the package-level logger.
func setLLNHLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// runLLNHPlugin runs the link-local-nexthop plugin using the SDK RPC protocol.
// It receives per-peer config during Stage 2 and registers capability 77
// for peers that have link-local-nexthop enabled during Stage 3.
func runLLNHPlugin(conn net.Conn) int {
	logger().Debug("llnh plugin starting (RPC)")

	p := sdk.NewWithConn("bgp-llnh", conn)
	defer func() { _ = p.Close() }()

	var issues atomic.Pointer[issuequeue.Queue]
	var issuesOnce sync.Once
	defer func() {
		if q := issues.Swap(nil); q != nil {
			q.Stop()
		}
	}()

	// The same refusal at the two points a configuration arrives. config-verify
	// runs inside the commit transaction, so the operator meets the refusal at
	// the prompt. Stage 2 runs at startup, where the refusal stops the daemon
	// (FatalOnConfigError, register.go).
	p.OnConfigVerify(refuseLinkLocalCapabilityWithoutAddressSections)

	// OnConfigure refuses a peer that would advertise capability 77 with no
	// Link-Local address to send; the declaration then runs after it, and a
	// reload's config-verify answer carries the candidate's declaration
	// (sdk.Plugin.DeclareCapabilitiesFrom).
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if err := refuseLinkLocalCapabilityWithoutAddressSections(sections); err != nil {
			return err
		}
		issuesOnce.Do(func() {
			issues.Store(issuequeue.Start(p))
		})
		return nil
	})
	p.DeclareCapabilitiesFrom(llnhCapabilityExtractor(&issues))
	// llnh reads no other leaf, so an accepted reload leaves it nothing to
	// apply.
	p.DeclareAppliesNothing("reads only the link-local next-hop capability leaves, whose declaration the engine installs")

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig: []string{configRootBGP, instanceRootBGP},
	})
	if err != nil {
		logger().Error("llnh plugin failed", "error", err)
		return 1
	}

	return 0
}

// isLLNHEnabled reads the link-local-nexthop leaf of a capability map: whether
// the map states the leaf, and whether it enables the capability. The YANG leaf
// is an enumeration of enable and disable, so any other value came from a
// builder that bypassed the schema. That value is an error, never a guess:
// reading "not disable" as enable advertised capability 77 for the old presence
// spelling "true" and for any typo.
func isLLNHEnabled(capMap map[string]any) (explicit, enabled bool, err error) {
	if capMap == nil {
		return false, false, nil
	}
	llnhVal, exists := capMap[llnhCapabilityLeaf]
	if !exists {
		return false, false, nil
	}
	mode, isStr := llnhVal.(string)
	if !isStr {
		return true, false, fmt.Errorf("link-local-nexthop holds %T, not enable or disable; "+
			"write link-local-nexthop enable or link-local-nexthop disable", llnhVal)
	}
	if mode == modeEnable {
		return true, true, nil
	}
	if mode == modeDisable {
		return true, false, nil
	}
	return true, false, fmt.Errorf("link-local-nexthop is %q, not enable or disable; "+
		"write link-local-nexthop enable or link-local-nexthop disable", mode)
}

// llnhEnabledFor reports whether a peer advertises capability 77: its own
// capability container decides, and the enclosing group's applies only when the
// peer states none. Both the advertisement and the refusal read this one answer,
// so they cannot disagree about which peer carries the capability. A leaf value
// outside the enumeration is returned as the error, with no answer.
func llnhEnabledFor(peerMap, groupMap map[string]any) (bool, error) {
	peerHasExplicit, peerEnabled, err := isLLNHEnabled(configjson.GetCapability(peerMap))
	if err != nil {
		return false, err
	}
	if peerHasExplicit {
		return peerEnabled, nil
	}
	if groupMap == nil {
		return false, nil
	}
	_, groupEnabled, err := isLLNHEnabled(configjson.GetCapability(groupMap))
	if err != nil {
		return false, fmt.Errorf("group: %w", err)
	}
	return groupEnabled, nil
}

var errInvalidBGPSection = errors.New("bgp config section is not valid JSON")

// llnhCapabilities computes llnh's declaration from the bgp and
// network/instance/*/bgp roots. runLLNHPlugin registers it; the tests drive it
// through the SDK's CandidateCapabilities.
var llnhCapabilities = llnhCapabilityExtractor(nil)

func parseLLNHBGPSection(section sdk.ConfigSection, issues *issuequeue.Queue) (bgpSubtree map[string]any, instance string, err error) {
	switch section.Root {
	case configRootBGP:
		subtree, ok := configjson.ParseBGPSubtree(section.Data)
		if !ok {
			logger().Warn("invalid JSON in bgp config", "code", diagnostic.CodeDoctorInternalDefect)
			reportLLNHInternalDefect(issues, "bgp-config-json", "bgp-llnh: received invalid JSON in bgp config section while building LLNH capabilities")
			return nil, "", errInvalidBGPSection
		}
		return subtree, "", nil
	case instanceRootBGP:
		if section.NetworkInstance == "" {
			return nil, "", errors.New("network instance bgp section: missing network-instance name")
		}
		if section.NetworkInstance == ni.DefaultName {
			return nil, "", fmt.Errorf("network instance %s bgp section: default instance belongs at top-level bgp", section.NetworkInstance)
		}
		inst, normErr := rpc.NormalizeWireNetworkInstance(section.NetworkInstance)
		if normErr != nil {
			return nil, "", normErr
		}
		var root map[string]any
		if unmarshalErr := json.Unmarshal([]byte(section.Data), &root); unmarshalErr != nil {
			logger().Warn("invalid JSON in network instance bgp config", "code", diagnostic.CodeDoctorInternalDefect, "network-instance", inst)
			reportLLNHInternalDefect(issues, "bgp-config-json/"+inst, "bgp-llnh: received invalid JSON in network instance "+inst+" bgp config section while building LLNH capabilities")
			return nil, inst, errInvalidBGPSection
		}
		if root == nil {
			return nil, inst, errInvalidBGPSection
		}
		if len(root) == 0 {
			return nil, inst, nil
		}
		networkMap := configvalue.Section(ni.ConfigRoot, root)
		if networkMap == nil {
			return nil, inst, fmt.Errorf("network instance %s bgp section: missing %s container", inst, ni.ConfigRoot)
		}
		entries := configvalue.ListEntries(networkMap[ni.InstanceListKey])
		if len(entries) == 0 {
			return nil, inst, nil
		}
		if len(entries) > 1 {
			return nil, inst, fmt.Errorf("network instance %s bgp section: holds %d instances, want 1", inst, len(entries))
		}
		if entries[0].Key != inst {
			return nil, inst, fmt.Errorf("network instance %s bgp section: holds instance %q", inst, entries[0].Key)
		}
		rawBGP, present := entries[0].Fields[configRootBGP]
		// refuse-by-default: guards llnhCapabilityExtractor -- an instance entry with no bgp container declares no LLNH capabilities
		if !present {
			return nil, inst, nil
		}
		subtree, ok := rawBGP.(map[string]any)
		if !ok {
			return nil, inst, fmt.Errorf("network instance %s bgp section: bgp value holds %T, not an object", inst, rawBGP)
		}
		return subtree, inst, nil
	default:
		return nil, "", fmt.Errorf("bgp-llnh: unexpected config root %q", section.Root)
	}
}

// refuseLinkLocalCapabilityWithoutAddressSections runs
// refuseLinkLocalCapabilityWithoutAddressSubtree over every bgp and
// network/instance/*/bgp section delivered.
func refuseLinkLocalCapabilityWithoutAddressSections(sections []sdk.ConfigSection) error {
	for _, section := range sections {
		switch section.Root {
		case configRootBGP:
			if err := refuseLinkLocalCapabilityWithoutAddress(section.Data); err != nil {
				return err
			}
		case instanceRootBGP:
			bgpSubtree, inst, err := parseLLNHBGPSection(section, nil)
			if err != nil {
				return err
			}
			if bgpSubtree == nil {
				continue
			}
			if err := refuseLinkLocalCapabilityWithoutAddressSubtree(bgpSubtree, inst); err != nil {
				return err
			}
		}
	}
	return nil
}

// refuseLinkLocalCapabilityWithoutAddress returns an error naming the first peer
// that enables capability 77 with no `session > link-local` address configured,
// on the peer or on its group.
//
// draft-ietf-idr-linklocal-capability Section 2: "A BGP speaker that is willing
// to use (send and receive) IPv6 Link-Local-only next hops SHOULD advertise the
// Link-Local Next Hop Capability to its peers only when: 1. It is capable of
// sending IPv6 Link-Local-only next hops for a route."
// Section 4: "If the route is directly connected to the speaker, ... the next
// hop MUST include its own Link-Local IPv6 address."
// The leaf is the only source of Ze's own Link-Local on every rail
// (linkScope.linkLocalNextHop, internal/component/bgp/reactor/link_scope.go), so
// a peer without it would negotiate the capability and then break Section 4.
// Deriving the address from the interface instead would make the next hop
// depend on runtime state the configuration does not show.
func refuseLinkLocalCapabilityWithoutAddress(jsonStr string) error {
	bgpSubtree, ok := configjson.ParseBGPSubtree(jsonStr)
	if !ok {
		return nil
	}
	return refuseLinkLocalCapabilityWithoutAddressSubtree(bgpSubtree, "")
}

func refuseLinkLocalCapabilityWithoutAddressSubtree(bgpSubtree map[string]any, instance string) error {
	var refusal error
	configjson.ForEachPeer(bgpSubtree, func(peerName string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
		if refusal != nil {
			return
		}
		enabled, err := llnhEnabledFor(peerMap, groupMap)
		if err != nil {
			if instance == "" {
				refusal = fmt.Errorf("peer %s: session capability %w", peerName, err)
			} else {
				refusal = fmt.Errorf("network instance %s bgp peer %s: session capability %w", instance, peerName, err)
			}
			return
		}
		if !enabled {
			return
		}
		if sessionLinkLocal(peerMap) != "" {
			return
		}
		if sessionLinkLocal(groupMap) != "" {
			return
		}
		if instance == "" {
			refusal = fmt.Errorf("peer %s: session capability link-local-nexthop requires session link-local, "+
				"the IPv6 link-local address Ze sends after its global next hop", peerName)
		} else {
			refusal = fmt.Errorf("network instance %s bgp peer %s: session capability link-local-nexthop requires session link-local, "+
				"the IPv6 link-local address Ze sends after its global next hop", instance, peerName)
		}
	})
	return refusal
}

// sessionLinkLocal returns the `session > link-local` value of a peer or group
// config map, or "" when the map states none.
func sessionLinkLocal(m map[string]any) string {
	if m == nil {
		return ""
	}
	session, ok := m["session"].(map[string]any)
	// refuse-by-default: guards refuseLinkLocalCapabilityWithoutAddressSubtree -- a peer or group without a session container states no link-local address
	if !ok {
		return ""
	}
	linkLocal, _ := session["link-local"].(string)
	return linkLocal
}

func llnhCapabilityExtractor(issues *atomic.Pointer[issuequeue.Queue]) sdk.CapabilityExtractor {
	return func(sections []sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
		var q *issuequeue.Queue
		if issues != nil {
			q = issues.Load()
		}
		var declaration sdk.CapabilityDeclaration
		for _, section := range sections {
			if section.Root != configRootBGP && section.Root != instanceRootBGP {
				continue
			}
			bgpSubtree, inst, err := parseLLNHBGPSection(section, q)
			if err != nil {
				return sdk.CapabilityDeclaration{}, err
			}
			if bgpSubtree == nil {
				continue
			}
			caps := extractLLNHCapabilitiesFromSubtree(bgpSubtree, inst, q)
			declaration.Capabilities = append(declaration.Capabilities, caps...)
		}
		return declaration, nil
	}
}

func reportLLNHInternalDefect(issues *issuequeue.Queue, subject, message string) {
	if issues == nil {
		return
	}
	reportErr := issues.RaiseError(diagnostic.CodeDoctorInternalDefect, subject, message, "ze show doctor", func(cbErr error) {
		logger().Warn("bgp-llnh: failed to report internal defect to daemon",
			"code", diagnostic.CodeDoctorInternalDefect, "subject", subject, "error", cbErr)
	})
	if reportErr != nil {
		logger().Warn("bgp-llnh: could not enqueue internal defect report",
			"code", diagnostic.CodeDoctorInternalDefect, "subject", subject, issuequeue.Outcome(reportErr))
	}
}

// extractLLNHCapabilities parses bgp config JSON and returns per-peer capabilities.
// Handles both standalone peers (bgp.peer) and grouped peers (bgp.group.<name>.peer).
// draft-ietf-idr-linklocal-capability: capability code 77, empty payload.
//
// Caller MUST run refuseLinkLocalCapabilityWithoutAddress over the same section
// first: this function declares the capability for every peer that enables it.
func extractLLNHCapabilities(jsonStr string) []sdk.CapabilityDecl {
	return extractLLNHCapabilitiesWithIssues(jsonStr, nil)
}

func extractLLNHCapabilitiesWithIssues(jsonStr string, issues *issuequeue.Queue) []sdk.CapabilityDecl {
	bgpSubtree, ok := configjson.ParseBGPSubtree(jsonStr)
	// refuse-by-default: guards llnhCapabilityExtractor -- invalid BGP config JSON declares no LLNH capabilities after logging and raising doctor-internal-defect
	if !ok {
		logger().Warn("invalid JSON in bgp config", "code", diagnostic.CodeDoctorInternalDefect)
		reportLLNHInternalDefect(issues, "bgp-config-json", "bgp-llnh: received invalid JSON in bgp config section while building LLNH capabilities")
		return nil
	}
	return extractLLNHCapabilitiesFromSubtree(bgpSubtree, "", issues)
}

func extractLLNHCapabilitiesFromSubtree(bgpSubtree map[string]any, instance string, issues *issuequeue.Queue) []sdk.CapabilityDecl {
	var caps []sdk.CapabilityDecl

	configjson.ForEachPeer(bgpSubtree, func(peerAddr string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		enabled, err := llnhEnabledFor(peerMap, groupMap)
		if err != nil {
			// The caller's refusal pass returns this same error before this
			// function runs, so this branch means that contract was broken.
			// Declaring capability 77 would guess; declaring nothing is said here.
			logger().Error("link-local-nexthop capability not declared",
				"code", diagnostic.CodeDoctorInternalDefect, "network-instance", instance, "peer", peerAddr, "error", err)
			reportLLNHInternalDefect(issues, "llnh-capability/"+peerAddr,
				textbuf.New().Str("bgp-llnh: link-local-nexthop capability not declared for peer ").Str(peerAddr).Str(": ").Err(err).String())
			return
		}
		if !enabled {
			return
		}

		// Capability 77 has empty payload -- just the code signals support
		caps = append(caps, sdk.CapabilityDecl{
			NetworkInstance: instance,
			Code:            llnhCapCode,
			Peers:           []string{configjson.CapabilitySelector(peerAddr, origin)},
		})
		logger().Debug("link-local-nexthop capability", "network-instance", instance, "peer", peerAddr)
	})

	return caps
}

// getLLNHYANG returns the embedded YANG for the llnh plugin.
func getLLNHYANG() string {
	return yang.ZeLinkLocalNexthop.SourceText()
}

// lLNHDecodableCapabilities returns the capability codes this plugin can decode.
func lLNHDecodableCapabilities() []uint8 {
	return []uint8{llnhCapCode}
}

// runLLNHDecodeMode runs the plugin in decode mode for ze bgp decode.
// Reads decode requests from stdin, writes responses to stdout.
//
// Capability 77 has no payload, so decoding always succeeds with the same output.
func runLLNHDecodeMode(input io.Reader, output io.Writer) int {
	writeResponse := func(s string) {
		_, err := io.WriteString(output, s)
		_ = err // Protocol writes - pipe failure causes exit
	}
	writeUnknown := func() { writeResponse("decoded unknown\n") }

	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		// Parse request: "decode [json|text] capability <code> <hex>"
		parts := strings.Fields(line)
		if len(parts) < 3 || parts[0] != "decode" {
			writeUnknown()
			continue
		}

		// Determine format and adjust parts index
		format := "json"
		capIdx := 1
		if parts[1] == "json" || parts[1] == "text" {
			format = parts[1]
			capIdx = 2
			if len(parts) < 4 {
				writeUnknown()
				continue
			}
		}

		if parts[capIdx] != "capability" {
			writeUnknown()
			continue
		}

		codeIdx := capIdx + 1
		if parts[codeIdx] != "77" {
			writeUnknown()
			continue
		}

		// Capability 77 has empty payload — no hex to decode
		if format == "text" {
			writeResponse("decoded text link-local-nexthop\n")
		} else {
			result := map[string]any{
				"name": "link-local-nexthop",
			}
			jsonBytes, err := json.Marshal(result)
			if err != nil {
				writeUnknown()
				continue
			}
			writeResponse("decoded json " + string(jsonBytes) + "\n")
		}
	}
	// bufio.Scanner reports a read failure and an over-long line through Err(),
	// never through Scan(). Without this the caller sees a clean, complete decode.
	if err := scanner.Err(); err != nil {
		var eb textbuf.Buffer
		writeResponse(eb.Str("decoded error ").Err(err).Byte('\n').String())
		return 1
	}
	return 0
}

// runLLNHCLIDecode decodes hex capability data directly from CLI arguments.
// For capability 77, the payload is always empty — this just confirms the capability.
func runLLNHCLIDecode(hexData string, textOutput bool, stdout, stderr io.Writer) int {
	write := func(w io.Writer, s string) {
		_, err := io.WriteString(w, s)
		_ = err // CLI output - pipe failure causes exit
	}

	if textOutput {
		write(stdout, "link-local-nexthop\n")
	} else {
		result := map[string]any{
			"name": "link-local-nexthop",
		}
		jsonBytes, err := json.Marshal(result)
		if err != nil {
			write(stderr, "error: JSON encoding: "+err.Error()+"\n")
			return 1
		}
		write(stdout, string(jsonBytes)+"\n")
	}
	return 0
}
