// Design: docs/architecture/hub-architecture.md -- infrastructure setup hook
// Related: ssh.go -- SSH server config extraction used by hub Stage 2 and reload
// Related: authz.go -- authorization extraction used by hub Stage 2 and reload

// Package infra holds the always-on daemon-startup contract between the hub and
// whichever routing engine constructs a reactor.
//
// It exists because both sides must survive the other being compiled out. The
// hub owns AAA/authorization/accounting and (when ze_ssh is on) the SSH server
// independently of BGP; the BGP engine, once it has built its reactor, calls
// back through Hook so reactor GR lifecycle, login warnings, and response
// formatting attach dynamically without coupling SSH lifetime to BGP. Neither
// the extraction nor the hook contract is BGP-specific, so keeping them here
// lets internal/component/bgp compile out entirely (//go:build ze_bgp) while
// `ze config validate`, the SSH startup path, and the AAA stack keep working.
//
// This is a CHILD of internal/component/config on purpose: the extractors need
// internal/component/authz and internal/component/aaa, and both of those already
// import internal/component/config, so the code cannot live in config itself.
package infra

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// SSHExtractedConfig holds SSH server configuration extracted from the config
// tree as plain data. The caller converts this to ssh.Config and creates the
// server. This avoids the extractor importing the ssh package.
type SSHExtractedConfig struct {
	// Listen is the address of the first of Listeners, with no instance in it. A
	// config that names no listener leaves both empty.
	Listen string
	// Listeners is each entry of the server list, in the network instance it names.
	Listeners    []vrfnet.Endpoint
	HostKeyPath  string
	HostCertPath string
	IdleTimeout  uint32
	MaxSessions  int
	AllowFrom    []string
	DenyFrom     []string
	HasConfig    bool // true when environment/ssh is present and enabled (enabled true)
}

// LoginWarning holds a warning message and optional command for the SSH login
// banner. Mirrors cli.LoginWarning to avoid this package importing the cli
// package.
type LoginWarning struct {
	Message string
	Command string
}

// ReactorHandle is the always-on view of a running protocol reactor: the four
// operations daemon-startup infrastructure needs once the engine exists. The
// BGP *reactor.Reactor satisfies it; always-on code never names the concrete
// type, which is what lets internal/component/bgp be compiled out
// (ai/rules/plugins.md, "no feature type in an always-on
// signature").
type ReactorHandle interface {
	// SetPostStartFunc registers a callback the reactor runs once it is up.
	SetPostStartFunc(func())
	// Dispatcher returns the command dispatcher to attach authorization and
	// accounting to. May be nil before post-start.
	Dispatcher() *plugindispatch.Dispatcher
	// Stop signals the reactor to shut down for good, telling each peer why.
	Stop()
	// StopForRestart signals the reactor to shut down in silence, for a stop
	// this daemon means to come back from. It pairs with PrepareGRMarker: a
	// restarting speaker asks its peers to hold its routes, and RFC 4724
	// Section 5 has a peer DELETE them on any NOTIFICATION, unconditionally.
	StopForRestart()
}

// HookParams holds the reactor-attachment data passed to the infrastructure hook.
// SSH and AAA startup are owned by the hub independently of the reactor.
type HookParams struct {
	RunningConfig func() map[string]any // Current accepted daemon configuration for its own SSH editor.

	Reactor    ReactorHandle
	ConfigTree *config.Tree // full config tree for component-specific extraction
	ConfigDir  string
	ConfigPath string
	Store      storage.Storage

	// CollectLoginWarnings returns prefix warnings for the SSH login banner.
	// Called lazily on each SSH login, not at startup.
	CollectLoginWarnings func(rl plugin.ReactorIntrospector) []LoginWarning

	// FormatResponseData formats command response data for SSH display.
	FormatResponseData func(data any) string

	// APIServer returns the reactor's API server (available after post-start).
	APIServer func() *pluginserver.Server
}

// Hook attaches reactor lifecycle (graceful-restart marker wiring, dynamic
// login warnings, and response formatting) to the hub after reactor creation.
// Provided by the hub via SetHook before the engine starts.
type Hook func(params HookParams)

// hook is the package-level hook for infrastructure setup.
// Set by the hub before engine start. Called by the engine once its reactor
// exists (BGP: CreateReactorFromTree).
var hook Hook

// SetHook registers the infrastructure setup hook.
// MUST be called before the engine starts.
func SetHook(h Hook) {
	hook = h
}

// Run invokes the registered infrastructure setup hook, if any. The engine
// calls this after building its reactor. A nil hook (no hub, e.g. an offline
// CLI load) is a no-op, so the engine never needs its own nil check.
func Run(params HookParams) {
	if hook != nil {
		hook(params)
	}
}
