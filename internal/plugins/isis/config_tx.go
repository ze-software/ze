// Design: docs/architecture/isis/isis-4-component-config.md -- one parsed runtime transaction.
// Related: register.go -- startup staging and runtime installation.
package isis

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// runtimeConfig is the typed protocol config and the compiled export chain that
// must move together. Its zero is the unconfigured, idle engine with no export
// chain. An owned root with no NET is also valid and keeps the engine idle.
type runtimeConfig struct {
	cfg    Config
	export exportChainConfig
}

// parseRuntimeConfig builds a candidate without changing the running engine or
// export chain. A missing owned root leaves the running value unchanged; an
// explicitly empty section removes the config. ConfigReads delivers the policy
// section with IS-IS so export filters compile against the same candidate.
func parseRuntimeConfig(sections []sdk.ConfigSection) (runtimeConfig, bool, error) {
	return parseRuntimeConfigAt(sections, time.Now())
}

// parseRuntimeConfigAt is parseRuntimeConfig at the instant now. The time decides
// one refusal only: a gap between two send windows is refused until it is over
// (refuseSendGap).
func parseRuntimeConfigAt(sections []sdk.ConfigSection, now time.Time) (runtimeConfig, bool, error) {
	next, present, err := parseClockFreeConfig(sections)
	if err != nil {
		return runtimeConfig{}, false, err
	}
	if gaps := sendGaps(next.cfg, now); len(gaps) > 0 {
		return runtimeConfig{}, false, gaps[0]
	}
	return next, present, nil
}

// configParser is the parse function of the one ConfigTx. A start and a commit refuse the
// same faults with the same text. The one difference is a gap between two send windows,
// the only answer that depends on the clock: inside start it is logged and not refused. A
// device with no battery clock can start in the past, where a gap that is over looks like
// one to come, so refusing it would refuse a configuration that a commit accepted. The
// signer sends nothing during a real gap. A SIGHUP reload that adds IS-IS starts the
// plugin, which cannot tell it from a boot, so it goes through start too.
type configParser struct {
	now      func() time.Time // the clock, which MUST be set
	starting atomic.Bool
}

// start runs configure, the startup callback of the ConfigTx, with a gap logged and not
// refused. OnConfigure MUST go through it.
func (p *configParser) start(configure func([]sdk.ConfigSection) error, sections []sdk.ConfigSection) error {
	p.starting.Store(true)
	defer p.starting.Store(false)
	return configure(sections)
}

// parse builds a candidate, as parseRuntimeConfig does. Inside start it logs each gap.
func (p *configParser) parse(sections []sdk.ConfigSection) (runtimeConfig, bool, error) {
	if !p.starting.Load() {
		return parseRuntimeConfigAt(sections, p.now())
	}
	next, present, err := parseClockFreeConfig(sections)
	if err != nil {
		return runtimeConfig{}, false, err
	}
	for _, gap := range sendGaps(next.cfg, p.now()) {
		logger().LogAttrs(context.Background(), slog.LevelWarn, "isis: "+gap.Problem(),
			gap.LogAttrs(slog.String("code", codeNoUsableKey))...)
	}
	return next, present, nil
}

// parseClockFreeConfig builds a candidate and refuses every fault whose answer does not
// depend on the clock: all that a commit refuses, except a gap between two send windows.
func parseClockFreeConfig(sections []sdk.ConfigSection) (runtimeConfig, bool, error) {
	present := false
	for _, section := range sections {
		if section.Root == configRoot {
			present = true
		}
	}
	if !present {
		return runtimeConfig{}, false, nil
	}
	values := toConfigSections(sections)
	cfg, err := parseISISConfig(values)
	if err != nil {
		return runtimeConfig{}, false, err
	}
	if cfg.Present() {
		if err := validateConfig(cfg); err != nil {
			return runtimeConfig{}, false, err
		}
	} else {
		if err := validateInterfaceLevels(cfg); err != nil {
			return runtimeConfig{}, false, err
		}
		if err := validateDrainOnShutdown(cfg); err != nil {
			return runtimeConfig{}, false, err
		}
	}
	if err := validateKeyChains(cfg); err != nil {
		return runtimeConfig{}, false, err
	}
	export, err := parseExportChain(values)
	if err != nil {
		return runtimeConfig{}, false, err
	}
	return runtimeConfig{cfg: cfg, export: export}, true, nil
}

// verifyISISConfig is the registry's InProcessConfigVerifier: it runs the parse a
// commit runs and discards the result. parseRuntimeConfig changes no engine and
// no export chain, so a refusal here is the refusal the commit would give.
func verifyISISConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseRuntimeConfig(sections)
	return err
}

// circuitOpenError retains the backend cause while naming the configured
// interface and the readiness command that diagnoses its dependency failure.
func circuitOpenError(name string, cause error) error {
	var tb textbuf.Buffer
	return opererr.Wrap(cause,
		tb.Str("IS-IS cannot open interface ").Str(name).String(),
		"The requested configuration cannot become active without its raw circuit.",
		"ze doctor")
}

// runningConfigLost admits the SDK compensation path only when installing the
// candidate and restoring the running config both failed. The first failure is
// retained beside the repair failure, so an operator can diagnose both.
func runningConfigLost(applyErr, undoErr error) error {
	return sdk.RunningConfigLost(fmt.Errorf("%w; restoring the running IS-IS config: %w", applyErr, undoErr),
		"IS-IS could not install the requested config or restore its running circuits",
		"run `ze doctor` and fix the interface or raw-socket problem named above")
}
