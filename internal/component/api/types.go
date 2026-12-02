// Design: docs/architecture/api/architecture.md -- API engine shared types
// Related: engine.go -- engine that uses these types
// Related: schema.go -- OpenAPI generation from CommandMeta
// Related: config_session.go -- config session manager

package api

import (
	"net"

	"github.com/ze-software/ze/internal/component/command"

	"github.com/ze-software/ze/internal/component/plugin"
)

// IsLoopbackAddr returns true if the host portion of addr resolves to a
// loopback address or is literally "localhost". Used by REST and gRPC
// transports to enforce loopback-only policies for plaintext listeners.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// CommandMeta describes a registered command for API consumers. REST
// `GET /api/v1/commands` serializes it as is, so every field carries a
// kebab-case json tag. ReadOnly has no omitempty: false is an answer.
type CommandMeta struct {
	Name string `json:"name"` // Dispatch path, e.g. "show bgp rib status"
	// ShortHelp is the one-line summary, from the YANG ze:help extension
	// or from the plugin's registration. It is the OpenAPI operation `summary`.
	ShortHelp string `json:"short-help,omitempty"`
	// Description is the explanation the command declares with the YANG
	// description statement, or that a
	// plugin sends as CommandDecl.Description. It is the OpenAPI operation
	// `description`, which OpenAPI defines as the long form. Empty means the
	// command declares no explanation, and the operation then carries no
	// description key at all.
	Description string      `json:"description,omitempty"`
	ReadOnly    bool        `json:"read-only"`        // True if read-only command
	Params      []ParamMeta `json:"params,omitempty"` // Exact CLI leaves, or RPC-only input fallback
	// ArgDefs retain the registered immutable validation authority for local
	// invocation matching. This slice belongs to this metadata generation and
	// never appears in REST/gRPC metadata or the external schema.
	ArgDefs []command.ArgDef `json:"-"`
}

// ParamMeta describes a parameter of the selected YANG command path, using
// that path's CLI leaves or the published RPC input when no CLI leaves exist.
// ShortHelp is the JSON Schema `title` and Description the JSON Schema
// `description`; neither is derived from the other, and an empty one writes
// no key. The json tags are kebab-case, and Required has no omitempty.
type ParamMeta struct {
	Name           string `json:"name"`                  // Parameter name (kebab-case from YANG)
	Type           string `json:"type"`                  // YANG type: "string", "uint32", "boolean", etc.
	ShortHelp      string `json:"short-help,omitempty"`  // One-line summary, from the ze:help extension
	Description    string `json:"description,omitempty"` // Long explanation, from the YANG description
	Required       bool   `json:"required"`              // Mandatory in YANG
	Anchor         string `json:"anchor,omitempty"`      // Path keyword the value follows
	Flag           bool   `json:"flag,omitempty"`        // Keyword alone supplies this argument
	PositionalOnly bool   `json:"-"`                     // Structured invocation placement, derived from the command model
}

// ExecResult is the standard API response envelope. It is an alias for the
// unified command-result envelope plugin.Response; the API transports render
// the same {status, data, error} shape every other surface produces. See
// internal/component/plugin/dispatch.go.
type ExecResult = plugin.Response

// CallerIdentity carries trusted caller metadata for an API request. It is an
// alias for the unified plugin.CallerIdentity, relocated to the plugin
// infrastructure package so the shared CommandDispatcher type can reference it.
type CallerIdentity = plugin.CallerIdentity

// Authentication is one immutable request-authentication generation. The
// transport obtains it once per request, so credential mode, credential
// material, and the authorizer carried by the returned identity cannot mix
// across a reload publication.
//
// Required=false is the explicit local no-auth mode. Required=true with a nil
// Authenticate function is fail-closed staging.
type Authentication struct {
	Required     bool
	Authenticate func(authHeader, service string) (CallerIdentity, bool)
}

// AuthenticationProvider returns the currently published authentication
// generation. A provider is stable for the life of a server; reload swaps the
// generation it reads instead of rewriting REST and gRPC fields independently.
type AuthenticationProvider func() Authentication

// Status constants for ExecResult. Sourced from the single definition in the
// plugin package so the "done"/"error" literals live in exactly one place.
const (
	StatusDone  = plugin.StatusDone
	StatusError = plugin.StatusError
)

// CommandShowConfigRunning is the canonical read-only command path authorized
// when reading the running configuration (shared by gRPC GetRunningConfig and
// gNMI Get/Subscribe).
const CommandShowConfigRunning = "show config running"
