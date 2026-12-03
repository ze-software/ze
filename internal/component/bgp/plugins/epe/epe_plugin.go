// Design: docs/architecture/wire/nlri-bgpls.md -- native EPE plugin lifecycle

package epe

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const fixEPEShowDoctor = "ze show doctor"

func runEPEProducer(conn net.Conn) int {
	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()
	bus := registry.GetEventBus()
	if bus == nil {
		epeLogger.Error("native BGP EPE requires an internal plugin with the engine event bus",
			"code", diagnostic.CodeDoctorPluginExternalUnsupported)
		return 1
	}
	source := NewSource(bus)
	var (
		initialized       bool
		issues            *issuequeue.Queue
		unsubscribe       func()
		unsubscribeLabels func()
	)
	defer func() {
		if !initialized {
			return
		}
		// Unsubscribe before stopping the source, so a writer that opens
		// during teardown is not handed labels being withdrawn.
		if unsubscribeLabels != nil {
			unsubscribeLabels()
		}
		if unsubscribe != nil {
			unsubscribe()
		}
		stopEPESource(source)
		if issues != nil {
			issues.Stop()
		}
	}()
	p.OnBye(func(_ string) error {
		return source.Stop()
	})
	var configMu sync.Mutex
	var current, candidate, previous Config
	var staged, applied bool
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := ParseConfig(sections)
		if err != nil {
			return err
		}
		if !initialized {
			initialized = true
			issues = issuequeue.Start(p)
			unsubscribe = linkstateevents.Request.Subscribe(bus, func() {
				if err := source.Replay(); err != nil {
					reportEPEReplayFailure(issues, err)
				}
			})
			// A label writer that opens after EPE installed its labels (fib-vpp once
			// VPP connects, or after VPP restarted with an empty FIB) asks for them
			// again. The deferred unsubscribe runs before the deferred Stop, so a
			// writer that opens during teardown is not handed labels being withdrawn.
			unsubscribeLabels = mplsfib.ReplayRequest.Subscribe(bus, source.ReplayLabels)
		}
		if err := source.Configure(cfg); err != nil {
			return err
		}
		configMu.Lock()
		current = cfg
		configMu.Unlock()
		return nil
	})
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := ParseConfig(sections)
		if err != nil {
			return err
		}
		configMu.Lock()
		candidate, staged, applied = cfg, true, false
		configMu.Unlock()
		return nil
	})
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		configMu.Lock()
		if !staged {
			configMu.Unlock()
			return errors.New("BGP EPE apply without verified configuration")
		}
		previous, current, staged, applied = current, candidate, false, true
		cfg := current
		configMu.Unlock()
		return source.Configure(cfg)
	})
	p.OnConfigRollback(func(_ string) error {
		configMu.Lock()
		if applied {
			current, applied = previous, false
		}
		staged = false
		cfg := current
		configMu.Unlock()
		return source.Configure(cfg)
	})
	p.SetEventFormat("json")
	p.OnEvent(func(payload string) error {
		event, err := bgp.ParseEvent([]byte(payload))
		if err != nil {
			return err
		}
		if event.GetEventType() != rpc.EventKindState {
			return nil
		}
		return source.State(event)
	})
	p.OnAllPluginsReady(func() error {
		if err := source.Replay(); err != nil {
			reportEPEReplayFailure(issues, err)
			return err
		}
		return nil
	})
	// The bgp-epe-label-entries check reads the refusals EPE's own process
	// holds, so it is answered here.
	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		if name != labelEntriesCheckName {
			return nil, fmt.Errorf("unknown %s doctor check %s", Name, name)
		}
		return source.labelDoctorFindings(), nil
	})
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{WantsConfig: []string{configRoot},
		Sends:        epeBusSends(),
		Receives:     epeBusReceives(),
		DoctorChecks: []rpc.DoctorCheckDecl{labelEntriesCheckDecl}}); err != nil {
		epeLogger.Error("BGP EPE producer stopped", "error", err)
		return 1
	}
	return 0
}

// stopEPESource runs best-effort teardown when the EPE producer exits and logs
// any failure under doctor-internal-defect (AC-84).
func stopEPESource(source *Source) {
	if err := source.Stop(); err != nil {
		epeLogger.Error("BGP EPE teardown failed",
			"code", diagnostic.CodeDoctorInternalDefect,
			"error", err)
	}
}

// reportEPEReplayFailure logs and raises a transient error event under
// doctor-bgp-epe-replay-failed when EPE snapshot replay fails (AC-39).
func reportEPEReplayFailure(issues *issuequeue.Queue, err error) {
	var msg textbuf.Buffer
	msg.Str("BGP EPE snapshot replay failed, so consumers such as bgp-ls-export may lack current PeerNode SID entries: ").
		Err(err)
	detail := fitEPEReportMessage(msg.String())
	queued := issues.RaiseError(codeDoctorBGPEPEReplayFailed, Name, detail, fixEPEShowDoctor,
		func(cbErr error) {
			epeLogger.Warn("BGP EPE snapshot failure did not reach the daemon's report bus",
				"code", codeDoctorBGPEPEReplayFailed,
				"error", cbErr,
				"fix", fixEPEShowDoctor)
		})
	epeLogger.Error("BGP EPE snapshot failed",
		"code", codeDoctorBGPEPEReplayFailed,
		"error", err,
		"fix", fixEPEShowDoctor,
		issuequeue.Outcome(queued))
}

// fitEPEReportMessage truncates msg to rpc.ReportMessageMax on a UTF-8 rune boundary.
func fitEPEReportMessage(msg string) string {
	if len(msg) <= rpc.ReportMessageMax {
		return msg
	}
	cut := rpc.ReportMessageMax
	for cut > 0 && !utf8.RuneStart(msg[cut]) {
		cut--
	}
	return msg[:cut]
}
