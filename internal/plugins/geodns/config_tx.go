// Design: docs/architecture/config/transaction-protocol.md -- a plugin's verify, apply and rollback of one parsed config
// Related: register.go -- runGeoDNSPlugin, which registers the transaction

package geodns

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// parseGeoDNSSections reads service and policy in either order. present is
// false when the delivery carries no service section. It changes no state.
func parseGeoDNSSections(sections []sdk.ConfigSection) (geodnsConfig, bool, error) {
	var service map[string]any
	var groups policygroup.Lookup
	var present bool
	for _, s := range sections {
		if requested := s.Root == configRootService || s.Root == policy.RootName; !requested {
			continue
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return geodnsConfig{}, true, fmt.Errorf("geodns: decode %s: %w", s.Root, err)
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
		return geodnsConfig{}, false, nil
	}
	cfg, err := parseGeoDNS(service, groups)
	if err != nil {
		return geodnsConfig{}, true, fmt.Errorf("geodns: %w", err)
	}
	return cfg, true, nil
}

// registerGeoDNSConfigTx binds tx to the plugin's configure, verify, apply and
// rollback, counting a refused configure or verify in reloadTotal{error}.
// sdk.ConfigTx installs nothing when the parsed config equals the running one,
// so an edit elsewhere under service restarts no listener and counts nothing.
// The configure installs through in at boot, with lenient binds.
func registerGeoDNSConfigTx(p *sdk.Plugin, tx *sdk.ConfigTx[geodnsConfig], in *geodnsInstaller) {
	p.OnConfigure(countGeoDNSError(func(sections []sdk.ConfigSection) error {
		return in.configureAtBoot(tx, sections)
	}))
	p.OnConfigVerify(countGeoDNSError(tx.Verify))
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return tx.Apply() })
	p.OnConfigRollback(func(_ string) error { return tx.Rollback() })
}

func countGeoDNSError(step func([]sdk.ConfigSection) error) func([]sdk.ConfigSection) error {
	return func(sections []sdk.ConfigSection) error {
		err := step(sections)
		if err != nil {
			gmetrics().reloadTotal.With("error").Inc()
		}
		return err
	}
}

// geodnsInstaller makes a parsed config the running one: it computes the SOA
// serial for the generation, publishes the resolver snapshot and reconciles
// the UDP and TCP listeners (rebinding only when the endpoint set changes).
// Called under the ConfigTx lock; not safe for concurrent use on its own.
type geodnsInstaller struct {
	mgr *geodnsServer
	log *slog.Logger

	// boot is true only while the Stage 2 configure installs, whose binds are
	// lenient (dnsserver.BindLenient): no previous config exists to keep.
	boot bool
}

// configureAtBoot runs the Stage 2 configure of tx with lenient binds, so a
// listener that cannot be bound at boot is logged and the rest serve.
func (in *geodnsInstaller) configureAtBoot(tx *sdk.ConfigTx[geodnsConfig], sections []sdk.ConfigSection) error {
	in.boot = true
	defer func() { in.boot = false }()
	return tx.Configure(sections)
}

// install applies cfg. On a reload a listener that cannot be bound, or
// DoT/DoH TLS material that cannot be loaded, fails the install: dnsserver
// binds the previous listeners again and the previous snapshot is published
// back, so the running config keeps serving and the commit is refused
// (R-13). When a previous listener cannot be bound again the error wraps
// sdk.ErrRunningConfigLost, so the transaction's rollback installs the
// running config again or restarts the plugin. At boot such a failure is
// logged, and what bound serves.
func (in *geodnsInstaller) install(cfg geodnsConfig) error {
	prev := loadState()
	var prevSerial uint32
	if prev != nil {
		prevSerial = prev.serial
	}
	next := buildState(cfg)
	next.serial = computeSerial(cfg.SOA, prevSerial, time.Now())

	if in.boot {
		storeState(next)
		if aerr := in.mgr.reconcile(cfg, dnsserver.BindLenient); aerr != nil {
			in.log.Error("geodns: listener setup failed", "error", aerr)
		}
	} else {
		// While a reload reconciles listeners, serve the intersection of the
		// running and candidate source access policies so a refused reload
		// never widens access even transiently.
		if prev != nil {
			window := *prev
			window.access = sourceaccess.Compose(prev.access, next.access)
			storeState(&window)
		}
		if aerr := in.mgr.reconcile(cfg, dnsserver.BindStrict); aerr != nil {
			storeState(prev)
			gmetrics().reloadTotal.With("error").Inc()
			if errors.Is(aerr, dnsserver.ErrPreviousListenersLost) {
				return sdk.RunningConfigLost(aerr,
					"geodns could not apply the new config, and could not bind the running config's listeners again",
					sdk.RunningConfigLostListenerFix)
			}
			return fmt.Errorf("geodns: %w", aerr)
		}
		storeState(next)
	}
	gmetrics().reloadTotal.With("success").Inc()
	allowCount, denyCount := cfg.Access.counts()
	in.log.Info("geodns: config applied",
		"enabled", cfg.Enabled,
		"listeners", len(cfg.Listeners),
		"allow-from", allowCount,
		"deny-from", denyCount,
		"zones", len(cfg.Zones),
		"host-sets", len(cfg.HostSets),
		"sources", len(cfg.Sources))
	return nil
}
