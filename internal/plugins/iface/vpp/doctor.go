// Design: ai/rules/repo-maintenance.md -- self-contained doctor checks owned by
// the plugin that owns the runtime dependency.
// Overview: register.go -- init() registers these checks.
//
// The vpp interface backend adds runtime dependencies that ze doctor surfaces,
// so a misconfiguration is caught before apply rather than as a raw VPP API
// error:
//
//   - wireguard: a wireguard interface under backend vpp needs the VPP
//     wireguard plugin. The plugin loads only when vpp.plugins.wireguard is
//     enabled (plugin default { disable }); doctor warns when the interface is
//     configured but the toggle is off.
//   - lcp netns: LCP TAPs land in vpp.lcp.netns, and VPP resolves that leaf as a
//     namespace NAME under /var/run/netns/. doctor warns when the leaf names a
//     namespace ze does not run in (BGP cannot bind there, see A-4) and when that
//     namespace is absent from this host (LCP pair creation then fails at apply).
//     `host` or `root` is a single warning instead: it is wrong for one reason,
//     the remedy is the empty leaf, and the namespace being there does not change
//     that. A name of the namespace ze runs in is no finding, whatever the name.
//     The omitted leaf is empty and is no finding either; doctor_lcp_netns.go
//     then asks the running VPP where it put the TAPs.
//   - lcp plugin: enabling vpp.lcp makes startup.conf load linux_cp_plugin.so
//     (component/vpp/startupconf.go). On a VPP built without it no interface gets
//     a Linux device. A port, a VLAN or a tunnel still forwards. A dummy or a bond
//     fails the whole apply at the binapi layer with a raw VPP error. Doctor
//     probes the RUNNING VPP and says so first.
//   - lcp names and host routes: doctor_lcp_config.go judges both from the
//     configuration, so an operator sees them before an upgrade.

package ifacevpp

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// vppDoctorChecks are the checks this backend owns. register.go's init()
// installs them through registerDoctorChecks, and the registry-reach test
// reads the same table.
//
// The api-socket and version entries arrive from internal/component/doctor,
// where the runner called each one by name (doctor_api.go). Their Order
// reproduces the position each held in that sequence: the socket probe ran
// before the runner's registry dispatch, between the BGP peer-config check
// (110) and the interface checks (130), so it keeps a low order; the version
// probe ran after it, between the clock-skew check (2100) and the BGP MD5
// check (2120), on the 2100 scale the doctor-owned table uses. The three
// plugin checks keep the 740-742 band they were registered in.
var vppDoctorChecks = []diagnostic.DoctorCheck{
	{
		Name:         "vpp-api-socket",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        120,
		Component:    backendVPP,
		Dependencies: []string{"vpp-api-socket"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeVPPUnreachable},
		Check:        checkVPPAPISocket,
	},
	{
		Name:         "vpp-version",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        2110,
		Component:    backendVPP,
		Dependencies: []string{"vppctl"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeVPPVersion},
		Check:        checkVPPVersion,
	},
	{
		Name:         "vpp-wireguard-plugin",
		Phase:        diagnostic.DoctorPhaseParsedConfig,
		Order:        740,
		Component:    backendVPP,
		Dependencies: []string{"vpp-wireguard-plugin"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPWireguard},
		Check:        checkVPPWireguardPlugin,
	},
	{
		Name:         "vpp-lacp-plugin",
		Phase:        diagnostic.DoctorPhaseParsedConfig,
		Order:        743,
		Component:    backendVPP,
		Dependencies: []string{"vpp-lacp-plugin"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPLACP},
		Check:        checkVPPLACPPlugin,
	},
	{
		Name:         "vpp-lcp-plugin",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        742,
		Component:    backendVPP,
		Dependencies: []string{lcpDependency},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPLCPPlugin},
		Check:        checkVPPLCPPlugin,
	},
	{
		Name:         "vpp-lcp-netns",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        741,
		Component:    backendVPP,
		Dependencies: []string{lcpDependency},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPLCPNetns},
		Check:        checkVPPLCPNetns,
	},
	{
		Name:         "vpp-lcp-netns-observed",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        741,
		Component:    backendVPP,
		Dependencies: []string{lcpDependency},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPLCPNetns},
		Check:        checkVPPLCPNetnsObserved,
	},
	{
		Name:         "vpp-lcp-pair",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        744,
		Component:    backendVPP,
		Dependencies: []string{lcpDependency},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPLCPPair},
		Check:        checkVPPLCPPairs,
	},
	{
		Name:         "vpp-lcp-name",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        745,
		Component:    backendVPP,
		Dependencies: []string{lcpDependency},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPLCPPair},
		Check:        checkVPPLCPNames,
	},
	{
		Name:         "vpp-host-routes",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        746,
		Component:    backendVPP,
		Dependencies: []string{lcpDependency},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorVPPHostRoutes},
		Check:        checkVPPHostRoutes,
	},
}

// lcpDependency is what the lcp checks depend on, as the registry names it.
const lcpDependency = "vpp-lcp"

// registerDoctorChecks installs the vpp iface backend's doctor checks. Called
// from init() in register.go so the checks travel with the plugin.
func registerDoctorChecks() error {
	for i := range vppDoctorChecks {
		if err := diagnostic.RegisterDoctorCheck(vppDoctorChecks[i]); err != nil {
			return err
		}
	}
	return nil
}

// checkVPPWireguardPlugin warns when a wireguard interface is configured under
// the vpp backend but vpp.plugins.wireguard is not enabled: without the toggle
// startup.conf leaves wireguard_plugin.so disabled and the interface fails to
// program at apply. It delegates to checkWireguardPluginTree so `ze doctor`
// and the original-tree validator report the exact same condition and fix.
func checkVPPWireguardPlugin(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards vppDoctorChecks -- a context holding a non-*Tree is rejected by the doctor runner
	if !ok {
		return nil
	}
	// refuse-by-default: guards vppDoctorChecks -- missing-config phase supplies a nil tree
	if tree == nil {
		return nil
	}
	ifaces, err := checkWireguardPluginTree(tree)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorVPPWireguard,
			Fix:      configValidateFix,
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
		}}
	}
	if len(ifaces) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorVPPWireguard,
		Fix:      fixEnableVPPWireguardPlugin,
		Severity: diagnostic.SeverityError,
		Message: tb.Str(wireguardPluginMissingProblem(ifaces)).
			Str("; wireguard_plugin.so will not load and the interface will fail at apply").String(),
	}}
}

// checkVPPLACPPlugin reports an error when an 802.3ad bond is configured under
// interface backend vpp while vpp.plugins.lacp is not enabled. It delegates to
// checkLACPPluginTree so `ze doctor` and verifyLACPPluginTree share one rule.
func checkVPPLACPPlugin(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards vppDoctorChecks -- a context holding a non-*Tree is rejected by the doctor runner
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	bonds, err := checkLACPPluginTree(tree)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorVPPLACP,
			Fix:      configValidateFix,
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
		}}
	}
	if len(bonds) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorVPPLACP,
		Fix:      fixEnableVPPLACPPlugin,
		Severity: diagnostic.SeverityError,
		Message: tb.Str(lacpPluginMissingProblem(bonds)).
			Str("; lacp_plugin.so will not load and the bond will fail at apply").String(),
	}}
}

// checkVPPLCPNetns warns when the LCP TAPs will not land where ze can use them.
// An empty or omitted vpp.lcp.netns names no namespace, and a name of the
// namespace this process runs in puts the TAPs where ze binds, so neither is
// reported. Any other name, one ze cannot compare with its own namespace
// included, takes one of two routes:
//
//   - a MARKER ("host", "root") gets ONE diagnostic. The operator wrote a name
//     believing it meant the host namespace; VPP has no such name, and the one
//     remedy is the empty leaf. Whether /var/run/netns/<marker> happens to exist
//     changes nothing about that answer: present, the TAPs land there and ze
//     still cannot bind; absent, LCP pair creation fails. A second diagnostic
//     telling the operator to CREATE the namespace would entrench the belief the
//     first one corrects.
//   - any other NAME gets up to two, because they are separate facts with
//     separate consequences: what the CONFIG proves on every platform (the leaf
//     names a namespace ze does not run in, so BGP cannot bind on an
//     LCP-shadowed interface, A-4), and what the HOST proves where named
//     namespaces exist (the namespace VPP will open is absent, so LCP pair
//     creation fails at apply). A host that has the namespace still has the
//     BGP-bind problem, which is why the second does not replace the first.
func checkVPPLCPNetns(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards vppDoctorChecks -- a context holding a non-*Tree is rejected by the doctor runner
	if !ok {
		return nil
	}
	// refuse-by-default: guards vppDoctorChecks -- no configuration to judge
	if tree == nil {
		return nil
	}
	lcp := tree.GetContainerPath("vpp/lcp")
	// refuse-by-default: guards vppDoctorChecks -- no lcp block, so the leaf has its empty default
	if lcp == nil {
		return nil
	}
	if !lcpEnabled(tree) {
		return nil
	}
	netns := vppcomp.LCPNetnsDefault
	if v, ok := lcp.Get("netns"); ok {
		netns = v
	}
	// With no name ze asks VPP for no namespace, so the configuration proves
	// nothing against it. Every value, `host` and `root` included, is a NAME.
	if netns == "" {
		return nil
	}
	// A comparison ze cannot make takes the path of another namespace: the
	// findings below then say what is known about the name.
	if relation, err := compareNetns(netns); err == nil {
		if relation == netnsOwn {
			return nil
		}
	}
	if lcpNetnsIsRootMarker(netns) {
		return []diagnostic.Diagnostic{lcpNetnsMarkerDiagnostic(netns)}
	}
	var diags []diagnostic.Diagnostic
	if d, ok := lcpNetnsConfigDiagnostic(tree, netns); ok {
		diags = append(diags, d)
	}
	if d, ok := lcpNetnsHostDiagnostic(netns); ok {
		diags = append(diags, d)
	}
	return diags
}

// lcpNetnsMarkerDiagnostic reports a vpp.lcp.netns that carries one of ze's own
// host markers. It is emitted whether or not BGP is configured: the value is
// wrong even where nothing binds, because LCP pair creation is what fails.
//
// The remediation names the EMPTY leaf first. It is the only value that puts the
// TAPs in the namespace ze runs in, and no marker does that.
func lcpNetnsMarkerDiagnostic(netns string) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	msg := tb.Str("vpp.lcp.netns=").Quoted(netns).
		Str(" is not the host network namespace. VPP resolves the leaf as a namespace name under ").Str(lcpNetnsPathPrefix).
		Str(", so the LCP TAPs land in ").Str(lcpNetnsPathPrefix).Str(netns).
		Str(" and ze cannot bind on them from its own namespace. Leave vpp.lcp.netns empty to keep the TAPs in VPP's own network namespace, where ze runs; the other remedy is to run ze in the ").Quoted(netns).
		Str(" namespace so BGP binds where the TAPs are, or see ").Str(fixShowLCPNetns).String()
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPLCPNetns,
		Fix:      fixShowLCPNetns,
		Severity: diagnostic.SeverityWarning,
		Message:  msg,
	}
}

// lcpNetnsConfigDiagnostic reports what the config alone proves about a
// vpp.lcp.netns that names an ordinary namespace. It reads no host state, so it
// speaks on every platform, and it is gated on BGP because there the only harm
// is the bind (A-4). Markers never reach it (lcpNetnsMarkerDiagnostic).
func lcpNetnsConfigDiagnostic(tree *config.Tree, netns string) (diagnostic.Diagnostic, bool) {
	if tree.GetContainer("bgp") == nil {
		return diagnostic.Diagnostic{}, false
	}
	// Remediation: no NAME puts the TAPs where a root-netns ze can bind, because
	// VPP resolves the leaf as a namespace name under /var/run/netns/ (linux-cp
	// lcp_set_default_ns, third_party/vpp-linux-cp/src/lcp.c) and ze has no
	// netns-aware listener (RealListenerFactory.Listen,
	// internal/core/network/network.go). The empty leaf is not a name, and it is
	// the one value that does: lcp_itf_pair_create then creates the TAP in VPP's
	// own namespace. Naming another value here is what the previous message did,
	// and following it fails LCP pair creation. The long form lives in the
	// registered code's description (internal/core/diagnostic/codes.go), which ze
	// explain prints.
	var tb textbuf.Buffer
	msg := tb.Str("bgp is enabled and vpp.lcp.netns=").Quoted(netns).
		Str(" is not root-reachable; BGP cannot bind on an LCP-shadowed interface in a separate namespace. VPP resolves the leaf as a namespace name under /var/run/netns/, so no name puts the TAPs where a root-netns ze binds. Leave vpp.lcp.netns empty to keep the TAPs in VPP's own network namespace, or run ze in the ").Quoted(netns).
		Str(" namespace so BGP binds where the TAPs are; see ").Str(fixShowLCPNetns).String()
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPLCPNetns,
		Fix:      fixShowLCPNetns,
		Severity: diagnostic.SeverityWarning,
		Message:  msg,
	}, true
}

// lcpNetnsHostDiagnostic reports what THIS host proves about a non-empty
// vpp.lcp.netns: whether the namespace VPP will open is there. It says nothing
// where the host keeps no named namespaces (lcpNetnsDir empty), because absence
// of the directory is not evidence about the target machine.
//
// A probe that cannot answer gets its own diagnostic rather than being folded
// into "the namespace is absent": a stat error is not evidence of absence, and
// the two ask different things of the operator.
func lcpNetnsHostDiagnostic(netns string) (diagnostic.Diagnostic, bool) {
	if lcpNetnsDir == "" {
		return diagnostic.Diagnostic{}, false
	}
	resolves, err := lcpNetnsResolves(netns)
	var tb textbuf.Buffer
	switch {
	case err != nil:
		msg := tb.Str("vpp.lcp.netns=").Quoted(netns).Str(" could not be checked against ").Str(lcpNetnsPathPrefix).Str(": ").Err(err).
			Str(". VPP opens that path for the LCP TAPs, so a missing namespace fails LCP pair creation at apply. Leave vpp.lcp.netns empty to keep the TAPs in VPP's own network namespace, or run ze in the ").Quoted(netns).
			Str(" namespace so BGP binds where the TAPs are; see ").Str(fixShowLCPNetns).String()
		return diagnostic.Diagnostic{
			Code:     codeDoctorVPPLCPNetns,
			Fix:      fixShowLCPNetns,
			Severity: diagnostic.SeverityWarning,
			Message:  msg,
		}, true
	case !resolves:
		msg := tb.Str("vpp.lcp.netns=").Quoted(netns).Str(" names a network namespace that is absent from ").Str(lcpNetnsPathPrefix).
			Str(" on this host. VPP opens that path for the LCP TAPs, so LCP pair creation fails at apply with a raw VPP error. Leave vpp.lcp.netns empty to keep the TAPs in VPP's own network namespace, or create the namespace with ip netns add ").Str(netns).
			Str(" and run ze in the ").Quoted(netns).
			Str(" namespace so BGP binds where the TAPs are").String()
		return diagnostic.Diagnostic{
			Code:     codeDoctorVPPLCPNetns,
			Fix:      "sudo ip netns add " + netns,
			Severity: diagnostic.SeverityWarning,
			Message:  msg,
		}, true
	}
	return diagnostic.Diagnostic{}, false
}

// lcpNetnsPathPrefix is where VPP's linux-cp resolves vpp.lcp.netns:
// lcp_set_default_ns formats the leaf into /var/run/netns/<name> and opens it
// (third_party/vpp-linux-cp/src/lcp.c), and lcp_itf_pair_create hands a per-pair
// name to the same convention through tap_create_if
// (third_party/vpp-linux-cp/src/lcp_interface.c). VPP hardcodes the path, so ze
// states it as a fact about VPP rather than as a location ze chooses.
const lcpNetnsPathPrefix = "/var/run/netns/"

// lcpNetnsDir is the directory the doctor check PROBES for a named network
// namespace. It is lcpNetnsPathPrefix on Linux and EMPTY elsewhere, where
// nothing keeps named namespaces and the absence of the directory says nothing
// about the machine that will run VPP.
//
// A var rather than a const so the unit tests can point the probe at a temporary
// directory and drive both outcomes on any platform. Every test that calls
// checkVPPLCPNetns must set it: left alone on Linux it reads the real
// /var/run/netns, and the result would depend on which namespaces the host
// happens to have.
var lcpNetnsDir = defaultLCPNetnsDir()

// goosLinux is the runtime.GOOS value VPP runs under. Both host-reading checks
// in this file gate on it, because neither a VPP API socket nor a named network
// namespace exists anywhere else.
const goosLinux = "linux"

// defaultLCPNetnsDir returns the namespace directory to probe on this platform.
func defaultLCPNetnsDir() string {
	if runtime.GOOS != goosLinux {
		return ""
	}
	return lcpNetnsPathPrefix
}

// lcpNetnsResolves reports whether name is a named network namespace present on
// this host. A non-nil error means the probe could not answer, which is not the
// same as absence and is never reported as absence.
func lcpNetnsResolves(name string) (bool, error) {
	if _, err := os.Stat(filepath.Join(lcpNetnsDir, name)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// lcpNetnsIsRootMarker reports whether an LCP netns name is one an operator
// writes believing it means the host (root) network namespace. VPP has no special
// namespace names: it opens /var/run/netns/host for `host`. checkVPPLCPNetns
// gives such a name a warning of its own, which corrects that belief.
func lcpNetnsIsRootMarker(netns string) bool {
	switch netns {
	case "host", "root":
		return true
	default:
		return false
	}
}

// lcpPluginSO is the VPP plugin startup.conf enables when vpp.lcp is on
// (component/vpp/startupconf.go). Matched as a substring of `vppctl show
// plugins` output rather than probed on the filesystem: what matters is whether
// the RUNNING VPP loaded it, not whether some copy exists on disk.
const lcpPluginSO = "linux_cp_plugin.so"

// fixVPPShowPlugins is the command every lcp-plugin finding names as its fix:
// it lists the plugins the running VPP loaded, which is what the check reads.
const fixVPPShowPlugins = "vppctl show plugins"

// vppctlPluginsHeader is the first line `vppctl show plugins` prints, ahead of
// the column titles and the numbered plugin rows. The check requires it before
// it reads an ABSENT plugin name as evidence: vppctl exits zero for output that
// is empty or truncated, and a name missing from nothing says nothing about
// which plugins the running VPP loaded.
const vppctlPluginsHeader = "Plugin path is:"

// vppProbeTimeout bounds the vppctl probe. Doctor runs before apply and must
// stay responsive on a host where VPP is wedged rather than merely absent.
const vppProbeTimeout = 3 * time.Second

// lcpPluginProbe reports which plugins the RUNNING VPP loaded. It carries the
// raw text of `vppctl show plugins`. It is NIL on every platform VPP does not
// run on. "No probe is opened there" is then a property of the value, not of a
// branch no test can reach.
//
// A var rather than a plain function, for the reason lcpNetnsDir is one: the
// unit tests drive all three answers on any platform. The three are plugin
// listed, plugin absent, and probe failed. Every test that calls
// checkVPPLCPPlugin MUST set it and MUST restore it. Left alone on Linux it
// execs the real vppctl, and the answer then depends on the host.
var lcpPluginProbe = defaultLCPPluginProbe()

// defaultLCPPluginProbe returns the plugin probe for this platform, and nil
// where VPP does not run.
func defaultLCPPluginProbe() func(context.Context) (string, error) {
	if runtime.GOOS != goosLinux {
		return nil
	}
	return vppctlShowPlugins
}

// vppctlShowPlugins asks the running VPP which plugins it loaded. It goes
// through the CLI socket vppctl dials. It reports the same error for an absent
// vppctl binary, an absent socket and a wedged VPP. A caller MUST NOT read that
// error as evidence about the plugin set.
func vppctlShowPlugins(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "vppctl", "show", "plugins").Output() //nolint:gosec // fixed command, no user input
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// lcpEnabled reports whether vpp.lcp is on. In YANG, vpp.enabled defaults to
// false and vpp.lcp.enabled defaults to true. So when vpp.enabled is true an
// omitted vpp.lcp container is on; when vpp.enabled is explicitly false LCP is
// off; and a present vpp.lcp container with no `enabled` leaf means on.
func lcpEnabled(tree *config.Tree) bool {
	vpp := tree.GetContainer(backendVPP)
	if vpp == nil {
		return false
	}
	if vpp.IsInactive() {
		return false
	}
	vppEnabled, hasVPPEnabled := vpp.Get("enabled")
	if vpp.IsLeafInactive("enabled") {
		vppEnabled, hasVPPEnabled = "", false
	}
	if hasVPPEnabled && vppEnabled == schemaBoolFalse {
		return false
	}
	lcp := vpp.GetContainer("lcp")
	if lcp == nil {
		return hasVPPEnabled && vppEnabled == schemaBoolTrue
	}
	if lcp.IsInactive() {
		return hasVPPEnabled && vppEnabled == schemaBoolTrue
	}
	if lcp.IsLeafInactive("enabled") {
		return true
	}
	enabled, ok := lcp.Get("enabled")
	return !ok || enabled != schemaBoolFalse
}

// checkVPPLCPPlugin reports when vpp.lcp is enabled but the running VPP does
// not load linux_cp_plugin.so.
//
// Without the plugin no interface gets a Linux device. A port, a VLAN or a tunnel
// forwards all the same, and nothing on this host can bind its addresses. A dummy
// or a bond fails the WHOLE config apply, as a raw VPP binapi error that names the
// failing message, not the missing plugin. Probing here turns both into an
// actionable pre-apply diagnostic.
//
// Severity follows what the probe PROVED, so the two answers differ.
//
// A probe that ANSWERED and did not list the plugin is an ERROR. startup.conf
// asked for linux_cp_plugin.so (component/vpp/startupconf.go) and the running
// VPP does not have it. Every lcp_itf_pair_add_del then fails, so it is certain
// that no interface gets the Linux device the configuration asks for.
//
// A probe that gave no answer degrades to a WARNING and never claims the plugin
// is missing. `vppctl` exits non-zero for an absent binary, an absent socket and
// a wedged VPP alike. None of those is evidence about the plugin set. An error
// there would fail closed in the wrong direction: it would tell an operator to
// rebuild VPP while the real problem is that VPP is not running.
//
// Output that exits zero without vppctlPluginsHeader is no answer either. An
// empty or truncated stdout carries no plugin row at all, so linux_cp is absent
// from it whether or not VPP loaded it. That case degrades to the same WARNING,
// for the same reason: a non-answer is not evidence.
func checkVPPLCPPlugin(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards vppDoctorChecks -- a context holding a non-*Tree is rejected by the doctor runner
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	if !lcpEnabled(tree) {
		return nil
	}
	// VPP is Linux-only, so on any other host the probe is nil and nothing is
	// opened. Checked AFTER the config gate so the skip reason is "wrong
	// platform", not "config absent".
	// refuse-by-default: guards vppDoctorChecks -- nil probe means non-Linux platform where VPP does not run
	if lcpPluginProbe == nil {
		return nil
	}

	probeCtx, cancel := context.WithTimeout(context.Background(), vppProbeTimeout)
	defer cancel()
	out, err := lcpPluginProbe(probeCtx)
	var tb textbuf.Buffer
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorVPPLCPPlugin,
			Fix:      fixVPPShowPlugins,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Str("vpp.lcp is enabled but the running VPP could not be probed for ").
				Str(lcpPluginSO).Str(": ").Err(err).String(),
		}}
	}
	if !strings.Contains(out, vppctlPluginsHeader) {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorVPPLCPPlugin,
			Fix:      fixVPPShowPlugins,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Str("vpp.lcp is enabled but the running VPP could not be probed for ").
				Str(lcpPluginSO).Str(": the probe exited zero without the \"").Str(vppctlPluginsHeader).
				Str("\" line, so its output is empty or truncated").String(),
		}}
	}
	if strings.Contains(out, lcpPluginSO) {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorVPPLCPPlugin,
		Fix:      fixVPPShowPlugins,
		Severity: diagnostic.SeverityError,
		Message: tb.Reset().Str("vpp.lcp is enabled but the running VPP does not load ").Str(lcpPluginSO).
			Str("; the linux_cp API is unavailable, so no interface gets a Linux device. A port, a VLAN or a tunnel forwards without it, but BGP cannot bind its addresses. The config apply fails for a dummy or a bond").String(),
	}}
}
