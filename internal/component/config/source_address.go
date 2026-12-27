// Design: docs/architecture/config/yang-config-design.md -- shared outbound source-address check and registration
// Related: service_blocks.go -- closed leaves keep failing entries in the tree at start
// Related: tree_validators.go -- scoped tree checks run across every schema section

package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultSourceAddressLeaf   = "source-address"
	defaultSourceListenerLeaf  = "source-listener"
	defaultNetworkInstanceLeaf = "network-instance"
)

// ListenerCandidate is one listener declared by a listener-bearing service,
// carrying its configured name, its effective binding IP address (for
// example, MCP's bind-remote=false clamp reports "127.0.0.1"), and its
// normalized network instance ("default" when empty).
type ListenerCandidate struct {
	Name            string
	IP              string
	NetworkInstance string
}

// ListenerSourceSpec describes how a listener-bearing service resolves
// source-address listener and source-listener <name> against its own listeners.
type ListenerSourceSpec struct {
	// ServicePath is the human CLI path of the service (e.g. "service dns-resolver").
	ServicePath string
	// Listeners returns the declared listeners with effective binding IPs from root.
	Listeners func(root *Tree) []ListenerCandidate
	// IPv4Only restricts listener selection to IPv4 addresses (true for l2tp auth radius).
	IPv4Only bool
}

// SourceAddressRegistration describes one config location that requires an
// explicit outbound source-address (or listener source). RegisterSourceAddress
// installs its scoped tree validator, its closed leaf(s) for startup (unless
// WholeBlock is true), and its networkinstance.InterfaceUse registration
// together so none can land without the others.
type SourceAddressRegistration struct {
	// Name is the unique tree validator name.
	Name string
	// Path is either a list path ending in "[*]" or a fixed container path.
	Path string
	// Service is the human service name used in startup exclusion reports.
	Service string
	// Feature is the human feature phrase used in network-instance refusals.
	Feature string
	// Effect is what Ze does while the source is missing or invalid at start.
	Effect string
	// Leaf is the source leaf name; defaults to "source-address".
	Leaf string
	// ListenerLeaf is the companion leaf name when Listener != nil; defaults to "source-listener".
	ListenerLeaf string
	// Target returns the remote address or hostname of the entry or block.
	Target func(node *Tree, key string) string
	// Required reports whether the entry or block must state a source.
	// Nil means always required.
	Required func(node *Tree, key string) bool
	// Listener enables Option A (source-address listener and source-listener <name>).
	Listener *ListenerSourceSpec
	// IPv4Only rejects IPv6 source addresses.
	IPv4Only bool
	// WholeBlock skips closed-leaf registration and reports failures at the
	// enclosing block path so startup drops the whole service block instead.
	WholeBlock bool
	// SupportsNetworkInstance enables per-entry network-instance scoping for
	// interface-use validation and listener-source resolution.
	SupportsNetworkInstance bool
	// NetworkInstanceLeaf names the sibling leaf holding the entry's network
	// instance when SupportsNetworkInstance is true; defaults to
	// "network-instance".
	NetworkInstanceLeaf string
}

var sourceAddressRegistry struct {
	sync.RWMutex
	entries []SourceAddressRegistration
}

// RegisteredSourceAddresses returns a snapshot of all registered outbound
// source-address sites for schema-coverage tests.
func RegisteredSourceAddresses() []SourceAddressRegistration {
	sourceAddressRegistry.RLock()
	defer sourceAddressRegistry.RUnlock()
	return slices.Clone(sourceAddressRegistry.entries)
}

// sourceLeafError remembers which leaf on an entry produced the refusal so
// matchTreeFailure routes the failure to that exact closed leaf.
type sourceLeafError struct {
	leaf string
	err  error
}

func (e *sourceLeafError) Error() string { return e.err.Error() }
func (e *sourceLeafError) Unwrap() error { return e.err }

// splitSourcePath splits a normalized RegisterSourceAddress path into its
// list prefix, optional fixed subcontainer path below [*], and whether it
// addresses a list. Supported forms:
//   - "system/irr"                        (fixed container)
//   - "container/registry[*]"             (list entry)
//   - "container/registry[*]/mirror"      (fixed subcontainer below list entry)
func splitSourcePath(normalized string) (prefix, subPath string, isList bool, err error) {
	lastWild := strings.LastIndex(normalized, serviceBlockWildcardSuffix)
	if lastWild < 0 {
		return normalized, "", false, nil
	}
	listPart := normalized[:lastWild+len(serviceBlockWildcardSuffix)]
	after := normalized[lastWild+len(serviceBlockWildcardSuffix):]
	prefix, err = entryBlockPrefix(listPart, false)
	if err != nil {
		return "", "", false, err
	}
	if after == "" {
		return prefix, "", true, nil
	}
	rest, ok := strings.CutPrefix(after, PathSep)
	if !ok {
		return "", "", false, fmt.Errorf("source-address path %q requires a fixed subcontainer below [*]", normalized)
	}
	if rest == "" {
		return "", "", false, fmt.Errorf("source-address path %q requires a fixed subcontainer below [*]", normalized)
	}
	for seg := range strings.SplitSeq(rest, PathSep) {
		if !blockChildName(seg) {
			return "", "", false, fmt.Errorf("source-address path %q requires fixed path segments below [*]", normalized)
		}
	}
	return prefix, rest, true, nil
}

// RegisterSourceAddress registers the scoped tree validator, closed leaf(s)
// (when WholeBlock is false), and network-instance InterfaceUse for one
// outbound source-address site. Callers MUST register during init.
// Safe for concurrent use.
func RegisterSourceAddress(reg SourceAddressRegistration) error {
	if reg.Name == "" {
		return errors.New("source-address registration requires a name")
	}
	normalized := strings.TrimLeft(reg.Path, PathSep)
	if normalized == "" {
		return fmt.Errorf("source-address registration %q requires a non-empty path", reg.Name)
	}
	if strings.TrimSpace(reg.Service) == "" {
		return fmt.Errorf("source-address registration %q requires a service name", reg.Name)
	}
	if strings.TrimSpace(reg.Feature) == "" {
		return fmt.Errorf("source-address registration %q requires a feature description", reg.Name)
	}
	if !reg.WholeBlock && strings.TrimSpace(reg.Effect) == "" {
		return fmt.Errorf("source-address registration %q requires the effect of keeping its closed leaf", reg.Name)
	}
	leaf := reg.Leaf
	if leaf == "" {
		leaf = defaultSourceAddressLeaf
	}
	listenerLeaf := reg.ListenerLeaf
	if listenerLeaf == "" {
		listenerLeaf = defaultSourceListenerLeaf
	}
	niLeaf := reg.NetworkInstanceLeaf
	if niLeaf == "" {
		niLeaf = defaultNetworkInstanceLeaf
	}
	prefix, subPath, isList, err := splitSourcePath(normalized)
	if err != nil {
		return err
	}
	if !reg.WholeBlock {
		if err := RegisterClosedBlock(normalized+PathSep+leaf, reg.Service, reg.Effect); err != nil {
			return err
		}
		if reg.Listener != nil {
			if err := RegisterClosedBlock(normalized+PathSep+listenerLeaf, reg.Service, reg.Effect); err != nil {
				return err
			}
		}
	}

	if err := registerTreeCheck(reg.Name, func(tree *Tree) []treeValidatorFailure {
		if tree == nil {
			return nil
		}
		if !isList {
			node := tree.GetContainerPath(normalized)
			if node == nil {
				return nil
			}
			target := ""
			if reg.Target != nil {
				target = reg.Target(node, "")
			}
			required := true
			if reg.Required != nil {
				required = reg.Required(node, "")
			}
			cliPath := strings.ReplaceAll(normalized, PathSep, " ")
			err := checkSourceNode(cliPath, node, tree, leaf, listenerLeaf, niLeaf, target, required, reg.IPv4Only, reg.SupportsNetworkInstance, reg.Listener)
			if err == nil {
				return nil
			}
			reportPath := normalized + PathSep + leaf
			if reg.WholeBlock {
				reportPath = normalized
			} else if leafErr, ok := errors.AsType[*sourceLeafError](err); ok {
				reportPath = normalized + PathSep + leafErr.leaf
				err = leafErr.err
			}
			return []treeValidatorFailure{{name: reg.Name, blockPath: reportPath, err: err}}
		}

		parent, list := entryBlockList(tree, prefix)
		if parent == nil {
			return nil
		}
		var failures []treeValidatorFailure
		for _, entry := range parent.GetListOrdered(list) {
			key := parent.ListEntryKey(list, entry.Key)
			entryPath := prefix + "[" + entry.Key + "]"
			targetNode := entry.Value
			reportBase := entryPath
			cliPath := strings.ReplaceAll(prefix, PathSep, " ") + " " + key
			if subPath != "" {
				targetNode = entry.Value.GetContainerPath(subPath)
				if targetNode == nil {
					continue
				}
				reportBase = entryPath + PathSep + subPath
				cliPath += " " + strings.ReplaceAll(subPath, PathSep, " ")
			}
			target := ""
			if reg.Target != nil {
				target = reg.Target(targetNode, key)
			}
			required := true
			if reg.Required != nil {
				required = reg.Required(targetNode, key)
			}
			err := checkSourceNode(cliPath, targetNode, tree, leaf, listenerLeaf, niLeaf, target, required, reg.IPv4Only, reg.SupportsNetworkInstance, reg.Listener)
			if err == nil {
				continue
			}
			reportPath := reportBase + PathSep + leaf
			if reg.WholeBlock {
				reportPath = reportBase
			} else if leafErr, ok := errors.AsType[*sourceLeafError](err); ok {
				reportPath = reportBase + PathSep + leafErr.leaf
				err = leafErr.err
			}
			failures = append(failures, treeValidatorFailure{
				name:      reg.Name,
				blockPath: reportPath,
				err:       err,
			})
		}
		return failures
	}); err != nil {
		return err
	}

	schemaPath := strings.ReplaceAll(normalized, serviceBlockWildcardSuffix, "") + PathSep + leaf
	use := ni.InterfaceUse{
		Feature:     reg.Feature,
		SchemaPaths: []string{schemaPath},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      sourceAddressInterfaceUses(prefix, subPath, leaf, niLeaf, isList, reg.SupportsNetworkInstance),
	}
	if reg.SupportsNetworkInstance {
		use.InInstance = sourceAddressInInstanceUses(prefix, subPath, leaf, niLeaf, isList)
	}
	if err := ni.RegisterInterfaceUse(use); err != nil {
		return err
	}
	sourceAddressRegistry.Lock()
	sourceAddressRegistry.entries = append(sourceAddressRegistry.entries, reg)
	sourceAddressRegistry.Unlock()
	return nil
}

func normalizeNetworkInstance(raw string) string {
	if raw == "" {
		return ni.DefaultName
	}
	return raw
}

func collectSourceAddressUses(prefix, subPath, leaf, niLeaf string, isList bool, root map[string]any) []ni.InstanceInterfaceValue {
	parts := strings.Split(prefix, PathSep)
	if len(parts) == 0 {
		return nil
	}
	if root == nil {
		return nil
	}
	cliPrefix := strings.ReplaceAll(prefix, PathSep, " ")
	if !isList {
		section := configvalue.Section(strings.Join(parts, PathSep), root)
		raw, _ := section[leaf].(string) // absent or non-string leaf holds no address
		src, err := network.ParseSourceAddress(raw)
		if err != nil {
			return nil
		}
		if !src.IsAddr() {
			return nil
		}
		instRaw, _ := section[niLeaf].(string) // absent or non-string leaf means default instance
		use := ni.InterfaceUseValue{
			Value: src.Addr().String(),
			Path:  cliPrefix + " " + leaf,
		}
		return []ni.InstanceInterfaceValue{{
			Instance:          normalizeNetworkInstance(instRaw),
			InterfaceUseValue: use,
		}}
	}
	var subParts []string
	subCLI := ""
	if subPath != "" {
		subParts = strings.Split(subPath, PathSep)
		subCLI = " " + strings.ReplaceAll(subPath, PathSep, " ")
	}
	parent := root
	for _, part := range parts[:len(parts)-1] {
		next, ok := parent[part].(map[string]any)
		// refuse-by-default: guards ni.ValidateInterfaceUses -- an absent enclosing container holds no configured source-address.
		if !ok {
			return nil
		}
		parent = next
	}
	listName := parts[len(parts)-1]
	var values []ni.InstanceInterfaceValue
	for _, entry := range configvalue.ListEntries(parent[listName]) {
		fields := entry.Fields
		present := true
		for _, sp := range subParts {
			next, ok := fields[sp].(map[string]any)
			if !ok {
				present = false
				break
			}
			fields = next
		}
		if !present {
			continue
		}
		raw, _ := fields[leaf].(string) // absent or non-string leaf holds no address
		src, err := network.ParseSourceAddress(raw)
		if err != nil {
			continue
		}
		if !src.IsAddr() {
			continue
		}
		instRaw, _ := fields[niLeaf].(string) // absent or non-string leaf means default instance
		use := ni.InterfaceUseValue{
			Value: src.Addr().String(),
			Path:  cliPrefix + " " + configtext.QuoteCommandWord(entry.Key) + subCLI + " " + leaf,
		}
		values = append(values, ni.InstanceInterfaceValue{
			Instance:          normalizeNetworkInstance(instRaw),
			InterfaceUseValue: use,
		})
	}
	return values
}

func sourceAddressInterfaceUses(prefix, subPath, leaf, niLeaf string, isList, supportsNI bool) func(map[string]any) []ni.InterfaceUseValue {
	return func(root map[string]any) []ni.InterfaceUseValue {
		collected := collectSourceAddressUses(prefix, subPath, leaf, niLeaf, isList, root)
		if len(collected) == 0 {
			return nil
		}
		values := make([]ni.InterfaceUseValue, 0, len(collected))
		for _, item := range collected {
			if supportsNI && item.Instance != ni.DefaultName {
				continue
			}
			values = append(values, item.InterfaceUseValue)
		}
		return values
	}
}

func sourceAddressInInstanceUses(prefix, subPath, leaf, niLeaf string, isList bool) func(map[string]any) []ni.InstanceInterfaceValue {
	return func(root map[string]any) []ni.InstanceInterfaceValue {
		collected := collectSourceAddressUses(prefix, subPath, leaf, niLeaf, isList, root)
		if len(collected) == 0 {
			return nil
		}
		var values []ni.InstanceInterfaceValue
		for _, item := range collected {
			if item.Instance == ni.DefaultName {
				continue
			}
			values = append(values, item)
		}
		return values
	}
}

func checkSourceNode(cliPath string, node, root *Tree, leaf, listenerLeaf, niLeaf, target string, required, ipv4Only, supportsNI bool, listenerSpec *ListenerSourceSpec) error {
	sourceAddr, _ := node.Get(leaf)
	sourceListener := ""
	if listenerSpec != nil {
		sourceListener, _ = node.Get(listenerLeaf)
	}
	entryNI := ni.DefaultName
	if supportsNI {
		rawNI, _ := node.Get(niLeaf)
		entryNI = normalizeNetworkInstance(rawNI)
	}
	if listenerSpec != nil {
		var candidates []ListenerCandidate
		if listenerSpec.Listeners != nil {
			candidates = listenerSpec.Listeners(root)
		}
		if !required && sourceAddr == "" && sourceListener == "" {
			return nil
		}
		_, err := ResolveListenerSourceInInstance(cliPath, entryNI, sourceAddr, sourceListener, target, *listenerSpec, candidates)
		return err
	}
	if sourceAddr == "" {
		if !required {
			return nil
		}
		return &sourceLeafError{
			leaf: leaf,
			err: opererr.New(
				cliPath+": "+leaf+" is not set",
				"Ze opens this connection, so the configuration states the address it sends from",
				"set "+cliPath+" "+leaf+" auto",
			),
		}
	}
	src, err := network.ParseSourceAddress(sourceAddr)
	if err != nil {
		return &sourceLeafError{
			leaf: leaf,
			err:  sourceParseRefusal(cliPath, leaf, sourceAddr, err),
		}
	}
	if src.IsListener() {
		return &sourceLeafError{
			leaf: leaf,
			err: opererr.New(
				cliPath+": "+leaf+" listener is not supported on this service",
				"this service binds no listener of its own to reuse as an outbound source address",
				"set "+cliPath+" "+leaf+" auto, or give an address of this router",
			),
		}
	}
	if ipv4Only && src.IsAddr() && !src.Addr().Is4() {
		return &sourceLeafError{
			leaf: leaf,
			err: opererr.New(
				cliPath+": "+leaf+" "+src.Addr().String()+" is not an IPv4 address",
				"this service sends IPv4 packets only",
				"set "+cliPath+" "+leaf+" auto, or give an IPv4 address of this router",
			),
		}
	}
	if err := network.CheckSourceFamily(src, target); err != nil {
		return &sourceLeafError{
			leaf: leaf,
			err: opererr.New(
				cliPath+": "+err.Error(),
				"source-address and target must use the same IP address family",
				"set "+cliPath+" "+leaf+" auto, or give an address of the same family as "+target,
			),
		}
	}
	return nil
}

func sourceParseRefusal(cliPath, leaf, raw string, err error) error {
	if errors.Is(err, network.ErrUnspecifiedSource) {
		return opererr.New(
			cliPath+": "+leaf+" "+raw+" is not an address Ze can send from",
			"it means any address, and the word for that is auto",
			"set "+cliPath+" "+leaf+" auto, or give an address of this router",
		)
	}
	return opererr.New(
		cliPath+": "+leaf+" "+raw+" is not a valid source address",
		err.Error(),
		"set "+cliPath+" "+leaf+" auto, or give an address of this router",
	)
}

// ResolveListenerSource resolves Option A (source-address or source-listener)
// in the default network instance against the service's declared listeners. It
// enforces presence, mutual exclusion, non-wildcard matching, dangling-name
// refusal, IPv4-only bounds, and target family compatibility.
func ResolveListenerSource(cliPath, sourceAddr, sourceListener, target string, spec ListenerSourceSpec, candidates []ListenerCandidate) (network.SourceAddress, error) {
	return ResolveListenerSourceInInstance(cliPath, ni.DefaultName, sourceAddr, sourceListener, target, spec, candidates)
}

// ResolveListenerSourceInInstance resolves Option A (source-address or
// source-listener) in networkInstance against the service's declared listeners.
// It filters automatic listener matching to candidates in networkInstance and
// refuses a named source-listener declared on another network instance.
func ResolveListenerSourceInInstance(cliPath, networkInstance, sourceAddr, sourceListener, target string, spec ListenerSourceSpec, candidates []ListenerCandidate) (network.SourceAddress, error) {
	entryNI := normalizeNetworkInstance(networkInstance)
	sameInstance := make([]ListenerCandidate, 0, len(candidates))
	for _, cand := range candidates {
		if normalizeNetworkInstance(cand.NetworkInstance) == entryNI {
			sameInstance = append(sameInstance, cand)
		}
	}
	if sourceAddr != "" && sourceListener != "" {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceListenerLeaf,
			err: opererr.New(
				cliPath+": both source-address and source-listener are set",
				"set either source-address or source-listener on this entry, never both",
				"delete "+cliPath+" source-listener, or delete "+cliPath+" source-address",
			),
		}
	}
	if sourceAddr == "" && sourceListener == "" {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceAddressLeaf,
			err: opererr.New(
				cliPath+": source-address is not set",
				"Ze opens this connection, so the configuration states the address it sends from",
				"set "+cliPath+" source-address auto, or set "+cliPath+" source-listener <name>",
			),
		}
	}
	if sourceListener != "" {
		for _, cand := range candidates {
			if cand.Name != sourceListener {
				continue
			}
			candNI := normalizeNetworkInstance(cand.NetworkInstance)
			if candNI != entryNI {
				return network.SourceAddress{}, &sourceLeafError{
					leaf: defaultSourceListenerLeaf,
					err: opererr.New(
						cliPath+": source-listener "+sourceListener+" belongs to network-instance "+candNI+", not "+entryNI,
						"an outbound connection can reuse only a listener in the same network-instance",
						"set "+cliPath+" network-instance "+candNI+", choose a listener in "+entryNI+", or set "+cliPath+" source-address auto",
					),
				}
			}
		}
		return resolveNamedListener(cliPath, sourceListener, target, spec, sameInstance)
	}
	src, err := network.ParseSourceAddress(sourceAddr)
	if err != nil {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceAddressLeaf,
			err:  sourceParseRefusal(cliPath, defaultSourceAddressLeaf, sourceAddr, err),
		}
	}
	if src.IsAuto() {
		return src, nil
	}
	if src.IsAddr() {
		if spec.IPv4Only && !src.Addr().Is4() {
			return network.SourceAddress{}, &sourceLeafError{
				leaf: defaultSourceAddressLeaf,
				err: opererr.New(
					cliPath+": source-address "+src.Addr().String()+" is not an IPv4 address",
					"this service sends IPv4 packets only",
					"set "+cliPath+" source-address auto, or give an IPv4 address of this router",
				),
			}
		}
		if err := network.CheckSourceFamily(src, target); err != nil {
			return network.SourceAddress{}, &sourceLeafError{
				leaf: defaultSourceAddressLeaf,
				err: opererr.New(
					cliPath+": "+err.Error(),
					"source-address and target must use the same IP address family",
					"set "+cliPath+" source-address auto, or give an address of the same family as "+target,
				),
			}
		}
		return src, nil
	}
	return resolveMatchingListener(cliPath, target, spec, sameInstance)
}

func resolveNamedListener(cliPath, name, target string, spec ListenerSourceSpec, candidates []ListenerCandidate) (network.SourceAddress, error) {
	var found *ListenerCandidate
	names := make([]string, 0, len(candidates))
	for i := range candidates {
		names = append(names, candidates[i].Name)
		if candidates[i].Name == name {
			found = &candidates[i]
		}
	}
	if found == nil {
		slices.Sort(names)
		var why textbuf.Buffer
		if len(names) == 0 {
			why.Str(spec.ServicePath).Str(" declares no listeners")
		} else {
			why.Str(spec.ServicePath).Str(" declares listeners: ").Str(strings.Join(names, ", "))
		}
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceListenerLeaf,
			err: opererr.New(
				cliPath+": source-listener "+name+" does not exist",
				why.String(),
				"set "+cliPath+" source-listener <name>, set "+cliPath+" source-address auto, or give an explicit IP",
			),
		}
	}
	addr, err := netip.ParseAddr(found.IP)
	if err != nil {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceListenerLeaf,
			err: opererr.New(
				cliPath+": source-listener "+name+" has invalid binding address "+found.IP,
				err.Error(),
				"configure a concrete IP on "+spec.ServicePath+" listener "+name+", or set "+cliPath+" source-address auto",
			),
		}
	}
	unmapped := addr.Unmap()
	if unmapped.IsUnspecified() {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceListenerLeaf,
			err: opererr.New(
				cliPath+": source-listener "+name+" binds wildcard address "+unmapped.String(),
				"Ze cannot send from a wildcard listener binding address",
				"configure a concrete binding IP on listener "+name+", or set "+cliPath+" source-address auto",
			),
		}
	}
	if spec.IPv4Only && !unmapped.Is4() {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceListenerLeaf,
			err: opererr.New(
				cliPath+": source-listener "+name+" binds IPv6 address "+unmapped.String(),
				"this service sends IPv4 packets only",
				"configure an IPv4 listener, or set "+cliPath+" source-address auto",
			),
		}
	}
	src, err := network.SourceAddressFromAddr(unmapped)
	if err != nil {
		return network.SourceAddress{}, &sourceLeafError{leaf: defaultSourceListenerLeaf, err: err}
	}
	if err := network.CheckSourceFamily(src, target); err != nil {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceListenerLeaf,
			err: opererr.New(
				cliPath+": source-listener "+name+" ("+unmapped.String()+") does not match target "+target,
				err.Error(),
				"choose a listener of the same family, set "+cliPath+" source-address auto, or give an explicit IP",
			),
		}
	}
	return src, nil
}

func resolveMatchingListener(cliPath, target string, spec ListenerSourceSpec, candidates []ListenerCandidate) (network.SourceAddress, error) {
	wantFamily := ""
	const familyIPv4 = "IPv4"
	targetAddr, hasTargetAddr := parseTargetIP(target)
	if hasTargetAddr {
		if targetAddr.Is4() {
			wantFamily = familyIPv4
		} else {
			wantFamily = "IPv6"
		}
		if spec.IPv4Only && targetAddr.Is6() {
			return network.SourceAddress{}, &sourceLeafError{
				leaf: defaultSourceAddressLeaf,
				err: opererr.New(
					cliPath+": source-address listener cannot match IPv6 target "+targetAddr.String(),
					"this service selects IPv4 listeners only",
					"set "+cliPath+" source-address auto, or give an explicit IP",
				),
			}
		}
	} else if spec.IPv4Only {
		wantFamily = familyIPv4
	}

	type matchedListener struct {
		name string
		addr netip.Addr
	}
	var matches []matchedListener
	for _, cand := range candidates {
		addr, err := netip.ParseAddr(cand.IP)
		if err != nil {
			continue
		}
		unmapped := addr.Unmap()
		if unmapped.IsUnspecified() {
			continue
		}
		if wantFamily == "IPv4" && !unmapped.Is4() {
			continue
		}
		if wantFamily == "IPv6" && !unmapped.Is6() {
			continue
		}
		matches = append(matches, matchedListener{name: cand.Name, addr: unmapped})
	}

	familyLabel := ""
	if wantFamily != "" {
		familyLabel = wantFamily + " "
	}
	if len(matches) == 0 {
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceAddressLeaf,
			err: opererr.New(
				cliPath+": source-address listener matches no non-wildcard "+familyLabel+"listener",
				spec.ServicePath+" has no non-wildcard "+familyLabel+"listener to reuse as a source address",
				"set "+cliPath+" source-listener <name>, "+cliPath+" source-address auto, or an explicit IP",
			),
		}
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, m := range matches {
			names[i] = m.name
		}
		slices.Sort(names)
		return network.SourceAddress{}, &sourceLeafError{
			leaf: defaultSourceAddressLeaf,
			err: opererr.New(
				cliPath+": source-address listener matches multiple "+familyLabel+"listeners ("+strings.Join(names, ", ")+")",
				"Ze will not pick one listener silently",
				"set "+cliPath+" source-listener <name>, "+cliPath+" source-address auto, or an explicit IP",
			),
		}
	}
	src, err := network.SourceAddressFromAddr(matches[0].addr)
	if err != nil {
		return network.SourceAddress{}, &sourceLeafError{leaf: defaultSourceAddressLeaf, err: err}
	}
	return src, nil
}

func parseTargetIP(target string) (netip.Addr, bool) {
	if target == "" {
		return netip.Addr{}, false
	}
	host := target
	if h, _, err := net.SplitHostPort(target); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}
