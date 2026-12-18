// Design: docs/architecture/testing/interop.md -- what an integration gate needs
// Detail: actions.go -- the dispatch every row here is turned into
//
// gates.go defines integration, interop, stress, and live gates with their
// exact native callbacks or external toolchain arguments.
// Each gate needs infrastructure that is not present on every machine.
// The requirements include Docker, a network namespace, CAP_NET_ADMIN, root,
// QEMU, and internet access. For that reason, `./le verify current`
// does not include these evidence actions.
//
// The native QEMU area owns kernel staging, guards, boots, and its complete
// guest suite catalog. internal/le/test/qemu/alltests_test.go derives its target set
// from that catalog.
// Kernel staging and the host build share the same native definitions, so the
// guest proofs cannot boot an artifact produced by a different configuration.
//
// INTEROP_SCENARIO, IPSEC_INTEROP_SCENARIO and RADIUS_INTEROP_SCENARIO remain
// environment selectors.
// The three native interop callbacks read them before scenario discovery, so
// `./le test integration interop`, `./le test integration interop-ipsec` and
// `./le test integration interop-radius` select one exact scenario without a helper argv.
//
// Nine neighboring actions are not in this table. internal/le/test/deployment owns
// seven deployment actions, while internal/le/verify/evidence and internal/le/test/qemu own
// one each.
// The L2TP peer proof already uses this gate-family ownership.
// A duplicate row would make the parity census report drift.
//
// Step 10b of spec-le-is-a-ze-binary moved the ze-qemu- gate after its driver was ported.
// leaction derives verbs by removing only `ze-<area>-`.
// Keeping the gate here would expose its complete name as the verb.
package testintegration

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// Area is the word this command is typed as.
const Area = "test integration"

// goTool is the toolchain command the kernel and live actions run.
const goTool = "go"

// envString is the env registry's word for a string-valued entry.
const envString = "string"

// Action defines one integration action: its native verb, purpose, and native
// callback or external toolchain command. Exactly one of Native, NativeArgs and
// Argv is set.
type Action struct {
	Verb string
	// Does is the vocabulary verb a suite name performs (D-P4-vocab): every
	// suite here runs, so each declares run; a verb word declares nothing.
	Does    string
	Summary string
	Why     string
	Native  func(context.Context, string) (any, int)
	// Argv answers the external command for the checkout at root. A kernel
	// suite reads root's feature manifest for its tags, so it can refuse.
	Argv func(root string) ([]string, error)
	// NativeArgs is a native callback for a verb with a keyword grammar,
	// Parameters. It counts as Native for "exactly one runner".
	NativeArgs func(context.Context, string, leaction.Arguments) (any, int)
	Parameters []leaction.Parameter
	// Kernel is the kernel-facing suite a row runs through Argv, set by
	// kernelAction, and nil on every other row. IntegrationTimeout reads it.
	Kernel *KernelSuite
	// NoSlot is the reason the action takes no job slot, carried to its row
	// (leaction.Action.NoSlot). Every other action of the area is admitted by
	// the dispatcher: a lab holds one slot for its whole run.
	NoSlot string
}

// command answers this action's external command for the checkout at root, and
// whether it needs CGO_ENABLED=1, which a -race command does. Native callbacks
// own their process environment and have no command, so asking one is refused.
func (g Action) command(root string) (argv []string, cgo bool, err error) {
	if g.Argv == nil {
		return nil, false, errors.New(g.Verb + ": this action runs a native callback and has no external command")
	}
	argv, err = g.Argv(root)
	if err != nil {
		return nil, false, err
	}
	return argv, slices.Contains(argv, "-race"), nil
}

var (
	_ = env.MustRegister(env.EnvEntry{
		Key:         "interop.scenario",
		Type:        envString,
		Default:     "",
		Description: "one scenario under test/interop/scenarios/; empty runs every scenario",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "stress.scenario",
		Type:        envString,
		Default:     "",
		Description: "one scenario in the native BGP stress registry; empty runs all five",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "stress.prefixes",
		Type:        "int",
		Default:     "0",
		Description: "smoke runs only: replaces every Ze stress round's prefix count; 0 keeps the registry's counts",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ipsec.interop.scenario",
		Type:        envString,
		Default:     "",
		Description: "one scenario under test/interop-ipsec/; empty runs every scenario",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "radius.interop.scenario",
		Type:        envString,
		Default:     "",
		Description: "one scenario under test/interop-radius/; empty runs every scenario",
		Private:     true,
	})
)

// IntegrationTag is the build tag of a test that needs a real kernel. A file
// carrying it compiles in a kernel suite here and in the QEMU guest's
// integration pass, and nowhere else.
const IntegrationTag = "integration"

// IntegrationBase is the personality a kernel-facing test build compiles,
// before the gates IntegrationTags adds to it.
const IntegrationBase = "ze_core " + IntegrationTag

// IntegrationTags answers the -tags value every kernel-facing test build
// compiles with, on a host (KernelSuite) and in the QEMU guest alike:
// IntegrationBase, then every gate feature-gates.txt under root declares.
//
// `-tags integration` ADDS the integration files to a package; its ordinary
// unit tests compile and run beside them. Without ze_core and the gates, every
// feature-gated plugin and backend is compiled out and never registers, so a
// test that reaches one fails for a reason that is not its own. A missing or
// empty manifest is therefore an error, never a smaller tag set.
func IntegrationTags(root string) (string, error) {
	tags, err := repofeaturetags.DaemonBuildTags(root, IntegrationBase)
	if err != nil {
		var tb textbuf.Buffer
		return "", errors.New(tb.Str("the feature manifest could not be read, and without it every").
			Str(" feature-gated surface vanishes from the integration build: ").Err(err).String())
	}
	return tags, nil
}

// KernelSuite is one kernel-facing integration suite: the packages one
// `go test` under IntegrationTags runs, and the cap each package's test binary
// runs under. Its Table row is the one declaration of that cap: the row runs
// the suite on a host, and the QEMU guest's integration phase takes the same
// cap for every package it shares with the suite (IntegrationTimeout).
type KernelSuite struct {
	Timeout  time.Duration
	Packages []string
}

// argv answers the suite's command for the checkout at root, argument for
// argument. Its tags are IntegrationTags: the packages' `//go:build
// integration` files join their unit tests, and both link the same feature set
// `./le test unit` builds them under.
func (s KernelSuite) argv(root string) ([]string, error) {
	tags, err := IntegrationTags(root)
	if err != nil {
		return nil, err
	}
	argv := make([]string, 0, 8+len(s.Packages))
	argv = append(argv, goTool, "test", "-tags", tags, "-count=1", "-race", "-timeout", GoTestTimeout(s.Timeout))
	return append(argv, s.Packages...), nil
}

// GoTestTimeout answers the `go test -timeout` value of limit, in whole seconds.
func GoTestTimeout(limit time.Duration) string {
	var tb textbuf.Buffer
	return tb.Int(int64(limit / time.Second)).Byte('s').String()
}

// kernelAction completes a kernel-facing row: its Argv runs suite, and its
// Kernel carries suite, so the cap the row runs under is the cap
// IntegrationTimeout answers.
func kernelAction(action Action, suite KernelSuite) Action {
	action.Kernel = &suite
	action.Argv = suite.argv
	return action
}

// IntegrationTimeout answers the cap a `go test -tags integration` run of
// pattern needs: the largest Timeout among the kernel suites of Table that
// share a package with pattern, so no package runs under less than its own
// suite declares. ok is false when no suite shares one; the caller then
// applies its own default. A pattern is a directory, optionally followed by
// "/...".
func IntegrationTimeout(pattern string) (limit time.Duration, ok bool) {
	for _, action := range Table() {
		if action.Kernel == nil {
			continue
		}
		for _, suitePattern := range action.Kernel.Packages {
			if patternsOverlap(suitePattern, pattern) {
				limit = max(limit, action.Kernel.Timeout)
				ok = true
			}
		}
	}
	return limit, ok
}

// patternsOverlap reports whether two package patterns name a package in
// common: the same directory, or one under a pattern ending in "/...".
func patternsOverlap(first, second string) bool {
	firstDir, firstTree := patternDir(first)
	secondDir, secondTree := patternDir(second)
	if firstDir == secondDir {
		return true
	}
	if firstTree && strings.HasPrefix(secondDir, firstDir+"/") {
		return true
	}
	return secondTree && strings.HasPrefix(firstDir, secondDir+"/")
}

// patternDir answers the directory a package pattern names, and whether the
// pattern takes the whole tree under it.
func patternDir(pattern string) (dir string, tree bool) {
	return strings.CutSuffix(strings.TrimPrefix(pattern, "./"), "/...")
}

// fixed answers a command that reads nothing from the environment or the
// checkout.
func fixed(argv ...string) func(string) ([]string, error) {
	return func(string) ([]string, error) { return slices.Clone(argv), nil }
}

// doesRun is the vocabulary verb every suite name of this area performs.
const doesRun = "run"

// Table answers every action this area declares, in listing order.
func Table() []Action {
	return []Action{
		// ── Interop ──────────────────────────────────────────────────────
		{
			Verb:    "interop",
			Does:    doesRun,
			Native:  runGeneralInterop,
			Summary: "run BGP interop against FRR, BIRD and GoBGP",
			Why: "BGP interop against the FRR, BIRD and GoBGP containers, every scenario" +
				" under test/interop/scenarios/. Needs Docker. INTEROP_SCENARIO=<name>" +
				" runs one of them",
		},
		{
			Verb:    "interop-ipsec",
			Does:    doesRun,
			Native:  runIPsecInterop,
			Summary: "run IKEv2 and IPsec interop against strongSwan",
			Why: "IKEv2/IPsec interop against strongSwan. Needs Docker and privileged" +
				" containers. IPSEC_INTEROP_SCENARIO=<name> runs one scenario",
		},
		{
			Verb:    "interop-radius",
			Does:    doesRun,
			Native:  runRADIUSInterop,
			Summary: "run RADIUS admin-login interop with FreeRADIUS",
			Why: "RADIUS admin-login interop against a real FreeRADIUS server, every" +
				" scenario under test/interop-radius/scenarios/. Needs Docker and no" +
				" kernel module. RADIUS_INTEROP_SCENARIO=<name> runs one scenario",
		},
		{
			Verb:    "interop-radius-subscriber",
			Does:    doesRun,
			Native:  runRADIUSSubscriberInterop,
			Summary: "run subscriber RADIUS interop with FreeRADIUS",
			Why: "subscriber RADIUS interop: FreeRADIUS accounting and radclient CoA/DM" +
				" against ze's L2TP LNS with an xl2tpd + pppd LAC, every scenario under" +
				" test/interop-radius-subscriber/scenarios/. Needs Docker, NET_ADMIN and" +
				" the host's /dev/ppp. RADIUS_SUBSCRIBER_INTEROP_SCENARIO=<name> runs one scenario",
		},
		{
			Verb:       "interop-topology",
			Does:       doesRun,
			NativeArgs: runTopologyInterop,
			Parameters: []leaction.Parameter{{Keyword: topologyScenarioKeyword, Kind: leaction.KindString, Value: "name", Requirement: leaction.Optional,
				Help: "run only this named scenario from test/interop-topology/"}},
			Summary: "run multi-node topology scenarios on declared links",
			Why: "several Ze nodes and any suite's registered images on named VLAN links in one scenario, every" +
				" scenario under test/interop-topology/scenarios/. Needs Docker, NET_ADMIN and, for PPPoE," +
				" the host's /dev/ppp. scenario <name>, or TOPOLOGY_INTEROP_SCENARIO=<name>, runs one scenario",
		},
		{
			Verb:    "interop-rsvpte",
			Does:    doesRun,
			Native:  runRSVPTEInterop,
			Summary: "run RSVP-TE interop against freeRouter",
			Why: "RSVP-TE interop between Ze and freeRouter in ingress, transit, relay and egress roles, every" +
				" scenario under test/interop-rsvpte/scenarios/. Needs Docker, privileged" +
				" containers and host MPLS routing. RSVPTE_INTEROP_SCENARIO=<name> runs one scenario",
		},
		{
			Verb:       cleanupVerb,
			NativeArgs: runLabCleanup,
			Parameters: []leaction.Parameter{{Keyword: "dry", Kind: leaction.KindSwitch, Help: "list what would be removed and remove nothing"}},
			Summary:    "remove what a killed lab run left in Docker",
			Why: "remove the Docker containers, networks and run-owned image tags a killed lab run left" +
				" behind: only resources whose ze.lab owner labels prove the owner gone, never an unlabeled" +
				" one, a volume or a cache tag. `dry` lists what would go and what stays, and why",
			NoSlot: "removes containers and adds no load; queueing it protects nothing",
		},
		{
			Verb:    dockerPeersVerb,
			Does:    doesRun,
			Native:  runDockerPeers,
			Summary: "run every docker-tagged package test",
			Why: "every package test tagged `docker` (a real peer container started through interoplab," +
				" derived from the tree), with ZE_REQUIRE_DOCKER=1 so an absent Docker fails. Needs Docker" +
				" and no Ze kernel",
		},
		// ── Stress ───────────────────────────────────────────────────────
		{
			Verb:    StressAction,
			Does:    doesRun,
			Native:  runStressGate,
			Summary: "run the complete BGP stress registry",
			Why: "the complete native BGP stress registry: bulk IPv4, mixed families," +
				" session flap, BIRD baseline, and 1M-route profiling. Needs root," +
				" network namespaces, iproute2, ethtool, tcpdump, and BIRD." +
				" STRESS_SCENARIO=<name> runs one scenario",
		},
		{
			Verb:    "stress-bird",
			Does:    doesRun,
			Native:  stressBirdGate(realStressBirdSystem{}),
			Summary: "run the BIRD baseline for the stress numbers",
			Why: "the BIRD baseline the ze bulk-IPv4 stress numbers are read against." +
				" Needs root, bird2 and network namespaces",
		},
		{
			Verb: "stress-web",
			Does: doesRun,
			Argv: fixed(goTool, "test", "-tags", "ze_core stress", "-race", "-count=1",
				"-timeout", "300s", "./internal/component/web/",
				"-run", "TestWebConcurrentEditStress", "-v"),
			Summary: "stress the web UI with concurrent editors",
			Why: "50 or more concurrent editor sessions against the web UI," +
				" race-instrumented. Evidence tier: the `stress` build tag keeps it out" +
				" of ze-precommit-verify (R-6)",
		},
		{
			Verb: "stress-fleet",
			Does: doesRun,
			Argv: fixed(goTool, "test", "-tags", "ze_core fleetperf", "-count=1",
				"-timeout", "300s", "./cmd/ze/hub/",
				"-run", "TestFleetManyClientsPerf", "-v"),
			Summary: "stress a hub with 2,000 managed clients",
			Why: "2,000 managed clients holding simultaneous sessions against a real hub listener. Evidence tier: the" +
				" `fleetperf` build tag keeps it out of ze-precommit-verify (R-6)",
		},
		// ── Live ─────────────────────────────────────────────────────────
		{
			Verb:    liveRPKIVerb,
			Does:    doesRun,
			Native:  runLiveRPKI,
			Summary: "test the RPKI validator against stayrtr",
			Why: "the RPKI validator against a real stayrtr cache started through labtest, with" +
				" ZE_REQUIRE_DOCKER=1 so an absent Docker or an unpullable image fails. Needs Docker" +
				" and internet access",
		},
		// ── Integration (network namespace) ───────────────────────────────
		kernelAction(Action{
			Verb:    "iface",
			Does:    doesRun,
			Summary: "test the iface component against a real kernel",
			Why: "the iface component against a real kernel: netlink link, address and" +
				" route programming. Needs CAP_NET_ADMIN",
		}, KernelSuite{
			// Since 813ee68c52 and cf1fe4693e every kernel test of the package
			// re-executes its race binary in a user namespace of its own, and the
			// six DHCPv6 lease tests wait out real retransmissions, 11 to 18 s
			// each. The package then outran a 120 s bound on the runner two
			// nights running (evidence-nightly runs 41190043397 and 41298258262),
			// killed mid-test with no verdict, where it had finished in 84 s.
			Timeout:  600 * time.Second,
			Packages: []string{"./internal/component/iface/..."},
		}),
		kernelAction(Action{
			Verb:    "fib",
			Does:    doesRun,
			Summary: "test the kernel FIB backend",
			Why: "the kernel FIB backend: what a route looks like once the kernel has it, and" +
				" which route the kernel selects for a destination. Needs CAP_NET_ADMIN",
		}, KernelSuite{Timeout: 120 * time.Second, Packages: []string{"./internal/plugins/fib/kernel/..."}}),
		kernelAction(Action{
			Verb:    "firewall",
			Does:    doesRun,
			Summary: "test the kernel firewall backend and CoPP",
			Why: "the kernel firewall backend against a real nftables ruleset, and the CoPP" +
				" chain policing a SYN flood through it. Needs CAP_NET_ADMIN",
		}, KernelSuite{Timeout: 120 * time.Second, Packages: []string{
			"./internal/component/firewall", "./internal/plugins/firewall/nft/...", "./internal/plugins/copp/...",
		}}),
		kernelAction(Action{
			Verb:    "traffic",
			Does:    doesRun,
			Summary: "test the kernel traffic-control backend",
			Why: "the kernel traffic-control backend: qdisc and filter programming." +
				" Needs CAP_NET_ADMIN",
		}, KernelSuite{Timeout: 120 * time.Second, Packages: []string{"./internal/plugins/traffic/netlink/..."}}),
		kernelAction(Action{
			Verb:    "gtsm",
			Does:    doesRun,
			Summary: "test BGP GTSM against a Linux kernel",
			Why: "BGP GTSM and TTL-security, which live in a socket option only a Linux" +
				" kernel can answer for, and the route metric and nftables filter of a" +
				" GTSM peer's related ICMP messages, whose proofs need CAP_NET_ADMIN",
		}, KernelSuite{
			// The reactor package carries its whole unit suite beside its
			// integration tests, and under -race on a GitHub runner that suite
			// took 849 s in a passing verify shard of 18 December 2026. A
			// 600 s bound killed it in four nightlies while its tests still
			// progressed. The bound is there to end a hang, so it stands at
			// about twice the measured time.
			Timeout: 1800 * time.Second,
			Packages: []string{"./internal/core/network/...", "./internal/component/bgp/reactor/...",
				"./internal/component/gtsm/..."},
		}),
		kernelAction(Action{
			Verb:    "as112",
			Does:    doesRun,
			Summary: "test the AS112 plugin serving DNS on port 53",
			Why: "the AS112 plugin serving DNS on privileged port 53. Needs" +
				" CAP_NET_BIND_SERVICE or root",
		}, KernelSuite{Timeout: 60 * time.Second, Packages: []string{"./internal/plugins/as112/..."}}),
		// The loader proof skips on Ze's runtime kernel (kernelrelease.IsZe), so
		// the QEMU guest cannot run it, and it skips when act_police is already
		// loaded, so a workflow runs this row before any row whose tests can
		// make the kernel load act_police.
		kernelAction(Action{
			Verb:    "kernel-module",
			Does:    doesRun,
			Summary: "test the kernel module loader on a vendor kernel",
			Why: "the vendor-kernel module loader running the host's own modprobe to load" +
				" act_police for the ingress policer, which only a distribution kernel can" +
				" answer for. Needs root with CAP_SYS_MODULE",
		}, KernelSuite{Timeout: 120 * time.Second, Packages: []string{"./internal/component/kernelcap/loader"}}),
		kernelAction(Action{
			Verb:    "geodns",
			Does:    doesRun,
			Summary: "test the GeoDNS server against BIND dig",
			Why: "the GeoDNS server answering BIND's dig with the answer tailored to the" +
				" client subnet, and the ECS source and scope dig reads back. Needs dig on PATH",
		}, KernelSuite{Timeout: 120 * time.Second, Packages: []string{"./internal/plugins/geodns"}}),
	}
}

// topologyScenarioKeyword introduces the one scenario the interop-topology
// verb runs. It is a keyword, not a positional value, because a positional
// string could be mistaken for any keyword (leaction checkPositional).
const topologyScenarioKeyword = "scenario"
