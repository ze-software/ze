// Design: docs/architecture/provisioning/tftp-server.md -- TFTP server plugin registration

package tftpserver

import (
	"log/slog"
	"net"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	tftpyang "github.com/ze-software/ze/internal/plugins/tftpserver/yang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	configRootService     = "service"
	tftpServiceBlock      = "service/tftp-server"
	tftpServerServiceName = "tftp-server"
)

var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	loggerPtr.Store(slogutil.DiscardLogger())

	// StartAfter: the server binds each listen-interface in its Stage 2
	// configure, and the interface plugin creates the VLANs, bridges and dummies
	// of ze's own `interface {}` config in its own Stage 2 configure, so the
	// server starts in a later tier whenever both run. It is an order, not a
	// dependency: a config with no `interface` section does not load interface.
	reg := registry.Registration{
		Name:                    "tftpserver",
		Description:             "TFTP server: read-only file serving for PXE boot (RFC 1350, RFC 2347 option negotiation)",
		Features:                "yang",
		YANG:                    tftpyang.ZeTFTPServerConf,
		ConfigRoots:             []string{configRootService},
		ConfigReads:             []string{policy.RootName},
		StartAfter:              []string{"interface"},
		InProcessConfigVerifier: verifyTFTPConfig,
		RunEngine:               runTFTPServerPlugin,
		// The listeners bind the device iface.ListenDevice answers, from the
		// selector table and backend the interface plugin holds in the daemon.
		RunsInProcessOnly: true,
	}
	reg.ConfigureEngineLogger = func(loggerName string) {
		l := slogutil.Logger(loggerName)
		if l != nil {
			loggerPtr.Store(l)
		}
	}
	reg.ConfigureMetrics = func(metricsRegistry metrics.Registry) {
		tftpGuard.SetMetricsRegistry(metricsRegistry)
		setMetricsRegistry(metricsRegistry)
	}
	if err := config.RegisterServiceBlock(tftpServiceBlock, "tftp-server"); err != nil {
		panic("BUG: tftpserver: service block registration failed: " + err.Error())
	}
	if err := config.RegisterScopedTreeValidator("tftp-server", tftpServiceBlock, validateTFTPServerTree); err != nil {
		panic("BUG: tftpserver: tree validator registration failed: " + err.Error())
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: tftpserver: registration failed: " + err.Error())
	}
}

// verifyTFTPConfig is the static verifier: it answers what the sections do not
// decode or parse. validateTFTPServerTree answers the rest, so a validate that
// runs both prints each refusal once.
func verifyTFTPConfig(sections []sdk.ConfigSection) error {
	_, _, err := readTFTPSections(sections)
	return err
}

func runTFTPServerPlugin(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("tftpserver plugin starting")

	p := sdk.NewWithConn("tftpserver", conn)
	defer closeLogged(p, log, "plugin conn")

	var (
		issuesOnce sync.Once
		issuesPtr  atomic.Pointer[issuequeue.Queue]
	)
	ensureIssues := func() *issuequeue.Queue {
		issuesOnce.Do(func() {
			issuesPtr.Store(issuequeue.Start(p))
		})
		return issuesPtr.Load()
	}
	// Report-bus queue over the SDK connection; Stop runs after srv.stop()
	// closes listeners and ends transfers, and before closeLogged(p, ...).
	defer func() {
		if q := issuesPtr.Load(); q != nil {
			q.Stop()
		}
	}()

	srv := &tftpServer{
		log:      log,
		counters: sourceaccess.Counters{Report: countSourceRefusal},
	}
	tx := sdk.NewConfigTx(tftpConfig{}, parseTFTPSections, srv.install)
	tx.Register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if srv.issues == nil {
			srv.issues = ensureIssues()
		}
		return srv.configureAtBoot(tx, sections)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootService},
		VerifyBudget: 2,
		ApplyBudget:  5,
	}); err != nil {
		log.Error("tftpserver plugin failed", "error", err)
		srv.stop()
		return 1
	}

	srv.stop()
	log.Info("tftpserver plugin stopped")
	return 0
}

type closer interface {
	Close() error
}

func closeLogged(c closer, log *slog.Logger, what string) {
	// refuse-by-default: guards runTFTPServerPlugin -- teardown/reload close
	if err := c.Close(); err != nil {
		log.Debug("tftpserver: close failed", "what", what, "error", err)
	}
}

// bindDeviceFor answers the kernel device the listener of ifName binds with
// SO_BINDTODEVICE, or the *opererr.Error of a selector that names no single
// present device, and then no device: TFTP has no login, so the server never
// listens on a device the operator did not choose.
func bindDeviceFor(ifName string) (string, error) {
	return iface.ListenDevice(tftpServerServiceName, ifName)
}
