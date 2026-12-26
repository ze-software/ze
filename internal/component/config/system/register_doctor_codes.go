// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/config/system.

package system

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// CodeDoctorDNSNoServer is the doctor diagnostic code "doctor-dns-no-server".
	CodeDoctorDNSNoServer = "doctor-dns-no-server"
	// CodeDoctorDNSSourceEmpty is the doctor diagnostic code "doctor-dns-source-empty".
	CodeDoctorDNSSourceEmpty = "doctor-dns-source-empty"
	// CodeDoctorDNSSourceInterfaceSilent is the doctor diagnostic code "doctor-dns-source-interface-silent".
	CodeDoctorDNSSourceInterfaceSilent = "doctor-dns-source-interface-silent"
	// CodeDoctorDNSSourceSelfUnserved is the doctor diagnostic code "doctor-dns-source-self-unserved".
	CodeDoctorDNSSourceSelfUnserved = "doctor-dns-source-self-unserved"
	exampleDoctorJSON               = "ze doctor '|' json"
	exampleShowDoctor               = "ze show doctor"
	exampleShowSystemDNS            = "ze show system dns"
)

// codeConntrackProcfs names a netfilter sysctl tree that is absent or not
// writable. internal/core/diagnostic/codes.go declares it, so `ze show diagnostic
// doctor-conntrack-procfs` answers.
const codeConntrackProcfs = "doctor-conntrack-procfs"

// CodeDoctorConntrackHelperUnavailable and codeDoctorConntrackHelperUnknown
// report absent or indeterminate kernel conntrack helper modules configured
// under system conntrack module.
const (
	CodeDoctorConntrackHelperUnavailable = "doctor-conntrack-helper-unavailable"
	codeDoctorConntrackHelperUnknown     = "doctor-conntrack-helper-unknown"
)

// codeDoctorConntrackNATHelperUnavailable and
// codeDoctorConntrackNATHelperUnknown report an absent or indeterminate NAT
// companion (nf_nat_<helper>) of a conntrack helper listed under system
// conntrack module while a NAT rule translates. Every companion shares the
// pair, because the enrolments derive from conntrackHelpers.
const (
	codeDoctorConntrackNATHelperUnavailable = "doctor-conntrack-nat-helper-unavailable"
	codeDoctorConntrackNATHelperUnknown     = "doctor-conntrack-nat-helper-unknown"
)

// codeUpdateConfigIncompatible names a pre-upgrade configuration validation
// refusal by a staged release binary before publishing or restarting.
const codeUpdateConfigIncompatible = "doctor-update-config-incompatible"

// codeUpdateHistoryPersistFailed names a failure to persist the self-update
// history ring to the daemon's zefs store under meta/config/update-history.
const codeUpdateHistoryPersistFailed = "doctor-update-history-persist-failed"

// codeUpdateNoTrustedKey names an update-check configuration with no trusted
// Ed25519 public keys available (neither configured nor compiled-in).
const codeUpdateNoTrustedKey = "doctor-update-no-trusted-key"

// codeUpdatePackageManaged warns when system update-check auto-apply is
// enabled on a package-managed installation (deb, rpm, or homebrew) where
// self-updates are refused in favor of the host package manager.
const codeUpdatePackageManaged = "doctor-update-package-managed"

// codeUpdateSignatureInvalid names a remote update manifest that failed SSHSIG
// signature verification or lacked a signature.
const codeUpdateSignatureInvalid = "doctor-update-signature-invalid"

// codeImageVerificationInactive names a gokrazy appliance image whose
// /update/features endpoint does not advertise ze-signed.
const codeImageVerificationInactive = "doctor-image-verification-inactive"

// codeInstallMethod reports the detected installation method (deb, rpm,
// homebrew, or direct when no install-method marker exists).
const codeInstallMethod = "doctor-install-method"

// codeInstallMethodUnknown names an install-method marker file that holds an
// unrecognized value or cannot be read.
const codeInstallMethodUnknown = "doctor-install-method-unknown"

// codeZeHomeNotWritable names a versioned direct-install Ze home
// (<prefix>/lib/ze) that the ze service cannot write, blocking automatic
// updates.
const codeZeHomeNotWritable = "doctor-ze-home-not-writable"

// codeLauncherOutdated names a <prefix>/bin/ze launcher script whose contents
// differ from the running release's embedded launcher script.
const codeLauncherOutdated = "doctor-launcher-outdated"

// selfUpdateCode names self-update lifecycle notices raised on the report bus
// (available updates, server pause, minimum-version gate, staging, restart).
const selfUpdateCode = "self-update"

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        CodeDoctorDNSNoServer,
		Title:       "No usable DNS server for name lookups",
		Description: "One or more host names needed DNS resolution while Ze had no usable DNS server to ask (none configured or learned, configured system name-server entries state no source-address, or system dns-source excludes usable servers). Ze never reads /etc/resolv.conf. The finding lists up to 16 waiting names (counting any further names), names the exact cause, and gives the configuration commands (or fleet leave/commit/rejoin sequence on a managed device) that restore resolution. It clears automatically once Ze has a usable DNS server.",
		Examples:    []string{exampleShowDoctor, exampleShowSystemDNS, "ze show diagnostic doctor-dns-no-server"},
	},
	{
		Code:        CodeDoctorDNSSourceEmpty,
		Title:       "A dns-source list selected no resolver",
		Description: "A consumer's dns-source list (written, or its built-in default) names received, and the list selected no server, so that consumer offers no DNS resolver: no lease, router advertisement or PPP session has supplied one, and no later class in the list holds a usable server. Run show system dns to see the records and each selection. Add a fallback, for example set system name-server <address> source-address auto and the source configured, or check why no interface learned a resolver.",
		Examples:    []string{exampleShowDoctor, exampleShowSystemDNS},
	},
	{
		Code:        CodeDoctorDNSSourceInterfaceSilent,
		Title:       "A received-interface holds no learned resolver",
		Description: "A dns-source list narrows received to interfaces named under received-interface, and one of them holds no learned resolver record, so the list never selects from it. The interface may not have learned yet (no DHCP lease, no RA, no PPP session), or the name is wrong. Run show system dns to see which interfaces hold records, then correct the received-interface entry or bring the interface up.",
		Examples:    []string{exampleShowDoctor, exampleShowSystemDNS},
	},
	{
		Code:        CodeDoctorDNSSourceSelfUnserved,
		Title:       "A self DNS server is not served",
		Description: "A consumer hands Ze's own address to clients through the self source of its dns-source list (for a DHCP subnet, Ze's IPv4 address inside the subnet on the interface that serves it, which can differ from a configured server identifier; for an RA unit, the first global or unique-local IPv6 address Ze holds on the advertising unit, else the one a live prefix delegation gave it, never its link-local source; for an L2TP pool, the LNS's local IPCP address on the subscriber's PPP link), and no service dns-resolver listener answers on that address, so clients time out. Add a listener on that address, for example set service dns-resolver listener lan ip <address>, or remove self from that consumer's dns-source list.",
		Examples:    []string{exampleShowDoctor, exampleShowSystemDNS},
	},
	{
		Code:        codeConntrackProcfs,
		Title:       "Conntrack procfs unavailable",
		Description: "Conntrack tuning is configured but /proc/sys/net/netfilter/nf_conntrack_max is unavailable or not writable.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-conntrack-procfs"},
	},
	{
		Code:         CodeDoctorConntrackHelperUnavailable,
		Title:        "Conntrack helper kernel module unavailable",
		Description:  "A conntrack ALG helper is configured under system conntrack module, and the kernel lacks the corresponding nf_conntrack_<helper> support (CONFIG_NF_CONNTRACK_*). This is an ERROR: the daemon refuses to start. Remedy: load the named nf_conntrack_<helper> module or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-conntrack-helper-unavailable"},
		RelatedCodes: []string{codeDoctorConntrackHelperUnknown},
	},
	{
		Code:         codeDoctorConntrackHelperUnknown,
		Title:        "Conntrack helper kernel support could not be determined",
		Description:  "A conntrack ALG helper is configured under system conntrack module and its kernel capability probe gave no verdict because the kernel module and config sources could not be read. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-conntrack-helper-unknown"},
		RelatedCodes: []string{CodeDoctorConntrackHelperUnavailable},
	},
	{
		Code:         codeDoctorConntrackNATHelperUnavailable,
		Title:        "Conntrack helper NAT kernel module unavailable",
		Description:  "A conntrack ALG helper is configured under system conntrack module while a NAT rule translates, and the kernel lacks the helper's NAT companion, nf_nat_<helper> (CONFIG_NF_NAT_*), so connections the helper expects are not translated. Remedy: load the named nf_nat_<helper> module or boot a kernel with it built in, such as Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-conntrack-nat-helper-unavailable"},
		RelatedCodes: []string{codeDoctorConntrackNATHelperUnknown},
	},
	{
		Code:         codeDoctorConntrackNATHelperUnknown,
		Title:        "Conntrack helper NAT kernel support could not be determined",
		Description:  "A conntrack ALG helper is configured under system conntrack module while a NAT rule translates, and the probe of its NAT companion, nf_nat_<helper>, gave no verdict because the kernel module and config sources could not be read. The message carries the reason; ze doctor shows it.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-conntrack-nat-helper-unknown"},
		RelatedCodes: []string{codeDoctorConntrackNATHelperUnavailable},
	},
	{
		Code:        codeSystemHostNotApplied,
		Title:       "Kernel host name differs from system host",
		Description: "On the appliance, Ze sets the kernel host name from system host at start and on every reload. The kernel still carries another name, so setting it failed: the warn line in the log names the error and the fix.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-system-host-not-applied"},
	},
	{
		Code:        codeUpdateCheckUnreachable,
		Title:       "Update check URL unreachable",
		Description: "The configured firmware update-check URL did not respond to an HTTP HEAD probe within the timeout.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-update-check-unreachable"},
	},
	{
		Code:        codeUpdateConfigIncompatible,
		Title:       "Staged release refused the active configuration",
		Description: "Before publishing and restarting into a newly downloaded release, self-update validates the active configuration with the staged binary using ze config validate --local. The staged release refused the configuration, so staging was aborted, the staging directory was removed, and the running release continues serving unchanged. Correct the reported line (or run ze config migrate), then retry update system firmware apply.",
		Examples:    []string{exampleShowDoctor, "ze show system update history", "ze show diagnostic doctor-update-config-incompatible"},
	},
	{
		Code:        codeUpdateHistoryPersistFailed,
		Title:       "Update history failed to persist",
		Description: "The self-updater could not write the update event history to the daemon store under meta/config/update-history, so recent update events stay in memory and will not survive a daemon restart. Check store health and disk space with ze show data check.",
		Examples:    []string{exampleShowDoctor, "ze show data check", "ze show diagnostic doctor-update-history-persist-failed"},
	},
	{
		Code:        codeUpdateNoTrustedKey,
		Title:       "No trusted update signing key configured",
		Description: "system update-check has a URL configured, but neither trusted-key entries nor compiled-in Ze release keys are present. Ze refuses all updates until at least one ecdsa-sha2-nistp384 or ssh-mldsa-87 public key is trusted.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-update-no-trusted-key"},
	},
	{
		Code:  codeUpdatePackageManaged,
		Title: "Automatic binary self-update is incompatible with package-managed installs",
		Description: "system update-check auto-apply is enabled on a host where Ze is managed by a system package manager (deb, rpm, or homebrew) or carries an unreadable install-method marker. " +
			"Package-managed installs refuse in-place binary replacement to preserve package-database ownership and require upgrading through the host package manager instead. " +
			"Remove auto-apply from system update-check (`delete system update-check auto-apply`) and use the host package-manager upgrade command.",
		Examples: []string{exampleDoctorJSON, "ze show diagnostic doctor-update-package-managed"},
	},
	{
		Code:        codeUpdateSignatureInvalid,
		Title:       "Update manifest signature verification failed",
		Description: "The remote update manifest was missing a signature, signed by an untrusted key, or failed OpenSSH SSHSIG verification. Ze refused the manifest and did not download or advertise the update.",
		Examples:    []string{exampleShowDoctor, "ze show diagnostic doctor-update-signature-invalid"},
	},
	{
		Code:        codeImageVerificationInactive,
		Title:       "Appliance image signature verification is inactive",
		Description: "This gokrazy appliance image does not advertise the ze-signed feature on /update/features, so the device accepts unsigned OTA pushes until upgraded to a signed Ze image.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-image-verification-inactive"},
	},
	{
		Code:        codeInstallMethod,
		Title:       "Installation method",
		Description: "Reports how this Ze installation is managed: deb, rpm, homebrew, or direct when no <prefix>/share/ze/install-method marker is present.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-install-method"},
	},
	{
		Code:        codeInstallMethodUnknown,
		Title:       "Install-method marker unknown or unreadable",
		Description: "The <prefix>/share/ze/install-method marker file holds an unrecognized value or cannot be read. Ze refuses self-update fail-closed until the marker is repaired by reinstalling the package or removing the invalid file.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-install-method-unknown"},
	},
	{
		Code:        codeZeHomeNotWritable,
		Title:       "Ze home directory is not writable for automatic updates",
		Description: "On a direct versioned install (<prefix>/lib/ze), the Ze home directory is not writable by the ze service user, so automatic updates cannot stage and install new release directories there. Run sudo ze install systemd or transfer ownership of the Ze home to ze:ze.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-ze-home-not-writable"},
	},
	{
		Code:        codeLauncherOutdated,
		Title:       "Launcher script differs from the running release",
		Description: "The <prefix>/bin/ze launcher script differs from the running release's embedded launcher text (for example after an unprivileged self-update installed a newer release directory). Refresh the launcher as root.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-launcher-outdated"},
	},
	{
		Code:        selfUpdateCode,
		Title:       "Self-update lifecycle status",
		Description: "The self-updater raised a status notice on the report bus: a signed update is available, paused by the server, blocked by a minimum-version prerequisite, waiting for spread or maintenance window, staged, or restarting.",
		Examples:    []string{"ze show system update", exampleShowDoctor},
	},
}

var doctorEventCodes = []diagnostic.EventCode{
	{Code: CodeDoctorDNSNoServer},
	{Code: codeUpdateConfigIncompatible},
	{Code: codeUpdateHistoryPersistFailed},
	{Code: codeUpdateSignatureInvalid},
	{Code: selfUpdateCode},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: system: doctor code registration refused: " + err.Error())
		}
	}
	for _, event := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: system: doctor event code registration refused: " + err.Error())
		}
	}
}
