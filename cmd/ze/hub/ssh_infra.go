// Design: docs/architecture/hub-architecture.md -- infrastructure server setup
//
// The ssh compile-out seam. Always-on daemon-startup code (infraSetup, the
// no-bgp{} path in main.go) builds AAA/authorization/accounting and then, if an
// ssh implementation is registered, builds and wires the ssh server THROUGH
// this seam -- never importing internal/component/ssh directly. The seam
// carries only generic infra types (infra.HookParams, AAA, audit); the opaque
// sshServer handle hides *zessh.Server. When ze_ssh is compiled out, the seam
// vars stay nil, ssh is never built, and the ssh package is dropped. The
// looking-glass seam was the pilot for this shape and uses the same one.

package hub

import (
	"context"
	"log/slog"

	"github.com/ze-software/ze/internal/component/config/infra"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// sshServer is the always-on view of a built SSH server: its address and the
// cleanup the daemon's stop owner must join before releasing borrowed storage.
// The gated *zessh.Server satisfies it without always-on code naming that type.
type sshServer interface {
	Address() string
	Stop(context.Context) error
}

// sshBuildInputs carries everything the gated ssh builder needs to construct
// and start the server. Generic types only -- no zessh.
type sshBuildInputs struct {
	Config infra.SSHExtractedConfig
	Users  []aaa.UserCredential
	// UsersFunc is the running-config credential source (liveLocalUsers in
	// main_servers.go). Public-key authentication answers from it, so a user a
	// reload removed loses their key access without a daemon restart. It
	// REPLACES Users at the server rather than adding to it.
	UsersFunc     func() ([]aaa.UserCredential, error)
	Authenticator aaa.Authenticator
	Authorizer    aaa.Authorizer
	Recorder      audit.Recorder
	EphemeralFile string
	Params        infra.HookParams
	ConfigOwner   *configMutationOwner
	SourceAccess  *sourceaccess.Policy
	Log           *slog.Logger
}

// sshWireInputs carries the inputs for the post-start setter wiring (command
// executors, monitor and login warnings). The gated wire
// step re-derives the dispatcher and api server from the reactor/params.
//
// Reactor is the reactor-free infra.ReactorHandle, not *reactor.Reactor: this
// file is always-on, so naming the BGP type here would pin internal/component/bgp
// into every binary and defeat //go:build ze_bgp.
type sshWireInputs struct {
	Reactor infra.ReactorHandle
	Params  infra.HookParams
}

// sshStandaloneInputs carries the inputs for the no-bgp{} startup path
// (main.go): an ssh-only daemon (e.g. a gokrazy appliance with just an
// environment{} block) that wires a session model + a simple dispatch executor
// and starts the server. The AAA bundle is built always-on by the caller (it
// may also serve MCP/API); only the resolved authenticator crosses the seam.
type sshStandaloneInputs struct {
	Config infra.SSHExtractedConfig
	Users  []aaa.UserCredential
	// UsersFunc is the running-config credential source, as in sshBuildInputs.
	UsersFunc     func() ([]aaa.UserCredential, error)
	Authenticator aaa.Authenticator
	Authorizer    aaa.Authorizer
	Recorder      audit.Recorder
	ConfigDir     string
	Storage       storage.Storage
	ConfigPath    string
	EphemeralFile string
	Dispatch      plugin.CommandDispatcher
	// APIServer owns the dispatcher Dispatch runs on. Interactive live
	// views need it to authorize and account the line before opening.
	APIServer    *pluginserver.Server
	ConfigOwner  *configMutationOwner
	SourceAccess *sourceaccess.Policy
	Log          *slog.Logger
	// Migrator receives the started server, so a reload that changes the SSH
	// listener list moves it. Nil leaves the server out of the migration.
	Migrator *listenerMigrator
}

// sshBuild builds and starts the ssh server, returning a handle (or nil if ssh
// is not configured / failed to start). Set by register_ssh.go under
// //go:build ze_ssh; nil when ssh is compiled out. Inputs are passed by pointer
// (the struct embeds the heavy infra.HookParams).
var sshBuild func(in *sshBuildInputs) sshServer

// sshWirePostStart wires the ssh command executors and lifecycle callbacks onto
// a built server, inside the reactor's post-start callback. Set alongside
// sshBuild; nil when ssh is compiled out.
var sshWirePostStart func(srv sshServer, in *sshWireInputs)

// sshBuildStandalone builds + wires + starts ssh for the no-bgp{} path and
// returns a shutdown func (nil if ssh did not start). Set alongside sshBuild;
// nil when ssh is compiled out.
var sshBuildStandalone func(in *sshStandaloneInputs) func()
