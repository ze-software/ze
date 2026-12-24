// Design: docs/architecture/config/syntax.md -- daemon-startup SSH config extraction
// Related: authz.go -- authorization extraction from the same tree
// Related: hook.go -- the HookParams contract these feed

package infra

import (
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
)

// configTrue is the canonical string representation of a true boolean leaf in
// the parsed config tree.
const configTrue = "true"

// ExtractSSHSettings extracts SSH server configuration from the parsed config
// tree whenever environment/ssh is present, regardless of its enabled leaf.
// ok=true means the operator wrote an environment/ssh block; it does NOT mean
// config starts an SSH listener -- callers that decide whether to start or
// migrate SSH must use ExtractSSHConfig.
func ExtractSSHSettings(tree *config.Tree) (SSHExtractedConfig, bool) {
	cfg, _, present := extractSSHBlock(tree)
	if !present {
		return SSHExtractedConfig{}, false
	}
	return cfg, true
}

// ExtractSSHConfig extracts SSH server configuration from the parsed config tree
// when environment/ssh is present and enabled (enabled true per
// ze-ssh-conf.yang, default false). Returns plain data (no ssh package types).
// The caller converts to ssh.Config.
func ExtractSSHConfig(tree *config.Tree) SSHExtractedConfig {
	cfg, enabled, present := extractSSHBlock(tree)
	// refuse-by-default: guards SSHExtractedConfig -- absent environment/ssh leaves HasConfig false so SSH does not start
	if !present {
		return SSHExtractedConfig{}
	}
	// refuse-by-default: guards SSHExtractedConfig -- disabled or omitted enabled (default false) leaves HasConfig false so SSH does not start
	if !enabled {
		return SSHExtractedConfig{}
	}
	cfg.HasConfig = true
	return cfg
}

// extractSSHBlock parses environment/ssh in full and reports both whether the
// block asks for a listener (enabled) and whether the container exists (present).
// It applies no gate of its own; each caller above decides what its own result
// means.
func extractSSHBlock(tree *config.Tree) (cfg SSHExtractedConfig, enabled, present bool) {
	if tree == nil {
		return SSHExtractedConfig{}, false, false
	}
	env := tree.GetContainer("environment")
	if env == nil {
		return SSHExtractedConfig{}, false, false
	}

	sshContainer := env.GetContainer("ssh")
	if sshContainer == nil {
		return SSHExtractedConfig{}, false, false
	}

	// SSH must be explicitly enabled (default false in ze-ssh-conf.yang) for
	// config to start a listener. Settings are still parsed so source access
	// lists remain enforceable on ephemeral or flag-started listeners.
	enabledLeaf, _ := sshContainer.Get("enabled")
	enabled = enabledLeaf == configTrue

	if servers := sshContainer.GetListOrdered("server"); len(servers) > 0 {
		// Listen brackets an IPv6 address: "::" and "22" joined by hand give
		// ":::22", which net.Listen refuses.
		for _, ep := range config.ExtractServerEntries(sshContainer, "environment/ssh/server") {
			cfg.ListenAddrs = append(cfg.ListenAddrs, ep.Listen())
		}
		if len(cfg.ListenAddrs) > 0 {
			cfg.Listen = cfg.ListenAddrs[0]
		}
	} else if addrs := sshContainer.GetSlice("listen"); len(addrs) > 0 {
		cfg.Listen = addrs[0]
		cfg.ListenAddrs = addrs
	}
	if v, ok := sshContainer.Get("host-key"); ok {
		cfg.HostKeyPath = v
	}
	if v, ok := sshContainer.Get("host-certificate"); ok {
		cfg.HostCertPath = v
	}
	if v, ok := sshContainer.Get("idle-timeout"); ok {
		if n, err := strconv.ParseUint(v, 10, 32); err == nil {
			cfg.IdleTimeout = uint32(n)
		}
	}
	if v, ok := sshContainer.Get("max-sessions"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxSessions = n
		}
	}
	cfg.AllowFrom = config.SourceAccessMembers(sshContainer, "allow-from")
	cfg.DenyFrom = config.SourceAccessMembers(sshContainer, "deny-from")

	return cfg, enabled, true
}
