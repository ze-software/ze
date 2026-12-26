// Design: docs/architecture/doctor-and-health-checks.md -- readiness check when SSH listens only in named network instances
// Overview: register.go -- installs sshDefaultListenerDoctorCheck
// Related: listener_open.go -- warnIfNoDefaultListener logs the same warning at start and reload

package ssh

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// CodeSSHNoDefaultListener names the warning reported when SSH is enabled with
// server entries only in named network instances and none in the default
// instance, so local shell commands of ze on the router cannot reach the daemon.
const CodeSSHNoDefaultListener = "doctor-ssh-no-default-listener"

// fixSSHDefaultListener adds a loopback listener in the default network
// instance while keeping the named-instance SSH listeners intact.
const fixSSHDefaultListener = "set environment ssh server local ip 127.0.0.1"

// sshDefaultListenerDoctorCheck reports an enabled SSH configuration that
// listens in named network instances only. register.go registers it at order
// 2014, beside the host-key (2010) and login-mode (2012) checks.
var sshDefaultListenerDoctorCheck = diagnostic.DoctorCheck{
	Name:         "ssh-default-listener",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2014,
	Component:    componentSSH,
	Dependencies: []string{"config-tree"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{CodeSSHNoDefaultListener},
	Check:        checkSSHDefaultListener,
}

// checkSSHDefaultListener warns when environment ssh is enabled and every
// configured server entry belongs to a named network instance. An empty server
// list binds 127.0.0.1:2222 in the default instance, so it produces no finding.
func checkSSHDefaultListener(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, isTree := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards sshDefaultListenerDoctorCheck -- without a parsed config tree no SSH listeners can be judged, and the parse check reports why
	if !isTree {
		return nil
	}
	if tree == nil {
		return nil
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return nil
	}
	sshBlock := envBlock.GetContainer("ssh")
	if sshBlock == nil {
		return nil
	}
	enabled, _ := sshBlock.Get("enabled")
	if enabled != configLeafTrue {
		return nil
	}
	servers := sshBlock.GetListOrdered("server")
	if len(servers) == 0 {
		return nil
	}

	var named []string
	seen := make(map[string]struct{}, len(servers))
	for _, entry := range servers {
		inst, _ := entry.Value.Get("network-instance")
		if inst == "" {
			return nil
		}
		if inst == networkinstance.DefaultName {
			return nil
		}
		if _, dup := seen[inst]; !dup {
			seen[inst] = struct{}{}
			named = append(named, inst)
		}
	}

	noun := "instance"
	if len(named) > 1 {
		noun = "instances"
	}
	var msg textbuf.Buffer
	msg.Str("SSH is configured in named network ").Str(noun).Byte(' ').Join(named, ", ").
		Str(" only, with no listener in the default network instance: shell commands of ze on this router (such as ze show version) connect to the daemon over SSH in the default instance and cannot reach it")
	return []diagnostic.Diagnostic{{
		Code:     CodeSSHNoDefaultListener,
		Severity: diagnostic.SeverityWarning,
		Message:  msg.String(),
		Fix:      fixSSHDefaultListener,
	}}
}

// warnIfNoDefaultListener logs a warning under CodeSSHNoDefaultListener when
// SSH starts or reconfigures with listeners in named network instances only.
func (s *Server) warnIfNoDefaultListener(endpoints []vrfnet.Endpoint) {
	if len(endpoints) == 0 {
		return
	}
	if s.logger == nil {
		return
	}
	var named []string
	seen := make(map[string]struct{}, len(endpoints))
	for _, ep := range endpoints {
		if ep.Scope().IsDefault() {
			return
		}
		inst := ep.Device()
		if _, dup := seen[inst]; !dup {
			seen[inst] = struct{}{}
			named = append(named, inst)
		}
	}
	s.logger.Warn("SSH listens in named network instances only; shell commands of ze on this router cannot reach the daemon",
		"code", CodeSSHNoDefaultListener,
		"network-instances", named,
		"fix", fixSSHDefaultListener)
}
