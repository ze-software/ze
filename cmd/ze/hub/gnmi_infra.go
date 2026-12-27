// Design: ai/rules/plugins.md -- ze_gnmi compile-out seam
//
// The gNMI compile-out seam. Always-on daemon startup code asks this seam to
// build gNMI if an implementation is registered, but never imports the concrete
// gNMI component or names a gNMI concrete type. When ze_gnmi is absent, the hook
// vars stay nil, the reload hook is a no-op, and gNMI is dropped from the binary.

package hub

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// acceptedConfigTree holds the latest accepted parsed configuration tree so
// services such as gNMI Get/Subscribe always read committed and reloaded state
// rather than the boot-time tree snapshot.
var acceptedConfigTree atomic.Pointer[zeconfig.Tree]

func storeAcceptedConfigTree(tree *zeconfig.Tree) {
	if tree == nil {
		return
	}
	acceptedConfigTree.Store(tree)
}

func liveAcceptedConfigTree() *zeconfig.Tree {
	return acceptedConfigTree.Load()
}

// tlsPathsConfigured reports whether both a certificate path and a private-key
// path are configured. A half-named pair is never valid TLS.
func tlsPathsConfigured(certFile, keyFile string) bool {
	if certFile == "" {
		return false
	}
	return keyFile != ""
}

// gnmiMgmtListener builds the boot-time management-listener guard declaration
// for gNMI when gNMI is enabled. Every gNMI listener requires an
// authenticating mode (user or secret), and a non-loopback one TLS as well (both
// cert and key paths).
func gnmiMgmtListener(tree *zeconfig.Tree) (mgmtListener, bool) {
	cfg, enabled := zeconfig.ResolveGNMIConfig(tree)
	if !enabled {
		return mgmtListener{}, false
	}
	addrs := make([]string, 0, len(cfg.Servers))
	for _, srv := range cfg.Servers {
		if srv.Port == "" {
			addrs = append(addrs, srv.Host)
		} else {
			addrs = append(addrs, srv.Listen())
		}
	}
	certFile, keyFile := zeconfig.GNMITLSPaths(tree)
	tlsSet := tlsPathsConfigured(certFile, keyFile)
	return mgmtListenerFor(zeconfig.GNMIExposure(addrs, zeconfig.GNMIAuthModeAuthenticates(cfg.EffectiveAuthMode()), tlsSet)), true
}

// gnmiServer is the always-on view of a built gNMI server. The real
// *gnmi.Server stays behind the ze_gnmi-gated implementation.
type gnmiServer interface {
	Stop()
}

// gnmiBuildInputs carries generic inputs needed by the gated gNMI builder.
// No field may name a concrete gNMI component type.
type gnmiBuildInputs struct {
	Tree              *zeconfig.Tree
	TreeFn            func() *zeconfig.Tree
	Store             storage.Storage
	ConfigPath        string
	Endpoints         []vrfnet.Endpoint
	Follower          *vrffollow.Follower
	ReloadAfterCommit func() error
	ReloadWithOrigin  func(sourceaccess.CommitOrigin) error
	Recorder          audit.Recorder
	Authenticate      aaa.Authenticator
	LocalUsers        func() ([]aaa.UserCredential, error)
	Authorizer        aaa.Authorizer
	SourceAccess      *sourceaccess.Policy
}

// gnmiBuild builds and starts gNMI, returning an opaque handle. Nil means
// ze_gnmi is not compiled in, gNMI is disabled, or startup failed.
var gnmiBuild func(in *gnmiBuildInputs) gnmiServer

// gnmiReloadNotify notifies gNMI subscribers after a config reload. It is nil
// when ze_gnmi is compiled out.
var gnmiReloadNotify func()
