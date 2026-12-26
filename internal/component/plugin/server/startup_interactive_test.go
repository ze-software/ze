package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestStage1RefusesInteractiveWithoutOneShot verifies AC-19: a Stage 1
// interactive command declaration without a supported one-shot form is refused
// with a line naming the command and the missing or unknown declaration, and a
// non-interactive command carrying a stray one-shot form is refused as well.
//
// VALIDATES: validateInteractiveDecls and the interactive-commands entry in
// stage1Checks accept bounded interactive commands and non-interactive commands
// while refusing empty, unknown, and stray interactive-one-shot values.
// PREVENTS: an interactive command registering without a one-shot form for
// non-terminal surfaces (REST, web, MCP, gRPC Execute).
func TestStage1RefusesInteractiveWithoutOneShot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		commands []rpc.CommandDecl
		wantErr  string
	}{
		{
			name: "missing-one-shot",
			commands: []rpc.CommandDecl{{
				Name:        "request container shell",
				Interactive: true,
			}},
			wantErr: `command "request container shell": one-shot form is required`,
		},
		{
			name: "unknown-one-shot",
			commands: []rpc.CommandDecl{{
				Name:               "request container shell",
				Interactive:        true,
				InteractiveOneShot: "streaming",
			}},
			wantErr: `command "request container shell": unknown one-shot form "streaming"`,
		},
		{
			name: "stray-one-shot-on-non-interactive",
			commands: []rpc.CommandDecl{{
				Name:               "show container status",
				Interactive:        false,
				InteractiveOneShot: rpc.InteractiveOneShotBounded,
			}},
			wantErr: `command "show container status": interactive-one-shot "bounded" is only valid when interactive is true`,
		},
		{
			// MUTATION: remove the c.Instance refusal of validateInteractiveDecls,
			// and a session typed for one instance is the one of the bare command.
			name: "instance-on-interactive",
			commands: []rpc.CommandDecl{{
				Name:               "request container shell",
				Interactive:        true,
				InteractiveOneShot: rpc.InteractiveOneShotBounded,
				Instance:           true,
			}},
			wantErr: `command "request container shell": instance is not valid when interactive is true: the session handler of a plugin gets no network instance, so it would open the session of the bare command; remove instance from this command's declaration`,
		},
		{
			name: "valid-bounded-interactive",
			commands: []rpc.CommandDecl{{
				Name:               "request container shell",
				Interactive:        true,
				InteractiveOneShot: rpc.InteractiveOneShotBounded,
			}},
		},
		{
			name: "valid-non-interactive",
			commands: []rpc.CommandDecl{{
				Name: "show container status",
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := stage1.ValidateInteractiveDecls(tt.commands)
			judgement := stage1.JudgeDeclaration("test-plugin", &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Commands:        tt.commands,
			})
			verdict := verdictNamed(t, judgement, "interactive-commands")

			if tt.wantErr == "" {
				require.NoError(t, err)
				require.NoError(t, verdict.Err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			require.Error(t, verdict.Err)
			assert.Contains(t, verdict.Err.Error(), tt.wantErr)
		})
	}
}
