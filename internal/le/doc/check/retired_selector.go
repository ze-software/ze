// Design: docs/architecture/core-design.md -- native documentation verifier actions
// Related: retired.go -- shared historical record matcher (retiredRecords) and owned-row skipper
// Related: repository.go -- the tracked-file walk shared by links and retired sweeps
//
// The retired selector value sweep finds every whole-word occurrence of a
// retired data-plane selector value (netlink, nft, tc -> kernel) in every file
// git tracks, refusing any occurrence not covered by a declared file class
// (F-1 to F-4), occurrence class (O-1 to O-8), or line exception. The retired
// values and their successor kernel are declared once here. It exits 1 on any
// finding, 2 on an unreadable file, and runs as a stage of the
// full verify (internal/le/verify/engine/stages.go).

package doccheck

import (
	"bytes"
	"go/scanner"
	"go/token"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	docconsistency "github.com/ze-software/ze/internal/le/doc/consistency"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
)

// The three retired data-plane selector values and their single successor,
// declared once, in the sweep (AC-20 of spec-dataplane-compatibility-guard).
const (
	selectorValNetlink         = "netlink"
	selectorValNFT             = "nft"
	selectorValTC              = "tc"
	retiredSelectorReplacement = "kernel"
)

var retiredSelectorValues = [...]string{
	selectorValNetlink,
	selectorValNFT,
	selectorValTC,
}

// retiredSelectorNotZePrefixes declares file class F-2: vendored code, copied
// references, the website's vendored xterm.js build, and patches to Linux or
// vendored modules whose words Ze does not write. A published standard kept under
// standards/<publisher>/full/ is F-2 too (retiredSelectorStandardsCopy).
var retiredSelectorNotZePrefixes = [...]string{
	"vendor/",
	"third_party/",
	"standards/reference/",
	"website/assets/vendor/xterm/",
	"deploy/kernel/runtime/patches/",
	"internal/le/vendorpatch/patches/",
	creditTextsPrefix,
}

// retiredSelectorStandardsCopy reports whether rel is a published standard
// kept verbatim under standards/<publisher>/full/, for any publisher (file
// class F-2): its words are the publisher's, never Ze's.
func retiredSelectorStandardsCopy(rel string) bool {
	rest, found := strings.CutPrefix(rel, "standards/")
	if !found {
		return false
	}
	_, rest, found = strings.Cut(rest, "/")
	if !found {
		return false
	}
	return strings.HasPrefix(rest, "full/")
}

// retiredSelectorSweepFiles and retiredSelectorSweepDir declare file class
// F-3: the sweep itself, its test, and its fixture tree.
var retiredSelectorSweepFiles = [...]string{
	"internal/le/doc/check/retired_selector.go",
	"internal/le/doc/check/retired_selector_test.go",
}

const retiredSelectorSweepDir = "internal/le/doc/check/testdata/retired_selector/"

// retiredSelectorProofFiles declares file class F-4: the AC-19 tests that write
// an old selector value on purpose to prove it is refused.
var retiredSelectorProofFiles = [...]string{
	"internal/component/config/dataplane_retired_values_test.go",
	"test/parse/dataplane-refuses-old-backend-names.ci",
	"test/plugin/dataplane-old-backend-names-refuse-start.ci",
}

// retiredSelectorNetlinkWords, retiredSelectorNFTWords and
// retiredSelectorTCWords are the closed next-word lists of occurrence class
// O-5 (and O-7 for nft and tc). Singular and plural forms are derived from
// these lists once at package initialization.
const retiredKindCommand = "command"

// enumeration: exempt (these are Linux netlink mechanism prose words for O-5, not Ze CLI verbs)
var retiredSelectorNetlinkWords = [...]string{
	"socket", "message", "error", "call", "api", "family", "attribute", "attr",
	"field", "library", "handle", "request", "dump", "subscription",
	"multicast", "monitor", "monitoring", "event", "receive", "round",
	"round-trip", "reply", "write", "read", "operation", "protocol", "link",
	"route", "address", "neighbor", "neighbour", //nolint:misspell // UK spelling is matched intentionally in mechanism prose
	"notification", "update",
	"deadline", "timeout", "failure", "overflow",
	"batch", "batching", "buffer", "send", "writer", "exchange", "dial",
	"group",
}

// enumeration: exempt (these are the words that follow nft in prose about nft(8), for O-5 and O-7, not Ze CLI verbs)
var retiredSelectorNFTWords = [...]string{
	"table", "chain", "rule", "ruleset", "set", "expression", retiredKindCommand,
	"program", "binary", "tool", "list", "map", "element", "counter",
	"flowtable", "verdict", "syntax", "output",
	"delete", // The nft(8) subcommand an operator runs, as in `nft delete table`.
}

var retiredSelectorTCWords = [...]string{
	"qdisc", "class", "filter", "action", "mirred", "ingress", "egress",
	"sample", "clsact", "matchall", "police", "u32", "flower", "bpf", "chain",
	"monitor", retiredKindCommand, "program", "binary", "tool",
}

// retiredSelectorNetlinkPrefixes is the closed preceding-word list of
// occurrence class O-6.
var retiredSelectorNetlinkPrefixes = map[string]bool{
	"via":     true,
	"through": true,
	"over":    true,
	"using":   true,
	"generic": true,
	"raw":     true,
	"rt":      true,
	"linux":   true,
}

// mechanismWordsByValue maps each retired selector value to the lower-case
// singular and plural forms derived from its O-5 list.
var mechanismWordsByValue = map[string]map[string]bool{
	selectorValNetlink: buildMechanismWordSet(retiredSelectorNetlinkWords[:]),
	selectorValNFT:     buildMechanismWordSet(retiredSelectorNFTWords[:]),
	selectorValTC:      buildMechanismWordSet(retiredSelectorTCWords[:]),
}

// retiredSelectorException is one line-scoped exception for an occurrence that
// names a kernel mechanism, socket, DNS flag, acronym, or command rather than a
// data-plane selector value, in a shape no occurrence class covers.
type retiredSelectorException struct {
	file  string
	old   string
	lines []string
	why   string
}

const (
	selectorDoctorDepWhy        = "doctor dependency on the Linux netlink socket, not a selector value"
	selectorMonitorNetlinkWhy   = "the monitor system netlink command name or wire method, not a selector value"
	selectorDmesgNetlinkWhy     = "the dmesg filter for kernel netlink messages, not a selector value"
	selectorNftBinaryWhy        = "the Linux nftables nft(8) binary or CLI command, not a selector value"
	selectorTCBinaryWhy         = "the Linux iproute2 tc(8) binary or package name, not a selector value"
	selectorHWTCOffloadWhy      = "the Linux ethtool hw-tc-offload feature and YANG leaf name, not a selector value"
	selectorN1DecisionWhy       = "the verbatim N-1 design decision row naming the retired selector values"
	selectorStrongSwanPluginWhy = "strongSwan's upstream kernel-netlink plugin name, not a selector value"
	selectorVendorPatchWhy      = "the vendored vishvananda/netlink XFRM patch or Go library name, not a selector value"
	selectorIfaceNetlinkNameWhy = "the iface-netlink plugin directory or catalog name, not a selector value"
	selectorExclusiveGroupWhy   = "the functional test exclusive group name, not a selector value"
	selectorDNSFlagTCWhy        = "the DNS header truncated (TC) flag name, not a selector value"
	// selectorFunctionalTestsDoc is the functional-test guide, which several
	// exemptions name.
	selectorFunctionalTestsDoc  = "docs/functional-tests.md"
	selectorPolicyRouteCodeWhy  = "the policyroute-netlink doctor check or diagnostic code, not a selector value"
	selectorKernelConfigWhy     = "Linux kernel Kconfig netlink subsystem comment, not a selector value"
	selectorSwaggerAssetWhy     = "vendored third-party Swagger UI minified asset token, not a selector value"
	selectorSiteFixtureWhy      = "frozen published-site renderer fixture text, not a selector value"
	selectorStorageTCWhy        = "the tc storage-consumer restart fixture arm or output, not a selector value"
	selectorKernelProbeWhy      = "the kernel-capabilities JSON subsystem name for netlink, not a selector value"
	selectorHistoricalSpecWhy   = "historical spec slug, not a selector value"
	selectorGoPackageNetlinkWhy = "Go package or symbol fixture for the netlink package, not a selector value"
	selectorNftCheckActionWhy   = "the nft-check functional test action name, not a selector value"
	selectorTCSubsystemWhy      = "the Linux traffic-control (tc) actions a kernel option enables, not a selector value"
	selectorMPLSTrafficClassWhy = "tcpdump's MPLS traffic class field (tc), not a selector value"
	selectorNetlinkRouteWhy     = "the Linux netlink route and rule calls the design programs, not a selector value"
	selectorNetlinkMechanismWhy = "Linux netlink as the mechanism that writes or reads kernel objects, not a selector value"
)

// The container network tests create and remove a foreign nftables table with
// the nft binary, the same three lines in each of the three tests.
const (
	selectorForeignTableAddLine    = "exec=nft add table inet foreign_$PORT:"
	selectorForeignChainAddLine    = "exec=nft add chain inet foreign_$PORT input "
	selectorForeignTableDeleteLine = "exec=nft delete table inet foreign_$PORT:"
)

const (
	selectorCoreDesignFile            = "docs/architecture/core-design.md"
	selectorQemuIntegrationFile       = "docs/architecture/testing/qemu-integration.md"
	selectorDoctorForwardingSpecFile  = "plan/post-release/features/spec-doctor-coverage-10-forwarding.md"
	selectorFibDummySpecFile          = "plan/release/features/spec-fib-dummy.md"
	selectorPublishedYANGTreeFile     = "internal/le/site/testdata/published-yang-config-tree.json"
	selectorExclusiveGroupFirewallIRR = "option=exclusive:group=firewall-irr-nft"
	selectorExclusiveGroupFlowspec    = "option=exclusive:group=flowspec-nft"
	selectorN1DecisionLineCoreDesign  = "| Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`"
	selectorFragmentFile              = "website/changes/fragments/dataplane-compatibility-guard.md"
	selectorFragmentLine              = "the previous implementation names (`netlink`, `nft`, and `tc`) are refused without aliasing."
	selectorFragmentWhy               = "change fragment records the retired selector names for operator migration"
	selectorWeeklyRetiredFile         = "website/changes/discord/2026-11-23-weekly.md"
	selectorWeeklyRetiredLine         = "The old names `netlink`, `nft` and `tc` are refused."
	selectorWeeklyRetiredWhy          = "published weekly update records the retired selector names for operator migration"
)

// selectorDecisionCopies is the N-1 line exception for the named design specs.
// Only the three retired values in the binding copied from the recorded
// decision have this reason. Each spec's own explanation is still scanned.
var selectorDecisionCopies = struct {
	files  map[string]bool
	values []string
	why    string
}{
	files: map[string]bool{
		"plan/post-release/features/spec-fleet-2-config-templates.md":                               true,
		"plan/post-release/features/spec-fleet-3-audit-trail.md":                                    true,
		"plan/post-release/features/spec-fleet-5-staged-rollout.md":                                 true,
		"plan/post-release/features/spec-fleet-9-device-command-relay.md":                           true,
		"plan/post-release/features/spec-fleet-ui-4-device-tabs-and-console.md":                     true,
		"plan/post-release/features/spec-network-services-2-firewall-policyroute-defects.md":        true,
		"plan/post-release/features/spec-onie-3-installer.md":                                       true,
		"plan/post-release/features/spec-ospf-max-metric-startup-shutdown-windows.md":               true,
		"plan/post-release/features/spec-single-owner-reload-reconcile-3-firewall-nft-ownership.md": true,
		"plan/post-release/features/spec-vpp-interface-in-use.md":                                   true,
		"plan/post-release/features/spec-vpp-reply-deadline-iface-fib-static.md":                    true,
		"plan/release/delivery/spec-release-build.md":                                               true,
		"plan/release/features/spec-fib-dummy.md":                                                   true,
		"plan/release/features/spec-fleet-1-device-registry.md":                                     true,
		"plan/release/features/spec-fleet-10-drift-hash-chain.md":                                   true,
		"plan/release/features/spec-fleet-4-inventory-health.md":                                    true,
		"plan/release/features/spec-fleet-8-metric-history.md":                                      true,
		"plan/release/features/spec-fleet-ui-5-alarm-list.md":                                       true,
		"plan/release/fixes/spec-bgp-add-peer-listener-defects.md":                                  true,
		"plan/release/fixes/spec-bgp-export-policy-reload-readvertise.md":                           true,
		"plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md":         true,
		"plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md":                               true,
		"plan/release/fixes/spec-bgp-link-local-only-next-hop.md":                                   true,
		"plan/post-release/features/spec-bgp-ls-receiver-accept-and-limit-controls.md":              true,
		"plan/release/fixes/spec-bgp-next-hop-auto-rewrites-for-ebgp.md":                            true,
		"plan/post-release/features/spec-bgp-per-peer-received-counter.md":                          true,
		"plan/release/fixes/spec-bgp-received-update-counter-counts-wire-messages.md":               true,
		"plan/release/fixes/spec-bgp-refresh-reapplies-export-policy.md":                            true,
		"plan/release/fixes/spec-bgp-rs-replay-reaches-the-cut.md":                                  true,
		"plan/release/fixes/spec-bgp-selected-path-replay-ordering.md":                              true,
		"plan/release/fixes/spec-bgp-validation-change-nlri-keyed-consumers.md":                     true,
		"plan/release/fixes/spec-bmp-late-attach-and-forked.md":                                     true,
		"plan/release/fixes/spec-bmp-locrib-dump-end-of-rib-before-routes.md":                       true,
		"plan/release/fixes/spec-bmp-sflow-export-rfc-defects.md":                                   true,
		"plan/release/fixes/spec-config-archive-location-credentials.md":                            true,
		"plan/release/fixes/spec-config-bound-authority.md":                                         true,
		"plan/release/fixes/spec-config-yang-one-definer-per-node.md":                               true,
		"plan/release/fixes/spec-daemon-drain-before-stop.md":                                       true,
		"plan/release/fixes/spec-daemon-runtime-one-off-defects-3-plugin-infra.md":                  true,
		"plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md":                   true,
		"plan/release/fixes/spec-explicit-plugin-and-attach-config.md":                              true,
		"plan/post-release/features/spec-fault-investigation-0-umbrella.md":                         true,
		"plan/release/fixes/spec-fixit-selector-narrows-through-a-pipe.md":                          true,
		"plan/release/fixes/spec-lifecycle-invariants.md":                                           true,
		"plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md":                      true,
		"plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md":                     true,
		"plan/release/fixes/spec-review-sdk-boundary-versioning.md":                                 true,
		"plan/release/fixes/spec-review-typed-config-decode.md":                                     true,
		"plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md":                          true,
		"plan/release/fixes/spec-rfc4861-ze-owned-must-gaps.md":                                     true,
		"plan/release/fixes/spec-selfupdate-manifest-authenticity.md":                               true,
		"plan/release/fixes/spec-single-owner-lifecycle-1-plugin-process.md":                        true,
		"plan/release/fixes/spec-single-owner-lifecycle-3-bgp-plugins.md":                           true,
		"plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md":                true,
		"plan/release/fixes/spec-single-owner-reload-reconcile-4-web-form-atomic-save.md":           true,
		"plan/release/fixes/spec-software-version-mode-implements-two-of-four.md":                   true,
		"plan/release/fixes/spec-tombstone-forwarding-policy.md":                                    true,
		"plan/release/fixes/spec-typed-identity-keys.md":                                            true,
		"plan/release/fixes/spec-update-block-name-is-the-list-key.md":                              true,
		"plan/post-release/features/spec-vrrp-owner-arp-rfc-defects.md":                             true,
		"plan/post-release/features/spec-appliance-perm-format.md":                                  true,
		"plan/post-release/features/spec-onie-7-relocated-proof.md":                                 true,
		"plan/release/fixes/spec-yang-defaults-applied-once.md":                                     true,
		"plan/release/fixes/spec-yang-enum-vocabulary-agreement-gate.md":                            true,
		"plan/release/fixes/spec-yang-single-source-of-truth.md":                                    true,
	},
	values: retiredSelectorValues[:],
	why:    selectorN1DecisionWhy,
}

// retiredSelectorLiterals permits only occurrences inside the reviewed bytes.
// A second selector on the same line, before or after them, is still judged.
var retiredSelectorLiterals = [...]retiredSelectorException{
	{
		file:  "internal/plugins/rsvpte/dropped_messages_test.go",
		old:   selectorValNetlink,
		lines: []string{"Last cause: netlink", "strings.Repeat(\"netlink \""},
		why:   selectorNetlinkMechanismWhy,
	},
	{
		file:  "internal/plugins/rsvpte/transport_dump_linux_test.go",
		old:   selectorValNetlink,
		lines: []string{"errors.New(\"netlink refused\")"},
		why:   selectorNetlinkMechanismWhy,
	},
	{
		file: "plan/post-release/features/spec-iface-bond-lacp.md",
		old:  selectorValNetlink,
		lines: []string{
			"vendored netlink for supported fields",
			"never `netlink`",
			"→ netlink or VPP plugin",
			"→ netlink `Bond`",
			"→ netlink Bond →",
			"pure-netlink rule",
		},
		why: "the kernel interface and Go library the bond backend writes through, and the refusal of the old value",
	},
	{
		file:  "internal/component/cmd/show/drift_bad_packets_test.go",
		old:   selectorValNetlink,
		lines: []string{`Error:     "netlink query failed",`},
		why:   "injected kernel-query error returned by the fake drift handler",
	},
	{
		file:  "internal/plugins/container/network/export_test.go",
		old:   selectorValNetlink,
		lines: []string{`listHostInterfaces = func() ([]hostInterface, error) { return nil, errors.New("netlink failed") }`},
		why:   "injected host-interface listing error for the address-overlap doctor probe",
	},
	{
		file:  "internal/plugins/container/network/export_test.go",
		old:   selectorValNFT,
		lines: []string{`m.tablesApplyErr = "nft rejected table"`},
		why:   "injected nftables apply error for the translation-not-applied doctor check",
	},
	{
		file: "internal/component/firewall/drift_test.go",
		old:  selectorValNetlink,
		lines: []string{
			`listErr: errors.New("netlink permission denied"),`,
			`assert.Equal(t, "netlink permission denied", out.Error)`,
		},
		why: "the injected kernel permission error and the exact text the drift result must preserve",
	},
	{
		file:  "internal/component/iface/fleet_samples_test.go",
		old:   selectorValNetlink,
		lines: []string{`wantErr := errors.New("netlink failed")`},
		why:   "the kernel interface read error the fleet sample tracker must return",
	},
	{
		file:  "internal/component/managed/cmd_reports_test.go",
		old:   selectorValNetlink,
		lines: []string{`{Name: "fib", Status: fleet.HealthStatusDown, Reason: "netlink sync failed", CheckedAt: "2026-11-26T10:03:00Z"},`},
		why:   "the FIB synchronization error in the managed client's health report fixture",
	},
	{
		file:  "internal/component/mtu/cmd/run_test.go",
		old:   selectorValNetlink,
		lines: []string{`readErr: errors.New("netlink readback refused"),`},
		why:   "the injected error reading a kernel tunnel's live parameters",
	},
	{
		file:  "internal/component/plugin/all/runner_inertness_test.go",
		old:   selectorValNetlink,
		lines: []string{`"textbuf", "tx", "errors", "issuequeue", "locrib", "netlink",`},
		why:   "Go package identifier for vishvananda/netlink in the AST receiver classifier",
	},
	{
		file:  "internal/component/plugin/server/fleet_report_test.go",
		old:   selectorValNetlink,
		lines: []string{`fleet.HealthComponent{Name: "kernel", Status: fleet.HealthStatusDown, Reason: "netlink lost", CheckedAt: "2026-06-03T08:03:00Z"},`},
		why:   "the reported kernel component failure in the fleet health fixture",
	},
	{
		file:  "internal/component/traffic/metrics.go",
		old:   selectorValNetlink,
		lines: []string{`Description: "The 1-second traffic qdisc metrics push collector could not read live qdisc or class statistics from the active backend or kernel netlink reader.",`},
		why:   "published diagnostic text identifying the kernel statistics reader",
	},
	{
		file:  "internal/component/traffic/metrics_test.go",
		old:   selectorValNetlink,
		lines: []string{`readErr = errors.New("netlink busy")`},
		why:   "a simulated kernel statistics read failure following recovery",
	},
	{
		file:  "internal/core/textbuf/parse_test.go",
		old:   selectorValTC,
		lines: []string{`{"embedded_tab", "ab\tc", func(b *Buffer) error { _, err := b.ReadTokenString(); return err }, ErrInvalidTokenByte},`},
		why:   "the Go escape for a tab followed by the letter c in the invalid-token fixture",
	},
	{
		file:  "internal/plugins/dhcpserver/register_test.go",
		old:   selectorValNetlink,
		lines: []string{`return neighborEntry{}, errors.New("no netlink in unit test")`},
		why:   "fixture error from the stubbed Linux neighbor lookup",
	},
	{
		file:  "internal/plugins/flowexport/register_doctor_codes.go",
		old:   selectorValTC,
		lines: []string{`Title:       "flow-export tc packet-sampling filter teardown failed",`},
		why:   "the published diagnostic title for Linux packet sampling teardown",
	},
	{
		file: "internal/plugins/flowexport/sampling_worker.go",
		old:  selectorValTC,
		lines: []string{
			`msg := report.FitMessage("flow-export could not remove the tc packet-sampling filter on interface " + ifName +`,
			`loggerPtr.Load().Warn("flow-export could not remove the tc packet-sampling filter; a stale tc sample filter may remain on the interface",`,
		},
		why: "the report and log messages identifying the Linux packet sampling filter that could not be removed",
	},
	{
		file:  "internal/plugins/flowexport/sampling_worker_test.go",
		old:   selectorValNetlink,
		lines: []string{`return errors.New("netlink permission denied")`},
		why:   "fixture error from the stubbed removal of the Linux packet sampling filter",
	},
	{
		file:  "internal/plugins/iface/netlink/register_doctor_codes.go",
		old:   selectorValNetlink,
		lines: []string{`codeDoctorIfaceNetlinkMonitorEmit  = "doctor-iface-netlink-monitor-emit"`},
		why:   "registered machine-readable code for a failed interface monitor notification",
	},
	{
		file:  "internal/plugins/iface/netlink/register_doctor_codes.go",
		old:   selectorValNetlink,
		lines: []string{"Description: \"The netlink interface monitor failed to marshal or emit a link, address, or neighbor notification on the EventBus. Downstream subscribers (such as connected routes, OSPF, RSVP-TE, or BGP link tracking) may have missed the kernel interface change. Inspect interface state with `ze show interface` and daemon health with `ze show doctor`.\","},
		why:   "published diagnostic description of the Linux interface monitor",
	},
	{
		file:  "internal/plugins/iface/netlink/tunnel_linux.go",
		old:   selectorValNetlink,
		lines: []string{`return false, fmt.Errorf("read ip6gre flags (ifindex %d): got %d netlink answers, want 1", index, len(answers))`},
		why:   "the RTM_GETLINK reply-count error reported when reading IPv6 GRE flags",
	},
	{
		file: "website/changes/fragments/dropped-error-4-system-plugins.md",
		old:  selectorValTC,
		lines: []string{
			`- Flow export logged kernel conntrack destroy-listener setup failures only at info level and hid tc sampling filter removal failures at debug level.`,
			`- flow-export interfaces where tc sampling was never installed`,
		},
		why: "historical release note about installing and removing a Linux packet sampling filter",
	},
	{
		file: "website/changes/fragments/dropped-error-5-forwarding.md",
		old:  selectorValNetlink,
		lines: []string{
			`the Linux netlink and VPP interface monitors, and the sysctl plugin, 32 runtime`,
			`- DHCP lease publish failures, Linux netlink and VPP interface monitor EventBus`,
			`publish, netlink and VPP monitor emit, and Router Advertisement sends) suppress`,
		},
		why: "historical release note identifying the Linux and VPP interface notification publishers",
	},
	{
		file:  "website/changes/fragments/dropped-error-5-forwarding.md",
		old:   selectorValNetlink,
		lines: []string{"- Monitors and Router Advertisements: `doctor-iface-netlink-monitor-emit`,"},
		why:   "verbatim machine-readable code in the release note for interface monitor notification failures",
	},
	{
		file: selectorFibDummySpecFile,
		old:  selectorValNetlink,
		lines: []string{
			"| A-7 | The guard spec lands the rename `netlink` to `kernel` without changing the meaning of an empty `DataPlane` |",
		},
		why: "the recorded dependency on the N-1 rename in this spec",
	},
	{
		file:  "plan/post-release/features/spec-single-owner-reload-reconcile-3-firewall-nft-ownership.md",
		old:   selectorValNFT,
		lines: []string{"# Spec: single-owner-reload-reconcile-3-firewall-nft-ownership"},
		why:   selectorHistoricalSpecWhy,
	},
	{
		file:  "plan/release/fixes/spec-network-services-1-iface-dataplane-defects.md",
		old:   selectorValNetlink,
		lines: []string{"`monitor system netlink`"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file:  "plan/post-release/features/spec-doctor-coverage-10-forwarding.md",
		old:   selectorValNetlink,
		lines: []string{"`policyroute-netlink`"},
		why:   selectorPolicyRouteCodeWhy,
	},
	{
		file:  "plan/release/fixes/spec-yang-single-source-of-truth.md",
		old:   selectorValNetlink,
		lines: []string{"the missing `vxlan` `ttl` leaf (YANG + netlink wiring)", "`vxlan` `ttl` + netlink) | Unit tests in `bgp/config`"},
		why:   "the T-4 owner disposition and its recorded review describe the VXLAN kernel implementation",
	},
	{
		file:  "docs/architecture/bgp/interface-event-reactions.md",
		old:   selectorValNetlink,
		lines: []string{"live netlink condition-flip re-advertisement", "the same netlink flip"},
		why:   "the Linux kernel interface-state change the daemon tests drive through netlink, not a selector value",
	},
	{
		file:  "test/plugin/rfc2545-condition-flip-forked-adj-rib-in.ci",
		old:   selectorValNetlink,
		lines: []string{"netlink condition flip"},
		why:   "the Linux kernel interface-state change the test drives through netlink, not a selector value",
	},
	{
		file:  "third_party/gokrazy/patches/signed-update.patch",
		old:   selectorValTC,
		lines: []string{"for _, tc := range []struct {"},
		why:   "a Go table-test loop variable in the patched gokrazy updater code, not a selector value",
	},
	{
		file:  "internal/component/bgp/reactor/doctor_runtime_convergence_test.go",
		old:   selectorValNetlink,
		lines: []string{`"dmesg | grep -i -e netlink -e neigh"`, `"dmesg | grep -i netlink"`},
		why:   selectorDmesgNetlinkWhy,
	},
	{
		file:  "internal/component/cli/validated_span_test.go",
		old:   selectorValTC,
		lines: []string{`e := spanEditor(t, "bgp {\n\tdescription d\n\traw {\n\t\ta b\n\t\tc d\n\t}\n}\n")`},
		why:   "the Go escape for a tab followed by the letter c in the editor fixture, not a selector value",
	},
	{
		file:  "internal/plugins/fib/kernel/backend_linux.go",
		old:   selectorValNetlink,
		lines: []string{"netlink decodes RTA_PRIORITY from a uint32."},
		why:   "the vishvananda/netlink library decoding a kernel route attribute, not a selector value",
	},
	{
		file: "internal/test/fixture/storage_restore_filters.go",
		old:  selectorValNFT,
		lines: []string{
			"a failed nft read cannot satisfy the required complete set.",
			"nft can show intervals as prefixes or ranges.",
			"static nft is built without JSON.",
			"nft prints each top-level table without indentation.",
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "test/firewall/firewall-address-list.ci",
		old:   selectorValNFT,
		lines: []string{"# nft sorts the elements of an anonymous set"},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "plan/post-release/features/spec-conntrack-sync.md",
		old:   selectorValNetlink,
		lines: []string{"integrating with netlink `nfnetlink_conntrack`"},
		why:   "the Linux conntrack netlink subsystem a future plugin reads, not a selector value",
	},
	{
		file:  "plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md",
		old:   selectorValNFT,
		lines: []string{"names an nft feature the kernel lacks"},
		why:   "an nftables kernel feature, not a selector value",
	},
	{
		file:  "plan/post-release/features/spec-doctor-reports-failed-plugin-startup-3-essential-service-warning.md",
		old:   selectorValNetlink,
		lines: []string{"`iface-netlink`"},
		why:   selectorIfaceNetlinkNameWhy,
	},
	{
		file:  selectorWeeklyRetiredFile,
		old:   selectorValNetlink,
		lines: []string{selectorWeeklyRetiredLine},
		why:   selectorWeeklyRetiredWhy,
	},
	{
		file:  selectorWeeklyRetiredFile,
		old:   selectorValNFT,
		lines: []string{selectorWeeklyRetiredLine},
		why:   selectorWeeklyRetiredWhy,
	},
	{
		file:  selectorWeeklyRetiredFile,
		old:   selectorValTC,
		lines: []string{selectorWeeklyRetiredLine},
		why:   selectorWeeklyRetiredWhy,
	},
	{
		file:  "website/data/wiki.json",
		old:   selectorValNetlink,
		lines: []string{"backed by pure netlink."},
		why:   "wiki index summary naming the netlink mechanism the iface component uses, not a selector value",
	},
	{
		file:  "internal/plugins/container/network/doctor_test.go",
		old:   selectorValNetlink,
		lines: []string{`errors.New("netlink failed")`},
		why:   "the injected host interface listing error the container network doctor check must report",
	},
}

// retiredSelectorExceptions retains the existing file/line exceptions of AC-20.
// Each applies to a line containing its declared text in that file.
var retiredSelectorExceptions = [...]retiredSelectorException{
	{
		// The comment wraps inside the command name, so O-8 cannot see it.
		file:  "cmd/ze/hub/ssh_monitor_session_test.go",
		old:   selectorValNetlink,
		lines: []string{"// system netlink`, typed in an interactive session, is judged by the"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		// The comment wraps inside the command name, so O-8 cannot see it.
		file:  "internal/component/cli/model_monitor_test.go",
		old:   selectorValNetlink,
		lines: []string{"// netlink` both starting the all-namespace event-bus monitor, because the"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file:  "internal/component/gtsm/doctor.go",
		old:   selectorValNetlink,
		lines: []string{`Dependencies: []string{"config-tree", "netlink"},`},
		why:   selectorDoctorDepWhy,
	},
	{
		file:  "internal/plugins/ospf/register.go",
		old:   selectorValNetlink,
		lines: []string{`Dependencies: []string{dependencyConfigTree, "netlink"},`},
		why:   selectorDoctorDepWhy,
	},
	{
		file:  "internal/plugins/policyroute/register_doctor_codes.go",
		old:   selectorValNetlink,
		lines: []string{`Dependencies: []string{"netlink"},`},
		why:   selectorDoctorDepWhy,
	},
	{
		file:  "internal/plugins/iface/netlink/monitor_linux.go",
		old:   selectorValNetlink,
		lines: []string{"dmesg | grep -i netlink"},
		why:   "the command an operator runs to find the kernel's own netlink messages, not a selector value",
	},
	{
		file: "internal/plugins/policyroute/doctor_linux.go",
		old:  selectorValNetlink,
		lines: []string{
			`Dependencies: []string{"netlink"},`,
			`Name:         "policyroute-netlink",`,
		},
		why: "policyroute-netlink doctor check name and netlink socket dependency, not a selector value",
	},
	{
		file:  "internal/test/fixture/storage_consumer_restart.go",
		old:   selectorValTC,
		lines: []string{`return storageConsumerRestartArm(ctx, "tc", storageTCRestart)`},
		why:   selectorStorageTCWhy,
	},
	{
		file: "internal/test/dnsquery/query.go",
		old:  selectorValTC,
		lines: []string{
			`var flagNames = [...]string{"qr", "aa", "tc", "rd", "ra", "ad", "cd"}`,
			"flags <the ones set, of qr aa tc rd ra ad cd>",
		},
		why: selectorDNSFlagTCWhy,
	},
	{
		file:  "internal/le/site/plugins.go",
		old:   selectorValTC,
		lines: []string{`"sr": "SR", "tc": "TC", "te": "TE", "vpp": "VPP", "yang": "YANG",`},
		why:   "the plugin catalog acronym map entry for TC, not a selector value",
	},
	{
		file: "internal/component/iface/cmd/monitor_netlink.go",
		old:  selectorValNetlink,
		lines: []string{
			`const cmdMonitorSystemNetlink = "monitor system netlink"`,
			`tb.Str("unknown netlink group (valid: ").Join(netlinkGroups, ", ").Byte(')')`,
			`WireMethod: "ze-iface:monitor-system-netlink",`,
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file: "internal/component/iface/yang/ze-iface-monitor-cmd.yang",
		old:  selectorValNetlink,
		lines: []string{
			`description "The monitor system netlink command tree, owned by the iface component.";`,
			`revision 2026-06-06 { description "Relocated monitor system netlink out of the central monitor schema (plugin self-containment)."; }`,
			"container netlink {",
			`ze:command "ze-iface:monitor-system-netlink";`,
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file: "internal/component/ike/engine/dynamic_wan.go",
		old:  selectorValNetlink,
		lines: []string{
			`"fix", "none if the next line reports the watch running; if this repeats, look for the netlink error ze logged before it, and for kernel messages with: dmesg | grep -i netlink")`,
			`"fix", "none if the watch starts on the next try; if this repeats, look for kernel messages with: dmesg | grep -i netlink")`,
		},
		why: selectorDmesgNetlinkWhy,
	},
	{
		file:  ".github/workflows/qemu-nightly.yml",
		old:   selectorValNFT,
		lines: []string{"# The two namespace steps below need only setcap, getcap, nft and ip, which"},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "docs/architecture/api/commands.md",
		old:  selectorValNetlink,
		lines: []string{
			"| Monitor | monitor bgp (TUI dashboard), monitor event (live event streaming), monitor system netlink (kernel events) |",
			"| `OneShotStreamingOnly` | Not offered: the stream is a sequence of events, so no single answer holds its data. Typed in full, the command is refused with `StreamingOnlyError`, which names `ze <command>` and SSH, the places it streams | `monitor bgp`, `monitor event`, `monitor system netlink`, `monitor vpn ipsec` |",
			"monitor system netlink                   # All netlink groups (route + link + address)",
			"monitor system netlink all               # Explicit all (same as no argument)",
			"Wire method: `ze-iface:monitor-system-netlink`. Linux only; returns \"not available on this platform\" on other OSes.",
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file: "docs/architecture/appliance/docker-host.md",
		old:  selectorValNFT,
		lines: []string{
			"a static musl sudo, legacy iptables, iproute2's `ip`, nftables' `nft`, libcap's",
			"replaces busybox's `ip` alias; `nft`, `setcap` and `getcap` are also on",
			"kernel carries the legacy tables it uses. The image's `nft` is for functional",
			"`ip`, `nft`, `setcap` and `getcap` as root-owned executable files. A separate",
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  selectorCoreDesignFile,
		old:   selectorValNetlink,
		lines: []string{selectorN1DecisionLineCoreDesign},
		why:   selectorN1DecisionWhy,
	},
	{
		file:  selectorCoreDesignFile,
		old:   selectorValNFT,
		lines: []string{selectorN1DecisionLineCoreDesign},
		why:   selectorN1DecisionWhy,
	},
	{
		file:  selectorCoreDesignFile,
		old:   selectorValTC,
		lines: []string{selectorN1DecisionLineCoreDesign},
		why:   selectorN1DecisionWhy,
	},
	{
		file:  selectorFragmentFile,
		old:   selectorValNetlink,
		lines: []string{selectorFragmentLine},
		why:   selectorFragmentWhy,
	},
	{
		file:  selectorFragmentFile,
		old:   selectorValNFT,
		lines: []string{selectorFragmentLine},
		why:   selectorFragmentWhy,
	},
	{
		file:  selectorFragmentFile,
		old:   selectorValTC,
		lines: []string{selectorFragmentLine},
		why:   selectorFragmentWhy,
	},
	{
		file:  "docs/architecture/firewall/table-ownership-and-shutdown-flush.md",
		old:   selectorValNFT,
		lines: []string{"**nft 1.1.1 renders a MASKED source-address match raw.** `ip saddr"},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "docs/architecture/iface/netlink-monitor.md",
		old:   selectorValNetlink,
		lines: []string{"`monitor system netlink` streams kernel route, link and address changes. A"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file: "docs/architecture/iface/offload.md",
		old:  selectorValTC,
		lines: []string{
			"Per-interface ethtool offloads (GRO, GSO, SG, TSO, LRO, hw-tc-offload) and",
			"| hw-tc-offload | the generic `ETHTOOL_SFEATURES` API (string-set lookup, then bit manipulation) |",
			"hw-tc-offload has no legacy ioctl, so it pays for the variable-length",
		},
		why: selectorHWTCOffloadWhy,
	},
	{
		file:  "docs/architecture/ike/ipsec-7-ikev2-engine.md",
		old:   selectorValNetlink,
		lines: []string{"an `RTM_GETROUTE` request, as strongSwan's kernel-netlink `get_source_addr` does,"},
		why:   selectorStrongSwanPluginWhy,
	},
	{
		file:  "docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md",
		old:   selectorValNetlink,
		lines: []string{"<!-- source: internal/le/vendorpatch/patches/ -- netlink-xfrm-*.patch, XFRM state and policy decoding corrections -->"},
		why:   selectorVendorPatchWhy,
	},
	{
		file: "docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md",
		old:  selectorValNFT,
		lines: []string{
			"| `moving`, `FirewallMovingSince` ten seconds ago or longer | the ruleset has kept changing since at least the time it names, so bare ESP takes the complete path at its rate bound, at most 5000 datagrams per second; no restart is needed: the fast path comes back on once the commits pause long enough for one read, and that read finds no rule that can drop ESP; run the fix to see which tool keeps committing, then make that tool batch its changes, or stop it (fail2ban, for example) | `sudo nft monitor` |",
			"| An iptables compat expression (`xt`, which iptables-nft writes for an extension) | `xt compat` |",
			"an nftables `bridge` table is judged, and ebtables-nft writes one.",
			"Ze's, and the fix is the `nft insert` of an ESP accept at the head of that base",
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "docs/architecture/linux-limitations.md",
		old:   selectorValNetlink,
		lines: []string{"<!-- source: internal/le/vendorpatch/patches/ -- netlink-xfrm-*.patch, XFRM state and policy decoding corrections -->"},
		why:   selectorVendorPatchWhy,
	},
	{
		file: "docs/architecture/plugin/plugin-relationships.md",
		old:  selectorValNetlink,
		lines: []string{
			"### iface-netlink",
			"OS kernel -> iface-netlink (monitor)",
		},
		why: selectorIfaceNetlinkNameWhy,
	},
	{
		file:  "docs/architecture/testing/interop.md",
		old:   selectorValNFT,
		lines: []string{"withdraws the FlowSpec itself. Empty-ruleset checks require nft's JSON response,"},
		why:   selectorNftBinaryWhy,
	},
	{
		file: selectorQemuIntegrationFile,
		old:  selectorValNFT,
		lines: []string{
			"to a tool the image lacks (the image ships `ip`, `nft`, `setcap`, `getcap`, sudo,",
			"| `//go:build integration && linux` | Test needs a host grant (`/dev/ppp`), a binary `./le setup` does not install (`nft`), an explicitly supplied `ze` executable, or a privilege only the initial user namespace holds (`SO_RCVBUFFORCE`, an nftables payload write, BPF memlock) | `l2tp/bridge_integration_linux_test.go` |",
			"| Firewall table | nftables in netns | `nft add table ip ze_test` in an isolated namespace |",
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "docs/architecture/traffic/tc-original-qdisc-restore.md",
		old:   selectorValTC,
		lines: []string{"adapter does, and needs no `tc` binary: the guest's busybox `tc` cannot replace"},
		why:   selectorTCBinaryWhy,
	},
	{
		file:  "docs/contributing/testing.md",
		old:   selectorValNFT,
		lines: []string{"binary `./le setup` does not install (`nft`), needs a host grant (`/dev/ppp`,"},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "docs/contributing/writing-style.md",
		old:   selectorValNetlink,
		lines: []string{"| Technical nouns of this domain: `peer`, `prefix`, `NLRI`, `netlink`, `teardown` | A domain noun is precise. Keep it, and keep one spelling |"},
		why:   "writing-style table example of a technical domain noun, not a selector value",
	},
	{
		file: selectorFunctionalTestsDoc,
		old:  selectorValNFT,
		lines: []string{
			"The firewall-irr cluster (`option=exclusive:group=firewall-irr-nft`) contends on",
			"The FlowSpec cluster (`option=exclusive:group=flowspec-nft`) is the ratchet's",
		},
		why: selectorExclusiveGroupWhy,
	},
	{
		file:  selectorFunctionalTestsDoc,
		old:   selectorValTC,
		lines: []string{"| `flags <bits>` | the header bits set, in wire order, from `qr aa tc rd ra ad cd` |"},
		why:   selectorDNSFlagTCWhy,
	},
	{
		file: "docs/guide/command-catalogue.md",
		old:  selectorValNetlink,
		lines: []string{
			"`monitor system netlink`",
			"Wire: `ze-iface:monitor-system-netlink`",
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file:  "docs/guide/command-reference.md",
		old:   selectorValNetlink,
		lines: []string{"monitor system netlink [route|link|address|all]"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file:  "docs/guide/configuration.md",
		old:   selectorValTC,
		lines: []string{"| `hw-tc-offload` | kernel ioctl | Hardware TC offload: NIC executes TC rules in hardware |"},
		why:   selectorHWTCOffloadWhy,
	},
	{
		file:  "docs/guide/configuration.md",
		old:   selectorValNFT,
		lines: []string{"`nft delete table ip6 ze_iface_rpf` command to remove a table a privileged run"},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "docs/guide/flowspec-protected-router.md",
		old:   selectorValNFT,
		lines: []string{"sudo nft delete table inet flowspec"},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "docs/guide/ipsec.md",
		old:  selectorValNFT,
		lines: []string{
			"`sudo nft 'insert rule inet \"filter\" \"input\" meta l4proto esp accept'`. When",
			"insert that rule with nft. A table created with the owner flag, which",
			"`protocol esp` and for a rule an operator added with `nft` alike, because Ze",
			"is `sudo nft monitor`, which shows each commit as it lands, so you can see which",
			"in nftables, or load it with iptables-nft, whose rules are nftables rules",
			"which Ze reads, or load it with ebtables-nft.",
			"- Ze learns of a commit another program makes (an `nft` command, firewalld)",
		},
		why: selectorNftBinaryWhy,
	},
	{
		file: "docs/guide/plugins.md",
		old:  selectorValNetlink,
		lines: []string{
			"| `iface-netlink` | Kernel backend for iface: manage, monitor, bridge, sysctl, mirror | -- (registered as iface backend) |",
			"<!-- source: internal/plugins/iface/netlink/register.go -- iface-netlink backend registration -->",
			"`backend` leaf, default `kernel`). The `iface-netlink` backend handles all Linux",
		},
		why: selectorIfaceNetlinkNameWhy,
	},
	{
		file:  "docs/guide/policy-routing.md",
		old:   selectorValNFT,
		lines: []string{"one. An element added to the firewall table's set with `nft` by hand is not"},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "docs/guide/production-diagnostics.md",
		old:  selectorValNetlink,
		lines: []string{
			"| Route/link/addr changes | `monitor system netlink all` |",
			"monitor system netlink all",
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file:  "docs/guide/vpp.md",
		old:   selectorValNetlink,
		lines: []string{"│                         (netlink)      (GoVPP)           │"},
		why:   "ASCII architecture diagram labeling the Linux netlink kernel interface beside GoVPP",
	},
	{
		file:  "docs/integrations/flowtriq-api.md",
		old:   selectorValNFT,
		lines: []string{"`iptables`, `ip6tables`, `ipset`, `sysctl`, `nft`, `ufw`, `firewall-cmd`,"},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "docs/integrations/flowtriq-api.md",
		old:   selectorValTC,
		lines: []string{"`tc`, `ip route`, `fail2ban-client`, `nginx`, `apache2ctl`."},
		why:   selectorTCBinaryWhy,
	},
	{
		file: "docs/research/qos-map.md",
		old:  selectorValTC,
		lines: []string{
			"Arista uses CoS for the PCP field and traffic-class (TC) for internal priority. Both are 0-7. The two maps are called cos-tc (ingress) and tc-cos (egress).",
			"The port must trust CoS for the cos-tc map to take effect. Sub-interfaces inherit from the parent.",
		},
		why: "Arista EOS cos-tc and tc-cos QoS map names, not a selector value",
	},
	{
		file:  "features/core-diagnostics.md",
		old:   selectorValNetlink,
		lines: []string{"`monitor system netlink` streams kernel route/link/address change events as JSON (replaces `ip monitor`)."},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file:  "features/interfaces.md",
		old:   selectorValTC,
		lines: []string{"per-interface offload and steering (GRO, GSO, SG, TSO, LRO, hw-tc-offload via kernel ethtool ioctl;"},
		why:   selectorHWTCOffloadWhy,
	},
	{
		file:  "deploy/kernel/runtime/kernel.config",
		old:   selectorValNetlink,
		lines: []string{"# Netlink and xfrm userspace integration."},
		why:   selectorKernelConfigWhy,
	},
	{
		file:  "deploy/kernel/runtime/kernel.require",
		old:   selectorValNetlink,
		lines: []string{"#   CONFIG_NFT_COMPAT   xtables compatibility. ze speaks netlink directly and"},
		why:   selectorKernelConfigWhy,
	},
	{
		file: "deploy/kernel/runtime/runtime.config",
		old:  selectorValNetlink,
		lines: []string{
			"# L2TP_NETLINK was removed in kernel 7.0 (netlink is always built with L2TP).",
			"# Ze IPsec dataplane. kernel.config carries CONFIG_XFRM_USER, which is the netlink",
			"# Conntrack netlink, for flow-export's conntrack reader and the DDoS",
		},
		why: selectorKernelConfigWhy,
	},
	{
		file:  "internal/appliance/dockerhost/guest_linux.go",
		old:   selectorValNFT,
		lines: []string{`"/usr/sbin/nft":    shippedDir + "/nft",`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/appliance/dockerhost/guest_tools_linux_test.go",
		old:   selectorValNFT,
		lines: []string{`"/usr/sbin/nft":    "nft",`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/component/api/rest/assets/swagger-ui-bundle.js",
		old:   selectorValTC,
		lines: []string{`!function webpackUniversalModuleDefinition(s,o){"object"==typeof exports&&"object"==typeof module`},
		why:   selectorSwaggerAssetWhy,
	},
	{
		file:  "internal/component/api/rest/assets/swagger-ui.css",
		old:   selectorValTC,
		lines: []string{".swagger-ui{color:#3b4151;container-name:swagger-ui;container-type:inline-size;/*! normalize.css v7.0.0 | MIT License | github.com/necolas/normalize.css */"},
		why:   selectorSwaggerAssetWhy,
	},
	{
		file:  "internal/component/bgp/reactor/link_scope_neighbors.go",
		old:   selectorValNetlink,
		lines: []string{`return "none if the watch starts again, which ze logs; if this repeats, look for the netlink error ze logged just before this line, and for kernel messages with: dmesg | grep -i -e netlink -e neigh"`},
		why:   selectorDmesgNetlinkWhy,
	},
	{
		file:  "internal/component/bgp/reactor/reactor_address_watch.go",
		old:   selectorValNetlink,
		lines: []string{`return "none if the watch starts again, which ze logs; if this repeats, look for the netlink error ze logged just before this line, and for kernel messages with: dmesg | grep -i netlink"`},
		why:   selectorDmesgNetlinkWhy,
	},
	{
		file:  "internal/component/cmd/monitor/yang/self_containment_test.go",
		old:   selectorValNetlink,
		lines: []string{"`\"ze-iface:monitor-system-netlink\"`: \"netlink monitor -> internal/component/iface/yang\","},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file: "internal/component/cmd/monitor/yang/ze-cli-monitor-cmd.yang",
		old:  selectorValNetlink,
		lines: []string{
			`revision 2026-06-06 { description "Relocated event monitor (-> command component) and system-netlink (-> iface component). Bare anchor only."; }`,
			"// NOTE: `monitor system netlink` is owned by the iface component.",
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file: "internal/component/doctor/doctor_test.go",
		old:  selectorValNetlink,
		lines: []string{
			`"doctor-policyroute-netlink",`,
			`"netlink/policyroute":     "doctor-policyroute-netlink",`,
		},
		why: selectorPolicyRouteCodeWhy,
	},
	{
		file:  "internal/component/firewall/engine.go",
		old:   selectorValNFT,
		lines: []string{`"error", err, "fix", "nft list tables, then nft delete table <family> <ze_name>")`},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/component/iface/cmd/monitor_netlink_test.go",
		old:  selectorValNetlink,
		lines: []string{
			`t.Fatal("monitor system netlink not registered as streaming handler")`,
			`h, _ := streamingLookup(t, "monitor system netlink")`,
			`if !pluginserver.IsStreamingCommand("monitor system netlink") {`,
			`t.Error("monitor system netlink should be detected as streaming command")`,
			`if r.WireMethod == "ze-iface:monitor-system-netlink" {`,
			`t.Error("ze-iface:monitor-system-netlink handler must not be nil")`,
			`t.Fatal("ze-iface:monitor-system-netlink not registered via pluginserver.RegisterRPCs")`,
			`if err.Error() != "unknown netlink group (valid: route, link, address, all)" {`,
			"// netlink` reaches the group the streaming handler subscribes to. The plugin",
			"// fixture monitor-system-netlink proved this through the one-shot echo",
			`{"monitor system netlink", netlinkGroupAll},`,
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file:  "internal/component/iface/config.go",
		old:   selectorValTC,
		lines: []string{`o.HWTCOffload = parseBool("hw-tc-offload")`},
		why:   selectorHWTCOffloadWhy,
	},
	{
		file:  "internal/component/iface/config_test.go",
		old:   selectorValTC,
		lines: []string{`"hw-tc-offload": "true",`},
		why:   selectorHWTCOffloadWhy,
	},
	{
		file: "internal/component/iface/offload_linux.go",
		old:  selectorValTC,
		lines: []string{
			`if err := setEthtoolFeatureByName(fd, ifaceName, "hw-tc-offload", *cfg.HWTCOffload); err != nil {`,
			`log.Warn("iface offload: hw-tc-offload", "iface", ifaceName, "err", err)`,
			"// feature. Used for hw-tc-offload which has no legacy per-feature ioctl.",
		},
		why: selectorHWTCOffloadWhy,
	},
	{
		file:  "internal/component/iface/resolve_test.go",
		old:   selectorValNetlink,
		lines: []string{`if strings.Contains(pkg, "netlink") || strings.Contains(pkg, "vishvananda") || pkg == "net" {`},
		why:   selectorVendorPatchWhy,
	},
	{
		file: "internal/component/iface/yang/show_cmd_schema_test.go",
		old:  selectorValNetlink,
		lines: []string{
			"// self-containment invariant for `monitor system netlink`: the central",
			"`ze:command \"ze-iface:monitor-system-netlink\"`,",
			`"container netlink",`,
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file: "internal/component/iface/yang/ze-iface-conf.yang",
		old:  selectorValTC,
		lines: []string{
			"leaf hw-tc-offload {",
			`tc-offload on|off'.";`,
		},
		why: selectorHWTCOffloadWhy,
	},
	{
		file:  "internal/component/ike/dataplane/espform_fastpath_gate_linux.go",
		old:   selectorValNFT,
		lines: []string{`cmd.Str("sudo nft 'insert rule ").Str(site.Family).Str(" \"").Str(site.Table).Str("\" \"").Str(site.Chain).`},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/component/ike/dataplane/espform_fastpath_gate_linux_test.go",
		old:  selectorValNFT,
		lines: []string{
			"want:   `sudo nft 'insert rule inet \"filter\" \"input\" meta l4proto esp accept'`,",
			"want:   `sudo nft 'insert rule ip \"my $(rm -rf) table\" \"in;put *\" meta l4proto esp accept'`,",
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "internal/component/ike/dataplane/espform_state.go",
		old:   selectorValNFT,
		lines: []string{`const ESPFormFixMoving = "sudo nft monitor"`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/component/ike/dataplane/policy_final.go",
		old:   selectorValNetlink,
		lines: []string{"// strongSwan reaches the same kernel state by another route: its kernel-netlink plugin"},
		why:   selectorStrongSwanPluginWhy,
	},
	{
		file: "internal/component/ike/engine/doctor_esp_form_fast_path_test.go",
		old:  selectorValNFT,
		lines: []string{
			"acceptFix := `sudo nft 'insert rule inet \"filter\" \"input\" meta l4proto esp accept'`",
			`fix:   "sudo nft monitor",`,
			`lacks: []string{"sudo nft", rewritten},`,
			`lacks: []string{"set firewall", "sudo nft", "accept-esp"},`,
			`lacks: []string{"set firewall", "sudo nft"},`,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "internal/component/ike/engine/mobike_route_linux.go",
		old:   selectorValNetlink,
		lines: []string{"// It asks the routing table itself (RTM_GETROUTE), as strongSwan's kernel-netlink"},
		why:   selectorStrongSwanPluginWhy,
	},
	{
		file:  "internal/component/plugin/all/testdata/wire-methods.snapshot",
		old:   selectorValNetlink,
		lines: []string{"ze-iface:monitor-system-netlink"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file:  "internal/core/slogutil/slogutil_test.go",
		old:   selectorValTC,
		lines: []string{`"tab and equals":       "a=b\tc=d",`},
		why:   "tab escape \\t followed by c=d in a log-quoting test string, not a selector value",
	},
	{
		file: "internal/exabgp/migration/migrate_flow_traffic_class_test.go",
		old:  selectorValTC,
		lines: []string{
			"route tc {",
			`for _, word := range []string{"flow route tc", tc.match, strings.TrimPrefix(tc.want, "traffic-class "), "RFC 8955 Section 4.2.2.11"} {`,
		},
		why: "ExaBGP FlowSpec tc (traffic-class) syntax (RFC 8955), not a selector value",
	},
	{
		file:  "internal/le/doc/check/retired.go",
		old:   selectorValNFT,
		lines: []string{"lines: []string{\"| Firewall table | nftables in netns | `nft add table ip ze_test` in an isolated namespace |\"},"},
		why:   "retired-command exception quoting the nft add table line of qemu-integration.md",
	},
	{
		file: "internal/le/doc/check/retired_test.go",
		old:  selectorValNFT,
		lines: []string{
			"\"docs/architecture/testing/qemu-integration.md\": \"| Firewall table | nftables in netns | `nft add table ip ze_test` in an isolated namespace |\\n\",",
		},
		why: "retired-command test fixture quoting the nft add table line of qemu-integration.md",
	},
	{
		file:  "internal/le/interoplab/bgp/check_dns_resolver_predicate.go",
		old:   selectorValTC,
		lines: []string{`if !slices.Contains(got.flags, "tc") {`},
		why:   selectorDNSFlagTCWhy,
	},
	{
		file:  "internal/le/interoplab/bgp/check_dns_resolver_predicate_test.go",
		old:   selectorValTC,
		lines: []string{`tc, err := parseKdig(strings.Replace(kdigReply, "qr rd ra", "qr tc rd ra", 1))`},
		why:   selectorDNSFlagTCWhy,
	},
	{
		file:  "internal/le/interoplab/bgp/names.go",
		old:   selectorValNFT,
		lines: []string{`cmdNft           = "nft"`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/le/interoplab/bgp/prepare_link_local_test.go",
		old:   selectorValNFT,
		lines: []string{`if strings.Contains(scripts[peerFRR], "nft") {`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/le/interoplab/ipsec/dftreatment.go",
		old:   selectorValNFT,
		lines: []string{`dfCounterCommand = "nft"`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/le/interoplab/ipsec/unprotected_response.go",
		old:   selectorValNFT,
		lines: []string{`authHoldCommand = "nft"`},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/le/interoplab/kernelcheck_unknown_proof_test.go",
		old:  selectorValNetlink,
		lines: []string{
			"answer := `{\"ready\":false,\"capabilities\":[{\"subsystem\":\"xfrm-interface\",\"kernel\":\"CONFIG_XFRM_INTERFACE\",\"state\":\"unknown\",\"reason\":\"netlink probe: operation not permitted\"}]}`",
			`for _, want := range []string{"could not be checked", release, "xfrm-interface", "CONFIG_XFRM_INTERFACE", "unknown", "netlink probe: operation not permitted", "/ze doctor kernel-capabilities | json"} {`,
		},
		why: selectorKernelProbeWhy,
	},
	{
		file:  "internal/le/interoplab/rsvpte/rsvpte_test.go",
		old:   selectorValTC,
		lines: []string{"const labeledSample = `07:08:21.000000 MPLS (label 16, tc 0, [S], ttl 63)"},
		why:   "tcpdump MPLS Traffic Class (tc) output field, not a selector value",
	},
	{
		file: "internal/le/rfc/discriminate_kernel_test.go",
		old:  selectorValNetlink,
		lines: []string{
			`files[kernelFixtureNetlink] = "package netlink\n\ntype netlinkBackend struct{}\n\n" +`,
			`{"a unit importing netlink with no exclusion", kernelImportingFiles(), kernelEscape(), ProofEscapeUnfounded},`,
			`{"a unit importing netlink with its exclusion", kernelImportingFiles(), excluded, ProofVerified},`,
		},
		why: selectorGoPackageNetlinkWhy,
	},
	{
		file:  "internal/le/setup/docker/host/static.go",
		old:   selectorValNFT,
		lines: []string{`"getcap", "ip", "nft", "setcap",`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/le/setup/docker/host/static_test.go",
		old:   selectorValNFT,
		lines: []string{`for _, name := range []string{"ip", "nft", "setcap", "getcap"} {`},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/le/setup/vendor_real_publication_test.go",
		old:  selectorValNetlink,
		lines: []string{
			`nativeVendorUpstream = "package netlink\nconst Upstream = 42\n"`,
			`nativeVendorPatched  = "package netlink\nconst Upstream = 43\n"`,
			`body := fixtureStamp + "diff --git a/" + target + " b/" + target + "\n--- a/" + target + "\n+++ b/" + target + "\n@@ -1,2 +1,2 @@\n package netlink\n-const Upstream = 42\n+const Upstream = 43\n"`,
		},
		why: selectorGoPackageNetlinkWhy,
	},
	{
		file:  "internal/le/setup/vendor_stale_preservation_test.go",
		old:   selectorValNetlink,
		lines: []string{`write(filepath.Join(upstream, "upstream.go"), "package netlink\nconst Upstream = 42\n")`},
		why:   selectorGoPackageNetlinkWhy,
	},
	{
		file:  "internal/le/site/testdata/published-command-paths.txt",
		old:   selectorValNetlink,
		lines: []string{"monitor system netlink"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file: "internal/le/site/testdata/published-configuration.md",
		old:  selectorValTC,
		lines: []string{
			"- **hw-tc-offload** `boolean`: Hardware Traffic Control Offload: run TC filter rules in the NIC.",
			"The feature lets the NIC run TC flower and u32 filter rules in hardware, so a matched flow does not reach kernel processing. It needs NIC firmware support, which is common on mlx5, bnxt and nfp. Ze applies it through the kernel ioctl ETHTOOL_SFEATURES. It is equivalent to 'ethtool -K <dev> hw- tc-offload on|off'.",
		},
		why: selectorHWTCOffloadWhy,
	},
	{
		file: "internal/le/site/testdata/published-dependencies-body.html",
		old:  selectorValNetlink,
		lines: []string{
			`<input id="dep-search" type="search" placeholder="Filter dependencies (e.g. netlink, ssh, prometheus)..." aria-label="Filter dependencies" />`,
			`<tr><td><code class="concept-software">github.com/vishvananda/netns</code></td><td><code>v0.0.5</code></td><td><code>Apache-2.0</code></td><td>Vishvananda Ishaya, Docker, Inc.</td><td>Linux network-namespace handles, used alongside netlink for namespace-scoped route watching.</td></tr>`,
		},
		why: selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-dependencies.json",
		old:   selectorValNetlink,
		lines: []string{`"why": "Linux network-namespace handles, used alongside netlink for namespace-scoped route watching.",`},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-dependencies.md",
		old:   selectorValNetlink,
		lines: []string{"| `github.com/vishvananda/netns` | `v0.0.5` | `Apache-2.0` | Vishvananda Ishaya, Docker, Inc. | Linux network-namespace handles, used alongside netlink for namespace-scoped route watching. |"},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-features-body.html",
		old:   selectorValNetlink,
		lines: []string{`<span class="chip">Netlink</span>`},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-features.json",
		old:   selectorValNetlink,
		lines: []string{`"text": "Netlink",`},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-features.md",
		old:   selectorValNetlink,
		lines: []string{"*services / Complete · Experimental* -- `Netlink` `DHCP`"},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-milestones-body.html",
		old:   selectorValTC,
		lines: []string{"<p>nftables and tc-netlink backends sharing one YANG data model, with <code>show firewall</code> and <code>show traffic-control</code> commands.</p>"},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-milestones-body.html",
		old:   selectorValNetlink,
		lines: []string{"<p>nftables and tc-netlink backends sharing one YANG data model, with <code>show firewall</code> and <code>show traffic-control</code> commands.</p>"},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-milestones.json",
		old:   selectorValTC,
		lines: []string{"\"blurb\": \"nftables and tc-netlink backends sharing one YANG data model, with `show firewall` and `show traffic-control` commands.\""},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-milestones.json",
		old:   selectorValNetlink,
		lines: []string{"\"blurb\": \"nftables and tc-netlink backends sharing one YANG data model, with `show firewall` and `show traffic-control` commands.\""},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-milestones.md",
		old:   selectorValTC,
		lines: []string{"nftables and tc-netlink backends sharing one YANG data model, with `show firewall` and `show traffic-control` commands."},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-milestones.md",
		old:   selectorValNetlink,
		lines: []string{"nftables and tc-netlink backends sharing one YANG data model, with `show firewall` and `show traffic-control` commands."},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-plugin-registry.json",
		old:   selectorValTC,
		lines: []string{`"description": "Traffic control (tc) qdisc, class, and filter management",`},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-plugin-registry.json",
		old:   selectorValNFT,
		lines: []string{`"description": "DDoS local responder: on-host nft drop on attack detection",`},
		why:   selectorSiteFixtureWhy,
	},
	{
		file: "internal/le/site/testdata/published-plugins-index-body.html",
		old:  selectorValNFT,
		lines: []string{
			`<article class="card plugin-card tone-teal" id="plugin-ddos-local"`,
			`<p class="plugin-desc">DDoS local responder: on-host nft drop on attack detection</p>`,
		},
		why: selectorSiteFixtureWhy,
	},
	{
		file: "internal/le/site/testdata/published-plugins-index-body.html",
		old:  selectorValTC,
		lines: []string{
			`<article class="card plugin-card tone-sky" id="plugin-traffic"`,
			`<p class="plugin-desc">Traffic control (tc) qdisc, class, and filter management</p>`,
		},
		why: selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-plugins-index.md",
		old:   selectorValNFT,
		lines: []string{"| [`ddos-local`](ddos-local/index.md) | DDoS local responder: on-host nft drop on attack detection | `ddos/local` | `firewall` | `internal/plugins/ddos/local` |"},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  "internal/le/site/testdata/published-plugins-index.md",
		old:   selectorValTC,
		lines: []string{"| [`traffic`](traffic/index.md) | Traffic control (tc) qdisc, class, and filter management | `traffic/control` | None | `internal/component/traffic` |"},
		why:   selectorSiteFixtureWhy,
	},
	{
		file:  selectorPublishedYANGTreeFile,
		old:   selectorValTC,
		lines: []string{`"name": "hw-tc-offload",`},
		why:   selectorHWTCOffloadWhy,
	},
	{
		file: selectorPublishedYANGTreeFile,
		old:  selectorValNetlink,
		lines: []string{
			`"description": "The container holds one unit's IPv4 state. Ze installs the addresses\nthrough netlink. Ze turns each other leaf into a net.ipv4.conf.<iface>\nsysctl write, which it emits on the event bus for the sysctl plugin to\nperform.",`,
			`"description": "The container holds one unit's IPv6 state. Ze installs the addresses\nthrough netlink. Ze turns autoconf, accept-ra and forwarding into\nnet.ipv6.conf.<iface> sysctl writes, which it emits on the event bus for\nthe sysctl plugin to perform.",`,
		},
		why: `JSON-escaped \nthrough netlink mechanism phrase from ze-iface-conf.yang (O-6 covered in YANG), not a selector value`,
	},
	{
		file:  "dependency-ledger.txt",
		old:   selectorValNetlink,
		lines: []string{"golang.org/x/sys/unix\tinternal/core/iprule\tnetlink and route constants for the shared ip rule encoder (moved from policyroute)"},
		why:   "owner-approved dependency ledger row naming Linux netlink/route unix constants, not a selector value",
	},
	{
		file:  "internal/le/test/qemu/netns_linux.go",
		old:   selectorValNFT,
		lines: []string{`if err := requireGuestCommands("setcap", "getcap", "nft"); err != nil {`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/le/test/qemu/one_off_proof_test.go",
		old:   selectorValNFT,
		lines: []string{"nft() { :; }"},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/le/test/qemu/run.go",
		old:  selectorValNFT,
		lines: []string{
			`"{ nft add table inet ztrack 2>/dev/null || true; }",`,
			`"{ nft 'add chain inet ztrack out { type filter hook output priority -150 ; policy accept ; }' 2>/dev/null || true; }",`,
			`"{ nft add rule inet ztrack out ct state new,established,related counter 2>/dev/null || true; }",`,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "internal/plugins/firewall/nft/integration_linux_test.go",
		old:   selectorValNFT,
		lines: []string{`if nftBin, err := exec.LookPath("nft"); err == nil {`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/plugins/iface/netlink/address_watch_linux.go",
		old:   selectorValNetlink,
		lines: []string{`"fix", "none if the watch starts again; if this repeats, raise net.core.rmem_max for an ENOBUFS error, and look for kernel messages with: dmesg | grep -i netlink")`},
		why:   selectorDmesgNetlinkWhy,
	},
	{
		file: "internal/plugins/iface/netlink/monitor_subscribe_test.go",
		old:  selectorValNetlink,
		lines: []string{
			"plain := regexp.MustCompile(`netlink\\.` + family + `Subscribe\\(`)",
			`t.Errorf("netlink.%sSubscribe( is called without options, so that socket keeps the kernel default receive buffer and the kernel drops what it cannot queue; use %sSubscribeWithOptions with ReceiveBufferSize", family, family)`,
			"withOptions := regexp.MustCompile(`netlink\\.` + family + `SubscribeWithOptions\\(`)",
			`t.Errorf("no netlink.%sSubscribeWithOptions( call found; this test reads the source and the shape it reads has changed", family)`,
		},
		why: selectorVendorPatchWhy,
	},
	{
		file:  "internal/plugins/iface/netlink/native_ppp_linux.go",
		old:   selectorValNetlink,
		lines: []string{`file := os.NewFile(uintptr(socket), "ze-original-ppp-netlink")`},
		why:   "OS file descriptor name for an AF_NETLINK socket, not a selector value",
	},
	{
		file:  "internal/plugins/iface/netlink/neighbor_watch_linux.go",
		old:   selectorValNetlink,
		lines: []string{`"fix", "none if the watch starts again; if this repeats, raise net.core.rmem_max for an ENOBUFS error, and look for kernel messages with: dmesg | grep -i -e netlink -e neigh")`},
		why:   selectorDmesgNetlinkWhy,
	},
	{
		file:  "internal/plugins/iface/netlink/rpf_linux.go",
		old:   selectorValNFT,
		lines: []string{"\"if a privileged run left it, remove it with `nft delete table ip6 \"+rpfTableName+\"`\","},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/plugins/iface/netlink/vlanqoslab_integration_linux_test.go",
		old:  selectorValNFT,
		lines: []string{
			`exec.Command("nft", "delete", "table", family, table).Run() //nolint:errcheck,noctx // best-effort cleanup, runs after t.Context() is canceled`,
			`if _, err := exec.LookPath("nft"); err != nil {`,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "internal/plugins/policyroute/doctor_linux_test.go",
		old:   selectorValNetlink,
		lines: []string{"// VALIDATES: doctor-policyroute-netlink at warning severity, carrying the"},
		why:   selectorPolicyRouteCodeWhy,
	},
	{
		file: "internal/plugins/policyroute/register_doctor_codes.go",
		old:  selectorValNetlink,
		lines: []string{
			"// doctor-policyroute-netlink` answers.",
			`const codePolicyRouteNetlink = "doctor-policyroute-netlink"`,
			`Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-policyroute-netlink"},`,
		},
		why: selectorPolicyRouteCodeWhy,
	},
	{
		file:  "internal/test/dnsquery/query_test.go",
		old:   selectorValTC,
		lines: []string{`"flags qr aa tc rd ra ad cd\n",`},
		why:   selectorDNSFlagTCWhy,
	},
	{
		file: "internal/test/fixture/netfilter_fixture_firewall.go",
		old:  selectorValNFT,
		lines: []string{
			`commandIgnore(ctx, "nft", "delete", "table", "inet", "surfprotect")`,
			`if _, err := netfilterCommandOutput(ctx, "nft", args...); err != nil {`,
			`defer commandIgnore(ctx, "nft", "delete", "table", "inet", "surfprotect")`,
			`defer commandIgnore(context.Background(), "nft", "delete", "table", "inet", table)`,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "internal/test/fixture/netfilter_fixture.go",
		old:   selectorValNFT,
		lines: []string{`if (name == "nft" || name == "ip") && os.Getenv("ZE_TEST_NETNS") != "" {`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/test/fixture/netfilter_fixture_firewall_dynamic_group.go",
		old:   selectorValNFT,
		lines: []string{`dynNFTCommand          = "nft"`},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/test/fixture/plugin_fixture_07_flowspec.go",
		old:   selectorValNFT,
		lines: []string{`command, err := netfilterCommand(ctx, "nft", args...)`},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/test/fixture/rib_import_command_linux_test.go",
		old:  selectorValNFT,
		lines: []string{
			`direct := regexp.MustCompile(`,
			`{"nft", "", false},`,
			`{"nft", "1", true},`,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "internal/test/fixture/plugin_fixture_07_irr_refusal_test.go",
		old:   selectorValNFT,
		lines: []string{`require.NoError(t, os.WriteFile(filepath.Join(bin, "nft"), []byte(script), 0o700))`},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/test/fixture/plugin_fixture_10.go",
		old:  selectorValNetlink,
		lines: []string{
			`"plugin/monitor-system-netlink":      {pluginName: "monitor-system-netlink-test", scenario: fixture10MonitorSystemNetlink},`,
			`for _, command := range []string{"monitor system netlink", "monitor system netlink route"} {`,
			`bogus := fixture10Call(ctx, plugin, "monitor system netlink bogus")`,
			`fmt.Fprintln(os.Stderr, "OK: monitor system netlink all/route refused, bogus group refused")`,
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file:  "internal/test/fixture/ui_fixture_le_evidence_vpp_answers.go",
		old:   selectorValNetlink,
		lines: []string{`fmt.Println("{\"ready\":true,\"capabilities\":[{\"subsystem\":\"netlink\",\"kernel\":\"CONFIG_NET\",\"state\":\"present\"}]}")`},
		why:   selectorKernelProbeWhy,
	},
	{
		file: "internal/test/runner/exclusive_group_test.go",
		old:  selectorValNFT,
		lines: []string{
			`{"plugin", "firewall-irr-*.ci", "option=needs-linux:caps=net-admin", "option=exclusive:group=firewall-irr-nft", "the node-wide nftables ruleset they all program", 12},`,
			`{"plugin", "flowspec-fw-*.ci", "option=needs-linux:caps=net-admin", "option=exclusive:group=flowspec-nft", "the one ze_flowspec table they each program in the node-wide nftables ruleset", 4},`,
			"{\"firewall\", \"firewall-legacy-table-*.ci\", \"option=needs-linux:caps=net-admin\", \"option=exclusive:group=flowspec-nft\", \"the `table inet flowspec` it seeds, which any concurrent ze daemon sweeps\", 1},",
		},
		why: selectorExclusiveGroupWhy,
	},
	{
		file:  "internal/test/runner/work_dir_test.go",
		old:   selectorValTC,
		lines: []string{`for _, binName := range []string{"ze", "gobgp", "bird", "tc", "curl"} {`},
		why:   selectorTCBinaryWhy,
	},
	{
		file:  "internal/test/toolstub/stub.go",
		old:   selectorValNetlink,
		lines: []string{"kernelProbeAnswer = `{\"ready\":true,\"capabilities\":[{\"subsystem\":\"netlink\",\"kernel\":\"CONFIG_NET\",\"state\":\"present\"}]}`"},
		why:   selectorKernelProbeWhy,
	},
	{
		file: "plan/post-release/engineering/spec-netlink-xfrm-open-upstream-prs.md",
		old:  selectorValNetlink,
		lines: []string{
			"# Spec: netlink-xfrm-open-upstream-prs",
			"| Depends | - (patch series prepared by `spec-netlink-xfrm-upstream-series`, landed in `b43120b371`, `c9ce6ba81d`, and `8afd1ff560`) |",
			"Homed from `spec-netlink-xfrm-upstream-series` (Phase 7 / AC-11) at its closure on 2026-11-23: opening upstream pull requests is outward-facing and runs only on Thomas's explicit order.",
		},
		why: selectorVendorPatchWhy,
	},
	{
		file: "plan/post-release/engineering/spec-validated-construction-and-state-types.md",
		old:  selectorValNetlink,
		lines: []string{
			"| `pluginserver.StreamingHandler` | `plugin/server/handler.go` | 5 (`monitor vpn ipsec`, `monitor event`, `monitor traffic stat`, `monitor interface rate`, `monitor system netlink`) | R8 SSH streaming (`cmd/ze/hub/service_ssh.go`, `cmd/ze/hub/api.go`) | Yes, since 62842be4c7: `GetStreamingHandlerRendered` (`plugin/server/handler.go`), over the line `Dispatcher.ReadStreamLine` read, judges the words after the streaming prefix with `ValidateModelArgs` and returns the value with the handler |",
			"| `pluginserver.StreamingHandler` | `(ctx, *Server, io.Writer, username, args []string) error` | 5 handlers (`monitor vpn ipsec`, `monitor event`, `monitor traffic stat`, `monitor interface rate`, `monitor system netlink`) | `iface/cmd`, `trafficstat/cmd`, `ike/cmd`, `bgp/plugins/cmd/monitor`, `plugin/server` (declaration and registry), `cmd/ze/hub` (R8), `internal/component/ssh`, `internal/component/cli`, `internal/test/runner` | R8 | Step 1 |",
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file:  "plan/release/fixes/spec-iface-ethernet-speed-duplex.md",
		old:   selectorValTC,
		lines: []string{"| Offload ethtool path | `offload_linux.go` `applyOffloads`, `ethtoolIoctl`; `docs/architecture/iface/offload.md` | Sets GRO, GSO, TSO, LRO, SG and hw-tc-offload by `SIOCETHTOOL` on the resolved device; an absent leaf makes no call | Extends: link settings use the same socket pattern and the same per-entry loop, with the tri-state rule. Does not copy its warn-only failure handling |"},
		why:   selectorHWTCOffloadWhy,
	},
	{
		file: "plan/release/fixes/spec-iface-offload-failure-surfaced.md",
		old:  selectorValTC,
		lines: []string{
			"`interface ethernet <name> offload { gro; gso; sg; tso; lro; hw-tc-offload; rps;",
			"`hw-tc-offload` on a veth or a virtio NIC), or any ethtool or sysfs error, leaves",
		},
		why: selectorHWTCOffloadWhy,
	},
	{
		file: "plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md",
		old:  selectorValNetlink,
		lines: []string{
			"The netlink backend's",
			"of the netlink backend:",
		},
		why: "the internal/plugins/iface/netlink package whose counterSource.consume, ListInterfaces and readLink the spec changes, not a selector value",
	},
	{
		file: "plan/release/fixes/spec-single-owner-reload-reconcile.md",
		old:  selectorValNFT,
		lines: []string{
			"Children 3 (firewall nft ownership,",
			"the nft `NFTA_TABLE_USERDATA` work",
		},
		why: "the title of child spec-single-owner-reload-reconcile-3-firewall-nft-ownership and the nftables NFTA_TABLE_USERDATA attribute, not selector values",
	},
	{
		file:  "plan/release/fixes/spec-startup-deferred-reapply-idempotency.md",
		old:   selectorValTC,
		lines: []string{"(interfaces, routes, nft tables, tc, ip rules)"},
		why:   "the tc qdiscs a previous run left in the kernel, beside nft tables and ip rules, not a selector value",
	},
	{
		file: selectorDoctorForwardingSpecFile,
		old:  selectorValNetlink,
		lines: []string{
			"- every existing check and code of the area: `iface-ethernet`, `iface-macvlan`, `iface-ra-forwarding`, `sysctl-procfs`, the five VPP checks, `kernel-nexthop`, the MPLS capabilities, `policyroute-netlink`, `firewall-domain-group-data`, `firewall-irr-data-freshness`",
			"| Existing area checks | `iface-ethernet`, `iface-macvlan`, `iface-ra-forwarding`, `sysctl-procfs`, `vpp-api-socket`, `vpp-hugepages`, `vpp-cpu-isolation`, `vpp-dpdk`, `kernel-nexthop`, `policyroute-netlink`, `firewall-domain-group-data`, `firewall-irr-data-freshness`, MPLS capabilities | config plus host state per check | extends: `iface-ethernet` walks every configured kind (AC-46); `vpp-dpdk` gains the left-bound case (AC-92); `firewall-irr-data-freshness` declares its third code (AC-73) |",
			"| AC-74 | fib-kernel's route netlink handle could not open (`failedBackend`) | `doctor-fib-kernel-netlink` (error, runtime); a `post-config` probe opens a route netlink socket when fib-kernel is the writer and reports the same code locally | none |",
			"| AC-87 | Lines whose class is already covered: MPLS capability sites, `policyroute-netlink` | each line carries `doctor-mpls-transit-mtu-unenforced`, `doctor-mpls-transit-mtu-unknown`, `doctor-mpls-unavailable`, `doctor-mpls-unknown` or `doctor-policyroute-netlink` | none |",
		},
		why: selectorPolicyRouteCodeWhy,
	},
	{
		file: selectorDoctorForwardingSpecFile,
		old:  selectorValTC,
		lines: []string{
			"| AC-18 | An offload, RPS or RFS setting is not in effect (ethtool feature, `hw-tc-offload`, `rps_cpus`, `rps_flow_cnt`, global `rps_sock_flow_entries`) | `doctor-iface-offload-not-applied` (warning, local) naming device, setting, configured and kernel value | a NIC that does not offer the feature reads as not supported, not as not applied |",
			"| AC-70 | A persisted traffic control original-qdisc snapshot does not match the box (boot id, name, ifindex, MAC) or the store is unreadable | `doctor-traffic-tc-snapshot-mismatch` (error, local) naming interface and the mismatched field; fix names the command that clears the snapshot | none |",
		},
		why: "hw-tc-offload ethtool feature and doctor-traffic-tc-snapshot-mismatch diagnostic code, not selector values",
	},
	{
		file: selectorDoctorForwardingSpecFile,
		old:  selectorValNFT,
		lines: []string{
			"| AC-65 | `ze_` nft tables are in the kernel while no daemon runs and `flush-on-shutdown` is true | `doctor-firewall-tables-left-after-stop` (warning, local, only when no daemon answers) naming the tables; fix names `nft delete table` for each | R-3: with a daemon running the tables are its own |",
			"| 1 | runs `show doctor` after `nft flush ruleset` | `HandleDoctor` -> firewall runtime check -> `AuditTables` | `test/firewall/show-doctor-firewall-drift.ci` |", // <!-- doc-links: ignore (exact line of the forwarding coverage spec names a planned test) -->
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "plan/release/validation/spec-qemu-nightly-guests-run-ze-system.md",
		old:   selectorValNFT,
		lines: []string{"- [ ] `internal/appliance/dockerhost/guest_linux.go` - `shippedLinks`: sudo, sshd, ip, nft, setcap, getcap, docker, iptables; busybox applets otherwise"},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "plan/release/validation/spec-release-audit-1-surface-inventory.md",
		old:   selectorValNetlink,
		lines: []string{"| Monitor commands | `internal/component/bgp/plugins/cmd/monitor` | BGP events, ping, traceroute, interface-rate, netlink, vpn-ipsec | `test/plugin/monitor-*` | resilience/security, config/CLI | Known pipe-completeness risks for monitor log paths |"},
		why:   selectorMonitorNetlinkWhy,
	},
	{
		file:  "test/firewall/firewall-legacy-table-removed-with-no-config.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file: "test/interop-pppoe/Dockerfile.client",
		old:  selectorValTC,
		lines: []string{
			"# iproute2-tc: isolate the peer LCP termination path by dropping client PADT.",
			`RUN apk add --no-cache iproute2 iproute2-tc iputils tcpdump tcpreplay $(cat /.ppp-rundeps) \`,
		},
		why: selectorTCBinaryWhy,
	},
	{
		file:  "test/interop-radius-subscriber/Dockerfile.ze",
		old:   selectorValTC,
		lines: []string{"RUN apk add --no-cache tini iproute2 iproute2-tc ppp tcpdump"},
		why:   selectorTCBinaryWhy,
	},
	{
		file:  "test/parse/iface-offload-ethernet.ci",
		old:   selectorValTC,
		lines: []string{"hw-tc-offload false;"},
		why:   selectorHWTCOffloadWhy,
	},
	{
		file:  "test/plugin/firewall-irr-cold-cache-recovers.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-commit.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-empty-answer-keeps-last-good.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-iface-commit.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-iface-no-blackhole.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-iface-reject.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-refresh.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-reject.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-show.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-table-term-commit.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-table-term-uncached-reject.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/firewall-irr-update.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/managed/dataplane-door-pushed-config-sees-command-line-plugin.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/dataplane-door-api-sees-command-line-plugin.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/dataplane-door-ephemeral-editor-sees-command-line-plugin.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/dataplane-door-gnmi-sees-command-line-plugin.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/dataplane-door-ssh-editor-sees-command-line-plugin.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/dataplane-door-upload-sees-command-line-plugin.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/dataplane-door-web-editor-sees-command-line-plugin.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/flowspec-fw-legacy-table-removed.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/flowspec-fw-protocol-sctp.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/flowspec-fw-untranslatable-keeps-others.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/flowspec-metrics-registered.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/flowspec-fw-withdraw-removes-table.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFlowspec},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/irr-restart-keeps-firewall-sets.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/irr-shared-dataset.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file:  "test/plugin/irr-update-then-firewall-commit.ci",
		old:   selectorValNFT,
		lines: []string{selectorExclusiveGroupFirewallIRR},
		why:   selectorExclusiveGroupWhy,
	},
	{
		file: "test/plugin/monitor-system-netlink.ci",
		old:  selectorValNetlink,
		lines: []string{
			"# Test: `monitor system netlink` (and monitor system netlink route) dispatched from a plugin is refused",
			"# is refused with an error naming `ze monitor system netlink`, the terminal command that streams it",
			"# Native observer exercises monitor system netlink and its group validation.",
			"endpoint monitor-system-netlink-test {",
		},
		why: selectorMonitorNetlinkWhy,
	},
	{
		file:  "test/plugin/plugin-eof-no-spin.ci",
		old:   selectorValNetlink,
		lines: []string{"# VALIDATES: spec-netlink-ci-harness Fix C / AC-5 -- API.read_line() must set"},
		why:   selectorHistoricalSpecWhy,
	},
	{
		file:  "test/reload/background-ze-readiness.ci",
		old:   selectorValNetlink,
		lines: []string{"# VALIDATES: spec-netlink-ci-harness AC-1 (Fix A) -- native-driver suites"},
		why:   selectorHistoricalSpecWhy,
	},
	{
		file:  "test/traffic/storage-tc-restart.ci",
		old:   selectorValTC,
		lines: []string{"expect=stderr:contains=OK: tc consumer restored operational state from selected tree without config-dir pin"},
		why:   selectorStorageTCWhy,
	},
	{
		file:  "test/draft/ui/doctor-procfs-netlink.ci",
		old:   selectorValNetlink,
		lines: []string{"expect=stdout:contains=doctor-policyroute-netlink"},
		why:   selectorPolicyRouteCodeWhy,
	},
	{
		file:  "test/ui/doctor-procfs-netlink.ci",
		old:   selectorValNetlink,
		lines: []string{"expect=stdout:contains=doctor-policyroute-netlink"},
		why:   selectorPolicyRouteCodeWhy,
	},
	{
		file:  "website/assets/blog/testing-ze-on-my-home-router-dark.svg",
		old:   selectorValNetlink,
		lines: []string{"upstream bugs found in Go, netlink and goyang."},
		why:   selectorVendorPatchWhy,
	},
	{
		file:  "website/assets/blog/testing-ze-on-my-home-router.svg",
		old:   selectorValNetlink,
		lines: []string{"upstream bugs found in Go, netlink and goyang."},
		why:   selectorVendorPatchWhy,
	},
	{
		file:  "website/assets/ze-components-dark.svg",
		old:   selectorValTC,
		lines: []string{`<text x="117.5" y="29" text-anchor="middle" class="surface-copy">nftables · tc</text>`},
		why:   "SVG architecture diagram label naming Linux nftables and tc mechanisms",
	},
	{
		file:  "website/assets/ze-components.svg",
		old:   selectorValTC,
		lines: []string{`<text x="117.5" y="29" text-anchor="middle" class="surface-copy">nftables · tc</text>`},
		why:   "SVG architecture diagram label naming Linux nftables and tc mechanisms",
	},
	{
		file: "website/compare/nos.md",
		old:  selectorValNFT,
		lines: []string{
			"VyOS is primarily orchestration over Linux and daemons such as FRR, nft, strongSwan, VPP, etc.",
			"Conf mode scripts call systemctl, nft, ip, podman, etc.",
		},
		why: selectorNftBinaryWhy,
	},
	{
		file: "website/data/wiki.json",
		old:  selectorValNetlink,
		lines: []string{
			`"title": "iface-netlink",`,
			`"slug": "iface-netlink",`,
		},
		why: selectorIfaceNetlinkNameWhy,
	},
	{
		file:  "website/quality/qemu-interop-release.md",
		old:   selectorValNFT,
		lines: []string{"The QEMU guest uses Ze's kernel and system image. It provides Linux features that Docker Desktop on macOS cannot provide reliably. During a debug run, you can inspect `ip`, `nft`, `dmesg`, temporary files, process state, and generated logs inside the guest."},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "website/quality/verify-debugging.md",
		old:   selectorValNFT,
		lines: []string{"<tr><td>Linux diagnosis</td><td><code>./le test qemu run command '...' keep-alive</code>, then inspect <code>ip</code>, <code>nft</code>, <code>dmesg</code>, and temp files.</td></tr>"},
		why:   selectorNftBinaryWhy,
	},
	{
		file: selectorFunctionalTestsDoc,
		old:  selectorValNFT,
		lines: []string{
			"`nft-check` and `large-ruleset-check` take the kernel's table name",
			"`nft-check` prints the listing, then",
		},
		why: selectorNftCheckActionWhy,
	},
	{
		file:  "docs/guide/developer-setup.md",
		old:   selectorValTC,
		lines: []string{"`NFT_FIB_INET`; and the tc"},
		why:   selectorTCSubsystemWhy,
	},
	{
		file:  "internal/component/ike/dataplane/espform_firewall_linux.go",
		old:   selectorValNFT,
		lines: []string{"a rule another program loaded (nft, firewalld)"},
		why:   selectorNftBinaryWhy,
	},
	{
		file:  "internal/le/interoplab/bgp/prepare_sr_own_sid.go",
		old:   selectorValTC,
		lines: []string{`"MPLS (label 16200, tc 0, [S], ttl 64)"`},
		why:   selectorMPLSTrafficClassWhy,
	},
	{
		file: "internal/le/interoplab/bgp/prepare_sr_own_sid_test.go",
		old:  selectorValTC,
		lines: []string{
			"MPLS (label 16200, tc 0, [S], ttl 255)",
			"MPLS (label 30100, tc 0, [S], ttl 64)",
		},
		why: selectorMPLSTrafficClassWhy,
	},
	{
		// The word is the \t escape followed by the letter c.
		file:  "internal/le/rfc/prefilter_test.go",
		old:   selectorValTC,
		lines: []string{`"a b\tc\u0085d\u00a0e\u2003f"`},
		why:   "a Go tab escape followed by the letter c in a whitespace fixture, not a selector value",
	},
	{
		file:  "internal/plugins/iface/netlink/register_link_requirements_linux.go",
		old:   selectorValNetlink,
		lines: []string{"// Related: tunnel_linux.go -- netlink devices for each encapsulation"},
		why:   selectorNetlinkMechanismWhy,
	},
	{
		file:  "internal/test/fixture/netfilter_nft_check_fixture.go",
		old:   selectorValNFT,
		lines: []string{"// nftCheckRead runs nft or ip and answers what it printed."},
		why:   selectorNftBinaryWhy,
	},
	{
		file: "internal/test/fixture/netfilter_nft_check_fixture_test.go",
		old:  selectorValNFT,
		lines: []string{
			"judges each nft-check step of one .ci",
			"nft-check takes two arguments, got %q",
		},
		why: selectorNftCheckActionWhy,
	},
	{
		file:  "internal/test/kernelfeature/kernelfeature.go",
		old:   selectorValTC,
		lines: []string{"inet FIB expressions, and the tc"},
		why:   selectorTCSubsystemWhy,
	},
	{
		file: "plan/post-release/features/spec-sla-0-umbrella.md",
		old:  selectorValNetlink,
		lines: []string{
			"atomic netlink active-route/rule switching",
			"Netlink `RouteReplace` / `RuleAdd` / `RuleDel`",
			"netlink auto-route kinds",
			"via netlink without rewriting `ze_pr`",
			"atomic netlink switching, and end-to-end",
			"dedicated auto-table + netlink `RouteReplace`",
		},
		why: selectorNetlinkRouteWhy,
	},
	{
		file: "plan/post-release/features/spec-sla-3-policy-routing.md",
		old:  selectorValNetlink,
		lines: []string{
			"executes a single netlink `RouteReplace`",
			"netlink `int` width boundary for table IDs",
			"and netlink bounds before apply",
			"| Netlink rule and auto-route manager |",
			"without opening netlink or subscribing to EventBus",
			"- netlink `RouteReplace` in the rule",
			"| Netlink `RouteReplace`, `RuleAdd`, `RuleDel`",
			"| Netlink auto-route (`rtproto.PolicyRoute`) |",
			"prior to netlink completion drain naturally",
			"-> netlink `RouteReplace` -> forwarded",
			"-> netlink switchover -> `show policy routes`",
			"kernel netlink forwarding is proven by Linux netns tests",
			"atomic netlink switchover with zero `ze_pr`",
			"**Phase: Generalized netlink auto-routes",
			"- Immediate netlink switchover does not pin existing NATed TCP flows",
		},
		why: selectorNetlinkRouteWhy,
	},
	{
		file: "test/container/container-network-crash-leftovers.ci",
		old:  selectorValNFT,
		lines: []string{
			selectorForeignTableAddLine,
			selectorForeignChainAddLine,
			selectorForeignTableDeleteLine,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file: "test/container/container-network-daemon-stop.ci",
		old:  selectorValNFT,
		lines: []string{
			selectorForeignTableAddLine,
			selectorForeignChainAddLine,
			selectorForeignTableDeleteLine,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file: "test/container/container-network-reload-removes.ci",
		old:  selectorValNFT,
		lines: []string{
			selectorForeignTableAddLine,
			selectorForeignChainAddLine,
			selectorForeignTableDeleteLine,
		},
		why: selectorNftBinaryWhy,
	},
	{
		file:  "test/container/container-port-transit-untouched.ci",
		old:   selectorValNFT,
		lines: []string{"only a real kernel with nft fib, two external namespaces"},
		why:   "the nftables fib expression a kernel must offer, not a selector value",
	},
	{
		file: "test/firewall/tproxy-intercept-e2e.ci",
		old:  selectorValNetlink,
		lines: []string{
			"out-of-band netlink element survival",
			"lowering, and netlink helpers in isolation",
		},
		why: selectorNetlinkMechanismWhy,
	},
	{
		file: "test/firewall/tproxy-intercept-e2e.ci",
		old:  selectorValNFT,
		lines: []string{
			"out-of-band `nft add element` entries",
			"nft add element inet ze_intercept pg4_ext-bypass-v4",
			"nft add element inet ze_intercept pg6_ext-bypass-v6",
			"out-of-band via nft and verify live readback",
		},
		why: selectorNftBinaryWhy,
	},
}

// RetiredSelectorMatch is one tracked occurrence of a retired selector value.
type RetiredSelectorMatch struct {
	File        string `json:"file"`
	Line        int    `json:"line"`
	Old         string `json:"old"`
	Replacement string `json:"replacement"`
}

// retiredSelectorReport is the answer of `le doc check retired-selector-values`.
type retiredSelectorReport struct {
	Matches    []RetiredSelectorMatch `json:"matches"`
	Count      int                    `json:"count"`
	Unreadable []string               `json:"unreadable,omitempty"`
}

// Text renders every finding naming its file, line, old value and successor,
// any unreadable file, and the finding count.
func (r retiredSelectorReport) Text() string {
	var out textbuf.Buffer
	for _, match := range r.Matches {
		out.Str(match.File).Byte(':').Int(int64(match.Line)).
			Str(": retired selector value ").Str(match.Old).
			Str(" (use ").Str(match.Replacement).Str(")\n")
	}
	for _, rel := range r.Unreadable {
		out.Str("unreadable: ").Str(rel).Byte('\n')
	}
	out.Int(int64(r.Count)).Str(" tracked occurrence(s) name a retired selector value\n")
	return out.String()
}

// byteSpan is a half-open byte range [start, end) inside a file.
type byteSpan struct {
	start int
	end   int
}

// buildMechanismWordSet expands a closed O-5 word list to include each word's
// lower-case singular and plural forms.
func buildMechanismWordSet(words []string) map[string]bool {
	set := make(map[string]bool, len(words)*2)
	for _, word := range words {
		lower := strings.ToLower(word)
		set[lower] = true
		set[pluralOf(lower)] = true
	}
	return set
}

// pluralOf returns the English plural form of a lower-case mechanism word.
func pluralOf(word string) string {
	if len(word) >= 2 && strings.HasSuffix(word, "y") && !isASCIIVowel(word[len(word)-2]) {
		return word[:len(word)-1] + "ies"
	}
	if strings.HasSuffix(word, "s") {
		return word + "es"
	}
	if strings.HasSuffix(word, "x") {
		return word + "es"
	}
	return word + "s"
}

func isASCIIVowel(b byte) bool {
	switch b {
	case 'a', 'e', 'i', 'o', 'u':
		return true
	default:
		return false
	}
}

func isASCIIAlpha(b byte) bool {
	if b >= 'a' && b <= 'z' {
		return true
	}
	return b >= 'A' && b <= 'Z'
}

func isASCIIAlphaNum(b byte) bool {
	if isASCIIAlpha(b) {
		return true
	}
	return b >= '0' && b <= '9'
}

func isHorizSpace(b byte) bool {
	if b == ' ' {
		return true
	}
	return b == '\t'
}

func isDoubleOrBackQuote(b byte) bool {
	if b == '"' {
		return true
	}
	return b == '`'
}

func isSlashOrDot(b byte) bool {
	if b == '/' {
		return true
	}
	return b == '.'
}

func isSlashOrHyphen(b byte) bool {
	if b == '/' {
		return true
	}
	return b == '-'
}

func isPathTokenByte(b byte) bool {
	if isWordByte(b) {
		return true
	}
	if b == '-' {
		return true
	}
	return isSlashOrDot(b)
}

func isOptionWordByte(b byte) bool {
	if isWordByte(b) {
		return true
	}
	return b == '-'
}

// retiredSelectorFileExcluded returns the file-class exclusion predicate
// applying F-1 through F-4 in order.
func retiredSelectorFileExcluded(recordMatch func(string) bool) func(string) bool {
	return func(rel string) bool {
		// F-1: history records shared with retired.go.
		if recordMatch(rel) {
			return true
		}
		// F-2: not Ze's text.
		if retiredSelectorStandardsCopy(rel) {
			return true
		}
		for _, prefix := range &retiredSelectorNotZePrefixes {
			if strings.HasPrefix(rel, prefix) {
				return true
			}
		}
		// F-3: the sweep itself, its tests, its fixture tree, and its spec.
		if slices.Contains(retiredSelectorSweepFiles[:], rel) {
			return true
		}
		if strings.HasPrefix(rel, retiredSelectorSweepDir) {
			return true
		}
		// F-4: the AC-19 refusal proof tests.
		return slices.Contains(retiredSelectorProofFiles[:], rel)
	}
}

// sweepRetiredSelectors walks every tracked file under root outside file
// classes F-1 to F-4 and returns every whole-word occurrence of a retired
// selector value not covered by occurrence classes O-1 to O-8 or line
// exceptions.
func sweepRetiredSelectors(root string) (retiredSelectorReport, error) {
	recordMatch := newRetiredRecordMatcher()
	files, err := trackedFiles(root)
	if err != nil {
		return retiredSelectorReport{}, err
	}

	// trackedFiles sorts paths, so the published decision is read before any plan.
	var decision string
	report := retiredSelectorReport{Matches: []RetiredSelectorMatch{}}
	unreadable, err := walkTracked(root, files, retiredSelectorFileExcluded(recordMatch), func(rel string, raw []byte) error {
		if slices.Contains(raw, 0) {
			return nil
		}
		if rel == selectorCoreDesignFile {
			decision = selectorRenameDecision(string(raw))
		}
		scanRetiredSelectorFile(rel, raw, decision, &report.Matches)
		return nil
	})
	if err != nil {
		return retiredSelectorReport{}, err
	}
	for _, file := range unreadable {
		var tb textbuf.Buffer
		report.Unreadable = append(report.Unreadable, tb.Str(file.rel).Str(": ").Err(file.err).String())
	}
	report.Count = len(report.Matches)
	return report, nil
}

// runRetiredSelectorCheck is `le doc check retired-selector-values` (AC-20).
func runRetiredSelectorCheck(root string) (any, int) {
	report, err := sweepRetiredSelectors(root)
	if err != nil {
		return errorReport{Error: err.Error()}, 2
	}
	if len(report.Unreadable) != 0 {
		return report, 2
	}
	if len(report.Matches) != 0 {
		return report, 1
	}
	return report, 0
}

// scanRetiredSelectorFile scans one tracked non-binary file and appends every
// uncovered retired selector occurrence to matches.
func scanRetiredSelectorFile(rel string, raw []byte, decision string, matches *[]RetiredSelectorMatch) {
	isGo := strings.HasSuffix(rel, ".go")
	var textSpans []byteSpan
	if isGo {
		textSpans = goTextSpans(rel, raw)
	}
	spanCursor := 0
	ownsRows := retiredOwnsRows(rel)
	inOwnedRows := false

	text := string(raw)
	bindings := selectorDecisionBindings(rel, text, decision)
	lineNo := 0
	for lineStart := 0; lineStart <= len(text); {
		end := strings.IndexByte(text[lineStart:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += lineStart
		}
		lineNo++
		line := text[lineStart:end]
		nextStart := end + 1

		if ownsRows {
			inOwnedRows = retiredOwnedRowsAfter(inOwnedRows, line)
			if inOwnedRows {
				lineStart = nextStart
				continue
			}
		}

		for pos := 0; pos < len(line); {
			if !isWordByte(line[pos]) {
				pos++
				continue
			}
			wordStart := pos
			for pos < len(line) && isWordByte(line[pos]) {
				pos++
			}
			old, matched := matchRetiredSelectorValue(line[wordStart:pos])
			if !matched {
				continue
			}
			// O-1: Go code outside comments and string/rune literals.
			if isGo {
				absStart := lineStart + wordStart
				absEnd := lineStart + pos
				if !offsetInTextSpans(textSpans, &spanCursor, absStart, absEnd) {
					continue
				}
			}
			if coveredByOccurrenceClass(rel, old, line, wordStart, pos) {
				continue
			}
			if binding, ok := bindings[lineNo]; ok && binding.start <= wordStart && pos <= binding.end && slices.Contains(selectorDecisionCopies.values, old) {
				continue
			}
			if retiredSelectorExempt(rel, old, line, wordStart, pos) {
				continue
			}
			*matches = append(*matches, RetiredSelectorMatch{
				File:        rel,
				Line:        lineNo,
				Old:         old,
				Replacement: retiredSelectorReplacement,
			})
		}
		lineStart = nextStart
	}
}

// selectorRenameDecision finds the N-1 decision in its published decision
// table. Several decisions have that source commit; the source line already
// declared above identifies this one. A missing source grants no exception.
func selectorRenameDecision(page string) string {
	prefix := strings.TrimPrefix(selectorN1DecisionLineCoreDesign, "| ")
	for _, row := range docconsistency.ParseDecisions(page).Rows {
		if row.Source == "1f82b2727d" && strings.HasPrefix(row.Decision, prefix) {
			return row.Decision
		}
	}
	return ""
}

// selectorDecisionBindings returns just the source bytes of the binding
// cell, indexed by line. A command in an adjacent cell or a fenced example
// remains a separate occurrence even when it repeats words from the decision.
func selectorDecisionBindings(rel, text, decision string) map[int]byteSpan {
	if decision == "" {
		return nil
	}
	if !selectorDecisionCopies.files[rel] {
		return nil
	}
	section, found := readrecord.Find(readrecord.Sections(text), "Design documents")
	// refuse-by-default: guards scanRetiredSelectorFile -- an absent section grants no binding-cell exception, so the sweep checks every occurrence.
	if !found {
		return nil
	}
	if section.Level != 2 {
		return nil
	}

	spans := make(map[int]byteSpan)
	lines := strings.Split(section.Text, "\n")
	var fence string
	inTable := false
	for offset := 0; offset < len(lines); offset++ {
		line := lines[offset]
		content := strings.TrimLeft(line, " ")
		if len(line)-len(content) > 3 {
			inTable = false
			continue
		}
		marker := ""
		if strings.HasPrefix(content, "```") || strings.HasPrefix(content, "~~~") {
			marker = content[:len(content)-len(strings.TrimLeft(content, content[:1]))]
		}
		if fence != "" {
			if strings.HasPrefix(marker, fence) && strings.TrimSpace(content[len(marker):]) == "" {
				fence = ""
			}
			continue
		}
		if marker != "" {
			fence = marker
			inTable = false
			continue
		}
		cells := selectorTableCells(line)
		if len(cells) == 0 {
			inTable = false
			continue
		}
		if slices.EqualFunc(cells, selectorDecisionColumns[:], func(cell readrecord.TableCell, column string) bool {
			return cell.Text == column
		}) {
			inTable = offset+1 < len(lines) && selectorDecisionSeparator(selectorTableCells(lines[offset+1]))
			if inTable {
				offset++
			}
			continue
		}
		if !inTable {
			continue
		}
		if len(cells) != len(selectorDecisionColumns) {
			continue
		}
		if cells[1].Text != "Design decisions" {
			continue
		}
		if cells[0].Text != selectorCoreDesignFile && cells[0].Text != "`"+selectorCoreDesignFile+"`" {
			continue
		}
		if cells[4].Text != "agrees" && cells[4].Text != "departs" {
			continue
		}
		cell := cells[3]
		if cell.Text != decision && cell.Text != "\""+decision+"\"" {
			continue
		}
		spans[section.Start+offset] = byteSpan{start: cell.Start, end: cell.Start + len(cell.Text)}
	}
	return spans
}

var selectorDecisionColumns = [...]string{
	"Document", "Section", "Derived from", "Binding statement", "Verdict", "How this design stands against it",
}

// selectorTableCells admits only ordinary Markdown table indentation for a selector exception.
func selectorTableCells(line string) []readrecord.TableCell {
	content := strings.TrimLeft(line, " ")
	if len(line)-len(content) > 3 {
		return nil
	}
	if !strings.HasPrefix(content, "|") {
		return nil
	}
	return readrecord.TableCells(line)
}

func selectorDecisionSeparator(cells []readrecord.TableCell) bool {
	if len(cells) != len(selectorDecisionColumns) {
		return false
	}
	for _, cell := range cells {
		dashes := strings.TrimSuffix(strings.TrimPrefix(cell.Text, ":"), ":")
		if dashes == "" {
			return false
		}
		if strings.Trim(dashes, "-") != "" {
			return false
		}
	}
	return true
}

// matchRetiredSelectorValue reports whether word folds to one of the declared
// retired selector values, returning its canonical lower-case spelling.
func matchRetiredSelectorValue(word string) (string, bool) {
	for _, value := range retiredSelectorValues {
		if len(word) == len(value) && strings.EqualFold(word, value) {
			return value, true
		}
	}
	return "", false
}

// goTextSpans returns sorted half-open byte ranges of every comment, string
// literal and rune literal in a Go file, as go/scanner tokenizes it.
func goTextSpans(rel string, raw []byte) []byteSpan {
	fset := token.NewFileSet()
	file := fset.AddFile(rel, fset.Base(), len(raw))
	var s scanner.Scanner
	s.Init(file, raw, nil, scanner.ScanComments)
	var spans []byteSpan
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		// Only comments, string literals and rune literals carry non-code text for O-1.
		//exhaustive:ignore
		switch tok {
		case token.COMMENT, token.STRING, token.CHAR:
			offset := file.Offset(pos)
			spans = append(spans, byteSpan{
				start: offset,
				end:   goTokenEnd(raw, offset, tok, lit),
			})
		}
	}
	return spans
}

// goTokenEnd computes the raw byte end offset of a comment, string, or rune
// token, avoiding CR-stripping drift on raw strings or comments.
func goTokenEnd(raw []byte, offset int, tok token.Token, lit string) int {
	// Only line comments, block comments and raw strings need raw-byte scanning.
	//exhaustive:ignore
	switch tok {
	case token.COMMENT:
		if offset+1 < len(raw) && raw[offset+1] == '/' {
			if nl := bytes.IndexByte(raw[offset:], '\n'); nl >= 0 {
				return offset + nl
			}
			return len(raw)
		}
		if offset+1 < len(raw) && raw[offset+1] == '*' {
			if closeIdx := bytes.Index(raw[offset+2:], []byte("*/")); closeIdx >= 0 {
				return offset + 2 + closeIdx + 2
			}
			return len(raw)
		}
	case token.STRING:
		if offset < len(raw) && raw[offset] == '`' {
			if closeIdx := bytes.IndexByte(raw[offset+1:], '`'); closeIdx >= 0 {
				return offset + 1 + closeIdx + 1
			}
			return len(raw)
		}
	}
	return min(offset+len(lit), len(raw))
}

// offsetInTextSpans reports whether [start, end) lies inside any sorted span,
// advancing cursor monotonically across the file.
func offsetInTextSpans(spans []byteSpan, cursor *int, start, end int) bool {
	for *cursor < len(spans) && spans[*cursor].end <= start {
		*cursor++
	}
	if *cursor >= len(spans) {
		return false
	}
	span := spans[*cursor]
	return span.start <= start && end <= span.end
}

// coveredByOccurrenceClass evaluates occurrence classes O-2 through O-7 in the
// order declared by AC-20, then O-8.
func coveredByOccurrenceClass(rel, old, line string, start, end int) bool {
	// O-2: joined name.
	if coveredByJoinedName(line, start, end) {
		return true
	}
	// O-3: all capitals.
	if coveredByAllCaps(line, start, end) {
		return true
	}
	// O-4: traffic YANG module prefix.
	if coveredByYANGPrefix(rel, line, start, end) {
		return true
	}
	// O-5: kernel mechanism by next word.
	if coveredByNextMechanismWord(old, line, end) {
		return true
	}
	// O-6: netlink after a mechanism word.
	if coveredByNetlinkPrefix(old, line, start, end) {
		return true
	}
	// O-7: a program's argument vector.
	if coveredByProgramArgv(line, start, end) {
		return true
	}
	// O-8: the monitor system netlink command name.
	return coveredByMonitorCommand(old, line, start)
}

// retiredSelectorMonitorCommand is what precedes netlink in the live command
// name `monitor system netlink`.
const retiredSelectorMonitorCommand = "monitor system "

// coveredByMonitorCommand implements O-8: lowercase netlink directly preceded
// by "monitor system " opening at a word boundary. The command streams the
// kernel's own netlink events, so its name is live and cannot be respelled.
func coveredByMonitorCommand(old, line string, start int) bool {
	if old != selectorValNetlink {
		return false
	}
	if !strings.HasPrefix(line[start:], selectorValNetlink) {
		return false
	}
	if !strings.HasSuffix(line[:start], retiredSelectorMonitorCommand) {
		return false
	}
	opening := start - len(retiredSelectorMonitorCommand)
	return opening == 0 || !isWordByte(line[opening-1])
}

// isSelectorPartner reports whether word is vpp, kernel, or any retired
// selector value, folded to lower case.
func isSelectorPartner(word string) bool {
	if strings.EqualFold(word, "vpp") {
		return true
	}
	if strings.EqualFold(word, retiredSelectorReplacement) {
		return true
	}
	_, retired := matchRetiredSelectorValue(word)
	return retired
}

// hasRefusedJoinPartner reports whether line[start:end] is joined on either
// side by '/' or '-' to a selector partner (vpp, kernel, or a retired value).
func hasRefusedJoinPartner(line string, start, end int) bool {
	if start >= 2 && isSlashOrHyphen(line[start-1]) && isWordByte(line[start-2]) {
		pStart := start - 2
		for pStart > 0 && isWordByte(line[pStart-1]) {
			pStart--
		}
		if isSelectorPartner(line[pStart : start-1]) {
			return true
		}
	}
	if end+1 < len(line) && isSlashOrHyphen(line[end]) && isWordByte(line[end+1]) {
		pEnd := end + 1
		for pEnd < len(line) && isWordByte(line[pEnd]) {
			pEnd++
		}
		if isSelectorPartner(line[end+1 : pEnd]) {
			return true
		}
	}
	return false
}

// coveredByJoinedName implements O-2: joined to [A-Za-z0-9_] by '/' or '.' on
// either side, or by '-' inside a file or path token (holding '/' or '.'
// followed by an ASCII letter), unless joined by '/' or '-' to a selector
// partner.
func coveredByJoinedName(line string, start, end int) bool {
	if hasRefusedJoinPartner(line, start, end) {
		return false
	}
	if start >= 2 && isSlashOrDot(line[start-1]) && isWordByte(line[start-2]) {
		return true
	}
	if end+1 < len(line) && isSlashOrDot(line[end]) && isWordByte(line[end+1]) {
		return true
	}
	leftHyphen := start >= 2 && line[start-1] == '-' && isWordByte(line[start-2])
	rightHyphen := end+1 < len(line) && line[end] == '-' && isWordByte(line[end+1])
	if !leftHyphen && !rightHyphen {
		return false
	}
	tStart := start
	for tStart > 0 && isPathTokenByte(line[tStart-1]) {
		tStart--
	}
	tEnd := end
	for tEnd < len(line) && isPathTokenByte(line[tEnd]) {
		tEnd++
	}
	return isPathOrFileToken(line[tStart:tEnd])
}

// isPathOrFileToken reports whether token contains '/' or '.' followed by an
// ASCII letter.
func isPathOrFileToken(token string) bool {
	if strings.ContainsRune(token, '/') {
		return true
	}
	for i := 0; i+1 < len(token); i++ {
		if token[i] == '.' && isASCIIAlpha(token[i+1]) {
			return true
		}
	}
	return false
}

// coveredByAllCaps implements O-3: all ASCII uppercase letters, except when
// followed by backend/backends (any case) or joined by '/' or '-' to a partner
// O-2 refuses.
func coveredByAllCaps(line string, start, end int) bool {
	for i := start; i < end; i++ {
		if line[i] < 'A' {
			return false
		}
		if line[i] > 'Z' {
			return false
		}
	}
	if hasRefusedJoinPartner(line, start, end) {
		return false
	}
	pos := end
	for pos < len(line) && isAllCapsGapByte(line[pos]) {
		pos++
	}
	if pos >= len(line) {
		return true
	}
	if !isWordByte(line[pos]) {
		return true
	}
	wEnd := pos
	for wEnd < len(line) && isWordByte(line[wEnd]) {
		wEnd++
	}
	next := line[pos:wEnd]
	if strings.EqualFold(next, "backend") {
		return false
	}
	if strings.EqualFold(next, "backends") {
		return false
	}
	return true
}

func isAllCapsGapByte(b byte) bool {
	if isHorizSpace(b) {
		return true
	}
	if isDoubleOrBackQuote(b) {
		return true
	}
	return b == '\''
}

// coveredByYANGPrefix implements O-4: lowercase tc directly followed by ':'
// and an ASCII letter in any file, or `prefix tc;` after line start, '{', or
// ';' in a .yang file.
func coveredByYANGPrefix(rel, line string, start, end int) bool {
	if line[start:end] != selectorValTC {
		return false
	}
	if end+1 < len(line) && line[end] == ':' && isASCIIAlpha(line[end+1]) {
		return true
	}
	if !strings.HasSuffix(rel, ".yang") {
		return false
	}
	if end >= len(line) {
		return false
	}
	if line[end] != ';' {
		return false
	}
	pEnd := start
	for pEnd > 0 && isHorizSpace(line[pEnd-1]) {
		pEnd--
	}
	if pEnd == start {
		return false
	}
	const prefixKeyword = "prefix"
	if pEnd < len(prefixKeyword) {
		return false
	}
	if line[pEnd-len(prefixKeyword):pEnd] != prefixKeyword {
		return false
	}
	before := pEnd - len(prefixKeyword)
	for before > 0 && isHorizSpace(line[before-1]) {
		before--
	}
	if before == 0 {
		return true
	}
	if line[before-1] == '{' {
		return true
	}
	return line[before-1] == ';'
}

// coveredByNextMechanismWord implements O-5: followed by one space and a
// singular/plural word of the closed list for old, or an option word starting
// with '-' for nft and tc.
func coveredByNextMechanismWord(old, line string, end int) bool {
	if end+1 >= len(line) {
		return false
	}
	if line[end] != ' ' {
		return false
	}
	wStart := end + 1
	if line[wStart] == '-' {
		wEnd := wStart
		for wEnd < len(line) && isOptionWordByte(line[wEnd]) {
			wEnd++
		}
		return matchesMechanismWord(old, line[wStart:wEnd])
	}
	if !isASCIIAlphaNum(line[wStart]) {
		return false
	}
	wEnd := wStart
	for wEnd < len(line) {
		if isWordByte(line[wEnd]) {
			wEnd++
			continue
		}
		if line[wEnd] == '-' && wEnd+1 < len(line) && isASCIIAlphaNum(line[wEnd+1]) {
			wEnd++
			continue
		}
		break
	}
	return matchesMechanismWord(old, line[wStart:wEnd])
}

// matchesMechanismWord reports whether candidate is in O-5's closed list
// (singular or plural) for old, or is a CLI option word for nft/tc.
func matchesMechanismWord(old, candidate string) bool {
	if candidate == "" {
		return false
	}
	if candidate[0] == '-' {
		if old == selectorValNetlink {
			return false
		}
		trimmed := strings.TrimLeft(candidate, "-")
		if trimmed == "" {
			return false
		}
		return isASCIIAlphaNum(trimmed[0])
	}
	words := mechanismWordsByValue[old]
	return words[strings.ToLower(candidate)]
}

// coveredByNetlinkPrefix implements O-6: netlink (any case) preceded by one
// mechanism prefix word and one space, except when followed by '/', a plane
// conjunction ("or/and vpp/kernel"), or when either of the next two words
// (punctuation skipped) starts with backend, plane, or default.
func coveredByNetlinkPrefix(old, line string, start, end int) bool {
	if old != selectorValNetlink {
		return false
	}
	if start < 2 {
		return false
	}
	if line[start-1] != ' ' {
		return false
	}
	if !isWordByte(line[start-2]) {
		return false
	}
	pStart := start - 2
	for pStart > 0 && isWordByte(line[pStart-1]) {
		pStart--
	}
	if !retiredSelectorNetlinkPrefixes[strings.ToLower(line[pStart:start-1])] {
		return false
	}
	if end < len(line) && line[end] == '/' {
		return false
	}
	if followedByPlaneConjunction(line, end) {
		return false
	}
	if nextTwoWordsNameSelector(line, end) {
		return false
	}
	return true
}

// followedByPlaneConjunction reports whether line[end:] starts with space +
// ("or" | "and") + space + optional quote/backtick + ("vpp" | "kernel").
func followedByPlaneConjunction(line string, end int) bool {
	if end+1 >= len(line) {
		return false
	}
	if line[end] != ' ' {
		return false
	}
	pos := end + 1
	w1Start := pos
	for pos < len(line) && isWordByte(line[pos]) {
		pos++
	}
	w1 := line[w1Start:pos]
	if !strings.EqualFold(w1, "or") && !strings.EqualFold(w1, "and") {
		return false
	}
	if pos+1 >= len(line) {
		return false
	}
	if line[pos] != ' ' {
		return false
	}
	pos++
	if isDoubleOrBackQuote(line[pos]) {
		pos++
	}
	w2Start := pos
	for pos < len(line) && isWordByte(line[pos]) {
		pos++
	}
	w2 := line[w2Start:pos]
	if strings.EqualFold(w2, "vpp") {
		return true
	}
	return strings.EqualFold(w2, retiredSelectorReplacement)
}

// nextTwoWordsNameSelector reports whether either of the next two word tokens
// after end (skipping non-word punctuation) starts with backend, plane, or
// default in any case.
func nextTwoWordsNameSelector(line string, end int) bool {
	pos := end
	for range 2 {
		for pos < len(line) && !isWordByte(line[pos]) {
			pos++
		}
		if pos >= len(line) {
			return false
		}
		wStart := pos
		for pos < len(line) && isWordByte(line[pos]) {
			pos++
		}
		word := strings.ToLower(line[wStart:pos])
		if strings.HasPrefix(word, "backend") {
			return true
		}
		if strings.HasPrefix(word, "plane") {
			return true
		}
		if strings.HasPrefix(word, "default") {
			return true
		}
	}
	return false
}

// coveredByProgramArgv implements O-7: an exact double- or back-quoted "nft" or
// "tc" literal followed by a comma and a quoted literal matching O-5's list for
// that program.
func coveredByProgramArgv(line string, start, end int) bool {
	word := line[start:end]
	if word != selectorValNFT && word != selectorValTC {
		return false
	}
	if start < 1 {
		return false
	}
	if end >= len(line) {
		return false
	}
	quote := line[start-1]
	if !isDoubleOrBackQuote(quote) {
		return false
	}
	if line[end] != quote {
		return false
	}
	pos := end + 1
	for pos < len(line) && isHorizSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) {
		return false
	}
	if line[pos] != ',' {
		return false
	}
	pos++
	for pos < len(line) && isHorizSpace(line[pos]) {
		pos++
	}
	if pos >= len(line) {
		return false
	}
	argQuote := line[pos]
	if !isDoubleOrBackQuote(argQuote) {
		return false
	}
	pos++
	argStart := pos
	for pos < len(line) && line[pos] != argQuote {
		pos++
	}
	if pos >= len(line) {
		return false
	}
	return matchesMechanismWord(word, line[argStart:pos])
}

// retiredSelectorExempt reports whether a declared line exception covers old on
// line of rel.
func retiredSelectorExempt(rel, old, line string, start, end int) bool {
	for _, literal := range &retiredSelectorLiterals {
		if literal.file != rel {
			continue
		}
		if literal.old != old {
			continue
		}
		for _, text := range literal.lines {
			// A fragment covering [start, end) begins between end-len(text) and start.
			first := max(0, end-len(text))
			offset := strings.Index(line[first:], text)
			if offset >= 0 && first+offset <= start {
				return true
			}
		}
	}
	for _, exception := range &retiredSelectorExceptions {
		if exception.file != rel {
			continue
		}
		if exception.old != old {
			continue
		}
		for _, text := range exception.lines {
			if strings.Contains(line, text) {
				return true
			}
		}
	}
	return false
}
