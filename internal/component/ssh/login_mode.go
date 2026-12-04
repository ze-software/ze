// Design: docs/guide/cli.md -- the mode a plain SSH login opens in
// Overview: ssh.go -- SSH server lifecycle
// Related: session.go -- parseSessionRequest, the mode a client asks for
//
// A client that asks for a mode (ZE_CLI_MODE, sent by `ze cli` and
// `ze config edit`) gets it. A client that asks for nothing, such as a plain
// `ssh` login, opens in the mode environment/ssh/login-mode names, which the
// ze.ssh.login-mode env var overrides.

package ssh

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CodeSSHLoginModeInvalid names a login mode value that names no mode, so
// plain SSH logins open operational instead of the mode asked for.
const CodeSSHLoginModeInvalid = "doctor-ssh-login-mode-invalid"

// LoginModeEnvKey overrides environment/ssh/login-mode. Its final segment is
// the leaf name.
const LoginModeEnvKey = "ze.ssh.login-mode"

const (
	loginModeOperationalName   = "operational"
	loginModeConfigurationName = "configuration"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         LoginModeEnvKey,
	Type:        env.TypeString,
	Default:     loginModeOperationalName,
	Description: "Mode a plain SSH login opens in: operational or configuration (overrides environment/ssh/login-mode)",
})

// LoginMode is the mode an interactive SSH session opens in when its client
// asked for none.
type LoginMode uint8

const (
	// LoginModeUnspecified is the zero value; ResolveLoginMode never answers it.
	LoginModeUnspecified LoginMode = iota
	// LoginModeOperational opens on the operational prompt.
	LoginModeOperational
	// LoginModeConfiguration opens in the configuration editor.
	LoginModeConfiguration
)

// ResolveLoginMode answers the mode a plain SSH login opens in. The
// ze.ssh.login-mode env var wins over configured, the committed
// environment/ssh/login-mode value; with neither set the mode is operational.
// A value that names no mode is not used: the login opens operational and the
// answered error says which value was refused and how to fix it, for the
// caller to show on the login screen rather than only in a log.
// Safe for concurrent use.
func ResolveLoginMode(configured string) (LoginMode, *opererr.Error) {
	if value := env.Get(LoginModeEnvKey); value != "" {
		mode, ok := parseLoginMode(value)
		if ok {
			return mode, nil
		}
		return LoginModeOperational, unknownLoginMode("the "+LoginModeEnvKey+" environment variable", value,
			"the login opened in operational mode, the default; ze reads the variable from its own environment, so a corrected value applies after a restart",
			"unset ZE_SSH_LOGIN_MODE")
	}
	if configured == "" {
		return LoginModeOperational, nil
	}
	mode, ok := parseLoginMode(configured)
	if ok {
		return mode, nil
	}
	return LoginModeOperational, unknownLoginMode("environment ssh login-mode", configured,
		"the login opened in operational mode, the default; the leaf takes operational or configuration",
		"set environment ssh login-mode operational")
}

// parseLoginMode reads a mode name as the YANG enumeration spells it.
func parseLoginMode(value string) (LoginMode, bool) {
	switch value {
	case loginModeOperationalName:
		return LoginModeOperational, true
	case loginModeConfigurationName:
		return LoginModeConfiguration, true
	}
	return LoginModeUnspecified, false
}

// unknownLoginMode is the refusal of a value that names no login mode.
func unknownLoginMode(source, value, why, fix string) *opererr.Error {
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str(source).Str(" is ").Quoted(value).Str(", which names no SSH login mode").String(),
		why,
		fix)
}

// sshLoginModeDoctorCheck reports the value a plain SSH login would refuse.
// register.go registers it. Order 2012 sorts it beside the host key check.
var sshLoginModeDoctorCheck = diagnostic.DoctorCheck{
	Name:         "ssh-login-mode",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2012,
	Component:    componentSSH,
	Dependencies: []string{"config-tree"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{CodeSSHLoginModeInvalid},
	Check:        checkSSHLoginMode,
}

// checkSSHLoginMode judges the login mode the way each plain SSH login does:
// the env var first, then environment/ssh/login-mode from the config tree.
// A tree this check cannot read leaves only the env var to judge.
func checkSSHLoginMode(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	configured := ""
	if tree, isTree := ctx.Tree.(*config.Tree); isTree {
		configured = treeLoginMode(tree)
	}
	_, refusal := ResolveLoginMode(configured)
	if refusal == nil {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     CodeSSHLoginModeInvalid,
		Severity: diagnostic.SeverityWarning,
		Message:  refusal.Problem() + ": " + refusal.Why(),
		Fix:      refusal.Fix(),
	}}
}

// treeLoginMode answers environment/ssh/login-mode from a doctor run's config
// tree; empty when the tree or the leaf is absent.
func treeLoginMode(tree *config.Tree) string {
	if tree == nil {
		return ""
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return ""
	}
	sshBlock := envBlock.GetContainer("ssh")
	if sshBlock == nil {
		return ""
	}
	configured, _ := sshBlock.Get("login-mode")
	return configured
}
