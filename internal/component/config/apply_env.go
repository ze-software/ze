// Design: docs/architecture/config/syntax.md -- YANG environment block plumbing to env vars
// Related: environment_extract.go -- config tree -> section/option map extractor

package config

import (
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/version"
)

// EnvKeyLoadKernelModules is the Ze env key plumbed from
// `environment { daemon { load-kernel-modules <bool>; } }`. It is declared and
// registered here rather than in internal/component/kernelcap (which imports
// config) so apply_env.go and kernelcap/loader share one registered key with no
// import cycle.
const EnvKeyLoadKernelModules = "ze.daemon.load-kernel-modules"

var _ = env.MustRegister(env.EnvEntry{
	Key:         EnvKeyLoadKernelModules,
	Type:        env.TypeBool,
	Default:     configTrue,
	Description: "Load required kernel modules via modprobe on vendor Linux kernels at startup",
})

// applyEnvLogger is the subsystem logger for YANG->env plumbing diagnostics.
// Controlled by ze.log.config.
//
//nolint:gochecknoglobals // Package-level lazy logger.
var applyEnvLogger = slogutil.LazyLogger("config")

// envPlumbing maps YANG `environment/<section>/<option>` (or a top-level
// `environment/<option>`) to a Ze env-var key. Entries land in os.Environ
// via env.Set, which lets child processes (e.g. the exabgp bridge) inherit
// them and read via os.Getenv. OS-env is authoritative: a pre-existing
// value for the target key is NOT overwritten.
type envPlumbing struct {
	section string // "" for top-level leaves under `environment/<option>`
	option  string
	envKey  string
}

// envPlumbingTable is the authoritative list of YANG-to-env mappings that
// bypass slogutil.ApplyLogConfig (the log path owns everything under
// `environment/log/`).
//
//nolint:gochecknoglobals // Table-driven plumbing.
var envPlumbingTable = []envPlumbing{
	{section: sectionDaemon, option: "pid", envKey: "ze.pid.file"},
	{section: sectionDaemon, option: "user", envKey: "ze.user"},
	{section: sectionDaemon, option: "load-kernel-modules", envKey: EnvKeyLoadKernelModules},
	{section: sectionBGP, option: "openwait", envKey: "ze.bgp.openwait"},
	{section: sectionBGP, option: "announce-delay", envKey: "ze.bgp.announce.delay"},
	{section: sectionChaos, option: "seed", envKey: "ze.bgp.chaos.seed"},
	{section: sectionChaos, option: "rate", envKey: "ze.bgp.chaos.rate"},
	{section: sectionReactor, option: "speed", envKey: "ze.bgp.reactor.speed"},
	{section: sectionReactor, option: "cache-ttl", envKey: "ze.bgp.reactor.cache-ttl"},
	{section: sectionReactor, option: "cache-max", envKey: "ze.bgp.reactor.cache-max"},
	{section: sectionReactor, option: "update-groups", envKey: "ze.bgp.reactor.update-groups"},
	{section: sectionReactor, option: "coalesce", envKey: "ze.bgp.reactor.coalesce"},
	{section: sectionReactor, option: "forward-queue-size", envKey: "ze.fwd.chan.size"},
	{section: sectionReactor, option: "forward-batch-limit", envKey: "ze.fwd.batch.limit"},
	{section: sectionReactor, option: "forward-pool-max-bytes", envKey: "ze.fwd.pool.maxbytes"},
	{section: sectionReactor, option: "forward-pool-headroom", envKey: "ze.fwd.pool.headroom"},
	{section: sectionReactor, option: "forward-teardown-grace", envKey: "ze.fwd.teardown.grace"},
	{section: sectionReactor, option: "read-buffer-size", envKey: "ze.buf.read.size"},
	{section: sectionReactor, option: "write-buffer-size", envKey: "ze.buf.write.size"},
	{section: "exabgp.api", option: "ack", envKey: "exabgp.api.ack"},
	{section: "exabgp.api", option: "version", envKey: "exabgp.api.version"},
	{section: "cli.format", option: "default", envKey: "ze.cli.format"},
	{section: "cli", option: "transcript", envKey: "ze.cli.transcript"},
	// The key is registered by internal/component/mtu/cmd, which reads it.
	{section: sectionMTU, option: "reference-address", envKey: "ze.mtu.reference-address"},
	{section: "", option: "pprof", envKey: "ze.pprof"},
	{section: "", option: "flight-recorder", envKey: "ze.flight-recorder"},
	// The key is registered by internal/core/version, which reads it, rather
	// than by environment.go: env.Set ends the process on an unregistered key,
	// so naming the constant here is what guarantees the registration is linked.
	{section: "", option: "hide-version", envKey: version.EnvKeyHideVersion},
}

// ApplyEnvConfig plumbs surviving `environment/` YANG leaves into Ze env vars.
// This is the sibling of slogutil.ApplyLogConfig: the log path owns
// `environment/log/*`, this function owns everything else listed in
// envPlumbingTable.
//
// Priority: OS env var > config file value. A key already present in the OS
// environment is NOT overwritten -- the operator's explicit setting wins.
//
// Call immediately after slogutil.ApplyLogConfig during config load.
func ApplyEnvConfig(configValues map[string]map[string]string) {
	if configValues == nil {
		return
	}

	for _, p := range envPlumbingTable {
		value, ok := lookupPlumbValue(configValues, p)
		if !ok {
			continue
		}
		if existing := env.Get(p.envKey); existing != "" {
			applyEnvLogger().Debug("apply-env: OS env wins over config",
				"key", p.envKey, "os", existing, "config", value)
			continue
		}
		_ = env.Set(p.envKey, value)
		applyEnvLogger().Debug("apply-env: set from config",
			"key", p.envKey, "value", value, "section", p.section, "option", p.option)
	}
}

// EnvironmentEntries answers the env settings an `environment` block asks
// for, as "key=value" entries under the dotted env key: the log settings
// slogutil.ApplyLogConfig applies, then each envPlumbingTable leaf the block
// sets, in the order LoadConfig applies them to the daemon. configValues is
// what ExtractEnvironment answers; nil answers no entry.
//
// It applies nothing. It is for the environment of a plugin forked before the
// full parse, when the daemon has not applied the block to itself: the fork
// merges the entries under the daemon's own environment for that child alone
// (env.WithDefaults), with the priority ApplyEnvConfig keeps, so the child
// reads what it reads when forked after the block was applied.
func EnvironmentEntries(configValues map[string]map[string]string) []string {
	entries := slogutil.LogConfigEntries(configValues)
	for _, p := range envPlumbingTable {
		value, ok := lookupPlumbValue(configValues, p)
		if !ok {
			continue
		}
		entries = append(entries, p.envKey+"="+value)
	}
	return entries
}

// lookupPlumbValue returns the value for a plumbing entry. Top-level leaves
// (section == "") are stored in configValues[""]. Nested containers like
// `exabgp.api` are stored as a dot-joined section key.
func lookupPlumbValue(configValues map[string]map[string]string, p envPlumbing) (string, bool) {
	section, ok := configValues[p.section]
	if !ok {
		return "", false
	}
	value, ok := section[p.option]
	if !ok || value == "" {
		return "", false
	}
	return value, true
}
