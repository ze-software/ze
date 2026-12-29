// Design: docs/architecture/testing/ci-format.md -- what a functional suite is
// Detail: budget.go -- the wall-clock cap each suite runs under
//
// suites.go defines which suites exist, what they run, why they are separate, and which suites gate.
//
// Each suite has one name. Gating supplies the run list and progress denominator.
// The .ci verify tiers are also derived from Gating.
// Suites supplies each command, while each gate and the gating run read the same record.
// The Makefile stored these facts in three lists that drifted.
// For example, `ipsec` increased the denominator and assigned a tier but ran no recipe.

package testfunctional

import (
	"errors"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Area is the word this command is typed as, and the prefix leaction removes
// from each gate name to derive its verb.
const Area = "test functional"

// LE is the name the le personality carries in the isolated set. Every suite
// runs as `le test <suite>` from that file, so a run tests the harness of the
// tree under test and never the host bin/le. A suite's command opens with the
// name, and commandLine swaps in the binary this run built.
const LE = "le"

// leTestWord is the namespace every harness command sits under.
const leTestWord = "test"

// BinaryNeed identifies the optional secondary binaries a functional suite
// executes beyond the default ze and le pair.
type BinaryNeed uint16

const (
	// needStripped includes ze-stripped (ze_core ze_ssh).
	needStripped BinaryNeed = 1 << iota
	// needStrippedFlow includes ze-stripped-flow (flow features, no ze_bgp).
	needStrippedFlow
	// needUpgrade includes ze-upgrade (DUT tags with release stamp).
	needUpgrade
	// needFakeFilter includes ze-fakefilter (SDK-only test plugin).
	needFakeFilter
	// needContainerProbe includes ze-containerprobe (container store fixture).
	needContainerProbe
	// needNoDaemon marks a suite (such as runner) that runs without ze.
	needNoDaemon
)

// Suite defines what one functional suite runs and why it is separate.
//
// Args is the harness command line after `le test`.
// Scaled selects derived concurrency. A suite with -p in Args has fixed concurrency.
// A suite with neither setting uses the runner's default.
type Suite struct {
	Name    string
	Args    []string
	Summary string
	Why     string
	Scaled  bool
	// Warm compiles packages that this suite's .ci commands build inside
	// their own deadlines before the suite starts.
	Warm bool
	// NativeReport says this suite produces its own structured verdict rather
	// than runner.Display.Summary (for example `le test smoke run`).
	NativeReport bool
	// AllowAllSkipped names the host condition under which skipping every test
	// in this suite is legitimate (for example unprivileged or non-Linux hosts).
	AllowAllSkipped string
	// Binaries declares which optional secondary binaries (or needNoDaemon)
	// this suite's tests execute.
	Binaries BinaryNeed
}

// Rerun is the command a failure report tells the reader to type.
func (s Suite) Rerun() string {
	var tb textbuf.Buffer
	return tb.Str("./le test functional ").Str(s.Name).String()
}

// SelectCommand is the command that runs chosen tests of this suite: the
// harness line up to its `--all`, which a selector (`--pattern TEXT`,
// `--start ID` or positional ids) takes the place of. A suite action runs the
// whole suite, so this is the line a reader who wants some of it types.
func (s Suite) SelectCommand() string {
	var tb textbuf.Buffer
	tb.Str("./le ").Str(leTestWord)
	for _, arg := range s.Args {
		if arg == allTests {
			break
		}
		tb.Byte(' ').Str(arg)
	}
	return tb.String()
}

// Command is the suite's own command: the bare binary name and its arguments.
//
// The name rather than a path, because the path depends on which isolated set
// this run built. commandLine substitutes it.
func (s Suite) Command() []string {
	argv := make([]string, 0, len(s.Args)+4)
	argv = append(argv, LE, leTestWord)
	argv = append(argv, s.Args...)
	if s.Scaled {
		argv = append(argv, "-p", Parallel(s.Name))
	}
	return argv
}

// The suite names, one constant each.
//
// Constants make the run list and suite table use the same names.
// A typo then becomes a compile error instead of an unresolved name.
// This catches the `ipsec` failure before GatingSuites does.
// enumeration: exempt (these are functional test suite names, not plugin names; the list being hand-written is its own defect, recorded in plan/journal/plugin-list-hardcoded.md)
const (
	suiteEncode    = "encode"
	suitePlugin    = "plugin"
	suiteParse     = "parse"
	suiteDecode    = "decode"
	suiteReload    = "reload"
	suiteUi        = "ui"
	suiteEditor    = "editor"
	suiteManaged   = "managed"
	suiteL2tp      = "l2tp"
	suiteFirewall  = "firewall"
	suitePolicy    = "policy"
	suiteIpsec     = "ipsec"
	suiteLdp       = "ldp"
	suiteRsvpte    = "rsvpte"
	suiteIsis      = "isis"
	suiteOspf      = "ospf"
	suiteOspfv3    = "ospfv3"
	suiteWeb       = "web"
	suiteInstall   = "installer"
	suiteAppliance = "appliance"
	// gosec reads "l2tp-wire" as a credential because the name ends in a word
	// its heuristic watches for. It is a suite name.
	suiteL2tpWire   = "l2tp-wire" //nolint:gosec // a suite name, not a secret
	suiteIsisWire   = "isis-wire"
	suiteOspfWire   = "ospf-wire"
	suiteRunner     = "runner"
	suiteStatic     = "static"
	suiteTraffic    = "traffic"
	suiteFlowExport = "flow-export"
	suiteVpp        = "vpp"
	suitePppoe      = "pppoe"
	suiteVrrp       = "vrrp"
	suiteBfd        = "bfd"
	suiteDhcp       = "dhcp"
	suiteContainer  = "container"
	suiteSmoke      = "smoke"
)

// allTests is the le test flag that selects every .ci of a suite, and bgpVerb
// is the le test subcommand the four BGP suites run under.
const (
	allTests = "--all"
	bgpVerb  = "bgp"
	// wireVerb is the le test subcommand the wire-level suites run under.
	wireVerb = "wire"
)

// AllTests is the selector a caller replaces to run ONE test of a suite.
//
// Exported for internal/le/rfc, which runs a single tagged .ci to observe the
// red one discrimination record rests on: a suite-wide run cannot attribute a
// failure to one carrier.
const AllTests = allTests

// Gating is the run list, in the order the gating run runs them.
//
// It is also the progress denominator and the population from which every
// .ci's verify tier is derived (internal/le/rfc/actions.go,
// functional_suites). A suite missing from here runs only when it is named.
var Gating = []string{
	suiteEncode,
	suitePlugin,
	suiteParse,
	suiteDecode,
	suiteReload,
	suiteUi,
	suiteEditor,
	suiteManaged,
	suiteL2tp,
	suiteFirewall,
	suitePolicy,
	suiteIpsec,
	suiteLdp,
	suiteRsvpte,
	suiteIsis,
	suiteOspf,
	suiteOspfv3,
	suiteWeb,
	suiteInstall,
	suiteAppliance,
	suiteL2tpWire,
	suiteIsisWire,
	suiteOspfWire,
	suiteRunner,
	suiteBfd,
	suiteDhcp,
	suiteVrrp,
	suiteSmoke,
}

// Suites defines what each name runs. Gating decides which of them gate, and
// this table is ordered to agree with it: the gating suites first, then the
// suites that need platform tooling or a fixture ze-precommit-verify does not
// provide. Those supply release evidence, not merge gates, so their .ci files
// have no verify tier.
// enumeration: exempt (these are functional test suite names, not plugin names; the list being hand-written is its own defect, recorded in plan/journal/plugin-list-hardcoded.md)
var Suites = []Suite{
	{
		Name: suiteEncode, Args: []string{bgpVerb, "encode", allTests}, Scaled: true,
		Summary: "run the BGP wire-encoding suite",
		Why:     "BGP wire encoding; one of the two suites whose concurrency was measured",
	},
	{
		Name: suitePlugin, Args: []string{bgpVerb, "plugin", allTests}, Scaled: true,
		Binaries: needFakeFilter | needContainerProbe,
		Summary:  "run the plugin behavior suite",
		Why:      "plugin behavior: 663 .ci files, and the one suite with a budget of its own",
	},
	{Name: suiteParse, Args: []string{bgpVerb, "parse", allTests}, Summary: "run the config-parsing suite", Why: "config parsing"},
	{Name: suiteDecode, Args: []string{bgpVerb, "decode", allTests}, Summary: "run the wire-decoding suite", Why: "wire decoding"},
	{
		Name: suiteReload, Args: []string{bgpVerb, "reload", allTests, "-p", "1"},
		Binaries: needContainerProbe,
		Summary:  "run the config-reload suite, serially",
		Why:      "config reload; serial, because it shares the kernel routing table with managed",
	},
	{
		Name: suiteUi, Args: []string{"ui", allTests, "-p", "8"},
		Binaries: needStripped | needStrippedFlow | needUpgrade,
		Summary:  "run the CLI and completion suite",
		Why:      "CLI and completion, bounded because native le fixtures compile Go tools during their deadlines",
	},
	{Name: suiteEditor, Args: []string{"editor", allTests}, Summary: "run the TUI editor suite (.et files)", Why: "the TUI editor (.et files)"},
	{
		Name: suiteManaged, Args: []string{"managed", allTests, "-p", "1"},
		Summary: "run the managed-config suite, serially",
		Why:     "managed config; serial, because it shares the kernel routing table with reload",
	},
	{Name: suiteL2tp, Args: []string{"l2tp", allTests}, Summary: "run the L2TP suite", Why: "L2TP"},
	{Name: suiteFirewall, Args: []string{"firewall", allTests}, Summary: "run the firewall suite", Why: "firewall"},
	{
		Name: suitePolicy, Args: []string{"policy", allTests},
		AllowAllSkipped: "policy-routing fixtures require Linux/root (option=needs-linux)",
		Summary:         "run the policy-routing suite", Why: "policy routing",
	},
	{
		Name: suiteIpsec, Args: []string{"ipsec", allTests},
		Summary: "run the IPsec and IKEv2 suite",
		Why: "IPsec/IKEv2 (test/ipsec/*.ci). It was declared gating and dispatched by" +
			" nothing, so it counted toward the progress denominator, never ran, and" +
			" still earned every tag in test/ipsec/ a merge-gate tier",
	},
	{Name: suiteLdp, Args: []string{"ldp", allTests}, Summary: "run the LDP suite", Why: "LDP"},
	{
		Name: suiteRsvpte, Args: []string{"rsvpte", allTests},
		AllowAllSkipped: "RSVP-TE fixtures require Linux/root (option=needs-linux)",
		Summary:         "run the RSVP-TE suite", Why: "RSVP-TE",
	},
	{Name: suiteIsis, Args: []string{"isis", allTests}, Summary: "run the IS-IS config and doctor suite", Why: "IS-IS config and doctor"},
	{Name: suiteOspf, Args: []string{"ospf", allTests}, Warm: true, Summary: "run the OSPF config and doctor suite", Why: "OSPF config and doctor"},
	{Name: suiteOspfv3, Args: []string{"ospfv3", allTests}, Warm: true, Summary: "run the OSPFv3 config and doctor suite", Why: "OSPFv3 config and doctor"},
	{
		Name: suiteWeb, Args: []string{"web", allTests},
		Summary: "run the web UI suite",
		Why:     "the web UI; the only suite that starts the chaos dashboard (option=server:kind=chaos)",
	},
	{Name: suiteInstall, Args: []string{"install", allTests}, Summary: "run the installer, PXE and kernel config suite", Why: "installer, PXE, kernel config"},
	{
		Name: suiteAppliance, Args: []string{"appliance", allTests},
		Binaries: needContainerProbe,
		Summary:  "run the appliance CLI suite",
		Why:      "the appliance CLI: build, iso, list, serial-login",
	},
	{Name: suiteL2tpWire, Args: []string{wireVerb, "l2tp", allTests}, Summary: "run the L2TP wire-level suite", Why: "L2TP wire level"},
	{Name: suiteIsisWire, Args: []string{wireVerb, "isis", allTests}, Summary: "run the IS-IS wire-level decode suite", Why: "IS-IS wire-level decode"},
	{Name: suiteOspfWire, Args: []string{wireVerb, "ospf", allTests}, Summary: "run the OSPFv2 wire-level decode suite", Why: "OSPFv2 wire-level decode"},
	{
		Name: suiteRunner, Args: []string{"runner", allTests},
		Summary: "run the test-runner primitives suite",
		Why: "the test-runner primitives (test/runner/*.ci). Host-safe: it spawns sh, tail," +
			" and isolated ze processes with no privileged tooling, which is why it stays in the gating run",
	},
	{
		Name: suiteBfd, Args: []string{"bfd", allTests},
		Summary: "run the BFD suite",
		Why: "BFD (test/bfd/*.ci). Its own suite because RFC 5880, 5881 and 5883 own 98" +
			" gated MUSTs whose only evidence was a Go unit test: a .ci needs a suite the" +
			" run list names before it earns a verify tier at all (internal/le/rfc/carriers.go)",
	},
	{
		Name: suiteDhcp, Args: []string{"dhcp", allTests},
		Summary: "run the DHCP server suite",
		Why: "the DHCP server (test/dhcp/*.ci). Its own suite for BFD's reason: RFC 2131" +
			" and RFC 2132 own 28 gated MUSTs and test/parse only reaches the config surface",
	},
	{
		Name: suiteVrrp, Args: []string{"vrrp", allTests},
		Summary: "run the VRRP config, show and doctor suite",
		Why: "VRRP config, show and doctor. The tests that boot a daemon carry" +
			" option=needs-linux and skip off Linux; the config, show and doctor tests run" +
			" on every host, so the suite gates rather than supplying release evidence only",
	},
	{
		Name: suiteSmoke, Args: []string{"smoke", "run"}, NativeReport: true,
		Summary: "run the plugin smoke suite",
		Why: "plugin smoke runs (le test smoke run); selects plugins reached by the change" +
			" set via dependency closure and fails on crashes, races, startup refusals," +
			" or unclean stops",
	},
	{
		Name: suiteStatic, Args: []string{"static", allTests},
		Summary: "run the static-route suite on Linux",
		Why:     "static routes; needs the Linux daemon (release evidence only)",
	},
	{
		Name: suiteTraffic, Args: []string{"traffic", allTests},
		Summary: "run the traffic-control suite on Linux",
		Why:     "traffic control; needs the Linux daemon (release evidence only)",
	},
	{
		Name: suiteFlowExport, Args: []string{"flow-export", allTests},
		Summary: "run the sFlow, NetFlow and IPFIX export suite",
		Why: "sFlow v5, NetFlow v9 and IPFIX export; needs the Linux daemon and, for" +
			" packet sampling, CAP_NET_ADMIN plus kernel psample (release evidence only)",
	},
	{
		Name: suiteVpp, Args: []string{"vpp", allTests},
		Summary: "run the VPP stub suite",
		Why: "the VPP stub; it carries no -p because its serial default lives in the" +
			" command itself (evidence for the release that ships VPP, after the first release)",
	},
	{
		Name: suitePppoe, Args: []string{"pppoe", allTests},
		Summary: "run the PPPoE access-concentrator suite",
		Why: "PPPoE; discovery and data-plane scenarios need network namespaces and" +
			" ze's runtime kernel (release evidence only)",
	},
	{
		Name: suiteContainer, Args: []string{"container", allTests},
		Binaries: needContainerProbe,
		Summary:  "run the container suite as root on Linux",
		Why: "containers ze runs itself; a test that starts one needs root, control" +
			" groups and ze's runtime kernel, so the suite runs in the QEMU guest" +
			" (release evidence only)",
	},
}

// SuiteNamed answers the suite called name.
func SuiteNamed(name string) (Suite, bool) {
	for _, suite := range Suites {
		if name == suite.Name {
			return suite, true
		}
	}
	return Suite{}, false
}

// ErrNoSuchSuite says the gating list names something this area does not hold.
var ErrNoSuchSuite = errors.New("functional: the gating run names a suite this area does not declare")

// GatingSuites resolves the run list against the suite table.
//
// GatingSuites refuses a name that has no suite.
// This refusal is the purpose of the function.
// run_gating (internal/le/test/functional/actions.go) instead removes an unresolved name.
// A typo CAN therefore remove a suite from both the run and the denominator.
func GatingSuites(gating []string, suites []Suite) ([]Suite, error) {
	chosen := make([]Suite, 0, len(gating))
	for _, name := range gating {
		found := false
		for _, suite := range suites {
			if suite.Name == name {
				chosen = append(chosen, suite)
				found = true
				break
			}
		}
		if !found {
			var tb textbuf.Buffer
			return nil, errors.New(tb.Err(ErrNoSuchSuite).Str(": ").Str(name).String())
		}
	}
	return chosen, nil
}
