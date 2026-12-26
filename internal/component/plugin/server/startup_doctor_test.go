package server

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestRegistrationFromRPCDoctorChecks(t *testing.T) {
	t.Parallel()

	input := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		DoctorChecks: []rpc.DoctorCheckDecl{
			{
				Name:         "rpki-cache-reachable",
				Phase:        rpc.DoctorPhasePostConfig,
				Order:        100,
				Dependencies: []string{"config-loaded"},
				Platforms:    []string{"any"},
				Codes:        []string{"doctor-rpki-cache-unreachable"},
			},
		},
	}

	reg := registrationFromRPC(input)
	require.Len(t, reg.DoctorChecks, 1)

	dc := reg.DoctorChecks[0]
	assert.Equal(t, "rpki-cache-reachable", dc.Name)
	assert.Equal(t, rpc.DoctorPhasePostConfig, dc.Phase)
	assert.Equal(t, 100, dc.Order)
	assert.Equal(t, []string{"config-loaded"}, dc.Dependencies)
	assert.Equal(t, []string{"any"}, dc.Platforms)
	assert.Equal(t, []string{"doctor-rpki-cache-unreachable"}, dc.Codes)
}

func TestRegistrationFromRPCDoctorChecksEmpty(t *testing.T) {
	t.Parallel()

	input := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        []rpc.CommandDecl{{Name: "test-cmd"}},
	}

	reg := registrationFromRPC(input)
	assert.Empty(t, reg.DoctorChecks)
	assert.Len(t, reg.Commands, 1)
}

func TestRegistrationFromRPCDoctorChecksDefaultPlatform(t *testing.T) {
	t.Parallel()

	input := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		DoctorChecks: []rpc.DoctorCheckDecl{
			{
				Name:  "my-check",
				Phase: rpc.DoctorPhasePreConfig,
				Codes: []string{"doctor-my-fail"},
			},
		},
	}

	reg := registrationFromRPC(input)
	require.Len(t, reg.DoctorChecks, 1)
	assert.Equal(t, []string{"any"}, reg.DoctorChecks[0].Platforms)
}

func TestDoctorCheckDeclValidation(t *testing.T) {
	t.Parallel()

	valid := []rpc.DoctorCheckDecl{
		{
			Name:  "valid-check",
			Phase: rpc.DoctorPhasePostConfig,
			Order: 100,
			Codes: []string{"doctor-valid-fail"},
		},
	}
	require.NoError(t, stage1.ValidateDoctorCheckDecls(valid))

	tests := []struct {
		name   string
		checks []rpc.DoctorCheckDecl
		errMsg string
	}{
		{
			name: "empty name",
			checks: []rpc.DoctorCheckDecl{
				{Name: "", Phase: rpc.DoctorPhasePostConfig, Codes: []string{"doctor-x"}},
			},
			errMsg: "invalid doctor check name",
		},
		{
			name: "non-kebab name",
			checks: []rpc.DoctorCheckDecl{
				{Name: "BadName", Phase: rpc.DoctorPhasePostConfig, Codes: []string{"doctor-x"}},
			},
			errMsg: "must be kebab-case",
		},
		{
			name: "invalid phase",
			checks: []rpc.DoctorCheckDecl{
				{Name: "my-check", Phase: "invalid-phase", Codes: []string{"doctor-x"}},
			},
			errMsg: "invalid doctor check phase",
		},
		{
			name: "order too high",
			checks: []rpc.DoctorCheckDecl{
				{Name: "my-check", Phase: rpc.DoctorPhasePostConfig, Order: 10000, Codes: []string{"doctor-x"}},
			},
			errMsg: "invalid doctor check order",
		},
		{
			name: "no codes",
			checks: []rpc.DoctorCheckDecl{
				{Name: "my-check", Phase: rpc.DoctorPhasePostConfig},
			},
			errMsg: "invalid doctor check codes count",
		},
		{
			name: "code without prefix",
			checks: []rpc.DoctorCheckDecl{
				{Name: "my-check", Phase: rpc.DoctorPhasePostConfig, Codes: []string{"bad-code"}},
			},
			errMsg: "must start with \"doctor-\"",
		},
		{
			name: "duplicate name",
			checks: []rpc.DoctorCheckDecl{
				{Name: "dup", Phase: rpc.DoctorPhasePostConfig, Codes: []string{"doctor-a"}},
				{Name: "dup", Phase: rpc.DoctorPhasePostConfig, Codes: []string{"doctor-b"}},
			},
			errMsg: "duplicate doctor check name",
		},
		{
			name: "too many checks",
			checks: func() []rpc.DoctorCheckDecl {
				checks := make([]rpc.DoctorCheckDecl, 33)
				for i := range checks {
					checks[i] = rpc.DoctorCheckDecl{
						Name:  "check-" + strconv.Itoa(i),
						Phase: rpc.DoctorPhasePostConfig,
						Codes: []string{"doctor-x"},
					}
				}
				return checks
			}(),
			errMsg: "too many doctor checks",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := stage1.ValidateDoctorCheckDecls(tt.checks)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errMsg)
		})
	}
}

// TestRefuseDoctorCheckDeclaredTwice declares one doctor check both in a
// plugin's registry row and at Stage 1, and one only at Stage 1.
//
// VALIDATES: a check declared both ways is refused at Stage 1 with both
// declarations named, and a check with one declaration passes, as does a
// plugin with no registry row.
// PREVENTS: show doctor running one check twice, once through the registry
// function in doctor.Answer and once through the doctor callback, and
// listing its findings twice.
func TestRefuseDoctorCheckDeclaredTwice(t *testing.T) {
	t.Parallel()

	row := &registry.Registration{
		Name:         "fixture-plugin",
		DoctorChecks: []registry.DoctorCheckDef{{Name: "fixture-config-check"}},
	}
	twice := []rpc.DoctorCheckDecl{{Name: "fixture-config-check"}}
	err := refuseDoctorCheckDeclaredTwice("fixture-plugin", row, twice)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"fixture-config-check" twice`)
	assert.Contains(t, err.Error(), "registry.Registration DoctorChecks")
	assert.Contains(t, err.Error(), "sdk.Registration DoctorChecks")

	once := []rpc.DoctorCheckDecl{{Name: "fixture-live-check"}}
	require.NoError(t, refuseDoctorCheckDeclaredTwice("fixture-plugin", row, once))
	require.NoError(t, refuseDoctorCheckDeclaredTwice("external-plugin", nil, twice))
}
