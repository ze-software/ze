// Design: docs/architecture/isis/isis-4-component-config.md -- one parsed runtime transaction.
// Related: register.go -- startup staging and runtime installation.
package isis

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// vrfRuntimeConfig is the typed protocol config, routing table ID, member
// interfaces, and compiled export chain of one named network instance.
type vrfRuntimeConfig struct {
	instance   string
	table      uint32
	interfaces []string
	cfg        Config
	export     exportChainConfig
}

// runtimeConfig is the typed protocol config and the compiled export chain
// across the default instance (cfg, export, hasDefault) and every configured
// named network instance (instances, keyed by instance name). Its zero is the
// unconfigured, idle state with no export chain and no named instances. An
// owned root with no NET is also valid and keeps that instance's engine idle.
type runtimeConfig struct {
	hasDefault bool
	cfg        Config
	export     exportChainConfig
	instances  map[string]vrfRuntimeConfig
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
// (refuseSendGapWithPrefix).
func parseRuntimeConfigAt(sections []sdk.ConfigSection, now time.Time) (runtimeConfig, bool, error) {
	next, present, err := parseClockFreeConfig(sections)
	if err != nil {
		return runtimeConfig{}, false, err
	}
	if gaps := allSendGaps(next, now); len(gaps) > 0 {
		return runtimeConfig{}, false, gaps[0]
	}
	return next, present, nil
}

// allSendGaps returns every future send-window gap across the default instance
// and every configured named instance, in deterministic instance-name order.
func allSendGaps(next runtimeConfig, now time.Time) []*opererr.Error {
	gaps := sendGapsWithPrefix(next.cfg, now, configRoot)
	for _, name := range slices.Sorted(maps.Keys(next.instances)) {
		inst := next.instances[name]
		gaps = append(gaps, sendGapsWithPrefix(inst.cfg, now, instanceConfigPath(name))...)
	}
	return gaps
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
	for _, gap := range allSendGaps(next, p.now()) {
		logger().LogAttrs(context.Background(), slog.LevelWarn, "isis: "+gap.Problem(),
			gap.LogAttrs(slog.String("code", codeNoUsableKey))...)
	}
	return next, present, nil
}

// parseClockFreeConfig builds a candidate across the default instance and every
// delivered named network instance, refusing every fault whose answer does not
// depend on the clock: all that a commit refuses, except a gap between two send
// windows.
func parseClockFreeConfig(sections []sdk.ConfigSection) (runtimeConfig, bool, error) {
	hasDefault := false
	hasInstance := false
	for _, section := range sections {
		switch section.Root {
		case configRoot:
			hasDefault = true
		case instanceRoot:
			hasInstance = true
		}
	}
	if !hasDefault && !hasInstance {
		return runtimeConfig{}, false, nil
	}

	policyCfg, err := parsePolicyTree(sections)
	if err != nil {
		return runtimeConfig{}, false, err
	}

	var next runtimeConfig
	if hasDefault {
		values := toConfigSections(sections)
		cfg, err := parseISISConfig(values)
		if err != nil {
			return runtimeConfig{}, false, err
		}
		if err := validateClockFreeISIS(cfg, configRoot); err != nil {
			return runtimeConfig{}, false, err
		}
		export, err := parseExportChain(values)
		if err != nil {
			return runtimeConfig{}, false, err
		}
		next.hasDefault = true
		next.cfg = cfg
		next.export = export
	}

	if hasInstance {
		instances, err := parseInstanceISISSections(sections, policyCfg)
		if err != nil {
			return runtimeConfig{}, false, err
		}
		next.instances = instances
	}

	return next, true, nil
}

// validateClockFreeISIS runs every clock-independent validation check on cfg,
// naming prefix (`isis` or `network instance <name> isis`) in every refusal.
func validateClockFreeISIS(cfg Config, prefix string) error {
	if cfg.Present() {
		if err := validateConfigWithPrefix(cfg, prefix); err != nil {
			return err
		}
	} else {
		if err := validateInterfaceLevelsWithPrefix(cfg, prefix); err != nil {
			return err
		}
		if err := validateDrainOnShutdownWithPrefix(cfg, prefix); err != nil {
			return err
		}
	}
	return validateKeyChainsWithPrefix(cfg, prefix)
}

// parseInstanceISISSections parses and validates every `network/instance/*/isis`
// section delivered in sections. Each named instance section carries JSON shaped
// like {"network":{"instance":{"<name>":{"isis":{...}}}}} (or {} when removed).
func parseInstanceISISSections(sections []sdk.ConfigSection, policyCfg map[string]any) (map[string]vrfRuntimeConfig, error) {
	instances := make(map[string]vrfRuntimeConfig)
	for _, section := range sections {
		if section.Root != instanceRoot {
			continue
		}
		vrfCfg, present, err := parseInstanceISISSection(section, policyCfg)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		if _, dup := instances[vrfCfg.instance]; dup {
			return nil, fmt.Errorf("isis: duplicate configuration section for network instance %q", vrfCfg.instance)
		}
		instances[vrfCfg.instance] = vrfCfg
	}
	return instances, nil
}

// parseInstanceISISSection parses and validates one delivered
// `network/instance/*/isis` ConfigSection. An empty section ("", "{}") or one
// holding no `isis` block means the block was removed and answers present=false.
func parseInstanceISISSection(section sdk.ConfigSection, policyCfg map[string]any) (vrfRuntimeConfig, bool, error) {
	if section.Data == "" {
		return vrfRuntimeConfig{}, false, nil
	}
	if section.Data == "{}" {
		return vrfRuntimeConfig{}, false, nil
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(section.Data), &data); err != nil {
		return vrfRuntimeConfig{}, false, fmt.Errorf("isis: invalid config JSON for network instance %q: %w", section.NetworkInstance, err)
	}
	blocks := instanceISISBlocks(data)
	if len(blocks) == 0 {
		return vrfRuntimeConfig{}, false, nil
	}
	if section.NetworkInstance == "" {
		return vrfRuntimeConfig{}, false, fmt.Errorf("isis: network instance section is missing network-instance name")
	}
	if len(blocks) > 1 {
		return vrfRuntimeConfig{}, false, fmt.Errorf("isis: section for network instance %q holds %d IS-IS blocks", section.NetworkInstance, len(blocks))
	}
	block := blocks[0]
	if block.instance != section.NetworkInstance {
		return vrfRuntimeConfig{}, false, fmt.Errorf("isis: section of network instance %q holds the IS-IS config of %q", section.NetworkInstance, block.instance)
	}
	if err := ni.ValidateTableID(section.NetworkInstance, section.Table); err != nil {
		return vrfRuntimeConfig{}, false, err
	}
	cfg, err := parseISISConfigTree(block.fields, block.path)
	if err != nil {
		return vrfRuntimeConfig{}, false, err
	}
	if err := validateClockFreeISIS(cfg, block.path); err != nil {
		return vrfRuntimeConfig{}, false, err
	}
	export, err := parseExportChainTree(block.path, block.fields, policyCfg)
	if err != nil {
		return vrfRuntimeConfig{}, false, err
	}
	return vrfRuntimeConfig{
		instance:   block.instance,
		table:      section.Table,
		interfaces: slices.Clone(section.Interfaces),
		cfg:        cfg,
		export:     export,
	}, true, nil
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
