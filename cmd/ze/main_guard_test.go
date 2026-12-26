// Design: docs/architecture/resolve.md -- EnforceNoResolvConf in every connecting program and le opt-in
// Related: main.go -- calls network.EnforceNoResolvConf right after certpath.EnforceDefaultTransport
// Related: main_path_rules_test.go -- verifies certpath.EnforceDefaultTransport in cmd/ze/main.go

package main

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/registry"
	coreenv "github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// TestEveryProgramSetsTheGuard proves every cmd/<prog>/main.go that can make
// network connections installs network.EnforceNoResolvConf immediately after
// certpath.EnforceDefaultTransport as top-level statements in func main, before
// starting its work.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 2, AC-21 -- every
// connecting Ze binary arms the /etc/resolv.conf guard before any goroutine or
// connection starts.
// PREVENTS: a program entry point dropping or reordering EnforceNoResolvConf,
// or a new cmd/<prog>/main.go shipping without being classified.
func TestEveryProgramSetsTheGuard(t *testing.T) {
	root := personalityRepoRoot(t)
	cmdRoot := filepath.Join(root, "cmd")
	entries, err := os.ReadDir(cmdRoot)
	require.NoError(t, err)

	// Programs that can connect MUST call certpath.EnforceDefaultTransport()
	// immediately followed by network.EnforceNoResolvConf() before their start.
	mustGuard := map[string]string{
		"ze":           "dispatchMain",
		"ze-installer": "RunInitrd",
	}
	// Programs that open no outbound DNS-using connections are explicitly listed
	// so any newly added cmd/<prog>/main.go fails this test until classified.
	noOutbound := map[string]string{
		"ze-serial-shell": "local symlink helper for gokrazy serial login; makes no network calls",
		"ze-docker-host":  "QEMU docker-host guest supervisor; writes resolv.conf for dockerd and dials only local Unix sockets",
	}

	seen := make(map[string]bool)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		mainPath := filepath.Join(cmdRoot, entry.Name(), "main.go")
		_, statErr := os.Stat(mainPath)
		if os.IsNotExist(statErr) {
			continue
		}
		require.NoError(t, statErr)
		seen[entry.Name()] = true

		if startFn, ok := mustGuard[entry.Name()]; ok {
			t.Run(entry.Name(), func(t *testing.T) {
				requireMainGuardsBeforeStart(t, mainPath, startFn)
			})
			continue
		}
		if reason, ok := noOutbound[entry.Name()]; ok {
			require.NotEmpty(t, reason)
			continue
		}
		t.Errorf("unclassified program cmd/%s/main.go: add network.EnforceNoResolvConf() and list it in mustGuard, or document why it makes no network calls", entry.Name())
	}

	for name := range mustGuard {
		assert.True(t, seen[name], "expected cmd/%s/main.go to exist", name)
	}

	for _, rel := range []string{"cmd/ze/main.go", "cmd/ze/dispatch.go"} {
		body, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		require.NoError(t, readErr)
		assert.NotContains(t, string(body), "EnableHostResolverForTooling",
			"%s must never opt into the host resolver; only internal/le may do so", rel)
	}
}

func requireMainGuardsBeforeStart(t *testing.T, path, startFn string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	require.NoError(t, err, "parse %s", path)

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv != nil {
			continue
		}
		if fn.Name.Name != "main" {
			continue
		}
		certIdx := -1
		netIdx := -1
		startIdx := -1
		for i, stmt := range fn.Body.List {
			if certIdx < 0 {
				if isTopLevelPkgCall(stmt, "certpath", "EnforceDefaultTransport") {
					certIdx = i
				}
			}
			if netIdx < 0 {
				if isTopLevelPkgCall(stmt, "network", "EnforceNoResolvConf") {
					netIdx = i
				}
			}
			if startIdx < 0 {
				if stmtCallsFunc(stmt, startFn) {
					startIdx = i
				}
			}
		}
		require.NotEqual(t, -1, startIdx, "%s: main never calls %s", path, startFn)
		require.NotEqual(t, -1, certIdx, "%s: main never calls certpath.EnforceDefaultTransport()", path)
		require.NotEqual(t, -1, netIdx, "%s: main never calls network.EnforceNoResolvConf()", path)
		assert.Equal(t, certIdx+1, netIdx, "%s: network.EnforceNoResolvConf() must stand immediately after certpath.EnforceDefaultTransport()", path)
		assert.Less(t, netIdx, startIdx, "%s: network.EnforceNoResolvConf() must run before %s", path, startFn)
		return
	}
	t.Fatalf("%s declares no func main", path)
}

func isTopLevelPkgCall(stmt ast.Stmt, pkg, fn string) bool {
	exprStmt, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := exprStmt.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == pkg && sel.Sel.Name == fn
}

func stmtCallsFunc(stmt ast.Stmt, name string) bool {
	found := false
	ast.Inspect(stmt, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return !found
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			found = found || fn.Name == name
		case *ast.SelectorExpr:
			found = found || fn.Sel.Name == name
		}
		return !found
	})
	return found
}

var (
	leResolverProbeOnce sync.Once
	leResolverProbeFn   atomic.Pointer[func()]
)

func registerLeResolverProbe() {
	leResolverProbeOnce.Do(func() {
		leroot.RegisterBeforeDispatch("test-le-resolver-probe", func(string) {
			if fn := leResolverProbeFn.Load(); fn != nil {
				(*fn)()
			}
		})
	})
}

// TestLeKeepsTheMachinesResolver proves that dispatching through the le
// personality enables the host machine's resolver while leaving normal ze
// commands under network.EnforceNoResolvConf.
//
// VALIDATES: spec-names-never-through-resolv-conf R-6 and Section 8 -- ./le
// keeps the developer machine's resolver while normal ze keeps the guard.
// PREVENTS: EnforceNoResolvConf breaking ./le downloads or le opting normal ze
// commands out of the guard.
func TestLeKeepsTheMachinesResolver(t *testing.T) {
	registerLeResolverProbe()

	t.Setenv("ZE_REPO_ROOT", t.TempDir())
	t.Setenv("ZE_LE_STORE_TRIM", "off")
	coreenv.ResetCache()
	t.Cleanup(coreenv.ResetCache)

	restoreGuard := network.EnforceNoResolvConf()
	t.Cleanup(restoreGuard)
	restoreClient := network.RegisterDNSClient(nil)
	t.Cleanup(restoreClient)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Before le runs, the guard refuses Go's default resolver and no client is registered.
	assert.Nil(t, network.CurrentDNSClient())
	_, preErr := net.DefaultResolver.LookupHost(ctx, "guard-check.example.invalid")
	require.Error(t, preErr)
	assert.True(t, isGoResolverRefused(preErr), "expected ErrGoResolverRefused, got: %v", preErr)

	var (
		probed          bool
		sawHostClient   bool
		sawRefusedInLe  bool
		sawDialHookInLe bool
	)
	probe := func() {
		probed = true
		sawHostClient = network.CurrentDNSClient() != nil
		sawDialHookInLe = net.DefaultResolver.Dial != nil
		_, err := net.DefaultResolver.LookupHost(ctx, "localhost")
		sawRefusedInLe = isGoResolverRefused(err)
	}
	leResolverProbeFn.Store(&probe)
	t.Cleanup(func() { leResolverProbeFn.Store(nil) })

	leHandler := registry.LookupRoot("le")
	require.NotNil(t, leHandler, "internal/le must register the le root")

	code := runWithCapturedStdio(t, func() int {
		return leHandler(&registry.RuntimeContext{}, []string{"--help"})
	})
	assert.Equal(t, 0, code)
	assert.True(t, probed, "le dispatch must execute before-dispatch hooks after enabling the host resolver")
	assert.True(t, sawHostClient, "le personality must register the host DNS client adapter")
	assert.False(t, sawDialHookInLe, "le personality must restore the host net.DefaultResolver")
	assert.False(t, sawRefusedInLe, "le personality must not refuse Go's resolver")

	// After le returns, the guard is restored cleanly.
	assert.Nil(t, network.CurrentDNSClient())
	_, postErr := net.DefaultResolver.LookupHost(ctx, "guard-check.example.invalid")
	require.Error(t, postErr)
	assert.True(t, isGoResolverRefused(postErr), "expected ErrGoResolverRefused after le returns, got: %v", postErr)

	// A normal ze command dispatched via defaultDispatch keeps the guard active.
	const zeProbeRoot = "ze-resolver-guard-probe"
	var (
		zeRan          bool
		zeClientDuring network.DNSClient
		zeLookupErr    error
	)
	registry.MustRegisterRootHandler(zeProbeRoot, func(*registry.RuntimeContext, []string) int {
		zeRan = true
		zeClientDuring = network.CurrentDNSClient()
		_, zeLookupErr = net.DefaultResolver.LookupHost(ctx, "guard-check.example.invalid")
		return 0
	}, registry.Meta{ShortHelp: "resolver guard probe", Mode: commandModeOffline, Section: registry.SectionTest})

	savedArgs := slices.Clone(os.Args)
	os.Args = []string{"ze"}
	t.Cleanup(func() { os.Args = savedArgs })

	assert.Equal(t, 0, defaultDispatch([]string{zeProbeRoot}))
	assert.True(t, zeRan)
	assert.Nil(t, zeClientDuring, "normal ze dispatch must not install the host DNS client")
	require.Error(t, zeLookupErr, "normal ze dispatch must keep EnforceNoResolvConf active")
	assert.True(t, isGoResolverRefused(zeLookupErr), "normal ze dispatch must keep EnforceNoResolvConf active, got: %v", zeLookupErr)
}

// isGoResolverRefused reports whether err came from network.ErrGoResolverRefused.
// Go's net/dnsclient_unix.go stringifies Dial errors into net.DNSError.Err
// without setting UnwrapErr on multi-try paths, so both errors.Is and message
// matching are required.
func isGoResolverRefused(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, network.ErrGoResolverRefused) ||
		strings.Contains(err.Error(), network.ErrGoResolverRefused.Error())
}

func runWithCapturedStdio(t *testing.T, fn func() int) int {
	t.Helper()
	sink, err := os.CreateTemp(t.TempDir(), "stdio")
	require.NoError(t, err)
	defer sink.Close() //nolint:errcheck // temporary capture file
	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = sink, sink
	defer func() {
		os.Stdout, os.Stderr = origOut, origErr
	}()
	return fn()
}
