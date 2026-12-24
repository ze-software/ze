// Design: docs/architecture/testing/interop.md -- what an integration gate needs
// Design: docs/architecture/testing/qemu-integration.md -- what the VM proves
// Related: ../gates.go -- builds Table rows from KernelSuites
// Related: ../stress.go -- executes StressScenarioSpecs and returns StressReport
//
// Package testintegrationspec holds pure metadata, types, and helpers shared
// between internal/le/test/integration and internal/le/test/qemu so callers
// that only need suite specs, build tags, timeouts, or stress report shapes do
// not link interoplab/* or internal/component/plugin/all.
package testintegrationspec

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// IntegrationTag is the build tag of a test that needs a real kernel. A file
// carrying it compiles in a kernel suite and in the QEMU guest's integration
// pass, and nowhere else.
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
// runs under. KernelSuites is the one declaration of that cap:
// internal/le/test/integration builds its Table row from it, and the QEMU
// guest's integration phase takes the same cap for every package it shares
// with the suite (IntegrationTimeout).
type KernelSuite struct {
	Verb     string
	Summary  string
	Why      string
	Timeout  time.Duration
	Packages []string
}

var kernelSuites = [...]KernelSuite{
	{
		Verb:    "iface",
		Summary: "test the iface component against a real kernel",
		Why: "the iface component against a real kernel: netlink link, address and" +
			" route programming. Needs CAP_NET_ADMIN",
		// Since 813ee68c52 and cf1fe4693e every kernel test of the package
		// re-executes its race binary in a user namespace of its own, and the
		// six DHCPv6 lease tests wait out real retransmissions, 11 to 18 s
		// each. The package then outran a 120 s bound on the runner two
		// nights running (evidence-nightly runs 41190043397 and 41298258262),
		// killed mid-test with no verdict, where it had finished in 84 s.
		Timeout:  600 * time.Second,
		Packages: []string{"./internal/component/iface/..."},
	},
	{
		Verb:    "fib",
		Summary: "test the kernel FIB backend",
		Why: "the kernel FIB backend: what a route looks like once the kernel has it, and" +
			" which route the kernel selects for a destination. Needs CAP_NET_ADMIN",
		Timeout:  120 * time.Second,
		Packages: []string{"./internal/plugins/fib/kernel/..."},
	},
	{
		Verb:    "firewall",
		Summary: "test the kernel firewall backend and CoPP",
		Why: "the kernel firewall backend against a real nftables ruleset, and the CoPP" +
			" chain policing a SYN flood through it. Needs CAP_NET_ADMIN",
		Timeout: 120 * time.Second,
		Packages: []string{
			"./internal/component/firewall", "./internal/plugins/firewall/nft/...", "./internal/plugins/copp/...",
		},
	},
	{
		Verb:    "traffic",
		Summary: "test the kernel traffic-control backend",
		Why: "the kernel traffic-control backend: qdisc and filter programming." +
			" Needs CAP_NET_ADMIN",
		Timeout:  120 * time.Second,
		Packages: []string{"./internal/plugins/traffic/netlink/..."},
	},
	{
		Verb:    "gtsm",
		Summary: "test BGP GTSM against a Linux kernel",
		Why: "BGP GTSM and TTL-security, which live in a socket option only a Linux" +
			" kernel can answer for, and the route metric and nftables filter of a" +
			" GTSM peer's related ICMP messages, whose proofs need CAP_NET_ADMIN",
		// The reactor package carries its whole unit suite beside its
		// integration tests, and under -race on a GitHub runner that suite
		// took 849 s in a passing verify shard of 18 December 2026. A
		// 600 s bound killed it in four nightlies while its tests still
		// progressed. The bound is there to end a hang, so it stands at
		// about twice the measured time.
		Timeout: 1800 * time.Second,
		Packages: []string{
			"./internal/core/network/...", "./internal/component/bgp/reactor/...",
			"./internal/component/gtsm/...",
		},
	},
	{
		Verb:    "as112",
		Summary: "test the AS112 plugin serving DNS on port 53",
		Why: "the AS112 plugin serving DNS on privileged port 53. Needs" +
			" CAP_NET_BIND_SERVICE or root",
		Timeout:  60 * time.Second,
		Packages: []string{"./internal/plugins/as112/..."},
	},
	// The loader proof skips on Ze's runtime kernel (kernelrelease.IsZe), so
	// the QEMU guest cannot run it, and it skips when act_police is already
	// loaded, so a workflow runs this row before any row whose tests can
	// make the kernel load act_police.
	{
		Verb:    "kernel-module",
		Summary: "test the kernel module loader on a vendor kernel",
		Why: "the vendor-kernel module loader running the host's own modprobe to load" +
			" act_police for the ingress policer, which only a distribution kernel can" +
			" answer for. Needs root with CAP_SYS_MODULE",
		Timeout:  120 * time.Second,
		Packages: []string{"./internal/component/kernelcap/loader"},
	},
	{
		Verb:    "geodns",
		Summary: "test the GeoDNS server against BIND dig",
		Why: "the GeoDNS server answering BIND's dig with the answer tailored to the" +
			" client subnet, and the ECS source and scope dig reads back. Needs dig on PATH",
		Timeout:  120 * time.Second,
		Packages: []string{"./internal/plugins/geodns"},
	},
}

// KernelSuites returns a copy of every kernel-facing integration suite in
// listing order.
func KernelSuites() []KernelSuite {
	out := make([]KernelSuite, len(kernelSuites))
	for i := range &kernelSuites {
		suite := kernelSuites[i]
		suite.Packages = slices.Clone(suite.Packages)
		out[i] = suite
	}
	return out
}

// GoTestTimeout answers the `go test -timeout` value of limit, in whole seconds.
func GoTestTimeout(limit time.Duration) string {
	var tb textbuf.Buffer
	return tb.Int(int64(limit / time.Second)).Byte('s').String()
}

// IntegrationTimeout answers the cap a `go test -tags integration` run of
// pattern needs: the largest Timeout among the kernel suites of KernelSuites
// that share a package with pattern, so no package runs under less than its own
// suite declares. ok is false when no suite shares one; the caller then
// applies its own default. A pattern is a directory, optionally followed by
// "/...".
func IntegrationTimeout(pattern string) (limit time.Duration, ok bool) {
	for i := range &kernelSuites {
		for _, suitePattern := range kernelSuites[i].Packages {
			if patternsOverlap(suitePattern, pattern) {
				limit = max(limit, kernelSuites[i].Timeout)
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

// StressAction is the native verb of the BGP stress runner.
const StressAction = "stress"

// StressBirdRoundReport is one completed or failed BIRD injection round.
type StressBirdRoundReport struct {
	PrefixBase       string  `json:"prefix-base"`
	Prefixes         int     `json:"prefixes"`
	PeerTimeoutSecs  int     `json:"peer-timeout-seconds"`
	RouteTimeoutSecs int     `json:"route-timeout-seconds"`
	ObservedRoutes   int     `json:"observed-routes"`
	RouteQueries     int     `json:"route-queries"`
	InjectSeconds    float64 `json:"inject-seconds"`
	IngestSeconds    float64 `json:"ingest-seconds"`
	RoutesPerSecond  float64 `json:"routes-per-second"`
	Passed           bool    `json:"passed"`
}

// StressBirdFailure identifies the first failed phase and keeps its exit code.
type StressBirdFailure struct {
	Phase    string `json:"phase"`
	Round    int    `json:"round-prefixes,omitempty"`
	Message  string `json:"message"`
	ExitCode int    `json:"exit-code"`
}

// StressBirdReport is the structured result of the complete BIRD baseline.
type StressBirdReport struct {
	Action        string                  `json:"action"`
	Scenario      string                  `json:"scenario"`
	Root          string                  `json:"root"`
	ZeNamespace   string                  `json:"ze-namespace"`
	PeerNamespace string                  `json:"peer-namespace"`
	Rounds        []StressBirdRoundReport `json:"rounds"`
	CleanupErrors []string                `json:"cleanup-errors,omitempty"`
	Warnings      []string                `json:"warnings,omitempty"`
	Failure       *StressBirdFailure      `json:"failure,omitempty"`
	Passed        bool                    `json:"passed"`
	Code          int                     `json:"code"`
}

// Text answers the producer-compatible default summary. Structured renderers
// still receive StressBirdReport itself.
func (r StressBirdReport) Text() string {
	var text textbuf.Buffer
	if r.Passed {
		return text.Str("PASS  1 scenario(s): ").Str(r.Scenario).String()
	}
	if r.Failure == nil {
		return text.Str("FAIL  ").Str(r.Scenario).String()
	}
	return text.Str("FAIL  ").Str(r.Scenario).Str(": ").Str(r.Failure.Message).String()
}

// StressPeerMetrics preserves the injector's message, byte, build, and wire-rate result.
type StressPeerMetrics struct {
	Messages  int     `json:"messages,omitempty"`
	Bytes     int64   `json:"bytes,omitempty"`
	BuildTime string  `json:"build-time,omitempty"`
	SendTime  string  `json:"send-time,omitempty"`
	MBps      float64 `json:"mbps,omitempty"`
}

// StressRoundReport is one complete injector session.
type StressRoundReport struct {
	PrefixBase      string            `json:"prefix-base"`
	Prefixes        int               `json:"prefixes"`
	Dwell           string            `json:"dwell"`
	TimeoutSeconds  int               `json:"timeout-seconds"`
	ElapsedSeconds  float64           `json:"elapsed-seconds"`
	RoutesPerSecond float64           `json:"routes-per-second"`
	Metrics         StressPeerMetrics `json:"metrics"`
}

// StressProfileReport identifies a profile file and its observed result bytes.
type StressProfileReport struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	// Routes is the best table's route total when a query rendered it; a
	// profile file carries none.
	Routes int64 `json:"routes,omitempty"`
}

// StressScenarioReport is the verdict for one exact former checker.
type StressScenarioReport struct {
	Name          string                `json:"name"`
	Passed        bool                  `json:"passed"`
	Rounds        []StressRoundReport   `json:"rounds,omitempty"`
	Profiles      []StressProfileReport `json:"profiles,omitempty"`
	Queries       []StressProfileReport `json:"queries,omitempty"`
	Binary        string                `json:"binary,omitempty"`
	Bird          *StressBirdReport     `json:"bird,omitempty"`
	Warnings      []string              `json:"warnings,omitempty"`
	CleanupErrors []string              `json:"cleanup-errors,omitempty"`
	Failure       string                `json:"failure,omitempty"`
	ExitCode      int                   `json:"exit-code"`
}

// StressReport is the result of the native stress runner.
type StressReport struct {
	Action    string                 `json:"action"`
	Root      string                 `json:"root"`
	Selection string                 `json:"selection,omitempty"`
	Scenarios []StressScenarioReport `json:"scenarios"`
	Passed    int                    `json:"passed"`
	Failed    int                    `json:"failed"`
	Code      int                    `json:"code"`
	Failure   string                 `json:"failure,omitempty"`
}

// Text preserves the runner's pass/fail summary while structured output keeps all metrics.
func (r StressReport) Text() string {
	if r.Failure != "" {
		return r.Failure
	}
	var text textbuf.Buffer
	if r.Failed == 0 {
		return text.Str("PASS  ").Int(int64(r.Passed)).Str(" scenario(s)").String()
	}
	failed := make([]string, 0, r.Failed)
	for i := range r.Scenarios {
		if !r.Scenarios[i].Passed {
			failed = append(failed, r.Scenarios[i].Name)
		}
	}
	return text.Str("FAIL  ").Int(int64(r.Passed)).Str(" passed, ").
		Int(int64(r.Failed)).Str(" failed: ").Join(failed, " ").String()
}

// StressScenarioSpec names one scenario in the native BGP stress registry and
// states the one-line summary help and completion display for it.
type StressScenarioSpec struct {
	Name    string
	Summary string
}

var stressScenarioSpecs = [...]StressScenarioSpec{
	{Name: "01-bulk-ipv4", Summary: "one peer, 100k to 1M IPv4 prefixes, a round each"},
	{Name: "02-multi-peer", Summary: "500k IPv4 from one peer, then 250k IPv6 from a second"},
	{Name: "03-session-flap", Summary: "ten 100k IPv4 rounds with a pause after each"},
	{Name: "04-bulk-ipv4-bird", Summary: "BIRD in place of ze, 100k to 1M IPv4 prefixes"},
	{Name: "05-profile-1m", Summary: "1M IPv4 prefixes, one per UPDATE, profiled"},
}

// StressScenarioSpecs returns the stress scenario metadata in runner order.
func StressScenarioSpecs() []StressScenarioSpec {
	return slices.Clone(stressScenarioSpecs[:])
}

// StressScenarios returns the exact, stable scenario registry in runner order.
func StressScenarios() []string {
	names := make([]string, 0, len(stressScenarioSpecs))
	for _, scenario := range stressScenarioSpecs {
		names = append(names, scenario.Name)
	}
	return names
}

// StressScenarioHelp answers the summary of every scenario StressScenarios
// names, keyed by name, for the scenario keyword's ValueHelp.
func StressScenarioHelp() map[string]string {
	help := make(map[string]string, len(stressScenarioSpecs))
	for _, scenario := range stressScenarioSpecs {
		help[scenario.Name] = scenario.Summary
	}
	return help
}
