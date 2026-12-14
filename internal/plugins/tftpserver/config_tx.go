// Design: docs/architecture/config/transaction-protocol.md -- a plugin's verify, apply and rollback of one parsed config
// Related: register.go -- runTFTPServerPlugin, which registers the transaction

package tftpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	fixShowDoctor           = "ze show doctor"
	fixShowInterface        = "ze show interface"
	subjectIfaceFallback    = "tftp-interface"
	subjectTransferDial     = "transfer-dial"
	subjectFileReadFallback = "tftp-file"

	tftpWarnInterval = time.Minute
)

func fitSubject(s, fallback string) string {
	if s == "" {
		return fallback
	}
	if len(s) <= rpc.ReportSubjectMax {
		return s
	}
	cut := rpc.ReportSubjectMax
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// tftpWarnLimiter bounds per-server transfer warnings and report-bus raises
// to at most one per tftpWarnInterval. Safe for concurrent use.
type tftpWarnLimiter struct {
	lastUnixNano atomic.Int64
}

func (l *tftpWarnLimiter) allow() bool {
	now := time.Now().UnixNano()
	for {
		prev := l.lastUnixNano.Load()
		if prev != 0 {
			if time.Duration(now-prev) < tftpWarnInterval {
				return false
			}
		}
		if l.lastUnixNano.CompareAndSwap(prev, now) {
			return true
		}
	}
}

// parseTFTPSections reads service and policy sections in either order.
// present is false when the delivery carries no service section. It changes
// no state, so it is also the static verifier (verifyTFTPConfig).
func parseTFTPSections(sections []sdk.ConfigSection) (tftpConfig, bool, error) {
	var service map[string]any
	var groups policygroup.Lookup
	var present bool
	for _, s := range sections {
		if s.Root != configRootService && s.Root != policy.RootName {
			continue
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return tftpConfig{}, true, fmt.Errorf("tftpserver: decode %s: %w", s.Root, err)
		}
		if s.Root == configRootService {
			service = root
			present = true
			continue
		}
		section := configvalue.Section(policy.RootName, root)
		if section == nil {
			// The engine delivers {} when the last policy was removed.
			section = map[string]any{}
		}
		groups = policygroup.FromSection(section)
	}
	if !present {
		return tftpConfig{}, false, nil
	}
	cfg, err := parseConfigMap(service, groups)
	if err != nil {
		return tftpConfig{}, true, fmt.Errorf("tftpserver: %w", err)
	}
	if err := verifyConfig(cfg); err != nil {
		return tftpConfig{}, true, err
	}
	return cfg, true, nil
}

// tftpListen is the per-device listener factory and tftpBindDeviceFor resolves
// a logical interface name to its kernel device (vars so tests can stub bind
// and resolution without privileges or a real interface).
var (
	tftpListen        = listenTFTP
	tftpBindDeviceFor = bindDeviceFor
)

// tftpServer is the running TFTP server: one listener per bound interface,
// the semaphore that bounds its transfers, and the generation every transfer
// it started runs under. It is written only by install, which sdk.ConfigTx
// serializes, and by stop after Run returned. Not safe for concurrent use on
// its own.
type tftpServer struct {
	// running is the config the listeners serve, which a failed install
	// binds again.
	running tftpConfig
	// boot is true only while the Stage 2 configure installs, whose binds
	// are not strict (bindTFTP).
	boot      bool
	listeners []tftpListener
	sem       chan struct{}
	// generation ends when a new config serves or the server stops, which
	// cuts every transfer started under the running config. It is nil until
	// the first install, and endTransfers names that guard.
	generation *transferGeneration
	// limits holds the transfer limits of the running config, which each
	// listener reads when a request arrives. An install that changes only
	// limits or source access swaps these values and keeps the listeners and
	// in-flight transfers.
	limits        atomic.Pointer[transferLimits]
	access        atomic.Pointer[sourceaccess.Policy]
	counters      sourceaccess.Counters
	log           *slog.Logger
	issues        *issuequeue.Queue
	resolveWarned map[string]struct{}
	dialLimiter   tftpWarnLimiter
	readLimiter   tftpWarnLimiter
}

// limitsOf answers the transfer limits cfg sets.
func limitsOf(cfg tftpConfig) *transferLimits {
	return &transferLimits{
		timeout:       time.Duration(cfg.Timeout) * time.Second,
		windowsizeMax: cfg.MaxWindowsize,
	}
}

// onlyLimitsChange reports whether cfg differs from the running config only in
// hot-swappable per-request settings (transfer limits or source access lists),
// while every interface of the running config is served: the listeners, the
// root directory, the semaphore, and in-flight transfers then stay.
func (s *tftpServer) onlyLimitsChange(cfg tftpConfig) bool {
	running := s.running
	if !running.Enabled {
		return false
	}
	if !cfg.Enabled {
		return false
	}
	if len(s.listeners) != len(running.ListenInterfaces) {
		return false
	}
	if running.RootDirectory != cfg.RootDirectory {
		return false
	}
	if running.MaxTransfers != cfg.MaxTransfers {
		return false
	}
	return slices.Equal(running.ListenInterfaces, cfg.ListenInterfaces)
}

// accessPolicyOf returns cfg.Access or an open policy when cfg.Access is nil.
func accessPolicyOf(cfg tftpConfig) *sourceaccess.Policy {
	if cfg.Access != nil {
		return cfg.Access
	}
	return openSourceAccessPolicy()
}

// install makes cfg the running config, or returns an error and leaves the
// running config serving. The listeners are closed and bound again with a
// new transfer semaphore and generation; a request that arrives during the
// swap is lost and the client retransmits it. Once the new listeners serve,
// the replaced generation is canceled, which cuts every transfer still in
// flight: no file is served from a root directory the operator replaced, and
// max-transfers holds at once. A disabled cfg stops serving the same way.
//
// When an interface of cfg cannot be bound, the replaced listeners are bound
// again under the replaced generation, so its transfers go on, and the error
// is returned, so the transaction rolls back. When one of those cannot be
// bound either, the error wraps sdk.ErrRunningConfigLost (restore), so the
// transaction's rollback installs the running config again or restarts the
// plugin.
//
// An install that changes only hot-swappable per-request settings (timeout,
// max-windowsize, or source access lists) stores them and keeps the listeners,
// the semaphore and the generation: no transfer is cut, a transfer in flight
// keeps the limits it started with, and the next request takes the new ones.
func (s *tftpServer) install(cfg tftpConfig) error {
	if s.onlyLimitsChange(cfg) {
		s.limits.Store(limitsOf(cfg))
		s.access.Store(accessPolicyOf(cfg))
		s.running = cfg
		s.log.Info("tftpserver: config applied",
			"timeout", cfg.Timeout, "max-windowsize", cfg.MaxWindowsize)
		return nil
	}
	served := s.listeners
	s.closeListeners()
	s.limits.Store(limitsOf(cfg))
	s.access.Store(accessPolicyOf(cfg))
	generation := newTransferGeneration()
	sem := make(chan struct{}, cfg.MaxTransfers)
	listeners, warnedIfaces, err := bindTFTP(generation, cfg, sem, &s.limits, &s.access, &s.counters, s.log, s.issues, &s.dialLimiter, &s.readLimiter, !s.boot)
	if err != nil {
		if len(warnedIfaces) > 0 {
			if s.resolveWarned == nil {
				s.resolveWarned = make(map[string]struct{}, len(warnedIfaces))
			}
			for ifName := range warnedIfaces {
				s.resolveWarned[ifName] = struct{}{}
			}
		}
		generation.end(s.log)
		s.limits.Store(limitsOf(s.running))
		s.access.Store(accessPolicyOf(s.running))
		return s.restore(served, err)
	}
	s.reconcileResolveWarnings(warnedIfaces)
	s.endTransfers()
	s.running, s.listeners, s.sem, s.generation = cfg, listeners, sem, generation
	if !cfg.Enabled {
		s.log.Debug("tftpserver: disabled in config")
		return nil
	}
	s.log.Info("tftpserver: config applied",
		"root-directory", cfg.RootDirectory, "max-transfers", cfg.MaxTransfers)
	return nil
}

// configureAtBoot runs the Stage 2 configure of tx with binds that are not
// strict, so an interface that cannot be bound at boot is logged and the
// daemon starts with the interfaces that can.
func (s *tftpServer) configureAtBoot(tx *sdk.ConfigTx[tftpConfig], sections []sdk.ConfigSection) error {
	s.boot = true
	defer func() { s.boot = false }()
	return tx.Configure(sections)
}

// restore binds again, one by one under the running generation and
// semaphore, the listeners that served before an install whose own listeners
// failed with cause, and answers the error install returns. A listener that
// binds serves again, so losing one interface does not close the others.
// When one cannot be bound, the running config is no longer what runs: the
// error wraps sdk.ErrRunningConfigLost and names each interface lost and
// why, and never says the running config was kept.
func (s *tftpServer) restore(served []tftpListener, cause error) error {
	var lost []error
	warnedIfaces := make(map[string]struct{})
	for _, previous := range served {
		conn, warned, err := listenInterface(previous.iface, s.log, s.issues)
		if warned {
			warnedIfaces[previous.iface] = struct{}{}
		}
		if err != nil {
			lost = append(lost, fmt.Errorf("interface %q: %w", previous.iface, err))
			continue
		}
		s.listeners = append(s.listeners, tftpListener{iface: previous.iface, conn: conn})
		go serveLimitedWithIssues(s.generation, conn, s.running.RootDirectory, s.sem, &s.limits, &s.access, &s.counters, s.log, s.issues, &s.dialLimiter, &s.readLimiter)
	}
	s.reconcileResolveWarnings(warnedIfaces)
	if len(lost) == 0 {
		return cause
	}
	return sdk.RunningConfigLost(fmt.Errorf("%w; binding the running interfaces again: %w", cause, errors.Join(lost...)),
		"the TFTP server could not apply the new config, and could not bind "+strconv.Itoa(len(lost))+
			" of the "+strconv.Itoa(len(served))+" interface(s) it served again, so they stopped serving",
		sdk.RunningConfigLostListenerFix)
}

// reconcileResolveWarnings clears any standing interface-resolve-fallback
// warning for interfaces that resolved cleanly or are no longer configured.
func (s *tftpServer) reconcileResolveWarnings(active map[string]struct{}) {
	if s.issues != nil {
		for ifName := range s.resolveWarned {
			if _, stillWarned := active[ifName]; stillWarned {
				continue
			}
			subject := fitSubject(ifName, subjectIfaceFallback)
			failed := func(rErr error) {
				s.log.Warn("TFTP server could not clear the interface-resolve warning on the daemon; check daemon health",
					"code", codeDoctorTFTPInterfaceResolveFallback, "interface", ifName, "error", rErr, "fix", fixShowInterface)
			}
			if cErr := s.issues.ClearWarning(codeDoctorTFTPInterfaceResolveFallback, subject, failed); cErr != nil {
				s.log.Warn("TFTP server could not queue the interface-resolve warning clear; stale warning may persist",
					"code", codeDoctorTFTPInterfaceResolveFallback, "interface", ifName, "fix", fixShowInterface, issuequeue.Outcome(cErr))
			}
		}
	}
	s.resolveWarned = active
}

// tftpListener is one bound listener and the interface it serves, which a
// refused reload binds again.
type tftpListener struct {
	iface string
	conn  *net.UDPConn
}

// listenInterface binds the TFTP listener of one logical interface. It
// resolves the name to its kernel device so SO_BINDTODEVICE binds the right
// interface when name != os device (os-name / mac-match selectors).
// Best-effort: when no iface backend is loaded -- the install/provision path
// configures the interface directly via netlink without starting the iface
// component -- bindDeviceFor returns the name verbatim, which is the kernel
// device in that case. Any other resolution error warns and raises a standing
// warning on issues.
func listenInterface(ifName string, log *slog.Logger, issues *issuequeue.Queue) (*net.UDPConn, bool, error) {
	device, rerr := tftpBindDeviceFor(ifName)
	warned := false
	if rerr != nil {
		if isNoBackendLoaded(rerr) {
			// refuse-by-default: guards bindTFTP -- no iface backend loaded on install/provision path; tftpListen validates and bindTFTP reports bind failure
			log.Debug("tftpserver: iface backend unavailable, binding by name",
				"interface", ifName, "device", device, "error", rerr)
		} else {
			warned = true
			subject := fitSubject(ifName, subjectIfaceFallback)
			msg := report.FitMessage("TFTP server could not resolve logical listen interface " + ifName +
				" and fell back to binding the literal interface name; if an os-name or mac-match selector maps it to another device, the listener may bind the wrong device. Cause: " + rerr.Error())
			failed := func(qFail error) {
				log.Warn("TFTP server could not deliver the interface-resolve warning to the daemon; check daemon health",
					"code", codeDoctorTFTPInterfaceResolveFallback, "interface", ifName, "error", qFail, "fix", fixShowInterface)
			}
			qErr := issues.RaiseWarning(codeDoctorTFTPInterfaceResolveFallback, subject, msg, fixShowInterface, failed)
			log.Warn("TFTP server could not resolve logical listen interface; fell back to binding the literal interface name",
				"code", codeDoctorTFTPInterfaceResolveFallback, "interface", ifName, "device", device,
				"error", rerr, "fix", fixShowInterface, issuequeue.Outcome(qErr))
		}
	}
	conn, err := tftpListen(device)
	return conn, warned, err
}

// bindTFTP binds a listener on every interface of cfg and serves each under
// generation. A disabled cfg binds nothing.
//
// strict is the reload mode: it binds every interface or none, and when one
// cannot be bound it closes the listeners already bound and returns an error
// naming the interface and the fix. Boot is not strict: it has no previous
// config to keep, and a configure error at boot fails the plugin and aborts
// the whole daemon start, so a failed interface is logged and the others
// serve. A device ze's own `interface {}` config creates exists by then,
// because the server starts after the interface plugin (StartAfter in init);
// a device that appears later is served only after the next reload.
func bindTFTP(generation *transferGeneration, cfg tftpConfig, sem chan struct{}, limits *atomic.Pointer[transferLimits], access *atomic.Pointer[sourceaccess.Policy], counters *sourceaccess.Counters, log *slog.Logger, issues *issuequeue.Queue, dialLimiter, readLimiter *tftpWarnLimiter, strict bool) ([]tftpListener, map[string]struct{}, error) {
	if !cfg.Enabled {
		return nil, nil, nil
	}
	var listeners []tftpListener
	warnedIfaces := make(map[string]struct{})
	for _, ifName := range cfg.ListenInterfaces {
		ln, warned, err := listenInterface(ifName, log, issues)
		if warned {
			warnedIfaces[ifName] = struct{}{}
		}
		if err != nil && !strict {
			log.Error("tftpserver: listen failed", "interface", ifName, "error", err)
			continue
		}
		if err != nil {
			for _, bound := range listeners {
				closeLogged(bound.conn, log, "udp listener")
			}
			return nil, warnedIfaces, fmt.Errorf("tftpserver: cannot listen on interface %q: %w. "+
				"The TFTP server does not take this config.\n"+
				"Fix: name an interface that exists in service tftp-server listen-interface, or remove %q from it", ifName, err, ifName)
		}
		listeners = append(listeners, tftpListener{iface: ifName, conn: ln})
	}

	if len(listeners) == 0 {
		log.Error("tftpserver: no interfaces bound; server not serving",
			"interfaces", cfg.ListenInterfaces)
		return nil, warnedIfaces, nil
	}
	for _, ln := range listeners {
		go serveLimitedWithIssues(generation, ln.conn, cfg.RootDirectory, sem, limits, access, counters, log, issues, dialLimiter, readLimiter)
	}
	log.Info("tftpserver: started",
		"root-directory", cfg.RootDirectory,
		"interfaces", cfg.ListenInterfaces,
		"listeners", len(listeners),
		"max-transfers", cfg.MaxTransfers,
		"timeout", cfg.Timeout,
		"max-windowsize", cfg.MaxWindowsize)
	return listeners, warnedIfaces, nil
}

// closeListeners closes every listener, which ends its serve loop.
func (s *tftpServer) closeListeners() {
	for _, ln := range s.listeners {
		closeLogged(ln.conn, s.log, "udp listener")
	}
	s.listeners = nil
}

// endTransfers ends the running generation, which closes the socket of every
// transfer it started before it returns. Before the first install no
// generation exists and no transfer runs, so there is nothing to cut.
func (s *tftpServer) endTransfers() {
	if s.generation == nil {
		return
	}
	s.generation.end(s.log)
}

// stop closes every listener and cuts every transfer. It MUST be called only
// after Run returned, when no install can run.
func (s *tftpServer) stop() {
	s.closeListeners()
	s.endTransfers()
	s.reconcileResolveWarnings(nil)
}
