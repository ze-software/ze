// Design: docs/architecture/cli/error-surface.md -- operator refusals for name resolution
// Related: lookup.go -- single name lookup and DNS client registration
// Related: internal/core/network/lookup.go -- package network re-exports

package source

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// NoServerReason classifies why Ze has no usable DNS server to ask for a name.
// The zero value is NoServerUnspecified and is rejected by NoServerError.
type NoServerReason uint8

const (
	// NoServerUnspecified is the invalid zero value.
	NoServerUnspecified NoServerReason = iota
	// NoServerNoneConfiguredOrLearned is the default daemon refusal: no DNS
	// server is configured and none has been learned.
	NoServerNoneConfiguredOrLearned
	// NoServerConfiguredSourceless means one or more configured name-server
	// entries state no source-address, so Ze is forbidden from asking them
	// (and no learned server is usable under system dns-source).
	NoServerConfiguredSourceless
	// NoServerLearnedOnlyWithConfigured means system dns-source uses learned
	// servers only, none is learned, and at least one usable configured server
	// exists.
	NoServerLearnedOnlyWithConfigured
	// NoServerLearnedOnlyWithoutConfigured means system dns-source uses
	// learned servers only, none is learned, and no usable configured server
	// exists.
	NoServerLearnedOnlyWithoutConfigured
	// NoServerConfiguredOnlyNoneConfigured means system dns-source uses
	// configured servers only, and none is configured.
	NoServerConfiguredOnlyNoneConfigured
	// NoServerOfflineCommand is an offline CLI command with no DNS server in
	// CLI flags, environment variables, or local ze.conf.
	NoServerOfflineCommand
	// NoServerManagedFirstStart is a managed device starting for the first
	// time with a hub written as a name and no stored DNS server.
	NoServerManagedFirstStart
)

const (
	exampleDNSServer        = "192.0.2.53"
	exampleHostIP           = "192.0.2.1"
	doesNotResolveSep       = " does not resolve: "
	daemonNoServerWhy       = "Ze asks only the DNS servers of its own configuration and those the network gave it"
	fleetFrozenWhySentence  = ". This device follows a hub, so it refuses a local change until it leaves the fleet"
	fixContinuationIndent   = "\n     "
	fixOrPrefix             = "\n or: "
	setNameServerPrefix     = "set system name-server "
	setNameServerAutoSuffix = " source-address auto"
	deleteDNSSourceFix      = "delete system dns-source"
)

// NoServerSpec describes the context needed to build the structured operator
// refusal returned when no DNS server is available for a name lookup.
type NoServerSpec struct {
	// Reason selects which refusal wording and fix apply. MUST NOT be
	// NoServerUnspecified.
	Reason NoServerReason

	// FirstSourcelessServer names the first configured system name-server entry
	// that states no source-address. Used by NoServerConfiguredSourceless and
	// NoServerLearnedOnlyWithoutConfigured; defaults to 192.0.2.53 when empty.
	FirstSourcelessServer string

	// FleetFrozen wraps a daemon refusal into the operational-prompt sequence
	// that leaves the fleet, commits the change, and rejoins.
	FleetFrozen bool

	// OfflineCommand is the command tail after "ze" for NoServerOfflineCommand
	// (for example "cli --host router1.example.net"). Defaults to
	// "cli --host <host>" when empty.
	OfflineCommand string

	// OfflineAddressCommand is the address-form alternative for
	// NoServerOfflineCommand (for example "ze cli --host 192.0.2.1"). Defaults
	// to "ze cli --host 192.0.2.1" when empty.
	OfflineAddressCommand string

	// ManagedServerFlag is the --server value supplied on first start of a
	// managed device (for example "hub.example.net:1791"). When non-empty,
	// NoServerManagedFirstStart preserves "--server <value>" in its fix.
	ManagedServerFlag string
}

// DaemonDNSState holds config-agnostic facts describing why the daemon's DNS
// server selection currently yields no usable server.
type DaemonDNSState struct {
	// UsesConfigured reports whether system dns-source includes configured servers.
	UsesConfigured bool
	// UsesReceived reports whether system dns-source includes learned servers.
	UsesReceived bool
	// HasUsableConfigured reports whether at least one configured name-server
	// entry carries a usable source-address.
	HasUsableConfigured bool
	// FirstSourcelessConfigured is the address of the first configured
	// name-server entry with no usable source-address, or empty when none exists.
	FirstSourcelessConfigured string
	// HasLearned reports whether at least one learned DNS server is present.
	HasLearned bool
	// FleetFrozen reports whether this device currently follows a hub and
	// refuses local configuration commits until it leaves the fleet.
	FleetFrozen bool
}

// ClassifyDaemonNoServer maps daemon DNS state (when zero servers are usable)
// to the corresponding NoServerSpec without importing configuration or fleet
// packages.
func ClassifyDaemonNoServer(state DaemonDNSState) NoServerSpec {
	spec := NoServerSpec{
		FirstSourcelessServer: state.FirstSourcelessConfigured,
		FleetFrozen:           state.FleetFrozen,
	}
	if isLearnedOnly(state) {
		if state.HasUsableConfigured {
			spec.Reason = NoServerLearnedOnlyWithConfigured
			return spec
		}
		spec.Reason = NoServerLearnedOnlyWithoutConfigured
		return spec
	}
	if hasBlockingSourcelessConfigured(state) {
		spec.Reason = NoServerConfiguredSourceless
		return spec
	}
	if isConfiguredOnly(state) {
		spec.Reason = NoServerConfiguredOnlyNoneConfigured
		return spec
	}
	spec.Reason = NoServerNoneConfiguredOrLearned
	return spec
}

func isLearnedOnly(state DaemonDNSState) bool {
	if !state.UsesReceived {
		return false
	}
	return !state.UsesConfigured
}

func hasBlockingSourcelessConfigured(state DaemonDNSState) bool {
	if !state.UsesConfigured {
		return false
	}
	if state.HasUsableConfigured {
		return false
	}
	return state.FirstSourcelessConfigured != ""
}

func isConfiguredOnly(state DaemonDNSState) bool {
	if !state.UsesConfigured {
		return false
	}
	return !state.UsesReceived
}

// NoServerError builds the structured *opererr.Error refusal for host under
// spec. It panics with BUG on empty host or NoServerUnspecified.
func NoServerError(host string, spec NoServerSpec) *opererr.Error {
	if host == "" {
		panic("BUG: network: NoServerError called with empty host")
	}
	switch spec.Reason {
	case NoServerUnspecified:
		panic("BUG: network: NoServerError called with NoServerUnspecified")
	case NoServerNoneConfiguredOrLearned:
		return buildDaemonNoServerError(
			host,
			"no DNS server is configured or learned",
			[]string{setNameServerAutoLine(exampleDNSServer)},
			spec.FleetFrozen,
		)
	case NoServerConfiguredSourceless:
		srv := serverOrExample(spec.FirstSourcelessServer)
		var cause textbuf.Buffer
		cause.Str("system name-server ").Str(srv).Str(" states no source-address")
		return buildDaemonNoServerError(
			host,
			cause.String(),
			[]string{setNameServerAutoLine(srv)},
			spec.FleetFrozen,
		)
	case NoServerLearnedOnlyWithConfigured:
		return buildDaemonNoServerError(
			host,
			"system dns-source uses learned servers only, and none is learned",
			[]string{deleteDNSSourceFix},
			spec.FleetFrozen,
		)
	case NoServerLearnedOnlyWithoutConfigured:
		srv := serverOrExample(spec.FirstSourcelessServer)
		return buildDaemonNoServerError(
			host,
			"system dns-source uses learned servers only, and none is learned",
			[]string{deleteDNSSourceFix, setNameServerAutoLine(srv)},
			spec.FleetFrozen,
		)
	case NoServerConfiguredOnlyNoneConfigured:
		return buildDaemonNoServerError(
			host,
			"system dns-source uses configured servers only, and none is configured",
			[]string{setNameServerAutoLine(exampleDNSServer)},
			spec.FleetFrozen,
		)
	case NoServerOfflineCommand:
		return buildOfflineNoServerError(host, spec)
	case NoServerManagedFirstStart:
		return buildManagedFirstStartNoServerError(host, spec.ManagedServerFlag)
	default:
		panic("BUG: network: unknown NoServerReason")
	}
}

func serverOrExample(server string) string {
	if server == "" {
		return exampleDNSServer
	}
	return server
}

func setNameServerAutoLine(server string) string {
	var tb textbuf.Buffer
	tb.Str(setNameServerPrefix).Str(server).Str(setNameServerAutoSuffix)
	return tb.String()
}

func buildDaemonNoServerError(host, cause string, configLines []string, fleetFrozen bool) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str(host).Str(doesNotResolveSep).Str(cause)

	var why textbuf.Buffer
	why.Str(daemonNoServerWhy)
	if fleetFrozen {
		why.Str(fleetFrozenWhySentence)
	}

	var fixLines []string
	if fleetFrozen {
		fixLines = make([]string, 0, len(configLines)+4)
		fixLines = append(fixLines, "request fleet disable", "configure")
		fixLines = append(fixLines, configLines...)
		fixLines = append(fixLines, "commit now", "run request fleet enable")
	} else {
		fixLines = configLines
	}

	return opererr.New(problem.String(), why.String(), strings.Join(fixLines, fixContinuationIndent))
}

func buildOfflineNoServerError(host string, spec NoServerSpec) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str(host).Str(doesNotResolveSep).Str("no DNS server is configured")

	addrCmd := spec.OfflineAddressCommand
	if addrCmd == "" {
		var tb textbuf.Buffer
		tb.Str("ze cli --host ").Str(exampleHostIP)
		addrCmd = tb.String()
	}

	subCmd := spec.OfflineCommand
	if subCmd == "" {
		var tb textbuf.Buffer
		tb.Str("cli --host ").Str(host)
		subCmd = tb.String()
	}

	var fix textbuf.Buffer
	fix.Str(addrCmd).
		Str(fixOrPrefix).
		Str(`ze --system-name-server "`).Str(exampleDNSServer).Str(` source-address auto" `).Str(subCmd).
		Str(fixOrPrefix).
		Str("ze config import-host-dns   (one-shot import into local ze.conf)")

	return opererr.New(
		problem.String(),
		"Ze does not use the DNS servers of this computer (/etc/resolv.conf)",
		fix.String(),
	)
}

func buildManagedFirstStartNoServerError(host, serverFlag string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str(host).Str(doesNotResolveSep).Str("no DNS server was given")

	var fix textbuf.Buffer
	fix.Str("ze ")
	if serverFlag != "" {
		fix.Str("--server ").Str(serverFlag).Byte(' ')
	}
	fix.Str(`--system-name-server "`).Str(exampleDNSServer).Str(` source-address auto" start`)

	return opererr.New(
		problem.String(),
		"this device has no configuration yet, so Ze knows no DNS server",
		fix.String(),
	)
}

// StripRefusalFix returns err's problem and explanation without any fix lines,
// so a caller that presents err under a fix of its own leaves no line of a
// single-line or multi-line lookup fix in the rendered text.
//
// It reads Problem and Why directly from *opererr.Error when present in err's
// chain, and parses rendered wire text (for example from a forked plugin) with
// opererr.FromRendered. It never uses opererr.WithoutFixes, which removes only
// the first line of a multi-line fix.
func StripRefusalFix(err error) string {
	if err == nil {
		return ""
	}
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		summary := formatOperErrWithoutFix(opErr)
		full := err.Error()
		rendered := opErr.Error()
		if prefix, found := strings.CutSuffix(full, rendered); found && prefix != "" {
			var tb textbuf.Buffer
			tb.Str(prefix).Str(summary)
			return tb.String()
		}
		return summary
	}
	if parsed, parseErr := opererr.FromRendered(err.Error()); parseErr == nil {
		return formatOperErrWithoutFix(parsed)
	}
	return err.Error()
}

func formatOperErrWithoutFix(opErr *opererr.Error) string {
	if opErr.Problem() == "" {
		return opErr.Error()
	}
	var tb textbuf.Buffer
	tb.Str(opErr.Problem())
	if why := opErr.Why(); why != "" {
		tb.Str(": ").Str(why)
	}
	if cause := opErr.Unwrap(); cause != nil {
		tb.Str(": ").Str(StripRefusalFix(cause))
	}
	return tb.String()
}
