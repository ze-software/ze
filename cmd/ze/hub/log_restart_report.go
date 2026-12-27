// Design: docs/guide/logging.md -- doctor-log-syslog-restart comparison and commit warning
// Related: register_log_syslog_doctor.go -- runtime doctor check registration
// Related: main.go -- recordBootSystemLog at startup
// Related: main_reload.go -- reconcileLogSyslogRestartFromTree after accepted reload

package hub

import (
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/cli"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fixRunRequestRestart = "run request restart"
	envKeySyslogHost     = "ze.system.log.syslog.host"
	envKeySyslogFacility = "ze.system.log.syslog.facility"
	envKeySyslogBlock    = "ze.system.log.syslog"
	envKeyLogBuffer      = "ze.system.log.buffer"
	envKeyLogBlock       = "ze.system.log"
	envKeyBootstrapDest  = "ze.log.destination"
	envKeyBootstrapSrc   = "ze.log.source-address"
)

// logOutputsSnapshot is the normalized comparison view of `system log` outputs
// recorded at boot and compared against the configuration after each accepted
// reload.
type logOutputsSnapshot struct {
	configured     bool
	stderr         slogutil.StreamOutputConfig
	stdout         slogutil.StreamOutputConfig
	kmsg           slogutil.KmsgOutputConfig
	buffer         slogutil.BufferConfig
	syslogEnabled  bool
	syslogFacility string
	syslogLocal    bool
	syslogSockets  []string
	syslogHosts    []slogutil.SyslogHostConfig
	bootstrapDest  string
	bootstrapSrc   string
}

func snapshotFromSystemLog(cfg slogutil.SystemLogConfig, bootstrapDest, bootstrapSrc string) logOutputsSnapshot {
	def := slogutil.DefaultSystemLogConfig()
	snap := logOutputsSnapshot{
		configured:     cfg.Configured,
		stderr:         cfg.Stderr,
		stdout:         cfg.Stdout,
		kmsg:           cfg.Kmsg,
		buffer:         cfg.Buffer,
		syslogEnabled:  cfg.Syslog.Enabled,
		syslogFacility: strings.ToLower(strings.TrimSpace(cfg.Syslog.Facility)),
		syslogLocal:    cfg.Syslog.Local,
		bootstrapDest:  strings.TrimSpace(bootstrapDest),
		bootstrapSrc:   strings.TrimSpace(bootstrapSrc),
	}
	if !cfg.Configured {
		snap.stderr = def.Stderr
		snap.stdout = def.Stdout
		snap.kmsg = def.Kmsg
		snap.buffer = def.Buffer
		snap.syslogFacility = def.Syslog.Facility
	}
	if snap.buffer.MaxEntries <= 0 {
		snap.buffer.MaxEntries = def.Buffer.MaxEntries
	}
	if snap.buffer.MaxMemory == 0 {
		snap.buffer.MaxMemory = def.Buffer.MaxMemory
	}
	if snap.stderr.Color == "" {
		snap.stderr.Color = slogutil.ColorModeAuto
	}
	if snap.stdout.Color == "" {
		snap.stdout.Color = slogutil.ColorModeAuto
	}
	if snap.syslogFacility == "" {
		snap.syslogFacility = def.Syslog.Facility
	}
	if snap.syslogEnabled {
		if len(cfg.Syslog.Sockets) > 0 {
			snap.syslogSockets = make([]string, 0, len(cfg.Syslog.Sockets))
			for _, s := range cfg.Syslog.Sockets {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					snap.syslogSockets = append(snap.syslogSockets, trimmed)
				}
			}
			slices.Sort(snap.syslogSockets)
			snap.syslogSockets = slices.Compact(snap.syslogSockets)
		}
		if len(cfg.Syslog.Hosts) > 0 {
			snap.syslogHosts = make([]slogutil.SyslogHostConfig, 0, len(cfg.Syslog.Hosts))
			for _, h := range cfg.Syslog.Hosts {
				addr := strings.TrimSpace(h.Address)
				if addr == "" {
					continue
				}
				port := h.Port
				if port == 0 {
					port = slogutil.DefaultSyslogPort
				}
				fac := strings.ToLower(strings.TrimSpace(h.Facility))
				if fac == snap.syslogFacility {
					fac = ""
				}
				snap.syslogHosts = append(snap.syslogHosts, slogutil.SyslogHostConfig{
					Address:         addr,
					Port:            port,
					SourceAddress:   strings.TrimSpace(h.SourceAddress),
					Facility:        fac,
					NetworkInstance: slogutil.NormalizeSyslogNetworkInstance(h.NetworkInstance),
				})
			}
			slices.SortFunc(snap.syslogHosts, compareSyslogHosts)
		}
	}
	snap.applyBootstrapDestination()
	return snap
}

// applyBootstrapDestination folds ze.log.destination (+ ze.log.source-address)
// into the normalized effective syslog targets so identical effective outputs
// never compare unequal and describeSyslogTargets renders the exact same set.
func (s *logOutputsSnapshot) applyBootstrapDestination() {
	if s.bootstrapDest == "" {
		return
	}
	switch slogutil.ClassifySyslogDestination(s.bootstrapDest) {
	case slogutil.SyslogDestIgnore:
		s.bootstrapDest = ""
		s.bootstrapSrc = ""
	case slogutil.SyslogDestLocal:
		s.syslogEnabled = true
		s.syslogLocal = true
	case slogutil.SyslogDestUnix:
		s.syslogEnabled = true
		if !slices.Contains(s.syslogSockets, s.bootstrapDest) {
			s.syslogSockets = append(s.syslogSockets, s.bootstrapDest)
			slices.Sort(s.syslogSockets)
		}
	case slogutil.SyslogDestHost:
		if _, err := slogutil.ParseSyslogSource(s.bootstrapSrc); err != nil {
			// Unusable source-address (or non-socket keyword without source):
			// slogutil opens no bootstrap network socket for this destination.
			s.bootstrapDest = ""
			s.bootstrapSrc = ""
			return
		}
		host, port, ok := parseBootstrapHostPort(s.bootstrapDest)
		if !ok {
			s.bootstrapDest = ""
			s.bootstrapSrc = ""
			return
		}
		s.syslogEnabled = true
		s.upsertBootstrapHost(host, port, s.bootstrapSrc)
	}
}

func (s *logOutputsSnapshot) upsertBootstrapHost(host string, port uint16, src string) {
	for i := range s.syslogHosts {
		if s.syslogHosts[i].Address == host && s.syslogHosts[i].Port == port {
			s.syslogHosts[i].SourceAddress = src
			slices.SortFunc(s.syslogHosts, compareSyslogHosts)
			return
		}
	}
	s.syslogHosts = append(s.syslogHosts, slogutil.SyslogHostConfig{
		Address:       host,
		Port:          port,
		SourceAddress: src,
	})
	slices.SortFunc(s.syslogHosts, compareSyslogHosts)
}

func parseBootstrapHostPort(dest string) (host string, port uint16, ok bool) {
	if h, p, err := net.SplitHostPort(dest); err == nil {
		trimmed := strings.TrimSpace(h)
		if trimmed == "" {
			return "", 0, false
		}
		n, convErr := strconv.Atoi(p)
		if convErr != nil {
			return "", 0, false
		}
		if n < 1 {
			return "", 0, false
		}
		if n > 65535 {
			return "", 0, false
		}
		return trimmed, uint16(n), true
	}
	if strings.Contains(dest, ":") {
		if _, err := netip.ParseAddr(dest); err != nil {
			return "", 0, false
		}
	}
	return dest, slogutil.DefaultSyslogPort, dest != ""
}

func compareSyslogHosts(a, b slogutil.SyslogHostConfig) int {
	if a.Address != b.Address {
		return strings.Compare(a.Address, b.Address)
	}
	if a.Port != b.Port {
		if a.Port < b.Port {
			return -1
		}
		return 1
	}
	if a.SourceAddress != b.SourceAddress {
		return strings.Compare(a.SourceAddress, b.SourceAddress)
	}
	if a.Facility != b.Facility {
		return strings.Compare(a.Facility, b.Facility)
	}
	return strings.Compare(
		slogutil.NormalizeSyslogNetworkInstance(a.NetworkInstance),
		slogutil.NormalizeSyslogNetworkInstance(b.NetworkInstance),
	)
}

func (s *logOutputsSnapshot) hasActiveSyslog() bool {
	if !s.syslogEnabled {
		return false
	}
	if s.syslogLocal {
		return true
	}
	if len(s.syslogSockets) > 0 {
		return true
	}
	return len(s.syslogHosts) > 0
}

func syslogOutputsEqual(running, configured *logOutputsSnapshot) bool {
	if !running.hasActiveSyslog() && !configured.hasActiveSyslog() {
		return true
	}
	if running.hasActiveSyslog() != configured.hasActiveSyslog() {
		return false
	}
	if running.syslogLocal != configured.syslogLocal {
		return false
	}
	if running.syslogFacility != configured.syslogFacility {
		return false
	}
	if !slices.Equal(running.syslogSockets, configured.syslogSockets) {
		return false
	}
	return slices.Equal(running.syslogHosts, configured.syslogHosts)
}

func streamOutputsEqual(a, b *logOutputsSnapshot) bool {
	return a.stderr == b.stderr && a.stdout == b.stdout && a.kmsg == b.kmsg
}

// logRestartTracker holds the daemon's boot-time active `system log` outputs
// and the latest comparison against the committed configuration. Safe for
// concurrent use.
type logRestartTracker struct {
	mu             sync.Mutex
	initialized    bool
	running        logOutputsSnapshot
	bootConfigured logOutputsSnapshot
	activeWarning  string
	runningDesc    string
	configuredDesc string
	lastLogged     string
}

var logRestartState logRestartTracker

// recordBootSystemLog records the daemon's active boot-time `system log`
// outputs and compares them against the file's pre-override configuration so
// a boot-time env/CLI override that differs from the configuration is reported
// immediately under doctor-log-syslog-restart.
func recordBootSystemLog(running, configured slogutil.SystemLogConfig, bootstrapDest, bootstrapSrc string, logger *slog.Logger) {
	logRestartState.recordBoot(running, configured, bootstrapDest, bootstrapSrc, logger)
}

// reconcileLogSyslogRestartReport compares the running boot outputs against
// the newly accepted configuration's `system log` outputs, logging once per
// new difference and updating the doctor finding and commit warning.
func reconcileLogSyslogRestartReport(configured slogutil.SystemLogConfig, logger *slog.Logger) {
	logRestartState.reconcile(configured, logger)
}

// reconcileLogSyslogRestartFromTree extracts the file's pre-override
// `system log` configuration from parsedTree and reconciles the restart report.
func reconcileLogSyslogRestartFromTree(parsedTree *zeconfig.Tree, logger *slog.Logger) {
	if parsedTree == nil {
		return
	}
	configured, ok := parsedTree.ConfiguredSystemLog()
	if !ok {
		configured = zeconfig.ExtractSystemLogConfig(parsedTree)
	}
	reconcileLogSyslogRestartReport(configured, logger)
}

// activeLogSyslogRestartWarnings returns the current doctor-log-syslog-restart
// advisory warning for live SSH and web commit answers, or nil when clean.
func activeLogSyslogRestartWarnings() []string {
	return logRestartState.warnings()
}

// registerLogSyslogCommitWarnings wires the hub's restart warning provider into
// the shared CLI/web commit answer path and returns a one-shot restore function.
func registerLogSyslogCommitWarnings() func() {
	return cli.RegisterPostReloadCommitWarnings(activeLogSyslogRestartWarnings)
}

// resetLogRestartReport clears recorded boot and reload restart state (on
// daemon shutdown or between unit tests).
func resetLogRestartReport() {
	logRestartState.reset()
}

// checkLogSyslogRestart is the runtime doctor check reporting
// doctor-log-syslog-restart whenever the committed `system log` outputs differ
// from what the running daemon booted with.
func checkLogSyslogRestart(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	warning := logRestartState.currentWarning()
	if warning == "" {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Severity: diagnostic.SeverityWarning,
		Code:     codeDoctorLogSyslogRestart,
		Message:  warning,
		Fix:      fixRunRequestRestart,
	}}
}

func (t *logRestartTracker) reset() {
	t.mu.Lock()
	t.initialized = false
	t.running = logOutputsSnapshot{}
	t.bootConfigured = logOutputsSnapshot{}
	t.activeWarning = ""
	t.runningDesc = ""
	t.configuredDesc = ""
	t.lastLogged = ""
	t.mu.Unlock()
}

func (t *logRestartTracker) recordBoot(running, configured slogutil.SystemLogConfig, bootstrapDest, bootstrapSrc string, logger *slog.Logger) {
	runSnap := snapshotFromSystemLog(running, bootstrapDest, bootstrapSrc)
	cfgSnap := snapshotFromSystemLog(configured, "", "")

	t.mu.Lock()
	t.initialized = true
	t.running = runSnap
	t.bootConfigured = cfgSnap
	t.activeWarning = ""
	t.runningDesc = ""
	t.configuredDesc = ""
	t.lastLogged = ""
	t.mu.Unlock()

	t.reconcile(configured, logger)
}

func (t *logRestartTracker) reconcile(configured slogutil.SystemLogConfig, logger *slog.Logger) {
	cfgSnap := snapshotFromSystemLog(configured, "", "")

	t.mu.Lock()
	if !t.initialized {
		t.mu.Unlock()
		return
	}
	warning, runningDesc, configuredDesc := compareLogOutputs(&t.running, &t.bootConfigured, &cfgSnap)
	t.activeWarning = warning
	t.runningDesc = runningDesc
	t.configuredDesc = configuredDesc
	shouldLog := warning != "" && warning != t.lastLogged
	if shouldLog {
		t.lastLogged = warning
	}
	if warning == "" {
		t.lastLogged = ""
	}
	t.mu.Unlock()

	if shouldLog && logger != nil {
		logger.Warn(warning,
			"code", codeDoctorLogSyslogRestart,
			"running", runningDesc,
			"configured", configuredDesc,
			"fix", fixRunRequestRestart,
		)
	}
}

func (t *logRestartTracker) currentWarning() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.activeWarning
}

func (t *logRestartTracker) warnings() []string {
	t.mu.Lock()
	warning := t.activeWarning
	t.mu.Unlock()
	if warning == "" {
		return nil
	}
	return []string{warning}
}

func compareLogOutputs(running, bootConfigured, configured *logOutputsSnapshot) (warning, runningDesc, configuredDesc string) {
	// A log setting that the configuration does not hold, and did not hold
	// when Ze started, counts as unchanged: a router whose log is set only by
	// environment variables gets no report.
	if !bootConfigured.configured && !configured.configured {
		return "", "", ""
	}

	if !syslogOutputsEqual(running, configured) {
		runningDesc = describeSyslogTargets(running, false)
		configuredDesc = describeSyslogTargets(configured, false)
		if runningDesc == configuredDesc {
			runningDesc = describeSyslogTargets(running, true)
			configuredDesc = describeSyslogTargets(configured, true)
		}
		envVar := selectSyslogEnvKey(running, configured)
		var tb textbuf.Buffer
		tb.Str(codeDoctorLogSyslogRestart).Str(": system log syslog still sends to ").
			Str(runningDesc).Str(" until Ze is restarted; the configuration says ").
			Str(configuredDesc).Str(". fix: ").Str(fixRunRequestRestart).
			Str(". If the environment or CLI that starts Ze sets ").Str(envVar).
			Str(", it wins over the configuration unless overridden on the CLI")
		return tb.String(), runningDesc, configuredDesc
	}

	if running.buffer != configured.buffer {
		runningDesc = describeBuffer(running.buffer)
		configuredDesc = describeBuffer(configured.buffer)
		var tb textbuf.Buffer
		tb.Str(codeDoctorLogSyslogRestart).Str(": system log buffer still uses ").
			Str(runningDesc).Str(" until Ze is restarted; the configuration says ").
			Str(configuredDesc).Str(". fix: ").Str(fixRunRequestRestart).
			Str(". If the environment or CLI that starts Ze sets ").Str(envKeyLogBuffer).
			Str(", it wins over the configuration unless overridden on the CLI")
		return tb.String(), runningDesc, configuredDesc
	}

	if !streamOutputsEqual(running, configured) {
		runningDesc = describeConsoleOutputs(running)
		configuredDesc = describeConsoleOutputs(configured)
		var tb textbuf.Buffer
		tb.Str(codeDoctorLogSyslogRestart).Str(": system log outputs still send to ").
			Str(runningDesc).Str(" until Ze is restarted; the configuration says ").
			Str(configuredDesc).Str(". fix: ").Str(fixRunRequestRestart).
			Str(". If the environment or CLI that starts Ze sets ").Str(envKeyLogBlock).
			Str(", it wins over the configuration unless overridden on the CLI")
		return tb.String(), runningDesc, configuredDesc
	}

	return "", "", ""
}

func selectSyslogEnvKey(running, configured *logOutputsSnapshot) string {
	if running.bootstrapDest != "" {
		if len(configured.syslogHosts) == 1 && !configured.syslogLocal && len(configured.syslogSockets) == 0 {
			h := configured.syslogHosts[0]
			if net.JoinHostPort(h.Address, strconv.Itoa(int(h.Port))) == running.bootstrapDest &&
				running.bootstrapSrc != h.SourceAddress {
				return envKeyBootstrapSrc
			}
		}
		return envKeyBootstrapDest
	}
	if !slices.Equal(running.syslogHosts, configured.syslogHosts) {
		return envKeySyslogHost
	}
	if running.syslogFacility != configured.syslogFacility {
		return envKeySyslogFacility
	}
	return envKeySyslogBlock
}

func describeSyslogTargets(snap *logOutputsSnapshot, includeDetail bool) string {
	if !snap.hasActiveSyslog() {
		return describeConsoleOutputs(snap)
	}
	var parts []string
	if snap.syslogEnabled {
		if snap.syslogLocal {
			parts = append(parts, "local")
		}
		parts = append(parts, snap.syslogSockets...)
		for _, h := range snap.syslogHosts {
			entry := net.JoinHostPort(h.Address, strconv.Itoa(int(h.Port)))
			if includeDetail {
				var detail []string
				if h.SourceAddress != "" {
					detail = append(detail, "source-address "+h.SourceAddress)
				}
				if h.Facility != "" {
					detail = append(detail, "facility "+h.Facility)
				}
				if ni := slogutil.NormalizeSyslogNetworkInstance(h.NetworkInstance); ni != "" {
					detail = append(detail, "network-instance "+ni)
				}
				if len(detail) > 0 {
					entry += " (" + strings.Join(detail, ", ") + ")"
				}
			}
			parts = append(parts, entry)
		}
	}
	if includeDetail && snap.syslogFacility != "" {
		parts = append(parts, "facility "+snap.syslogFacility)
	}
	return strings.Join(parts, ", ")
}

func describeBuffer(buf slogutil.BufferConfig) string {
	var tb textbuf.Buffer
	tb.Str("max-entries ").Int(int64(buf.MaxEntries)).Str(" max-memory ").Uint(buf.MaxMemory)
	return tb.String()
}

func describeConsoleOutputs(snap *logOutputsSnapshot) string {
	var parts []string
	if snap.stderr.Enabled {
		parts = append(parts, "standard error")
	}
	if snap.stdout.Enabled {
		parts = append(parts, "standard output")
	}
	if snap.kmsg.Enabled {
		parts = append(parts, "/dev/kmsg")
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}
