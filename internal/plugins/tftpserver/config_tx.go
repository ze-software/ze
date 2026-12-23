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
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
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

// parseTFTPSections reads a delivery and refuses a config the server cannot
// run (verifyConfig). The plugin's transaction runs it at boot and on every
// reload, so a delivery that no config validator saw is refused too.
func parseTFTPSections(sections []sdk.ConfigSection) (tftpConfig, bool, error) {
	cfg, present, err := readTFTPSections(sections)
	if err != nil {
		return tftpConfig{}, present, err
	}
	if !present {
		return tftpConfig{}, false, nil
	}
	if err := verifyConfig(cfg); err != nil {
		return tftpConfig{}, true, err
	}
	return cfg, true, nil
}

// readTFTPSections reads service and policy sections in either order.
// present is false when the delivery carries no service section. It changes
// no state, so it is also the static verifier (verifyTFTPConfig). It does not
// run verifyConfig: validateTFTPServerTree answers those refusals.
func readTFTPSections(sections []sdk.ConfigSection) (tftpConfig, bool, error) {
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
	listeners, unresolved, err := bindTFTP(generation, cfg, sem, &s.limits, &s.access, &s.counters, s.log, s.issues, &s.dialLimiter, &s.readLimiter, !s.boot)
	if err != nil {
		generation.end(s.log)
		s.limits.Store(limitsOf(s.running))
		s.access.Store(accessPolicyOf(s.running))
		return s.restore(served, err)
	}
	s.reconcileResolveWarnings(unresolved)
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
// failed with cause, and answers the error install returns. Each binds the
// device it was bound to, with no new resolve: the selector can name another
// device by now, which the running config never served. A listener that binds
// serves again, so losing one interface does not close the others.
// When one cannot be bound, the running config is no longer what runs: the
// error wraps sdk.ErrRunningConfigLost and names each interface lost and
// why, and never says the running config was kept.
func (s *tftpServer) restore(served []tftpListener, cause error) error {
	var lost []error
	for _, previous := range served {
		conn, err := tftpListen(previous.device)
		if err != nil {
			lost = append(lost, fmt.Errorf("interface %q: %w", previous.iface, err))
			continue
		}
		s.listeners = append(s.listeners, tftpListener{iface: previous.iface, device: previous.device, conn: conn})
		go serveLimitedWithIssues(s.generation, conn, s.running.RootDirectory, s.sem, &s.limits, &s.access, &s.counters, s.log, s.issues, &s.dialLimiter, &s.readLimiter)
	}
	if len(lost) == 0 {
		return cause
	}
	return sdk.RunningConfigLost(fmt.Errorf("%w; binding the running interfaces again: %w", cause, errors.Join(lost...)),
		"the TFTP server could not apply the new config, and could not bind "+strconv.Itoa(len(lost))+
			" of the "+strconv.Itoa(len(served))+" interface(s) it served again, so they stopped serving",
		sdk.RunningConfigLostListenerFix)
}

// reconcileResolveWarnings clears the standing unresolved-interface warning of
// each interface that active does not hold: it is served now, or is no longer
// configured. A refused install does not call it, so an interface the boot left
// unbound keeps its warning.
func (s *tftpServer) reconcileResolveWarnings(active map[string]struct{}) {
	if s.issues != nil {
		for ifName := range s.resolveWarned {
			if _, stillWarned := active[ifName]; stillWarned {
				continue
			}
			subject := fitSubject(ifName, subjectIfaceFallback)
			failed := func(rErr error) {
				s.log.Warn("TFTP server could not clear the unresolved-interface warning on the daemon; check daemon health",
					"code", codeDoctorTFTPInterfaceUnresolved, "interface", ifName, "error", rErr, "fix", fixShowInterface)
			}
			if cErr := s.issues.ClearWarning(codeDoctorTFTPInterfaceUnresolved, subject, failed); cErr != nil {
				s.log.Warn("TFTP server could not queue the unresolved-interface warning clear; stale warning may persist",
					"code", codeDoctorTFTPInterfaceUnresolved, "interface", ifName, "fix", fixShowInterface, issuequeue.Outcome(cErr))
			}
		}
	}
	s.resolveWarned = active
}

// tftpListener is one bound listener, the listen-interface it serves and the
// kernel device it is bound to, which a refused reload binds again.
type tftpListener struct {
	iface  string
	device string
	conn   *net.UDPConn
}

// listenInterface resolves one listen-interface to its kernel device and binds
// it. A refusal of iface.ListenDevice is a *opererr.Error, the only error here
// of that type, and nothing is bound. A device this host does not have is
// syscall.ENODEV from the bind.
func listenInterface(name string) (tftpListener, error) {
	device, err := tftpBindDeviceFor(name)
	if err != nil {
		return tftpListener{}, err
	}
	conn, err := tftpListen(device)
	if err != nil {
		return tftpListener{}, err
	}
	return tftpListener{iface: name, device: device, conn: conn}, nil
}

// absentInterface explains a listen-interface whose device the host does not
// have, for warnUnresolved.
func absentInterface(name string, cause error) *opererr.Error {
	var problem, fix textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("service tftp-server cannot listen on interface ").Quoted(name).String(),
		"this host had no such interface when ze started. `ze show interface` lists the devices",
		fix.Str("delete service tftp-server listen-interface ").Str(name).Str(", or create the interface").String())
}

// warnUnresolved reports an interface the boot leaves unbound because it stands
// for no device ze can bind, in the log and as a standing warning on issues,
// which reconcileResolveWarnings clears.
func warnUnresolved(name string, refusal *opererr.Error, log *slog.Logger, issues *issuequeue.Queue) {
	// A commit that corrects only the interface section leaves the TFTP config
	// as it was, so no install follows it and the interface stays unbound.
	fix := refusal.Fix() + ", then restart ze unless you changed service tftp-server"
	var tb textbuf.Buffer
	msg := report.FitMessage(tb.Str(refusal.Problem()).Str(": ").Str(refusal.Why()).
		Str(". The TFTP server does not serve it. Cause: ").Err(refusal.Unwrap()).String())
	failed := func(qFail error) {
		log.Warn("TFTP server could not deliver the unresolved-interface warning to the daemon; check daemon health",
			"code", codeDoctorTFTPInterfaceUnresolved, "interface", name, "error", qFail, "fix", fixShowInterface)
	}
	qErr := issues.RaiseWarning(codeDoctorTFTPInterfaceUnresolved, fitSubject(name, subjectIfaceFallback), msg, fix, failed)
	log.Warn("TFTP server does not serve a listen interface",
		"code", codeDoctorTFTPInterfaceUnresolved, "interface", name, "why", refusal.Why(),
		"error", refusal.Unwrap(), "fix", fix, issuequeue.Outcome(qErr))
}

// bindTFTP binds a listener on every interface of cfg and serves each under
// generation. A disabled cfg binds nothing.
//
// strict is the reload mode: it binds every interface or none, and when one
// cannot be bound it closes the listeners already bound and returns an error
// naming the interface and the fix. Boot is not strict: it has no previous
// config to keep, and a configure error at boot fails the plugin and aborts
// the whole daemon start, so a failed interface is logged and the others
// serve. One that stands for no device ze can bind, by its selector, its
// length or its absence, is reported as a standing warning (warnUnresolved)
// and answered in the second result. A device ze's own `interface {}` config
// creates exists by then, because the server starts after the interface plugin
// (StartAfter in init); a device that appears later is served only after the
// next reload that changes this service.
func bindTFTP(generation *transferGeneration, cfg tftpConfig, sem chan struct{}, limits *atomic.Pointer[transferLimits], access *atomic.Pointer[sourceaccess.Policy], counters *sourceaccess.Counters, log *slog.Logger, issues *issuequeue.Queue, dialLimiter, readLimiter *tftpWarnLimiter, strict bool) ([]tftpListener, map[string]struct{}, error) {
	if !cfg.Enabled {
		return nil, nil, nil
	}
	var listeners []tftpListener
	unresolved := make(map[string]struct{})
	for _, ifName := range cfg.ListenInterfaces {
		ln, err := listenInterface(ifName)
		if err == nil {
			listeners = append(listeners, ln)
			continue
		}
		refusal, noDevice := errors.AsType[*opererr.Error](err)
		if strict {
			for _, bound := range listeners {
				closeLogged(bound.conn, log, "udp listener")
			}
			if noDevice {
				return nil, nil, refusal
			}
			return nil, nil, fmt.Errorf("tftpserver: cannot listen on interface %q: %w. "+
				"The TFTP server does not take this config.\n"+
				"Fix: name an interface that exists in service tftp-server listen-interface, or remove %q from it", ifName, err, ifName)
		}
		if errors.Is(err, syscall.ENODEV) {
			refusal, noDevice = absentInterface(ifName, err), true
		}
		if noDevice {
			unresolved[ifName] = struct{}{}
			warnUnresolved(ifName, refusal, log, issues)
			continue
		}
		log.Error("tftpserver: listen failed", "code", codeTFTPListen, "interface", ifName, "error", err,
			"fix", "run ze doctor, correct what it reports, then restart ze")
	}

	if len(listeners) == 0 {
		log.Error("tftpserver: no interfaces bound; server not serving",
			"interfaces", cfg.ListenInterfaces)
		return nil, unresolved, nil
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
	return listeners, unresolved, nil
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
