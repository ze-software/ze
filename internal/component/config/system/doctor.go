// Design: docs/features/ai-first.md -- the readiness checks this component owns
// Design: docs/architecture/resolve.md -- platform coherence check for resolv-conf-path
// Overview: register.go -- the init() that installs every entry below
// Related: system.go -- ExtractSystemConfig, the parse of the leaves these checks read
// Related: resolv.go -- Resolvers, the writer of the path the resolv.conf check judges
// Related: update.go, backend_gokrazy.go -- the update check and the platform that ignores its config
//
// These four checks lived in internal/component/doctor and the runner reached
// each one by writing its name out. Each reads a leaf ze-system-conf.yang
// declares and this package consumes: the name servers it writes to
// resolv.conf, the resolv.conf path itself, and the update-check block
// (ai/patterns/registration.md, "Doctor Check Registry"). So they are owned
// here now, and dropping this component drops them with it.
//
// The Order of each entry reproduces the position it held in the runner's
// sequence. Every one ran after the runner's own phase dispatch, so each sorts
// in the 2000 band that internal/component/doctor/doctor_checks.go reserves
// for those; what the phase guarantees is that the config is loaded, and
// order inside it decides only the order the diagnostics print in.

package system

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codeDNSResolver names a configuration none of whose name servers answers.
// internal/core/diagnostic/codes.go declares it, as it does the two codes
// below, so `ze show diagnostic <code>` answers for each.
const codeDNSResolver = "doctor-dns-resolver"

// codeUpdateCheckUnreachable names an update-check URL that answers no HEAD.
const codeUpdateCheckUnreachable = "doctor-update-check-unreachable"

// codeConfigPlatformMismatch names a leaf whose value fits another platform
// than the one the daemon runs on.
const codeConfigPlatformMismatch = "doctor-config-platform-mismatch"

// codeDoctorServiceNotStarted matches the code cmd/ze/hub/doctor_codes.go
// registers for services and entries kept out of use at start. It is omitted
// from systemDoctorChecks.Codes because internal/component/doctor's metadata
// test does not link cmd/ze/hub.
const codeDoctorServiceNotStarted = "doctor-service-not-started"

// doctorComponentSystem names this package as the owner of every check it
// registers.
const doctorComponentSystem = "system"

// doctorDependencyConfigTree names the config-tree doctor check that every
// check reading the parsed config depends on.
const doctorDependencyConfigTree = "config-tree"

// Known resolv.conf paths referenced by checkResolvConfPath: the legacy
// /tmp/resolv.conf path that does not belong on standard Linux, and the
// standard Linux /etc/resolv.conf path.
const (
	gokrazyResolvConfPath = "/tmp/resolv.conf"
	linuxResolvConfPath   = "/etc/resolv.conf"
)

// Probe bounds. DoctorProbeTimeout can only shorten them.
const (
	dnsProbeTimeout         = 3 * time.Second
	updateCheckProbeTimeout = 5 * time.Second
)

const (
	installMethodDirect = "direct"
	fixShowSystemUpdate = "ze show system update"
	fixInstallSystemd   = "sudo ze install systemd"
)

// The probes the checks below run. Each is a variable so a test can stand
// in an unreachable server, custom gokrazy socket, or synthetic Ze home;
// nothing else assigns them.
var (
	dnsResolverResponds           = dnsServerResponds
	dnsResolverRespondsInInstance = dnsServerRespondsInInstance
	updateCheckHTTPHead           = diagnostic.DoctorHTTPReachableFrom
	gokrazyFeaturesProbe          = probeGokrazyFeatures
	probeZeHomeWritable           = defaultProbeZeHomeWritable
)

// systemDoctorChecks are the readiness checks this package owns, in the order
// the doctor runner ran them.
var systemDoctorChecks = []diagnostic.DoctorCheck{{
	// Ran right after the SSH host key check (2010,
	// internal/component/ssh/doctor.go) and before the TACACS+ server check
	// (2032, internal/component/tacacs/doctor.go).
	Name:         "dns-resolvers",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2030,
	Component:    doctorComponentSystem,
	Dependencies: []string{"dns-server"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDNSResolver},
	Check:        checkDNSResolvers,
}, {
	// Ran after the BMP collector check (2210, bgp/plugins/bmp/doctor.go) and
	// before the update backend check right below.
	Name:         "update-check-url",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2230,
	Component:    doctorComponentSystem,
	Dependencies: []string{"update-server"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeUpdateCheckUnreachable},
	Check:        checkUpdateCheckURL,
}, {
	Name:         "update-trusted-keys",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2235,
	Component:    doctorComponentSystem,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeUpdateNoTrustedKey},
	Check:        checkUpdateTrustedKeys,
}, {
	Name:         "update-backend-config",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2240,
	Component:    doctorComponentSystem,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeConfigPlatformMismatch, codeUpdatePackageManaged},
	Check:        checkUpdateBackendConfig,
}, {
	Name:         "install-method",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2242,
	Component:    doctorComponentSystem,
	Dependencies: []string{"install-method"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeInstallMethod, codeInstallMethodUnknown},
	Check:        checkInstallMethod,
}, {
	Name:         "ze-home-writable",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2243,
	Component:    doctorComponentSystem,
	Dependencies: []string{"ze-home"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeZeHomeNotWritable},
	Check:        checkZeHomeWritable,
}, {
	Name:         "launcher-version",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2244,
	Component:    doctorComponentSystem,
	Dependencies: []string{"ze-launcher"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeLauncherOutdated},
	Check:        checkLauncherOutdated,
}, {
	Name:         "image-verification",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2245,
	Component:    doctorComponentSystem,
	Dependencies: []string{"gokrazy-management"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeImageVerificationInactive},
	Check:        checkImageVerification,
}, {
	// Ran after the BGP capture directory check (2280,
	// bgp/config/doctor_checks.go).
	Name:         "resolv-conf-path",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2290,
	Component:    doctorComponentSystem,
	Dependencies: []string{doctorDependencyConfigTree},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeConfigPlatformMismatch},
	Check:        checkResolvConfPath,
}}

// registerSystemDoctorChecks installs every entry above. A refusal is a
// programmer error in the table beside it -- a duplicate name, a phase that
// does not exist, a code without the doctor prefix -- and none of them can be
// reached from a config or a peer, so it stops the process rather than leaving
// `ze doctor` quietly short of a check.
func registerSystemDoctorChecks() {
	for i := range systemDoctorChecks {
		if err := diagnostic.RegisterDoctorCheck(systemDoctorChecks[i]); err != nil {
			panic("BUG: system doctor check registration refused: " + err.Error())
		}
	}
}

// doctorTree answers the config tree a registered check reads.
//
// A nil tree is the missing-config phase, which these checks do not run in,
// and a context carrying anything else is a runner defect the runner's own
// type assertion reports (doctorTree, internal/component/doctor/registry.go).
func doctorTree(ctx diagnostic.DoctorCheckContext) *config.Tree {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return nil
	}
	return tree
}

// checkDNSResolvers warns when a name server lacks a usable source-address
// (without probing it) or when none of the usable name servers answers a
// query. One answer is enough, whatever it says: the resolver takes the
// servers in order and needs only one to be there.
func checkDNSResolvers(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	if tree == nil {
		return nil
	}
	sysBlock := tree.GetContainer("system")
	if sysBlock == nil {
		return nil
	}
	servers := extractNameServers(sysBlock)
	if len(servers) == 0 {
		return nil
	}

	var diags []diagnostic.Diagnostic
	var usable []struct {
		addr            string
		src             network.SourceAddress
		networkInstance string
	}
	for _, entry := range servers {
		src, err := parseNameServerSource(entry)
		if err != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeDoctorServiceNotStarted,
				Severity: diagnostic.SeverityWarning,
				Message:  "system name-server " + entry.Address + ": " + err.Error() + ", so no probe was sent",
				Path:     "system/name-server/" + entry.Address + "/source-address",
				Fix:      "set system name-server " + entry.Address + " source-address auto",
			})
			continue
		}
		usable = append(usable, struct {
			addr            string
			src             network.SourceAddress
			networkInstance string
		}{
			addr:            entry.Address,
			src:             src,
			networkInstance: network.NormalizeDevice(entry.NetworkInstance),
		})
	}

	if len(usable) == 0 {
		return diags
	}
	for _, entry := range usable {
		if entry.networkInstance != "" {
			if dnsResolverRespondsInInstance(entry.addr, entry.src, entry.networkInstance) {
				return diags
			}
			continue
		}
		if dnsResolverResponds(entry.addr, entry.src) {
			return diags
		}
	}

	return append(diags, diagnostic.Diagnostic{
		Code:     codeDNSResolver,
		Severity: diagnostic.SeverityWarning,
		Message:  "none of the configured name servers responded",
		Fix:      "check reachability to " + usable[0].addr + " port 53 from its configured source-address, or run ze show system dns",
	})
}

func parseNameServerSource(entry NameServer) (network.SourceAddress, error) {
	src, err := network.ParseSourceAddress(entry.SourceAddress)
	if err != nil {
		return network.SourceAddress{}, err
	}
	if src.IsListener() {
		return network.SourceAddress{}, errors.New("source-address listener is not supported on system name-server")
	}
	if err := network.CheckSourceFamily(src, entry.Address); err != nil {
		return network.SourceAddress{}, err
	}
	return src, nil
}

// dnsServerResponds probes a DNS server with a direct DNS query bound to src
// via github.com/miekg/dns over network.DialUDPContext (never consulting
// net.Resolver or /etc/resolv.conf). Returns true if the server responds at
// all (including NXDOMAIN, SERVFAIL, or REFUSED), false only if the server is
// unreachable, times out, or src cannot be used.
func dnsServerResponds(addr string, src network.SourceAddress) bool {
	return dnsEndpointResponds(strings.TrimSpace(addr), src)
}

func dnsServerRespondsInInstance(addr string, src network.SourceAddress, instance string) bool {
	return dnsEndpointRespondsInInstance(strings.TrimSpace(addr), src, instance)
}

func dnsEndpointResponds(addr string, src network.SourceAddress) bool {
	return dnsEndpointRespondsInInstance(addr, src, "")
}

func dnsEndpointRespondsInInstance(addr string, src network.SourceAddress, instance string) bool {
	if !src.IsStated() {
		return false
	}
	if src.IsListener() {
		return false
	}
	host := addr
	port := "53"
	if h, p, err := net.SplitHostPort(addr); err == nil {
		host = h
		port = p
	}
	dst, err := netip.ParseAddr(host)
	// refuse-by-default: guards probe -- unparseable server address cannot be dialed and reports unreachable.
	if err != nil {
		return false
	}
	target := net.JoinHostPort(dst.Unmap().String(), port)
	timeout := diagnostic.DoctorProbeTimeout(dnsProbeTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	conn, err := network.DialUDPContextInDevice(ctx, "udp", src, target, instance)
	// refuse-by-default: guards dnsServerResponds -- dial failure reports the server unreachable.
	if err != nil {
		return false
	}
	defer conn.Close() //nolint:errcheck // probe socket is discarded after the exchange

	msg := new(mdns.Msg)
	msg.SetQuestion("_dns-probe.invalid.", mdns.TypeA)
	msg.RecursionDesired = true

	client := &mdns.Client{Net: "udp", Timeout: timeout}
	dnsConn := &mdns.Conn{Conn: conn, UDPSize: 4096}
	resp, _, err := client.ExchangeWithConnContext(ctx, msg, dnsConn)
	// refuse-by-default: guards dnsServerResponds -- exchange timeout or transport failure reports the server unreachable.
	if err != nil {
		return false
	}
	return resp != nil
}

// checkUpdateCheckURL warns when the update-check URL answers no HTTP HEAD.
// gokrazy is skipped: that platform ignores the block, which
// checkUpdateBackendConfig reports instead.
func checkUpdateCheckURL(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	if tree == nil {
		return nil
	}
	uc := updateCheckBlock(tree)
	if uc == nil {
		return nil
	}
	if ctx.Platform != nil && ctx.Platform.Type == host.PlatformGokrazy {
		return nil
	}
	url, ok := uc.Get("url")
	if !ok || url == "" {
		return nil
	}
	rawSrc, _ := uc.Get("source-address")
	src, srcErr := parseUpdateCheckSource(url, rawSrc)
	if srcErr != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorServiceNotStarted,
			Severity: diagnostic.SeverityWarning,
			Message:  "system update-check: " + srcErr.Error() + ", so no probe was sent",
			Path:     "system/update-check/source-address",
			Fix:      "set system update-check source-address auto",
		}}
	}

	if err := updateCheckHTTPHead(url, src, diagnostic.DoctorProbeTimeout(updateCheckProbeTimeout)); err != nil {
		if reason, fix, ok := diagnostic.DoctorNoDNSServerReason(err); ok {
			return []diagnostic.Diagnostic{{
				Code:     codeUpdateCheckUnreachable,
				Severity: diagnostic.SeverityWarning,
				Message:  "update-check URL " + reason,
				Path:     url,
				Fix:      fix,
			}}
		}
		var tb textbuf.Buffer
		return []diagnostic.Diagnostic{{
			Code:     codeUpdateCheckUnreachable,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.Str("update-check URL unreachable: ").Err(err).String(),
			Path:     url,
		}}
	}
	return nil
}

// checkUpdateTrustedKeys warns when system update-check configures a URL on a
// non-gokrazy platform but neither trusted-key entries nor compiled-in release
// keys are present, so every update check and download fails closed.
func checkUpdateTrustedKeys(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	if tree == nil {
		return nil
	}
	if ctx.Platform != nil {
		if ctx.Platform.Type == host.PlatformGokrazy {
			return nil
		}
	}
	uc := updateCheckBlock(tree)
	if uc == nil {
		return nil
	}
	url, ok := uc.Get("url")
	// refuse-by-default: guards systemDoctorChecks -- an update-check block with no url performs no remote fetch, so trusted-key is not required
	if !ok {
		return nil
	}
	if url == "" {
		return nil
	}
	if len(uc.GetSlice("trusted-key")) > 0 {
		return nil
	}
	if len(releaseUpdateKeys()) > 0 {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeUpdateNoTrustedKey,
		Severity: diagnostic.SeverityWarning,
		Message:  "no update signing key is trusted; Ze refuses all firmware updates until a trusted-key is configured",
		Path:     "system/update-check/trusted-key",
		Fix:      fixTrustedKey,
	}}
}

// checkImageVerification warns on a gokrazy appliance when /update/features
// does not advertise ze-signed, meaning the running image predates signed OTA
// verification.
func checkImageVerification(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if ctx.Platform == nil {
		return nil
	}
	if ctx.Platform.Type != host.PlatformGokrazy {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(context.Background(), diagnostic.DoctorProbeTimeout(probeTimeout))
	defer cancel()
	features, err := gokrazyFeaturesProbe(probeCtx)
	// refuse-by-default: guards systemDoctorChecks -- an unreachable gokrazy socket cannot prove ze-signed is absent, so emit no false inactive finding
	if err != nil {
		return nil
	}
	if slices.Contains(features, GokrazyFeatureSigned) {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeImageVerificationInactive,
		Severity: diagnostic.SeverityWarning,
		Message:  "gokrazy /update/features does not advertise ze-signed; this appliance image accepts unsigned OTA pushes",
		Path:     "/update/features",
		Fix:      "ze appliance build <name> && ze appliance push <name>",
	}}
}

const fixDeleteUpdateAutoApply = "delete system update-check auto-apply"

// checkUpdateBackendConfig warns when a gokrazy appliance carries an
// update-check block (gokrazy manages the image, so the block is ignored), or
// when system update-check auto-apply is enabled on a package-managed install
// (deb, rpm, homebrew, or fail-closed marker), where self-updates are refused
// in favor of the host package manager.
func checkUpdateBackendConfig(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	if tree == nil {
		return nil
	}
	uc := updateCheckBlock(tree)
	if uc == nil {
		return nil
	}
	if ctx.Platform != nil {
		if ctx.Platform.Type == host.PlatformGokrazy {
			return []diagnostic.Diagnostic{{
				Code:     codeConfigPlatformMismatch,
				Severity: diagnostic.SeverityWarning,
				Message:  "system update-check config is ignored on gokrazy; image updates are managed by gokrazy",
				Path:     "system/update-check",
			}}
		}
	}

	autoApply, ok := uc.Get("auto-apply")
	// refuse-by-default: guards systemDoctorChecks -- unset auto-apply defaults to false in YANG and enables no in-place binary replacement
	if !ok {
		return nil
	}
	if autoApply != boolTrue {
		return nil
	}

	method, markerPath, methodErr := resolveInstallMethod()
	if methodErr == nil && method == "" {
		return nil
	}
	return []diagnostic.Diagnostic{updatePackageManagedDiagnostic(method, markerPath, methodErr)}
}

func updatePackageManagedDiagnostic(method, markerPath string, methodErr error) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("system update-check auto-apply is incompatible with ")
	if methodErr != nil {
		tb.Str("fail-closed package-managed installs (cannot determine install method")
		if markerPath != "" {
			tb.Str(" at ").Str(markerPath)
		}
		tb.Str(": ").Err(methodErr).Str(")")
	} else {
		tb.Str("package-managed (").Str(method).Str(") installs")
	}
	tb.Str("; Ze refuses automatic in-place binary replacement to preserve package ownership. Remove it with `")
	tb.Str(fixDeleteUpdateAutoApply).Str("`")
	if upgradeCmd := packageUpgradeCommand(method); upgradeCmd == "" {
		tb.Str(" and upgrade through the host package manager (`").
			Str(fixUpgradeDeb).Str("` or `").Str(fixUpgradeRPM).Str("`)")
	} else {
		tb.Str(" and upgrade through the package manager with `").Str(upgradeCmd).Str("`")
	}
	return diagnostic.Diagnostic{
		Code:     codeUpdatePackageManaged,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Path:     "system/update-check/auto-apply",
		Fix:      fixDeleteUpdateAutoApply,
	}
}

func packageUpgradeCommand(method string) string {
	switch method {
	case installlayout.InstallMethodDeb:
		return fixUpgradeDeb
	case installlayout.InstallMethodRPM:
		return fixUpgradeRPM
	case installlayout.InstallMethodHomebrew:
		return fixUpgradeHomebrew
	default:
		return ""
	}
}

// checkInstallMethod reports how this Ze binary was installed (deb, rpm,
// homebrew, or direct when no install-method marker is present). An unknown or
// unreadable marker file is reported as an error under
// doctor-install-method-unknown (AC-24).
func checkInstallMethod(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if ctx.Platform != nil {
		if ctx.Platform.Type == host.PlatformGokrazy {
			return nil
		}
	}

	method, markerPath, err := resolveInstallMethod()
	if err != nil {
		return []diagnostic.Diagnostic{installMethodErrorDiagnostic(markerPath, err)}
	}
	if method == "" {
		method = installMethodDirect
	}
	return []diagnostic.Diagnostic{{
		Code:     codeInstallMethod,
		Severity: diagnostic.SeverityInfo,
		Message:  "install method: " + method,
		Path:     markerPath,
		Fix:      fixShowSystemUpdate,
	}}
}

func installMethodErrorDiagnostic(markerPath string, err error) diagnostic.Diagnostic {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		var msg textbuf.Buffer
		msg.Str(opErr.Problem())
		if cause := opErr.Unwrap(); cause != nil {
			msg.Str(": ").Err(cause)
		}
		return diagnostic.Diagnostic{
			Code:     codeInstallMethodUnknown,
			Severity: diagnostic.SeverityError,
			Message:  msg.String(),
			Path:     markerPath,
			Fix:      opErr.Fix(),
		}
	}

	var msg textbuf.Buffer
	msg.Str("cannot read install-method marker")
	if markerPath != "" {
		msg.Byte(' ').Str(markerPath)
	}
	msg.Str(": ").Err(err)

	fix := "reinstall Ze from its package or check installation permissions"
	if markerPath != "" {
		fix = "reinstall Ze from its package or remove the invalid marker at " + markerPath
	}
	return diagnostic.Diagnostic{
		Code:     codeInstallMethodUnknown,
		Severity: diagnostic.SeverityError,
		Message:  msg.String(),
		Path:     markerPath,
		Fix:      fix,
	}
}

// checkZeHomeWritable verifies on a direct versioned install that the Ze home
// directory (<prefix>/lib/ze) is writable by the running service so automatic
// updates can stage and install new release directories (AC-51). Skipped on
// gokrazy and on package-managed installs (deb, rpm, homebrew).
func checkZeHomeWritable(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if ctx.Platform != nil {
		if ctx.Platform.Type == host.PlatformGokrazy {
			return nil
		}
	}

	binaryPath, err := resolveRunningBinary()
	// refuse-by-default: guards systemDoctorChecks -- binary resolution errors are reported by checkInstallMethod under doctor-install-method-unknown
	if err != nil {
		return nil
	}

	prefix, release, ok := installlayout.PrefixFromBinary(binaryPath)
	// refuse-by-default: guards systemDoctorChecks -- binaries outside a recognized prefix layout have no versioned Ze home directory to check
	if !ok {
		return nil
	}

	method, _, methodErr := resolveInstallMethod()
	// refuse-by-default: guards systemDoctorChecks -- install-method marker errors are reported by checkInstallMethod under doctor-install-method-unknown
	if methodErr != nil {
		return nil
	}
	if method != "" {
		return nil
	}

	zeHome := installlayout.ZeHome(prefix)
	if release == "" {
		if _, statErr := os.Stat(zeHome); errors.Is(statErr, fs.ErrNotExist) {
			return nil
		}
	}

	writable, owner, zeUserExists, probeErr := probeZeHomeWritable(zeHome)
	if writable {
		return nil
	}

	var msg textbuf.Buffer
	msg.Str("Ze home ").Str(zeHome).Str(" (owned by ").Str(owner).
		Str(") is not writable by the ze service; automatic updates cannot install new releases there")
	if probeErr != nil {
		msg.Str(": ").Err(probeErr)
	}

	fix := fixInstallSystemd
	if zeUserExists {
		fix = "sudo chown -R ze:ze " + zeHome
	}

	return []diagnostic.Diagnostic{{
		Code:     codeZeHomeNotWritable,
		Severity: diagnostic.SeverityWarning,
		Message:  msg.String(),
		Path:     zeHome,
		Fix:      fix,
	}}
}

// checkLauncherOutdated compares <prefix>/bin/ze against the running release's
// embedded installlayout.LauncherScript on versioned installs and warns when
// the on-disk launcher differs (AC-55).
func checkLauncherOutdated(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if ctx.Platform != nil {
		if ctx.Platform.Type == host.PlatformGokrazy {
			return nil
		}
	}

	binaryPath, err := resolveRunningBinary()
	// refuse-by-default: guards systemDoctorChecks -- binary resolution errors are reported by checkInstallMethod under doctor-install-method-unknown
	if err != nil {
		return nil
	}

	prefix, release, ok := installlayout.PrefixFromBinary(binaryPath)
	// refuse-by-default: guards systemDoctorChecks -- binaries outside a recognized prefix layout have no versioned launcher script to compare
	if !ok {
		return nil
	}
	if release == "" {
		return nil
	}

	launcherPath := installlayout.LauncherPath(prefix)
	onDisk, readErr := os.ReadFile(launcherPath) //nolint:gosec // launcher path derived from running binary prefix
	if readErr == nil {
		if bytes.Equal(onDisk, installlayout.LauncherScript) {
			return nil
		}
	}

	method, _, methodErr := resolveInstallMethod()
	if methodErr != nil {
		method = ""
	}
	fix := launcherRefreshFix(method, release)

	var msg textbuf.Buffer
	if readErr != nil {
		msg.Str("launcher at ").Str(launcherPath).Str(" could not be read: ").Err(readErr)
	} else {
		msg.Str("launcher at ").Str(launcherPath).Str(" differs from release ").Str(release).
			Str("'s launcher script; refresh it as root")
	}

	return []diagnostic.Diagnostic{{
		Code:     codeLauncherOutdated,
		Severity: diagnostic.SeverityWarning,
		Message:  msg.String(),
		Path:     launcherPath,
		Fix:      fix,
	}}
}

func launcherRefreshFix(method, release string) string {
	switch method {
	case installlayout.InstallMethodDeb:
		return "sudo apt install --reinstall ze"
	case installlayout.InstallMethodRPM:
		return "sudo dnf reinstall ze"
	case installlayout.InstallMethodHomebrew:
		return "brew reinstall ze"
	default:
		var tb textbuf.Buffer
		tb.Str("sudo ze install release ze_").Str(release).Byte('_').
			Str(runtime.GOOS).Byte('_').Str(runtime.GOARCH).Str(".tar.gz")
		return tb.String()
	}
}

// updateCheckBlock answers the system/update-check container, or nil when the
// config carries none.
func updateCheckBlock(tree *config.Tree) *config.Tree {
	sysBlock := tree.GetContainer("system")
	if sysBlock == nil {
		return nil
	}
	return sysBlock.GetContainer("update-check")
}

// checkResolvConfPath warns when the resolv.conf path the config names does
// not fit the platform: any non-empty path on gokrazy (the appliance operates
// without resolv.conf), or /tmp/resolv.conf on standard Linux, where the
// system resolver reads /etc/resolv.conf.
func checkResolvConfPath(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	if ctx.Platform == nil {
		return nil
	}
	tree := doctorTree(ctx)
	if tree == nil {
		return nil
	}
	path := effectiveResolvConfPath(tree)
	if path == "" {
		return nil
	}
	// Diagnose only platforms with a known resolv.conf path mismatch.
	//exhaustive:ignore
	switch ctx.Platform.Type {
	case host.PlatformGokrazy:
		return []diagnostic.Diagnostic{platformMismatch(
			"DNS resolv-conf-path is unused on gokrazy; the appliance operates without resolv.conf",
			"",
			path,
			"delete system dns resolv-conf-path",
		)}
	case host.PlatformSystemd, host.PlatformPlainLinux:
		if path == gokrazyResolvConfPath {
			return []diagnostic.Diagnostic{platformMismatch(
				"DNS resolv-conf-path uses /tmp/resolv.conf on "+ctx.Platform.Type.String(),
				linuxResolvConfPath,
				path,
				"set system dns resolv-conf-path /etc/resolv.conf",
			)}
		}
	default:
		return nil
	}
	return nil
}

// effectiveResolvConfPath answers the resolv-conf-path leaf as written, or
// empty (writing disabled, the YANG default) when the config carries none.
func effectiveResolvConfPath(tree *config.Tree) string {
	if sysBlock := tree.GetContainer("system"); sysBlock != nil {
		if dns := sysBlock.GetContainer("dns"); dns != nil {
			if value, ok := dns.Get("resolv-conf-path"); ok {
				return value
			}
		}
	}
	return ""
}

// platformMismatch builds the resolv.conf finding: the path the config names
// against the one the platform expects, with the exact command that fixes it.
func platformMismatch(message, expected, actual, fix string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     codeConfigPlatformMismatch,
		Severity: diagnostic.SeverityWarning,
		Message:  message,
		Path:     "system/dns/resolv-conf-path",
		Expected: expected,
		Actual:   actual,
		Fix:      fix,
	}
}
