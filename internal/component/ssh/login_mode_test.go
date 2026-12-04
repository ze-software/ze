package ssh

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// TestResolveLoginMode proves the precedence of the mode a plain SSH login
// opens in: the env var over the committed leaf, the leaf over the default,
// and operational as the default.
//
// VALIDATES: ze.ssh.login-mode > environment/ssh/login-mode > operational.
// PREVENTS: a login silently opening in a mode nobody configured, and a bad
// value being dropped without the operator seeing why.
func TestResolveLoginMode(t *testing.T) {
	tests := []struct {
		name       string
		envValue   string
		configured string
		want       LoginMode
		refusal    string
		fix        string
	}{
		{name: "default is operational", want: LoginModeOperational},
		{name: "configured configuration", configured: "configuration", want: LoginModeConfiguration},
		{name: "configured operational", configured: "operational", want: LoginModeOperational},
		{name: "env overrides config", envValue: "operational", configured: "configuration", want: LoginModeOperational},
		{name: "env alone", envValue: "configuration", want: LoginModeConfiguration},
		{name: "bad env value refused", envValue: "edit", configured: "configuration", want: LoginModeOperational, refusal: "ze.ssh.login-mode", fix: "unset ZE_SSH_LOGIN_MODE"},
		{name: "bad configured value refused", configured: "root", want: LoginModeOperational, refusal: "environment ssh login-mode", fix: "set environment ssh login-mode operational"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(LoginModeEnvKey, tt.envValue)
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			got, refusal := ResolveLoginMode(tt.configured)
			require.Equal(t, tt.want, got)
			if tt.refusal == "" {
				require.Nil(t, refusal)
				return
			}
			require.NotNil(t, refusal)
			require.Contains(t, refusal.Problem(), tt.refusal)
			require.Equal(t, tt.fix, refusal.Fix())
		})
	}
}

// TestCheckSSHLoginMode proves ze doctor reports the login mode value a plain
// SSH login would refuse, under its own code, and stays quiet otherwise.
//
// VALIDATES: doctor-ssh-login-mode-invalid fires on a bad env value.
// PREVENTS: an operator whose logins open operational with no doctor finding
// explaining why.
func TestCheckSSHLoginMode(t *testing.T) {
	t.Setenv(LoginModeEnvKey, "configuration")
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	require.Empty(t, checkSSHLoginMode(diagnostic.DoctorCheckContext{}))

	t.Setenv(LoginModeEnvKey, "edit")
	env.ResetCache()
	diags := checkSSHLoginMode(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	require.Equal(t, CodeSSHLoginModeInvalid, diags[0].Code)
	require.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	require.Contains(t, diags[0].Message, LoginModeEnvKey)
	require.Equal(t, "unset ZE_SSH_LOGIN_MODE", diags[0].Fix)
}
