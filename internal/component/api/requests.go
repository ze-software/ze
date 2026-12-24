// Design: docs/architecture/api/architecture.md -- domain request types for API transports
// Design: docs/architecture/api/commands.md -- the ordered pipe list of execute and stream

package api

import (
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ExecuteRequest is the domain request for command execution. Pipe is the
// optional ordered pipe list (command.PipeListParameter), written after the
// parameters as the chain of the invocation.
type ExecuteRequest struct {
	Caller  CallerIdentity
	Command string
	Params  map[string]string
	Pipe    []command.PipeListElement
}

// StreamRequest is the domain request for streaming command execution. Pipe
// is as on ExecuteRequest.
type StreamRequest struct {
	Caller  CallerIdentity
	Command string
	Params  map[string]string
	Pipe    []command.PipeListElement
}

// ListCommandsRequest is the domain request for listing commands.
type ListCommandsRequest struct {
	Caller CallerIdentity
	Prefix string
}

// DescribeCommandRequest is the domain request for describing a command.
type DescribeCommandRequest struct {
	Caller CallerIdentity
	Path   string
}

// ConfigSetRequest is the domain request for setting a config value. Path
// holds one element per configuration level or list key word.
type ConfigSetRequest struct {
	Username  string
	SessionID string
	Path      []string
	Value     string
}

// ConfigDeleteRequest is the domain request for deleting a config path. Path
// holds one element per configuration level or list key word.
type ConfigDeleteRequest struct {
	Username  string
	SessionID string
	Path      []string
}

// ConfigDiffRequest is the domain request for showing session diff.
type ConfigDiffRequest struct {
	Username  string
	SessionID string
}

// ConfigCommitRequest is the domain request for committing a session.
type ConfigCommitRequest struct {
	Username  string
	SessionID string
	Origin    sourceaccess.CommitOrigin
}

// ConfigVerifyRequest is the domain request for verifying a session without
// mutating or closing it.
type ConfigVerifyRequest struct {
	Username  string
	SessionID string
	Origin    sourceaccess.CommitOrigin
}

// ConfigVerifyResult carries the outcome and structured plugin warnings of a
// live verify-only check on a config session.
type ConfigVerifyResult struct {
	Valid    bool                `json:"valid"`
	Warnings []rpc.VerifyWarning `json:"warnings,omitempty"`
}

// ConfigDiscardRequest is the domain request for discarding a session.
type ConfigDiscardRequest struct {
	Username  string
	SessionID string
}

// ValidateParams preserves the transport's parameter refusal before it
// constructs a domain request. The engine also validates direct callers.
func ValidateParams(params map[string]string) error {
	for key, val := range params {
		if strings.ContainsAny(key, " \t\n\r") {
			return fmt.Errorf("parameter key %q must not contain whitespace", key)
		}
		if strings.ContainsAny(val, " \t\n\r") {
			return fmt.Errorf("parameter %q must not contain whitespace", key)
		}
	}
	return nil
}
