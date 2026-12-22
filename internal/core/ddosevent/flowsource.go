// Design: docs/architecture/ddos/cp-survival-5-detect-5-characterization.md -- which flow source names the victim

package ddosevent

import "github.com/ze-software/ze/internal/core/configvalue"

// TrafficUsageNamesVictim reports whether a `traffic usage` configuration
// block, in the map form config.Tree.ToMap gives, makes Ze count bytes per
// address on at least one interface. The detector reads the victim of an attack
// from those counts, so without them traffic usage names no victim.
//
// The rule belongs to the traffic-usage plugin: parseInterfaces and
// resolveInterface (internal/plugins/trafficusage/config.go) drop an interface
// whose `enabled` is false, and give each other one the global `track-ip`
// unless it sets its own. One plugin MUST NOT import another, and the DDoS
// plugins that report a missing source share this package, so the rule is
// restated here once. TestDDoSVictimRuleMatchesParsedConfig in the
// traffic-usage package compares the two.
//
// Safe for concurrent use.
func TrafficUsageNamesVictim(usage map[string]any) bool {
	if !boolLeaf(usage, "enabled", false) {
		return false
	}
	trackIP := boolLeaf(usage, "track-ip", false)
	listed := configvalue.ListEntries(configvalue.Section("interfaces", usage)["interface"])
	for _, entry := range listed {
		if !boolLeaf(entry.Fields, "enabled", true) {
			continue
		}
		if boolLeaf(entry.Fields, "track-ip", trackIP) {
			return true
		}
	}
	return false
}

const (
	// TrafficUsageInterfaceRequest asks the operator for the one value no
	// command can fill in, the interface to watch. A finding's message carries
	// it, after a clause that ends in a comma, when TrafficUsageVictimFix
	// answers no command. The operator can commit the listed interface alone,
	// and the next `ze doctor` run then gives complete commands.
	TrafficUsageInterfaceRequest = "list the interface to watch under `traffic usage interfaces interface`, commit, and run `ze doctor` " +
		"again. It then prints the `traffic usage` commands that are still needed"

	// ShowInterfacesCommand is the fix of a finding that waits for the operator
	// to list an interface and that no other source can end. It prints the
	// names to choose from.
	ShowInterfacesCommand = "ze show interface"

	// EnableDetectorCommand turns the detector on. It is the first line of the
	// fix of a responder that acts on attacks no detector reports.
	EnableDetectorCommand = "set ddos detect enabled true"

	// DetectorOffCause says why a responder hears of no attack while the
	// detector is off. A finding's message carries it after "because", and ends
	// the sentence. The daemon delivers the attack events of any plugin that
	// declares it sends them, so the last sentence keeps the finding true for an
	// operator who runs a detector of their own. No event crosses from one
	// router to another.
	DetectorOffCause = "`ddos detect enabled` is not true. The detector reports each attack to the responders of the same router, and the " +
		"detector of another router does not reach them. This warning does not apply if another plugin on this router publishes the attack events"
)

// TrafficUsageVictimFix returns the commands, one per line, that make the
// `traffic usage` block usage name the victim of an attack. A caller asks for
// them once TrafficUsageNamesVictim answered false. They turn address counting
// on for the first listed interface that is not disabled.
//
// interfaceListed is false, and commands empty, when the block lists no such
// interface. No complete command helps then: the traffic-usage plugin refuses
// `enabled true` without an interface, and a global `track-ip true` counts
// nothing. The caller MUST then ask for the interface in the message
// (TrafficUsageInterfaceRequest).
//
// Safe for concurrent use.
func TrafficUsageVictimFix(usage map[string]any) (commands string, interfaceListed bool) {
	for _, entry := range configvalue.ListEntries(configvalue.Section("interfaces", usage)["interface"]) {
		if !boolLeaf(entry.Fields, "enabled", true) {
			continue
		}
		countAddresses := "set traffic usage interfaces interface " + entry.Key + " track-ip true"
		if boolLeaf(usage, "enabled", false) {
			return countAddresses, true
		}
		return "set traffic usage enabled true\n" + countAddresses, true
	}
	return "", false
}

// boolLeaf reads one boolean leaf, and answers unset when the block does not
// write it. YANG refuses any other text at commit.
func boolLeaf(block map[string]any, leaf string, unset bool) bool {
	value, written := configvalue.Bool(block[leaf])
	if !written {
		return unset
	}
	return value
}
