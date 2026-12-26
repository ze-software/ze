// Design: docs/architecture/hub-architecture.md -- infrastructure server setup
//
// The ssh compile-out seam. Always-on daemon-startup code (setupHubManagement
// in infra_setup.go) builds AAA/authorization/accounting and then, if an ssh
// implementation is registered, builds and wires the ssh server THROUGH this
// seam -- never importing internal/component/ssh directly. The seam carries
// only generic infra types (AAA, audit, storage, plugin server); the opaque
// sshServer handle hides *zessh.Server. When ze_ssh is compiled out, sshBuild
// stays nil, ssh is never built, and the ssh package is dropped.

package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
)

// sshServer is the always-on view of a built SSH server: its address and the
// cleanup the daemon's stop owner must join before releasing borrowed storage.
// The gated *zessh.Server satisfies it without always-on code naming that type.
type sshServer interface {
	Address() string
	Stop(context.Context) error
}

// hubReactorCallbacks holds optional protocol-reactor callbacks attached after
// Stage 2 SSH startup (e.g., BGP login warnings and response formatting). SSH
// reads through this pointer lazily per session/command so Stage 2 SSH startup
// never waits for any routing protocol and never restarts when BGP starts,
// reloads, or stops.
type hubReactorCallbacks struct {
	mu                   sync.RWMutex
	collectLoginWarnings func(plugin.ReactorIntrospector) []infra.LoginWarning
	formatResponseData   func(any) string
}

// Attach installs protocol-reactor callbacks on the shared hub callback holder.
// Nil arguments leave the corresponding callback unset or unchanged.
func (c *hubReactorCallbacks) Attach(
	collectLoginWarnings func(plugin.ReactorIntrospector) []infra.LoginWarning,
	formatResponseData func(any) string,
) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if collectLoginWarnings != nil {
		c.collectLoginWarnings = collectLoginWarnings
	}
	if formatResponseData != nil {
		c.formatResponseData = formatResponseData
	}
	c.mu.Unlock()
}

// CollectLoginWarnings invokes the attached reactor login-warning collector,
// returning nil when no reactor collector is attached.
func (c *hubReactorCallbacks) CollectLoginWarnings(rl plugin.ReactorIntrospector) []infra.LoginWarning {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	fn := c.collectLoginWarnings
	c.mu.RUnlock()
	// refuse-by-default: guards SSH login banner -- no reactor callback attached means zero protocol-sourced login warnings
	if fn == nil {
		return nil
	}
	return fn(rl)
}

// FormatResponseData formats a command response Data payload using the attached
// reactor formatter when present, falling back to indented JSON encoding.
func (c *hubReactorCallbacks) FormatResponseData(data any) string {
	if c != nil {
		c.mu.RLock()
		fn := c.formatResponseData
		c.mu.RUnlock()
		if fn != nil {
			return fn(data)
		}
	}
	if data == nil {
		return ""
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", data)
	}
	return string(b)
}

// sshBuildInputs carries everything the unified gated ssh builder needs to
// construct, wire, and start the hub-owned SSH server at Stage 2. Generic types
// only -- no zessh.
type sshBuildInputs struct {
	Config infra.SSHExtractedConfig
	// Tree is the boot configuration tree used to diagnose default-listener
	// bind conflicts under doctor-service-not-started (AC-25).
	Tree *zeconfig.Tree
	// Follower tells the listeners of a named network instance of their VRF
	// device. It MUST outlive the server.
	Follower *vrffollow.Follower
	Users    []aaa.UserCredential
	// UsersFunc is the running-config credential source (liveAcceptedLocalUsers
	// in aaa_lifecycle.go). Public-key authentication answers from it, so a user
	// a reload removed loses their key access without a daemon restart. It
	// REPLACES Users at the server rather than adding to it.
	UsersFunc        func() ([]aaa.UserCredential, error)
	Authenticator    aaa.Authenticator
	Authorizer       aaa.Authorizer
	Recorder         audit.Recorder
	ConfigDir        string
	Storage          storage.Storage
	ConfigPath       string
	EphemeralFile    string
	APIServer        *pluginserver.Server
	Callbacks        *hubReactorCallbacks
	ConfigOwner      *configMutationOwner
	SourceAccess     *sourceaccess.Policy
	LiveVerify       liveVerifyFunc
	ReloadWithOrigin func(sourceaccess.CommitOrigin) error
	Log              *slog.Logger
}

// sshBuild builds, wires, and starts the hub-owned ssh server, returning a
// handle (or nil if ssh is not configured / failed to start). Set by
// register_ssh.go under //go:build ze_ssh; nil when ssh is compiled out.
var sshBuild func(in *sshBuildInputs) sshServer
