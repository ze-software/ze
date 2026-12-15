// Design: docs/architecture/container/network.md -- the port-blocked doctor check
// Related: verify.go -- the parse that reads the operator's forward chains
// Related: apply.go -- the apply that records what the check judges
// Related: tables.go -- the translation terms whose traffic the policy must accept
// Related: register.go -- the registration of the check and of its code

package network

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The doctor check of a published port the operator's firewall policy blocks,
// and its codes.
const (
	checkPortBlocked            = "container-port-blocked"
	codePortBlocked             = "doctor-container-port-blocked"
	codePortPolicyIndeterminate = "doctor-container-port-policy-indeterminate"
	// orderPortBlocked follows the runtime's and the store's container checks
	// (791 to 797).
	orderPortBlocked = 798
	// severityPortBlocked: the container runs and the port is published, and
	// a client beyond the router cannot reach it.
	severityPortBlocked = "warning"

	cmdShowFirewallAppliedDestinations = "show firewall applied-destinations"
	appliedDestinationsTimeout         = 5 * time.Second
	groupRefPrefix                     = "@"
	literalNone                        = "none"
)

// The words of the firewall schema the check reads and its fix line writes
// (internal/component/firewall/yang/ze-firewall-conf.yang). The accept action
// of a then block is the word chainPolicyAccept names.
const (
	leafFamily             = "family"
	listChain              = "chain"
	listTerm               = "term"
	leafHook               = "hook"
	leafPolicy             = "policy"
	leafOutputInterface    = "output-interface"
	leafDestinationAddress = "destination-address"
	leafDestinationPort    = "destination-port"
	familyInet             = "inet"
	hookForward            = "forward"
	policyDrop             = "drop"
	interfaceWildcard      = "*"
	// fixTermPrefix starts the name of the term the fix line adds:
	// container_INSTANCE_PORT. No instance or port name holds an underscore,
	// so two such names never collide.
	fixTermPrefix = "container_"
)

// ForwardChain is one base chain of the operator's firewall config at the
// forward hook whose policy is drop: a chain that drops every forwarded
// packet none of its terms accepts. A connection from beyond the router to a
// published port is forwarded after its translation, so it crosses each such
// chain. It holds no func and no channel, as Config requires.
type ForwardChain struct {
	Table string
	Chain string
	// IPv4 and IPv6 say which families the chain's table carries. A table of
	// another family (arp, bridge, netdev) carries neither: a routed
	// connection does not cross it.
	IPv4 bool
	IPv6 bool
	// Accepts are the chain's accepting terms that name an output interface
	// or a destination prefix, in the chain's order.
	Accepts []ForwardAccept
}

// ForwardAccept is what the check reads of one accepting term: the two
// matches the judgment is made on, and nothing else of the term.
type ForwardAccept struct {
	// Term is the term name inside the forward chain, recorded when the term
	// references a sourced policy address-group so the doctor check can look up
	// its applied destination intervals from the firewall component.
	Term string
	// OutputInterface is a literal output-interface match (exact name or
	// prefix before a trailing asterisk). Empty when the term has no literal
	// output-interface match: that emptiness is the guard namesBridge reads.
	OutputInterface string
	// OutputInterfaces holds the exact interface names resolved from an
	// @interface-group output-interface match, in definition order. Empty
	// when the term has no grouped output-interface match.
	OutputInterfaces []string
	// Destinations holds the resolved prefixes of the term's static
	// destination-address match, in order. Empty when the term has no static
	// destination-address match or defers to SourcedGroups.
	Destinations []netip.Prefix
	// SourcedGroups holds the sorted sourced policy address-group names
	// referenced by destination-address. Empty for static-only terms.
	SourcedGroups []string
	// DynamicGroups holds the sorted dynamic (packet-learned) policy
	// address-group names referenced by destination-address. Learned keys change
	// per packet, so container destination checks report these terms as
	// indeterminate.
	DynamicGroups []string
}

// parseForwardChains reads the operator's firewall config for the chains the
// port-blocked check judges, sorted by table then chain so two parses of one
// config compare equal. It resolves policy group references over groups and
// propagates missing or invalid definition errors. It judges nothing else of
// the firewall config: the firewall component verifies it. A term list whose
// order was not delivered is refused, as the firewall component refuses it.
func parseForwardChains(firewall map[string]any, groups policygroup.Lookup) ([]ForwardChain, error) {
	tables, held := firewall[sectionTableKey].(map[string]any)
	if !held {
		return nil, nil
	}
	var chains []ForwardChain
	for _, table := range slices.Sorted(maps.Keys(tables)) {
		fields, isObject := tables[table].(map[string]any)
		if !isObject {
			continue
		}
		found, err := tableForwardChains(table, fields, groups)
		if err != nil {
			return nil, err
		}
		chains = append(chains, found...)
	}
	return chains, nil
}

// tableForwardChains answers the dropping forward chains of one table.
func tableForwardChains(table string, fields map[string]any, groups policygroup.Lookup) ([]ForwardChain, error) {
	held, hasChains := fields[listChain].(map[string]any)
	if !hasChains {
		return nil, nil
	}
	ipv4, ipv6 := tableFamilies(fields[leafFamily])
	var chains []ForwardChain
	for _, name := range slices.Sorted(maps.Keys(held)) {
		chain, isObject := held[name].(map[string]any)
		if !isObject {
			continue
		}
		if !dropsAtForward(chain) {
			continue
		}
		accepts, err := forwardAccepts(table, name, chain, groups)
		if err != nil {
			return nil, err
		}
		chains = append(chains, ForwardChain{Table: table, Chain: name, IPv4: ipv4, IPv6: ipv6, Accepts: accepts})
	}
	return chains, nil
}

// tableFamilies answers which of the two routed families a table of the
// family leaf carries. The set of family words is the firewall schema's, open
// to this package: a word it does not list carries neither family here.
func tableFamilies(family any) (ipv4, ipv6 bool) {
	switch family {
	case familyInet:
		return true, true
	case familyIPv4:
		return true, false
	case familyIPv6:
		return false, true
	}
	return false, false
}

// dropsAtForward answers whether chain is a base chain at the forward hook
// whose policy is drop.
func dropsAtForward(chain map[string]any) bool {
	if chain[leafHook] != hookForward {
		return false
	}
	return chain[leafPolicy] == policyDrop
}

// forwardAccepts answers the accepting terms of chain that name an output
// interface or a destination prefix.
func forwardAccepts(table, chainName string, chain map[string]any, groups policygroup.Lookup) ([]ForwardAccept, error) {
	terms, err := configorder.Entries(chain, listTerm, leafName)
	if err != nil {
		return nil, opererr.Wrap(err,
			"the terms of chain "+chainName+" of firewall table "+table+" cannot be read in their order",
			"a published container port is judged against the accepting terms of each forward chain that drops",
			"ze show config "+firewallRoot,
		)
	}
	var accepts []ForwardAccept
	for _, term := range terms {
		then, hasThen := term.Map[leafThen].(map[string]any)
		if !hasThen {
			continue
		}
		if _, accepting := then[chainPolicyAccept]; !accepting {
			continue
		}
		when, hasWhen := term.Map[leafWhen].(map[string]any)
		if !hasWhen {
			continue
		}
		accept, named, err := acceptOf(when, table, chainName, term.Key, groups)
		if err != nil {
			return nil, err
		}
		if named {
			accepts = append(accepts, accept)
		}
	}
	return accepts, nil
}

// acceptOf resolves the output-interface and destination-address matches of a
// when block over groups, and answers whether the term holds a usable match
// the check can count as accepting. Because nftables ANDs all conditions in a
// when block, a term whose destination-address is present and resolves to zero
// effective prefixes (literal none, a nobody group alone, or an empty
// complement alone) matches no packets and is excluded even when
// output-interface matches the container bridge. Missing or invalid group
// definitions return an error.
func acceptOf(when map[string]any, table, chain, term string, groups policygroup.Lookup) (ForwardAccept, bool, error) {
	var accept ForwardAccept
	named := false
	if raw, hasOut := when[leafOutputInterface]; hasOut {
		device, isWord := raw.(string)
		if !isWord {
			return ForwardAccept{}, false, refuseNonStringOutputInterface(table, chain, term)
		}
		leafPath := termWhenLeafPath(table, chain, term, leafOutputInterface)
		res, err := policygroup.ResolveInterface(leafPath, device, groups)
		if err != nil {
			return ForwardAccept{}, false, err
		}
		switch {
		case res.IsGroup():
			accept.OutputInterfaces = res.Names
		case res.Wildcard:
			accept.OutputInterface = res.Name + interfaceWildcard
		default:
			accept.OutputInterface = res.Name
		}
		named = true
	}
	if raw, hasDest := when[leafDestinationAddress]; hasDest {
		leafPath := termWhenLeafPath(table, chain, term, leafDestinationAddress)
		tokens := configvalue.LeafList(raw)
		sourcedGroups, dynamicGroups, hasLive, err := detectLiveDestinationTokens(leafPath, tokens, groups)
		if err != nil {
			return ForwardAccept{}, false, err
		}
		if hasLive {
			accept.Term = term
			accept.SourcedGroups = sourcedGroups
			accept.DynamicGroups = dynamicGroups
			named = true
		} else {
			res, err := policygroup.ResolveStatic(leafPath, tokens, groups)
			if err != nil {
				return ForwardAccept{}, false, err
			}
			if res.LiteralNone {
				return ForwardAccept{}, false, nil
			}
			if len(res.IPv4)+len(res.IPv6) == 0 {
				return ForwardAccept{}, false, nil
			}
			accept.Destinations = make([]netip.Prefix, 0, len(res.IPv4)+len(res.IPv6))
			accept.Destinations = append(accept.Destinations, res.IPv4...)
			accept.Destinations = append(accept.Destinations, res.IPv6...)
			named = true
		}
	}
	return accept, named, nil
}

// detectLiveDestinationTokens checks whether tokens reference at least one
// sourced or dynamic policy address-group. When none is referenced it returns
// (nil, nil, false, nil) so the caller runs policygroup.ResolveStatic
// unchanged. When at least one sourced or dynamic group is referenced it
// validates every token's syntax and group references without lowering
// datasets and returns the sorted unique sourced and dynamic group names.
func detectLiveDestinationTokens(leafPath string, tokens []string, groups policygroup.Lookup) ([]string, []string, bool, error) {
	var sourcedSeen map[string]struct{}
	var dynamicSeen map[string]struct{}
	for _, tok := range tokens {
		name, isRef := strings.CutPrefix(tok, groupRefPrefix)
		if !isRef {
			continue
		}
		node, ok := groups.Group(policygroup.KindAddress, name)
		if !ok {
			continue
		}
		if _, isDynamic, err := policygroup.ParsePacketSet(name, node); err != nil {
			return nil, nil, false, err
		} else if isDynamic {
			if dynamicSeen == nil {
				dynamicSeen = make(map[string]struct{})
			}
			dynamicSeen[name] = struct{}{}
			continue
		}
		_, isSourced, err := policygroup.IsSourced(name, node)
		if err != nil {
			return nil, nil, false, err
		}
		if !isSourced {
			continue
		}
		if sourcedSeen == nil {
			sourcedSeen = make(map[string]struct{})
		}
		sourcedSeen[name] = struct{}{}
	}
	if len(sourcedSeen) == 0 && len(dynamicSeen) == 0 {
		return nil, nil, false, nil
	}
	if slices.Contains(tokens, literalNone) {
		return nil, nil, false, opererr.New(
			leafPath+" combines literal none with live address-group members",
			"literal none matches no address and cannot appear beside another address or group",
			"delete "+leafPath+" "+literalNone,
		)
	}
	for _, tok := range tokens {
		if name, isRef := strings.CutPrefix(tok, groupRefPrefix); isRef {
			node, ok := groups.Group(policygroup.KindAddress, name)
			if !ok {
				if _, err := policygroup.ResolveStatic(leafPath, []string{tok}, groups); err != nil {
					return nil, nil, false, err
				}
				continue
			}
			if _, isDynamic, err := policygroup.ParsePacketSet(name, node); err != nil {
				return nil, nil, false, err
			} else if isDynamic {
				continue
			}
			_, isSourced, err := policygroup.IsSourced(name, node)
			if err != nil {
				return nil, nil, false, err
			}
			if isSourced {
				if _, _, err := policygroup.SourceIdentityFromNode(name, node); err != nil {
					return nil, nil, false, err
				}
				continue
			}
			if _, err := policygroup.ResolveStatic(leafPath, []string{tok}, groups); err != nil {
				return nil, nil, false, err
			}
			continue
		}
		if _, err := netip.ParsePrefix(tok); err == nil {
			continue
		}
		if _, err := netip.ParseAddr(tok); err == nil {
			continue
		}
		if _, err := policygroup.ResolveStatic(leafPath, []string{tok}, groups); err != nil {
			return nil, nil, false, err
		}
	}
	var sourcedNames, dynamicNames []string
	if len(sourcedSeen) > 0 {
		sourcedNames = slices.Sorted(maps.Keys(sourcedSeen))
	}
	if len(dynamicSeen) > 0 {
		dynamicNames = slices.Sorted(maps.Keys(dynamicSeen))
	}
	return sourcedNames, dynamicNames, true, nil
}

// termWhenLeafPath builds the operator config path of one leaf inside a
// firewall term's when block, as policygroup errors display it.
func termWhenLeafPath(table, chain, term, leaf string) string {
	var tb textbuf.Buffer
	return tb.Str(firewallRoot).Byte(' ').Str(sectionTableKey).Byte(' ').Str(table).
		Byte(' ').Str(listChain).Byte(' ').Str(chain).
		Byte(' ').Str(listTerm).Byte(' ').Str(term).
		Byte(' ').Str(leafWhen).Byte(' ').Str(leaf).String()
}

func refuseNonStringOutputInterface(table, chain, term string) error {
	path := termWhenLeafPath(table, chain, term, leafOutputInterface)
	return opererr.New(
		path+" is not an interface name string",
		"the output-interface match must be a Linux interface name, a trailing '*' wildcard, or @interface-group",
		"set "+path+" eth0",
	)
}

// namesBridge answers whether the term's output-interface match names bridge:
// an exact member of a resolved interface group, the same literal name, or a
// prefix of it before a trailing asterisk.
func (a ForwardAccept) namesBridge(bridge string) bool {
	if slices.Contains(a.OutputInterfaces, bridge) {
		return true
	}
	if a.OutputInterface == "" {
		return false
	}
	prefix, wildcard := strings.CutSuffix(a.OutputInterface, interfaceWildcard)
	if wildcard {
		return strings.HasPrefix(bridge, prefix)
	}
	return a.OutputInterface == bridge
}

// namesAddress answers whether a member of the term's destination-address
// holds address. A term with no destination member names no address.
func (a ForwardAccept) namesAddress(address netip.Addr) bool {
	for _, destination := range a.Destinations {
		if destination.Contains(address) {
			return true
		}
	}
	return false
}

// carries answers whether the chain's table carries the family of address.
func (c ForwardChain) carries(address netip.Addr) bool {
	if address.Is4() {
		return c.IPv4
	}
	return c.IPv6
}

// blocks answers whether the chain drops a forwarded connection to one of
// the port's targets: the chain's table carries the target's family and no
// accepting term names the port's bridge as output interface or the target
// as destination. It judges those two matches only, so it reports a port a
// term accepts by another match, and misses a drop term ahead of the
// accepting one.
func (c ForwardChain) blocks(port publishedPort) bool {
	for _, target := range port.targets {
		if !c.carries(target) {
			continue
		}
		if !c.accepts(port.bridge, target) {
			return true
		}
	}
	return false
}

// accepts answers whether a term of the chain names bridge or target.
func (c ForwardChain) accepts(bridge string, target netip.Addr) bool {
	for _, accept := range c.Accepts {
		if accept.namesBridge(bridge) {
			return true
		}
		if accept.namesAddress(target) {
			return true
		}
	}
	return false
}

// publishedPort is one port entry of an enabled instance, as the apply
// translated it: what the port-blocked check judges.
type publishedPort struct {
	instance string
	port     string
	protocol string
	// containerPorts is the destination port a forwarded packet carries:
	// the translation rewrote the public port before the forward hook.
	containerPorts portRange
	bridge         string
	// targets are the instance's addresses on its first network the port is
	// translated to, one per family the port is published in.
	targets []netip.Addr
}

// portPolicy is what one apply recorded for the port-blocked check: the
// ports it translated and the chains of the operator's policy they cross.
// Its zero value holds no port, which reports nothing.
type portPolicy struct {
	ports  []publishedPort
	chains []ForwardChain
}

// publishedPorts answers the ports the tables of cfg translate, with the
// address each is translated to: the ports of every enabled instance, in
// instance and port name order. A disabled instance publishes nothing
// (publishedTerms), so it has no port here.
func publishedPorts(cfg Config, records map[string]addressRecord) []publishedPort {
	var ports []publishedPort
	for _, instance := range cfg.Instances {
		if !instance.publishes() {
			continue
		}
		network, _ := cfg.network(instance.Attachments[0].Network) // parseSections refused an attachment to an unknown network
		given := records[network.Name].Instances[instance.Name]
		for _, port := range instance.Ports {
			ports = append(ports, publishedPort{
				instance:       instance.Name,
				port:           port.Name,
				protocol:       port.Protocol,
				containerPorts: port.ContainerPorts,
				bridge:         network.Bridge,
				targets:        portTargets(network, port, given.Addresses),
			})
		}
	}
	return ports
}

// portTargets answers the instance's address in each family the port is
// published in. assigned holds one address per prefix of network, in the
// same order; buildTables refused a config whose assignment is shorter.
func portTargets(network Network, port Port, assigned []netip.Addr) []netip.Addr {
	var targets []netip.Addr
	for index, prefix := range network.Prefixes {
		if index >= len(assigned) {
			break
		}
		if port.publishedIn(prefix.Addr().Is4()) {
			targets = append(targets, assigned[index])
		}
	}
	return targets
}

// publishedIn answers whether the port is published in the asked family: in
// every family when it has no public address, else in the family of each.
func (p Port) publishedIn(ipv4 bool) bool {
	if len(p.PublicAddresses) == 0 {
		return true
	}
	for _, address := range p.PublicAddresses {
		if address.Is4() == ipv4 {
			return true
		}
	}
	return false
}

// findings answers one finding per published port and chain that blocks it,
// in port then chain order.
func (p portPolicy) findings() []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	for _, port := range p.ports {
		for _, chain := range p.chains {
			if !chain.blocks(port) {
				continue
			}
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codePortBlocked,
				Severity: severityPortBlocked,
				Message:  blockedMessage(port, chain),
				Fix:      acceptingTerm(port, chain),
			})
		}
	}
	return findings
}

// blockedMessage says which port is blocked, by which chain, and what the
// policy must hold.
func blockedMessage(port publishedPort, chain ForwardChain) string {
	addresses := make([]string, 0, len(port.targets))
	for _, target := range port.targets {
		if chain.carries(target) {
			addresses = append(addresses, target.String())
		}
	}
	return "container " + port.instance + " port " + port.port + " is published and the firewall policy blocks it: chain " +
		chain.Chain + " of firewall table " + chain.Table + " is at the forward hook with policy drop, and none of its accepting terms names output-interface " +
		port.bridge + " or destination-address " + strings.Join(addresses, " or ") +
		", so a connection from beyond the router is translated and then dropped. Paste the lines below into ze config edit: they add a term that accepts " +
		port.protocol + " to port " + port.containerPorts.String() + " leaving by " + port.bridge +
		". The replies need a term of their own, by connection-state established,related or by input-interface " + port.bridge +
		". The editor adds a new term after the chain's existing terms, so it accepts only what no earlier term drops"
}

// acceptingTerm answers the lines that add, to chain, the term that accepts
// the port's forwarded traffic, and commit it. The term matches the protocol,
// the container port (the destination after translation) and the bridge as
// output interface, so one term serves both families.
func acceptingTerm(port publishedPort, chain ForwardChain) string {
	term := "set " + firewallRoot + " " + sectionTableKey + " " + chain.Table + " " + listChain + " " + chain.Chain +
		" " + listTerm + " " + fixTermPrefix + port.instance + termSeparator + port.port + " "
	return term + leafWhen + " " + leafProtocol + " " + port.protocol + "\n" +
		term + leafWhen + " " + leafDestinationPort + " " + port.containerPorts.String() + "\n" +
		term + leafWhen + " " + leafOutputInterface + " " + port.bridge + "\n" +
		term + leafThen + " " + chainPolicyAccept + "\n" +
		"commit now"
}

// answerPortBlocked answers show doctor's request for the port-blocked
// check from what the last apply recorded. For static-only firewall configs it
// makes zero engine calls. When any forward chain references a sourced policy
// address-group in destination-address, it queries the firewall component's
// read-only applied destinations view and evaluates concrete applied intervals.
func (m *manager) answerPortBlocked() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	policy := m.policy
	client := m.client
	queryFn := m.destViewQuery
	m.mu.Unlock()

	if !policy.hasSourcedDestinations() {
		return policy.findings(), nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), appliedDestinationsTimeout)
	defer cancel()

	var view appliedDestinationsView
	var queryErr error
	if queryFn != nil {
		view, queryErr = queryFn(ctx)
	} else {
		view, queryErr = queryAppliedDestinations(ctx, client)
	}
	return policy.findingsWithAppliedView(view, queryErr), nil
}

// appliedInterval mirrors one closed inclusive interval from the firewall's
// `show firewall applied-destinations` JSON document.
type appliedInterval struct {
	Lo string `json:"lo"`
	Hi string `json:"hi"`
}

type appliedDestTerm struct {
	Chain         string            `json:"chain"`
	Term          string            `json:"term"`
	SourcedGroups []string          `json:"sourced-groups,omitempty"`
	DynamicGroups []string          `json:"dynamic-groups,omitempty"`
	Indeterminate bool              `json:"indeterminate,omitempty"`
	IntervalsV4   []appliedInterval `json:"intervals-v4,omitempty"`
	IntervalsV6   []appliedInterval `json:"intervals-v6,omitempty"`
}

type appliedDestTable struct {
	Table      string            `json:"table"`
	Family     string            `json:"family"`
	HeldBack   bool              `json:"held-back,omitempty"`
	HeldGroups []string          `json:"held-groups,omitempty"`
	Terms      []appliedDestTerm `json:"terms,omitempty"`
}

type appliedDestinationsView struct {
	Generation uint32             `json:"generation"`
	Tables     []appliedDestTable `json:"tables,omitempty"`
}

func (a ForwardAccept) hasOutputInterface() bool {
	return a.OutputInterface != "" || len(a.OutputInterfaces) > 0
}

func (c ForwardChain) hasSourcedDestinations() bool {
	for _, accept := range c.Accepts {
		if len(accept.SourcedGroups) > 0 {
			return true
		}
		if len(accept.DynamicGroups) > 0 {
			return true
		}
	}
	return false
}

func (p portPolicy) hasSourcedDestinations() bool {
	if len(p.ports) == 0 {
		return false
	}
	for _, chain := range p.chains {
		if chain.hasSourcedDestinations() {
			return true
		}
	}
	return false
}

func queryAppliedDestinations(ctx context.Context, client container.EngineClient) (appliedDestinationsView, error) {
	if client == nil {
		return appliedDestinationsView{}, errors.New("container plugin holds no engine connection")
	}
	status, raw, err := client.DispatchCommand(ctx, cmdShowFirewallAppliedDestinations)
	if err != nil {
		return appliedDestinationsView{}, err
	}
	if status != "done" {
		return appliedDestinationsView{}, errors.New("firewall applied-destinations returned status " + status)
	}
	var view appliedDestinationsView
	if err := json.Unmarshal(raw, &view); err != nil {
		return appliedDestinationsView{}, err
	}
	return view, nil
}

type sourcedChainVerdict uint8

const (
	verdictAccepted sourcedChainVerdict = iota
	verdictBlocked
	verdictIndeterminate
)

func (p portPolicy) findingsWithAppliedView(view appliedDestinationsView, queryErr error) []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	for _, port := range p.ports {
		for _, chain := range p.chains {
			if !chain.hasSourcedDestinations() {
				if !chain.blocks(port) {
					continue
				}
				findings = append(findings, rpc.DoctorCheckDiagnostic{
					Code:     codePortBlocked,
					Severity: severityPortBlocked,
					Message:  blockedMessage(port, chain),
					Fix:      acceptingTerm(port, chain),
				})
				continue
			}
			verdict, sourcedGroups, dynamicGroups, reason := chain.evaluateWithAppliedView(port, view, queryErr)
			switch verdict {
			case verdictAccepted:
				// Accepted by the chain; no finding.
			case verdictBlocked:
				findings = append(findings, rpc.DoctorCheckDiagnostic{
					Code:     codePortBlocked,
					Severity: severityPortBlocked,
					Message:  blockedMessage(port, chain),
					Fix:      acceptingTerm(port, chain),
				})
			case verdictIndeterminate:
				findings = append(findings, rpc.DoctorCheckDiagnostic{
					Code:     codePortPolicyIndeterminate,
					Severity: severityPortBlocked,
					Message:  indeterminateMessage(port, chain, sourcedGroups, dynamicGroups, reason),
					Fix:      indeterminateFix(sourcedGroups, dynamicGroups),
				})
			}
		}
	}
	return findings
}

func (c ForwardChain) evaluateWithAppliedView(port publishedPort, view appliedDestinationsView, queryErr error) (sourcedChainVerdict, []string, []string, string) {
	for _, target := range port.targets {
		if !c.carries(target) {
			continue
		}
		if c.acceptsStatically(port.bridge, target) {
			continue
		}
		verdict, sourcedGroups, dynamicGroups, reason := c.evaluateSourcedTarget(port.bridge, target, view, queryErr)
		if verdict != verdictAccepted {
			return verdict, sourcedGroups, dynamicGroups, reason
		}
	}
	return verdictAccepted, nil, nil, ""
}

func (c ForwardChain) acceptsStatically(bridge string, target netip.Addr) bool {
	for _, accept := range c.Accepts {
		if len(accept.SourcedGroups) > 0 {
			continue
		}
		if len(accept.DynamicGroups) > 0 {
			continue
		}
		if accept.namesBridge(bridge) {
			return true
		}
		if accept.namesAddress(target) {
			return true
		}
	}
	return false
}

func (c ForwardChain) evaluateSourcedTarget(bridge string, target netip.Addr, view appliedDestinationsView, queryErr error) (sourcedChainVerdict, []string, []string, string) {
	indeterminate := false
	indetSourced := make(map[string]struct{})
	indetDynamic := make(map[string]struct{})
	var indetReason string

	for _, accept := range c.Accepts {
		if len(accept.SourcedGroups) == 0 && len(accept.DynamicGroups) == 0 {
			continue
		}
		if accept.hasOutputInterface() && !accept.namesBridge(bridge) {
			continue
		}
		if len(accept.DynamicGroups) > 0 {
			indeterminate = true
			for _, g := range accept.DynamicGroups {
				indetDynamic[g] = struct{}{}
			}
			indetReason = "term " + accept.Term + " destination-address depends on dynamic policy address-group entries learned per packet"
			if len(accept.SourcedGroups) == 0 {
				continue
			}
		}
		if queryErr != nil {
			indeterminate = true
			for _, g := range accept.SourcedGroups {
				indetSourced[g] = struct{}{}
			}
			indetReason = "applied destinations for the sourced group are unavailable: " + queryErr.Error()
			continue
		}
		tbl, foundTable := findAppliedDestTable(view.Tables, c.Table)
		if !foundTable {
			indeterminate = true
			for _, g := range accept.SourcedGroups {
				indetSourced[g] = struct{}{}
			}
			indetReason = "firewall table " + c.Table + " is not present in the applied destinations view"
			continue
		}
		if tbl.HeldBack {
			indeterminate = true
			groups := tbl.HeldGroups
			if len(groups) == 0 {
				groups = accept.SourcedGroups
			}
			for _, g := range groups {
				indetSourced[g] = struct{}{}
			}
			indetReason = "firewall table " + c.Table + " is held back while its sourced policy address-group has no stored members"
			continue
		}
		term, foundTerm := findAppliedDestTerm(tbl.Terms, c.Chain, accept.Term)
		if !foundTerm {
			indeterminate = true
			for _, g := range accept.SourcedGroups {
				indetSourced[g] = struct{}{}
			}
			indetReason = "term " + accept.Term + " in chain " + c.Chain + " is not present in the applied destinations view"
			continue
		}
		rawIntervals := term.IntervalsV4
		if target.Is6() {
			rawIntervals = term.IntervalsV6
		}
		intervals, err := parseAppliedIntervals(rawIntervals)
		if err != nil {
			indeterminate = true
			for _, g := range accept.SourcedGroups {
				indetSourced[g] = struct{}{}
			}
			indetReason = "applied destinations for term " + accept.Term + " could not be decoded: " + err.Error()
			continue
		}
		if policygroup.IntervalsContain(intervals, target) {
			return verdictAccepted, nil, nil, ""
		}
		if term.Indeterminate {
			indeterminate = true
			for _, g := range term.DynamicGroups {
				indetDynamic[g] = struct{}{}
			}
			indetReason = "term " + accept.Term + " destination-address depends on dynamic policy address-group entries learned per packet"
		}
	}
	if indeterminate {
		return verdictIndeterminate, slices.Sorted(maps.Keys(indetSourced)), slices.Sorted(maps.Keys(indetDynamic)), indetReason
	}
	return verdictBlocked, nil, nil, ""
}

func findAppliedDestTable(tables []appliedDestTable, name string) (appliedDestTable, bool) {
	for _, tbl := range tables {
		if tbl.Table == name {
			return tbl, true
		}
	}
	return appliedDestTable{}, false
}

func findAppliedDestTerm(terms []appliedDestTerm, chain, term string) (appliedDestTerm, bool) {
	for _, t := range terms {
		if t.Chain == chain && t.Term == term {
			return t, true
		}
	}
	return appliedDestTerm{}, false
}

func parseAppliedIntervals(raw []appliedInterval) ([]policygroup.AddrInterval, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]policygroup.AddrInterval, 0, len(raw))
	for _, iv := range raw {
		lo, err := netip.ParseAddr(iv.Lo)
		if err != nil {
			return nil, err
		}
		hi, err := netip.ParseAddr(iv.Hi)
		if err != nil {
			return nil, err
		}
		out = append(out, policygroup.AddrInterval{Lo: lo, Hi: hi})
	}
	return out, nil
}

func indeterminateMessage(port publishedPort, chain ForwardChain, sourcedGroups, dynamicGroups []string, reason string) string {
	var tb textbuf.Buffer
	tb.Str("container ").Str(port.instance).Str(" port ").Str(port.port).
		Str(" firewall policy check is indeterminate for chain ").Str(chain.Chain).
		Str(" of firewall table ").Str(chain.Table)
	if len(sourcedGroups) > 0 || len(dynamicGroups) > 0 {
		tb.Str(" (")
		if len(sourcedGroups) > 0 {
			tb.Str("sourced address-group ").Join(sourcedGroups, ", ")
		}
		if len(dynamicGroups) > 0 {
			if len(sourcedGroups) > 0 {
				tb.Str("; ")
			}
			tb.Str("dynamic address-group ").Join(dynamicGroups, ", ")
		}
		tb.Byte(')')
	}
	tb.Str(": ").Str(reason)
	return tb.String()
}

func indeterminateFix(sourcedGroups, dynamicGroups []string) string {
	var tb textbuf.Buffer
	wrote := false
	for _, g := range sourcedGroups {
		if wrote {
			tb.Str("; ")
		}
		tb.Str("update policy address-group ").Str(g)
		wrote = true
	}
	for _, g := range dynamicGroups {
		if wrote {
			tb.Str("; ")
		}
		tb.Str("show firewall group ").Str(g)
		wrote = true
	}
	if len(sourcedGroups) > 0 || len(dynamicGroups) == 0 {
		if wrote {
			tb.Str("; ")
		}
		tb.Str("show policy address-group")
	}
	return tb.String()
}

// diagnosticCodes is the explanation of each code this package owns. It is
// registered from register.go, so a build without the plugin holds none.
var diagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codePortBlocked,
		Title: "The firewall policy blocks a published container port",
		Description: "A container publishes a port, and a base chain of the firewall configuration at the forward hook has policy drop and no accepting term that names the container network's bridge as output interface or the container's address as destination. " +
			"A connection from beyond the router to a published port is translated, then forwarded to the container, so it crosses every chain at the forward hook, and a drop in any of them is final: publishing a port never opens the firewall policy. " +
			"The check judges those two matches only, so it also reports a port that a term accepts by another match, and it does not see a drop term ahead of the accepting one. " +
			"It reads the forward hook only: a chain at the output or input hook that blocks a connection the router itself opens is not reported. " +
			"The finding names the container, the port entry, the chain and the table, and its fix lines add the accepting term. The replies need a term too, by connection state established,related or by input interface the bridge.",
		Examples: []string{"ze show doctor", "ze show diagnostic " + codePortBlocked},
	},
	{
		Code:  codePortPolicyIndeterminate,
		Title: "A published container port's firewall policy cannot be judged because a sourced address group is unavailable",
		Description: "A published container port crosses a forward-hook drop chain whose accepting destination-address term references a sourced policy address-group, and the firewall component's applied destination view is unavailable or the table is held back because the group has no stored members yet. " +
			"The container network check refuses to treat an unavailable sourced destination group either as a wildcard accept or as proof that the port is blocked.",
		Examples: []string{"ze show doctor", "ze show policy address-group", "ze show diagnostic " + codePortPolicyIndeterminate},
	},
}
