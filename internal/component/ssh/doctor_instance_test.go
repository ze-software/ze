// Design: docs/architecture/doctor-and-health-checks.md -- readiness check when SSH listens only in named network instances
// Related: doctor_instance.go -- checkSSHDefaultListener, sshDefaultListenerDoctorCheck

package ssh

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func sshTreeWithServers(enabled bool, servers []struct{ name, ip, instance string }) *config.Tree {
	tree := config.NewTree()
	sshBlock := tree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
	if enabled {
		sshBlock.Set("enabled", "true")
	} else {
		sshBlock.Set("enabled", "false")
	}
	for _, s := range servers {
		entry := config.NewTree()
		if s.ip != "" {
			entry.Set("ip", s.ip)
		}
		if s.instance != "" {
			entry.Set("network-instance", s.instance)
		}
		sshBlock.AddListEntry("server", s.name, entry)
	}
	return tree
}

// VALIDATES: AC-20 -- SSH enabled with server entries only in named network
// instances produces a warning under doctor-ssh-no-default-listener with fix
// `set environment ssh server local ip 127.0.0.1`.
// PREVENTS: an operator configuring SSH only in mgmt without realizing local
// shell commands like `ze show version` cannot reach the daemon.
func TestCheckSSHDefaultListener_NamedOnlyWarns(t *testing.T) {
	tree := sshTreeWithServers(true, []struct{ name, ip, instance string }{
		{name: "mgmt", ip: "0.0.0.0", instance: "mgmt"},
	})
	diags := checkSSHDefaultListener(diagnostic.DoctorCheckContext{Tree: tree})
	require.Len(t, diags, 1)
	assert.Equal(t, CodeSSHNoDefaultListener, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "mgmt")
	assert.Contains(t, diags[0].Message, "shell commands of ze")
	assert.Equal(t, fixSSHDefaultListener, diags[0].Fix)
}

// VALIDATES: AC-20 -- SSH with a default-instance entry beside a named-instance
// entry, an explicit `network-instance default`, an empty server list, or
// disabled SSH produces no doctor-ssh-no-default-listener warning.
// PREVENTS: false warnings when local shell access is available or SSH is off.
func TestCheckSSHDefaultListener_NoFindingWhenDefaultOrDisabled(t *testing.T) {
	cases := []struct {
		name string
		tree *config.Tree
	}{
		{
			name: "nil tree",
			tree: nil,
		},
		{
			name: "disabled ssh with named only",
			tree: sshTreeWithServers(false, []struct{ name, ip, instance string }{
				{name: "mgmt", ip: "0.0.0.0", instance: "mgmt"},
			}),
		},
		{
			name: "enabled ssh with empty server list",
			tree: sshTreeWithServers(true, nil),
		},
		{
			name: "named and implicit default",
			tree: sshTreeWithServers(true, []struct{ name, ip, instance string }{
				{name: "mgmt", ip: "0.0.0.0", instance: "mgmt"},
				{name: "local", ip: "127.0.0.1", instance: ""},
			}),
		},
		{
			name: "named and explicit default",
			tree: sshTreeWithServers(true, []struct{ name, ip, instance string }{
				{name: "mgmt", ip: "0.0.0.0", instance: "mgmt"},
				{name: "local", ip: "127.0.0.1", instance: "default"},
			}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := checkSSHDefaultListener(diagnostic.DoctorCheckContext{Tree: tc.tree})
			assert.Empty(t, diags)
		})
	}
}

// VALIDATES: ssh-default-listener is registered in the doctor check registry
// and doctor-ssh-no-default-listener resolves in diagnostic.Lookup.
// PREVENTS: a check or code that unit tests pass while `ze doctor` never runs it.
func TestSSHDefaultListenerDoctorCheckRegistered(t *testing.T) {
	want := sshDefaultListenerDoctorCheck
	var found *diagnostic.DoctorCheck
	for _, check := range diagnostic.DoctorChecksForPhase(want.Phase) {
		if check.Name == want.Name {
			c := check
			found = &c
			break
		}
	}
	require.NotNil(t, found, "doctor check %q is not registered for phase %q", want.Name, want.Phase)
	assert.Equal(t, want.Order, found.Order)
	assert.Equal(t, want.Component, found.Component)
	assert.Equal(t, want.Codes, found.Codes)

	diagnostic.RegisterBuiltinCodes()
	assert.NotNil(t, diagnostic.Lookup(CodeSSHNoDefaultListener), "diagnostic code %q is not registered", CodeSSHNoDefaultListener)
}
