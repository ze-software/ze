// Design: docs/architecture/config/syntax.md -- daemon-startup SSH config extraction
// Related: authz.go -- authorization extraction from the same tree
// Related: hook.go -- the HookParams contract these feed

package infra

import (
	"strconv"

	"github.com/ze-software/ze/internal/component/config"
)

// ExtractSSHConfig extracts SSH server configuration from the parsed config tree.
// Returns plain data (no ssh package types). The caller converts to ssh.Config.
func ExtractSSHConfig(tree *config.Tree) SSHExtractedConfig {
	env := tree.GetContainer("environment")
	if env == nil {
		return SSHExtractedConfig{}
	}

	sshContainer := env.GetContainer("ssh")
	if sshContainer == nil {
		return SSHExtractedConfig{}
	}

	var cfg SSHExtractedConfig
	cfg.HasConfig = true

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

	return cfg
}
