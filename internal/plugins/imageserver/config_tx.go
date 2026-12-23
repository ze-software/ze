// Design: docs/architecture/config/transaction-protocol.md -- a plugin's verify, apply and rollback of one parsed config
// Related: register.go -- runImageServerPlugin, which registers the transaction

package imageserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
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
	fixShowDoctor       = "ze show doctor"
	subjectZefsFallback = "zefs-tmp"
)

func fitSubject(s string) string {
	if s == "" {
		return subjectZefsFallback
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

// Test seams for zefs database creation and temporary directory cleanup.
var (
	buildZefsDBFn = buildZefsDB
	removeAllFn   = os.RemoveAll
)

// parseImageSections is readImageSections with verifyConfig over the result,
// so the running plugin never installs a config the tree validator refuses
// (validateImageServerTree), whatever delivered it.
func parseImageSections(sections []sdk.ConfigSection) (imageConfig, bool, error) {
	cfg, present, err := readImageSections(sections)
	if err != nil {
		return imageConfig{}, present, err
	}
	if !present {
		return imageConfig{}, false, nil
	}
	if err := verifyConfig(cfg); err != nil {
		return imageConfig{}, true, err
	}
	return cfg, true, nil
}

// readImageSections reads service and policy sections in either order.
// present is false when the delivery carries no service section. It changes
// no state, so it is also the static verifier (verifyImageConfig).
func readImageSections(sections []sdk.ConfigSection) (imageConfig, bool, error) {
	var service map[string]any
	var groups policygroup.Lookup
	var present bool
	for _, s := range sections {
		if s.Root != configRootService && s.Root != policy.RootName {
			continue
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return imageConfig{}, true, fmt.Errorf("imageserver: decode %s: %w", s.Root, err)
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
		return imageConfig{}, false, nil
	}
	cfg, err := parseConfigMap(service, groups)
	if err != nil {
		return imageConfig{}, true, fmt.Errorf("imageserver: %w", err)
	}
	return cfg, true, nil
}

// imageServer is the running image server: one HTTP server per bound
// interface, and the temporary directory holding the zefs database when SSH
// credentials are configured. It is written only by install, which
// sdk.ConfigTx serializes, and by stop after Run returned. Not safe for
// concurrent use on its own.
type imageServer struct {
	// running is the config the servers serve, which a failed install binds
	// again.
	running imageConfig
	// boot is true only while the Stage 2 configure installs, whose binds
	// are not strict (bindImage).
	boot           bool
	httpServers    []imageListener
	accessCounters sourceaccess.Counters
	zefsDir        string
	zefsPath       string
	log            *slog.Logger
	issues         *issuequeue.Queue
}

// onlySourceAccessChange reports whether cfg differs from the running config
// solely in its source-access policy while every expected listener is already
// serving, so install can atomically swap the policy without rebinding or
// cutting active HTTP downloads.
func (s *imageServer) onlySourceAccessChange(cfg imageConfig) bool {
	if s.boot {
		return false
	}
	if !s.running.Enabled {
		return false
	}
	if !cfg.Enabled {
		return false
	}
	if len(s.httpServers) != len(s.running.ListenInterfaces) {
		return false
	}
	return s.running.equalWithoutAccess(cfg)
}

// install makes cfg the running config, or returns an error and leaves the
// running config serving. The zefs database is built first, in a new
// directory, so a failure there touches nothing that runs. Every HTTP server
// is then closed, with its active connections, so a download in flight is
// cut and the client retries it against the new config, and new servers are
// bound for cfg.
//
// When an interface of cfg cannot be resolved or bound, the replaced config's
// servers are bound again over its zefs database and the error is returned,
// so the transaction rolls back. When one of those cannot be bound either,
// the error wraps sdk.ErrRunningConfigLost (restore), so the transaction's
// rollback installs the running config again or restarts the plugin.
func (s *imageServer) install(cfg imageConfig) error {
	if s.accessCounters.Report == nil {
		s.accessCounters.Report = countSourceRefusal
	}
	if s.onlySourceAccessChange(cfg) {
		pol := imagePolicy(cfg)
		for _, srv := range s.httpServers {
			if srv.access != nil {
				srv.access.SetPolicy(pol)
			}
		}
		s.running = cfg
		s.log.Info("imageserver: source access policy updated", "listeners", len(s.httpServers))
		return nil
	}
	zefsDir, zefsPath, err := prepareZefs(cfg, s.log, s.issues)
	if err != nil && s.boot {
		// Boot has no previous config to keep: report and serve nothing,
		// as the daemon did before reload existed.
		s.log.Error("imageserver: not serving", "error", err)
		return nil
	}
	if err != nil {
		return err
	}
	served := s.httpServers
	s.closeServers()
	servers, err := bindImage(cfg, zefsPath, &s.accessCounters, s.log, !s.boot)
	if err != nil {
		removeZefsDir(zefsDir, s.log, s.issues)
		return s.restore(served, err)
	}
	removeZefsDir(s.zefsDir, s.log, s.issues)
	s.running, s.httpServers, s.zefsDir, s.zefsPath = cfg, servers, zefsDir, zefsPath
	if !cfg.Enabled {
		s.log.Debug("imageserver: disabled in config")
		return nil
	}
	s.log.Info("imageserver: config applied",
		"image-directory", cfg.ImageDirectory, "boot-directory", cfg.BootDirectory)
	if len(servers) == 0 {
		return nil
	}

	logAvailableFiles(s.log, "image-directory", cfg.ImageDirectory)
	logAvailableFiles(s.log, "boot-directory", cfg.BootDirectory)
	logServedImage(s.log, cfg.ImageDirectory)

	s.log.Info("imageserver: started",
		"interfaces", cfg.ListenInterfaces,
		"listeners", len(servers),
		"image-directory", cfg.ImageDirectory,
		"boot-directory", cfg.BootDirectory)
	return nil
}

// configureAtBoot runs the Stage 2 configure of tx with binds that are not
// strict, so an interface that cannot be bound at boot is logged and the
// daemon starts with the interfaces that can.
func (s *imageServer) configureAtBoot(tx *sdk.ConfigTx[imageConfig], sections []sdk.ConfigSection) error {
	s.boot = true
	defer func() { s.boot = false }()
	return tx.Configure(sections)
}

// restore binds again, one by one over the running zefs database, the
// servers that served before an install whose own servers failed with cause,
// and answers the error install returns. Each binds the address it served,
// with no new resolve. A server that binds serves again, so losing one
// interface does not close the others. When one cannot be bound, the running
// config is no longer what runs: the error wraps sdk.ErrRunningConfigLost and
// names each interface lost and why, and never says the running config was
// kept.
func (s *imageServer) restore(served []imageListener, cause error) error {
	var lost []error
	for _, previous := range served {
		srv, access, err := imageServeTarget(s.running, s.zefsPath, previous.target, &s.accessCounters)
		if err != nil {
			lost = append(lost, lostImageTarget(previous.target, s.running.ListenPort, err))
			continue
		}
		s.httpServers = append(s.httpServers, imageListener{Server: srv, access: access, target: previous.target})
	}
	if len(lost) == 0 {
		return cause
	}
	return sdk.RunningConfigLost(fmt.Errorf("%w; binding the running interfaces again: %w", cause, errors.Join(lost...)),
		"the image server could not apply the new config, and could not bind "+strconv.Itoa(len(lost))+
			" of the "+strconv.Itoa(len(served))+" interface(s) it served again, so they stopped serving",
		sdk.RunningConfigLostListenerFix)
}

// lostImageTarget names a served target restore could not bind again.
func lostImageTarget(target listenTarget, port int, err error) error {
	return fmt.Errorf("interface %q (%s): %w", target.iface, listenAddr(target.ip, port), err)
}

// prepareZefs builds the zefs database of cfg in a new temporary directory
// and answers the directory and the database path, both empty when cfg
// carries no SSH credentials.
func prepareZefs(cfg imageConfig, log *slog.Logger, issues *issuequeue.Queue) (dir, path string, err error) {
	if !cfg.Enabled {
		return "", "", nil
	}
	// No SSH user: the image carries no zefs database, which is not an error.
	if cfg.SSHUsername == "" {
		return "", "", nil
	}
	// No password hash: the same, since a user without one cannot log in.
	if cfg.SSHPasswordHash == "" {
		return "", "", nil
	}
	dir, err = os.MkdirTemp("", "imageserver-zefs-*")
	if err != nil {
		return "", "", fmt.Errorf("imageserver: cannot create the directory for the zefs database: %w. "+
			"The image server does not take this config.\n"+
			"Fix: make the system temporary directory writable", err)
	}
	path, err = buildZefsDBFn(dir, cfg.SSHUsername, cfg.SSHPasswordHash)
	if err != nil {
		if rmErr := removeAllFn(dir); rmErr != nil {
			reportZefsCleanupFailed(dir, rmErr, log, issues)
		}
		return "", "", fmt.Errorf("imageserver: cannot build the zefs database for SSH user %q: %w. "+
			"The image server does not take this config.\n"+
			"Fix: check the SSH username and password hash under service image-server", cfg.SSHUsername, err)
	}
	return dir, path, nil
}

// removeZefsDir removes a zefs directory prepareZefs made. An empty dir is
// none.
func removeZefsDir(dir string, log *slog.Logger, issues *issuequeue.Queue) {
	if dir == "" {
		return
	}
	if err := removeAllFn(dir); err != nil {
		reportZefsCleanupFailed(dir, err, log, issues)
	}
}

// reportZefsCleanupFailed warns and enqueues a report-bus error event when a
// temporary zefs staging directory cannot be removed.
func reportZefsCleanupFailed(dir string, err error, log *slog.Logger, issues *issuequeue.Queue) {
	if log == nil {
		log = loggerPtr.Load()
	}
	subject := fitSubject(dir)
	msg := report.FitMessage("Image server could not remove temporary zefs directory " + dir +
		"; stale staging files may remain in the system temporary directory until removed manually. Cause: " + err.Error())
	failed := func(rErr error) {
		log.Warn("Image server could not deliver the zefs-cleanup failure report to the daemon; check daemon health",
			"code", codeDoctorImageServerZefsCleanupFailed, "dir", dir, "error", rErr, "fix", fixShowDoctor)
	}
	qErr := issues.RaiseError(codeDoctorImageServerZefsCleanupFailed, subject, msg, fixShowDoctor, failed)
	log.Warn("Image server could not remove temporary zefs directory; stale staging files may remain in the system temporary directory",
		"code", codeDoctorImageServerZefsCleanupFailed, "dir", dir, "error", err, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
}

// closeServers closes every HTTP server, with its active connections.
func (s *imageServer) closeServers() {
	for _, srv := range s.httpServers {
		// refuse-by-default: guards imageServer.stop -- teardown/reload close of HTTP servers
		if err := srv.Close(); err != nil {
			s.log.Debug("imageserver: http close failed", "addr", srv.Addr, "error", err)
		}
	}
	s.httpServers = nil
}

// stop closes every HTTP server and removes the zefs directory. It MUST be
// called only after Run returned, when no install can run.
func (s *imageServer) stop() {
	s.closeServers()
	removeZefsDir(s.zefsDir, s.log, s.issues)
	s.zefsDir, s.zefsPath = "", ""
}
