// Design: docs/architecture/api/process-protocol.md -- VRF-pinned external endpoint boundary and network-instance normalization
// Related: delivery_graph.go -- DeliveryGraph peerKey{instance, addr} and outbound VRF filtering
// Related: dispatch_registry.go -- inbound plugin-to-engine RPC enforcement

package server

import (
	"encoding/json"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	networkInstancePathPrefix    = "/network/instance/"
	wireKeyNetworkInstance       = "network-instance"
	wireKeySourceNetworkInstance = "source-network-instance"
	wireKeyCapabilities          = "capabilities"
	wireKeyRoutes                = "routes"
	wireKeyRoute                 = "route"
	wireKeyDecisions             = "decisions"
)

// normalizePeerInstance normalizes a network-instance name for runtime map keys
// and wire payloads: empty string and "default" map to "" (the default network
// instance), and any named VRF keeps its label. Allocates nothing.
func normalizePeerInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// peerInstanceFromScope converts a validated networkinstance.Scope to the
// canonical runtime instance key ("" for the default instance, else the VRF
// name). An unstated zero Scope returns "" and callers that require a stated
// scope MUST call scope.Validate() first.
func peerInstanceFromScope(scope networkinstance.Scope) string {
	if scope.IsDefault() {
		return ""
	}
	return normalizePeerInstance(scope.Name())
}

// scopeFromInstanceName converts a normalized or wire instance name ("" or
// "default" -> DefaultScope; named VRF -> NamedScope) via
// networkinstance.ScopeFromWire.
func scopeFromInstanceName(instance string) (networkinstance.Scope, error) {
	if instance == "" {
		return networkinstance.ScopeFromWire(nil)
	}
	return networkinstance.ScopeFromWire(&instance)
}

// networkInstanceFromBusPath extracts the normalized network-instance name from
// a canonical bus participant path. Top-level paths (e.g. "/bgp/peer/p1",
// "/bgp/group/g1/peer/p1") return "" (default); VRF paths (e.g.
// "/network/instance/red/bgp/peer/p1", "/network/instance/red/bgp/group/g1/peer/p1")
// return "red" (with "default" normalized to "").
func networkInstanceFromBusPath(path string) string {
	if !strings.HasPrefix(path, networkInstancePathPrefix) {
		return ""
	}
	rest := path[len(networkInstancePathPrefix):]
	if rest == "" {
		return ""
	}
	vrf, _, _ := strings.Cut(rest, "/")
	return normalizePeerInstance(vrf)
}

// endpointPin answers the network instance the operator pinned proc to, in the
// form of the runtime keys ("" for the default instance), and whether there is a
// pin. A reader MUST take "no pin" from pinned and never from an empty instance:
// a pin to `default` holds like any other. Allocates nothing.
func endpointPin(proc *process.Process) (instance string, pinned bool) {
	if proc == nil {
		return "", false
	}
	pin := proc.NetworkInstance()
	if pin == "" {
		return "", false
	}
	return normalizePeerInstance(pin), true
}

// enforceEndpointNetworkInstance validates and resolves the effective
// network-instance for an inbound plugin-to-engine RPC or DirectBridge call
// from proc, honoring Pillar 3 and Owner Decision C-2=(a):
//   - Unpinned endpoint (proc == nil or proc.NetworkInstance() == ""): validates
//     and normalizes wireInstance ("" or "default" -> "", named VRF -> named VRF).
//   - Pinned endpoint (proc.NetworkInstance() is a name, "default" included):
//   - absent ("") -> stamped with the pin
//   - the pin itself -> accepted
//   - any other instance (including explicit "default" on a pin to a VRF) ->
//     refused fail-closed with an *opererr.Error and doctor-plugin-request-refused.
//
// The answer is normalized, so a pin to "default" answers "".
//
// Allocates nothing on accepted calls (unpinned or pinned).
func enforceEndpointNetworkInstance(proc *process.Process, wireInstance string) (string, error) {
	pin, pinned := endpointPin(proc)
	if !pinned {
		return rpc.NormalizeWireNetworkInstance(wireInstance)
	}
	if wireInstance == "" {
		return pin, nil
	}
	if normalizePeerInstance(wireInstance) == pin {
		return pin, nil
	}
	if err := rpc.ValidateNetworkInstance(wireInstance); err != nil {
		return "", err
	}
	return "", refusePinnedNetworkInstanceMismatch(proc, proc.NetworkInstance(), wireInstance)
}

// enforceEndpointNetworkInstanceJSON enforces VRF pinning for a framed JSON RPC
// whose payload was already decoded into decodedInstance. Because rpc
// UnmarshalJSON normalizes both an absent "network-instance" key and an
// explicit "network-instance":"default" to "", this helper checks raw JSON when
// proc is VRF-pinned and decodedInstance is "" so an explicit "default" cannot
// masquerade as an absent field and bypass pinning (R-4).
func enforceEndpointNetworkInstanceJSON(proc *process.Process, raw json.RawMessage, decodedInstance string) (string, error) {
	return enforceEndpointNetworkInstanceJSONField(proc, raw, wireKeyNetworkInstance, decodedInstance)
}

// enforceEndpointNetworkInstanceJSONField is enforceEndpointNetworkInstanceJSON
// for a named JSON key (e.g. "network-instance" or "source-network-instance").
func enforceEndpointNetworkInstanceJSONField(proc *process.Process, raw json.RawMessage, key, decodedInstance string) (string, error) {
	if _, pinned := endpointPin(proc); !pinned {
		return rpc.NormalizeWireNetworkInstance(decodedInstance)
	}
	if decodedInstance == "" && len(raw) > 0 {
		present, err := rawJSONObjectHasKey(raw, key)
		if err != nil {
			return "", err
		}
		if present {
			return enforceEndpointNetworkInstance(proc, networkinstance.DefaultName)
		}
	}
	return enforceEndpointNetworkInstance(proc, decodedInstance)
}

// rawJSONObjectHasKey reports whether a JSON object contains key (including
// JSON-escaped key spellings). Returns an error on malformed non-object JSON so
// callers fail closed rather than treating unreadable JSON as an absent key.
func rawJSONObjectHasKey(raw json.RawMessage, key string) (bool, error) {
	if len(raw) == 0 {
		return false, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return false, err
	}
	_, present := fields[key]
	return present, nil
}

// rawJSONArrayElements extracts the raw JSON objects of an array field named
// arrayKey from a JSON object payload. Absent arrayKey returns (nil, nil);
// malformed JSON returns an error so callers fail closed.
func rawJSONArrayElements(raw json.RawMessage, arrayKey string) ([]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if arrRaw, present := fields[arrayKey]; present {
		var elems []json.RawMessage
		if err := json.Unmarshal(arrRaw, &elems); err != nil {
			return nil, err
		}
		return elems, nil
	}
	return nil, nil
}

// enforceDeclareCapabilitiesNetworkInstance enforces VRF pinning across every
// capability declaration in input, checking raw JSON (when non-empty) so
// explicit "network-instance":"default" on a pinned endpoint is refused (R-4).
func enforceDeclareCapabilitiesNetworkInstance(proc *process.Process, raw json.RawMessage, input *rpc.DeclareCapabilitiesInput) error {
	if input == nil {
		return nil
	}
	var rawElems []json.RawMessage
	if _, pinned := endpointPin(proc); pinned && len(raw) > 0 {
		var err error
		rawElems, err = rawJSONArrayElements(raw, wireKeyCapabilities)
		if err != nil {
			return err
		}
	}
	for i := range input.Capabilities {
		var elemRaw json.RawMessage
		if i < len(rawElems) {
			elemRaw = rawElems[i]
		}
		resolved, err := enforceEndpointNetworkInstanceJSONField(proc, elemRaw, wireKeyNetworkInstance, input.Capabilities[i].NetworkInstance)
		if err != nil {
			return err
		}
		input.Capabilities[i].NetworkInstance = resolved
	}
	return nil
}

// enforceRelayStoredRoutesNetworkInstance enforces VRF pinning on both the
// destination NetworkInstance and every stored route's SourceNetworkInstance.
func enforceRelayStoredRoutesNetworkInstance(proc *process.Process, raw json.RawMessage, input *rpc.RelayStoredRouteInput) error {
	resolved, err := enforceEndpointNetworkInstanceJSON(proc, raw, input.NetworkInstance)
	if err != nil {
		return err
	}
	input.NetworkInstance = resolved
	var rawElems []json.RawMessage
	if _, pinned := endpointPin(proc); pinned && len(raw) > 0 {
		rawElems, err = rawJSONArrayElements(raw, wireKeyRoutes)
		if err != nil {
			return err
		}
	}
	for i := range input.Routes {
		var elemRaw json.RawMessage
		if i < len(rawElems) {
			elemRaw = rawElems[i]
		}
		srcInst, err := enforceEndpointNetworkInstanceJSONField(proc, elemRaw, wireKeySourceNetworkInstance, input.Routes[i].SourceNetworkInstance)
		if err != nil {
			return err
		}
		input.Routes[i].SourceNetworkInstance = srcInst
	}
	return nil
}

// rawJSONNestedField extracts the raw JSON value of key from a JSON object
// payload. Absent key returns (nil, nil); malformed JSON returns an error so
// callers fail closed.
func rawJSONNestedField(raw json.RawMessage, key string) (json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if val, present := fields[key]; present {
		return val, nil
	}
	return nil, nil
}

// enforceSelectRoutesNetworkInstance enforces VRF pinning on both the
// destination NetworkInstance and any embedded StoredRoute.SourceNetworkInstance.
func enforceSelectRoutesNetworkInstance(proc *process.Process, raw json.RawMessage, input *rpc.SelectRoutesInput) error {
	resolved, err := enforceEndpointNetworkInstanceJSON(proc, raw, input.NetworkInstance)
	if err != nil {
		return err
	}
	input.NetworkInstance = resolved
	var rawElems []json.RawMessage
	if _, pinned := endpointPin(proc); pinned && len(raw) > 0 {
		rawElems, err = rawJSONArrayElements(raw, wireKeyRoutes)
		if err != nil {
			return err
		}
	}
	for i := range input.Routes {
		if input.Routes[i].Route == nil {
			continue
		}
		var routeRaw json.RawMessage
		if i < len(rawElems) {
			routeRaw, err = rawJSONNestedField(rawElems[i], wireKeyRoute)
			if err != nil {
				return err
			}
		}
		srcInst, err := enforceEndpointNetworkInstanceJSONField(proc, routeRaw, wireKeySourceNetworkInstance, input.Routes[i].Route.SourceNetworkInstance)
		if err != nil {
			return err
		}
		input.Routes[i].Route.SourceNetworkInstance = srcInst
	}
	return nil
}

// enforceBatchValidateNetworkInstance enforces VRF pinning across every
// validation decision in input.
func enforceBatchValidateNetworkInstance(proc *process.Process, raw json.RawMessage, input *rpc.BatchValidateInput) error {
	var rawElems []json.RawMessage
	if _, pinned := endpointPin(proc); pinned && len(raw) > 0 {
		var err error
		rawElems, err = rawJSONArrayElements(raw, wireKeyDecisions)
		if err != nil {
			return err
		}
	}
	for i := range input.Decisions {
		var elemRaw json.RawMessage
		if i < len(rawElems) {
			elemRaw = rawElems[i]
		}
		resolved, err := enforceEndpointNetworkInstanceJSONField(proc, elemRaw, wireKeyNetworkInstance, input.Decisions[i].NetworkInstance)
		if err != nil {
			return err
		}
		input.Decisions[i].NetworkInstance = resolved
	}
	return nil
}

// refusePinnedNetworkInstanceMismatch records a doctor-plugin-request-refused
// warning and report-bus event and returns an *opererr.Error refusing a
// VRF-pinned endpoint's attempt to target another network instance.
func refusePinnedNetworkInstanceMismatch(proc *process.Process, pinned, requested string) error {
	name := unknownPluginName
	if proc != nil && proc.Name() != "" {
		name = proc.Name()
	}
	var problem, fix textbuf.Buffer
	problem.Str("endpoint ").Quoted(name).Str(" is pinned to network-instance ").Quoted(pinned).
		Str(" and cannot target network-instance ").Quoted(requested)
	fix.Str("omit network-instance or set it to ").Quoted(pinned).
		Str(", or change bus endpoint ").Str(name).Str(" network-instance")
	problemText := problem.String()
	fixText := fix.String()

	logger().Warn("plugin request refused: network-instance mismatch on VRF-pinned endpoint",
		"code", diagnostic.CodeDoctorPluginRequestRefused,
		"plugin", name,
		"pinned", pinned,
		"requested", requested)
	refusePluginRequestWithFix(name, problemText, fixText)

	return opererr.New(
		problemText,
		"a VRF-pinned external endpoint may only operate inside its configured network instance",
		fixText,
	)
}

// resolvePinnedInstanceTable resolves the kernel routing table ID configured
// for the named network instance pinned. It checks the live command registry
// first and falls back to the reactor's current config tree when available.
func resolvePinnedInstanceTable(s *Server, pinned string) (uint32, bool) {
	if pinned == networkinstance.DefaultName {
		return networkinstance.DefaultTableID, true
	}
	known := command.NetworkInstances()
	for i := range known {
		if known[i].Name == pinned && known[i].TableID != 0 {
			return known[i].TableID, true
		}
	}
	if s != nil && s.reactor != nil {
		if tree := s.reactor.GetConfigTree(); tree != nil {
			if parsed, err := networkinstance.ParseMap(tree); err == nil && parsed != nil {
				if inst, err := parsed.Ref(pinned); err == nil && !inst.IsDefault() && inst.TableID() != 0 {
					return inst.TableID(), true
				}
			}
		}
	}
	return 0, false
}

// enforcePinnedEndpointTableID enforces AC-51 for table-scoped RPCs
// (inject-wire-route, route-metrics, route-install and route-remove): when proc
// is an external endpoint pinned to a network instance, tableID MUST be the
// routing table of that instance, 254 for `default`. Targeting any other table
// or an unresolvable instance is refused fail-closed naming the endpoint,
// instance, and both table IDs. Unpinned/shared plugins return nil.
func enforcePinnedEndpointTableID(s *Server, proc *process.Process, tableID uint32) error {
	// refuse-by-default: guards checkPinnedRouteTables -- an endpoint the operator did not pin may name the table of every instance
	if _, held := endpointPin(proc); !held {
		return nil
	}
	pinned := proc.NetworkInstance()
	name := proc.Name()
	if name == "" {
		name = unknownPluginName
	}
	pinnedTable, ok := resolvePinnedInstanceTable(s, pinned)
	if !ok {
		var problem, fix textbuf.Buffer
		problem.Str("endpoint ").Quoted(name).Str(" is pinned to network-instance ").Quoted(pinned).
			Str(" whose route table is not configured, and cannot target table-id ").Uint32(tableID)
		fix.Str("configure network instance ").Str(pinned).Str(" table <1000..1999> or update bus endpoint ").
			Str(name).Str(" network-instance")
		problemText := problem.String()
		fixText := fix.String()
		logger().Warn("plugin request refused: unresolved route table for VRF-pinned endpoint",
			"code", diagnostic.CodeDoctorPluginRequestRefused,
			"plugin", name,
			"pinned", pinned,
			"requested_table", tableID)
		refusePluginRequestWithFix(name, problemText, fixText)
		return opererr.New(
			problemText,
			"a VRF-pinned external endpoint may only access the routing table of its configured network instance",
			fixText,
		)
	}
	if tableID == pinnedTable {
		return nil
	}
	var problem, fix textbuf.Buffer
	problem.Str("endpoint ").Quoted(name).Str(" is pinned to network-instance ").Quoted(pinned).
		Str(" (table ").Uint32(pinnedTable).Str(") and cannot target table-id ").Uint32(tableID)
	fix.Str("set table-id to ").Uint32(pinnedTable).Str(" for network-instance ").Quoted(pinned).
		Str(", or change bus endpoint ").Str(name).Str(" network-instance")
	problemText := problem.String()
	fixText := fix.String()
	logger().Warn("plugin request refused: table-id mismatch on VRF-pinned endpoint",
		"code", diagnostic.CodeDoctorPluginRequestRefused,
		"plugin", name,
		"pinned", pinned,
		"pinned_table", pinnedTable,
		"requested_table", tableID)
	refusePluginRequestWithFix(name, problemText, fixText)
	return opererr.New(
		problemText,
		"a VRF-pinned external endpoint may only operate on the routing table of its configured network instance",
		fixText,
	)
}
