// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: reactor_peer_list.go -- putPeerInInstanceLocked, dropPeerInInstanceLocked, publishedPeers

package reactor

import (
	"context"
	"errors"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

// requirePublishedPeers fails unless r.peers holds exactly the peers at addrs
// and the published peer list holds exactly the peers of r.peers, each once.
// It compares the *Peer values, so a list left holding a removed or replaced
// Peer at the same address fails too.
func requirePublishedPeers(t *testing.T, r *Reactor, step string, addrs ...string) {
	t.Helper()
	r.mu.RLock()
	defer r.mu.RUnlock()

	want := make(map[netip.Addr]bool, len(addrs))
	for _, addr := range addrs {
		want[netip.MustParseAddr(addr)] = true
	}
	mapped := make(map[*Peer]bool, len(r.peers))
	for key, peer := range r.peers {
		require.True(t, want[key.Addr()], "%s: r.peers holds %s, which this step does not expect", step, key)
		mapped[peer] = true
	}
	require.Len(t, r.peers, len(addrs), "%s: r.peers does not hold the expected peers", step)

	published := r.publishedPeers()
	require.Len(t, published, len(r.peers), "%s: the published list and r.peers hold different numbers of peers", step)
	seen := make(map[*Peer]bool, len(published))
	for _, peer := range published {
		require.True(t, mapped[peer], "%s: the published list holds %s, which r.peers does not", step, peer.Settings().Address)
		require.False(t, seen[peer], "%s: the published list holds %s twice", step, peer.Settings().Address)
		seen[peer] = true
	}
}

// TestPublishedPeerListEqualsPeerMap proves the published peer list follows
// r.peers through every production path that adds a peer or removes one.
//
// VALIDATES: after New, AddPeer, RemovePeer, a reload's remove and add
// (reconcilePeersJournaled), the rollback of both, a dynamic peer's creation
// and removal, and the rollback of an AddPeer whose listener cannot start, the
// list holds exactly the *Peer values of r.peers.
// PREVENTS: a mutation site that writes r.peers and leaves the published list
// stale, so the filter-definition subscriber (onFilterDefinitionChanged) skips
// a peer it owes a watermark raise, or raises one that is gone.
func TestPublishedPeerListEqualsPeerMap(t *testing.T) {
	t.Run("configured, reloaded and rolled back", func(t *testing.T) {
		r := New(&Config{})
		adapter := &reactorAPIAdapter{r: r}
		requirePublishedPeers(t, r, "New")

		peerA := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0)
		peerA.Name = "peerA"
		peerB := NewPeerSettings(mustParseAddr("192.0.2.2"), 65000, 65002, 0)
		peerB.Name = "peerB"
		peerC := NewPeerSettings(mustParseAddr("192.0.2.3"), 65000, 65003, 0)
		peerC.Name = "peerC"

		require.NoError(t, r.AddPeer(peerA))
		requirePublishedPeers(t, r, "AddPeer A", "192.0.2.1")
		require.NoError(t, r.AddPeer(peerB))
		requirePublishedPeers(t, r, "AddPeer B", "192.0.2.1", "192.0.2.2")
		require.NoError(t, r.RemovePeer(peerA.Address))
		requirePublishedPeers(t, r, "RemovePeer A", "192.0.2.2")

		// The reload removes B through its remove closure and adds C.
		j := &testJournal{}
		require.NoError(t, adapter.reconcilePeersJournaled([]*PeerSettings{peerC}, Globals{}, dynamicGroupsNotRead, "test", j))
		requirePublishedPeers(t, r, "reload removed B and added C", "192.0.2.3")

		// The rollback removes C through the add's undo closure and adds B back.
		require.Empty(t, j.rollback())
		requirePublishedPeers(t, r, "rollback removed C and restored B", "192.0.2.2")
	})

	t.Run("dynamic", func(t *testing.T) {
		r := New(&Config{})
		endIdleTimesAtCleanup(t, r)
		group := newTestDynamicGroup("ix-peers", []string{"185.1.69.0/24"}, 100)
		group.Settings.Connection = ConnectionPassive
		r.dynamicGroups = []*DynamicGroupConfig{group}

		r.mu.Lock()
		peer, err := r.createDynamicPeer(group, netip.MustParseAddr("185.1.69.42"))
		r.mu.Unlock()
		require.NoError(t, err)
		requirePublishedPeers(t, r, "createDynamicPeer", "185.1.69.42")

		r.mu.Lock()
		removal := r.removeDynamicPeer(peer, message.NotifyCeasePeerDeconfigured)
		r.mu.Unlock()
		r.completeRemovals(removal)
		requirePublishedPeers(t, r, "removeDynamicPeer")
	})

	t.Run("listener failure rolls the add back", func(t *testing.T) {
		r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
		w := openStartWindow(t, r)

		listenPort := freePort(t)
		endpoint := startWindowEndpoint(listenPort)
		var lc net.ListenConfig
		occupier, err := lc.Listen(context.Background(), "tcp", endpoint)
		require.NoError(t, err)
		t.Cleanup(func() { _ = occupier.Close() })

		require.ErrorContains(t, r.AddPeer(startWindowPeer("127.0.0.2", listenPort)), "listen on "+endpoint)
		requirePublishedPeers(t, r, "AddPeer rolled back after its listener failed")

		w.release(t)
	})
}

// peerMapWriters are the only functions allowed to write the peer map of a
// network instance, keyed "<receiver type>.<name>" with an empty receiver for a
// plain function. New and ConfigureInstance give an instance its empty map.
var peerMapWriters = [...]string{
	"Reactor.putPeerInInstanceLocked", "Reactor.dropPeerInInstanceLocked",
	".New", "Reactor.ConfigureInstance",
}

// peerMapAccessor is the method that answers the peer map of an instance.
const peerMapAccessor = "peerMapLocked"

// refusingImporter resolves no import. The check below needs only the type of
// each selector's base, and every base it looks for is a type of this package,
// so it type-checks the package without its dependencies.
type refusingImporter struct{}

func (refusingImporter) Import(path string) (*types.Package, error) {
	return nil, errors.New("not resolved by this check: " + path)
}

// TestPeerMapWritesGoThroughThePublishers holds the second half of the
// published peer list's contract: no production code writes the peer map of an
// instance (Reactor.peers, instanceBGPConfig.peers) except the peerMapWriters.
//
// VALIDATES: every assignment to such a map or one of its keys, every delete,
// clear or maps.Copy/DeleteFunc/Insert of it, its address being taken, and every
// literal key naming the field, in the package's non-test files, sits in one of
// the writers; each writer is found writing one. A map that peerMapLocked
// answers counts, and so does a local variable that holds one.
// PREVENTS: a new peer-set mutation that skips the republish, which
// TestPublishedPeerListEqualsPeerMap would miss because it drives only the
// paths that exist today.
//
// It reads the source because the defect is a path nobody has written a test
// for yet. It resolves the two fields by type, so another type's own peers
// field (weightTracker.peers, a candidate's peers) is not mistaken for them. A
// write through a map passed to another function is not seen; none exists.
func TestPeerMapWritesGoThroughThePublishers(t *testing.T) {
	fset := token.NewFileSet()
	files := parseProductionSources(t, fset)

	info := &types.Info{
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
	}
	conf := types.Config{Importer: refusingImporter{}, Error: func(error) {}}
	pkg, _ := conf.Check("reactor", fset, files, info) //nolint:errcheck // every import is refused on purpose; the selections of this package's own types still resolve
	sources := peerMapSources(t, pkg)

	allowed := make(map[string]bool, len(peerMapWriters))
	for _, writer := range peerMapWriters {
		allowed[writer] = true
	}
	found := make(map[string]bool, len(peerMapWriters))
	for _, file := range files {
		for _, decl := range file.Decls {
			writer := declName(decl)
			for _, pos := range peerMapWrites(decl, info, sources) {
				if allowed[writer] {
					found[writer] = true
					continue
				}
				t.Errorf("%s: %s writes the peer map of an instance itself; call putPeerInInstanceLocked or dropPeerInInstanceLocked so the published peer list follows",
					fset.Position(pos), writer)
			}
		}
	}
	for _, writer := range peerMapWriters {
		require.True(t, found[writer], "%s writes no peer map, so this check reads less than it claims", writer)
	}
}

// parseProductionSources parses the package's non-test files that build here.
func parseProductionSources(t *testing.T, fset *token.FileSet) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		match, matchErr := build.Default.MatchFile(".", name)
		require.NoError(t, matchErr)
		if !match {
			continue
		}
		file, parseErr := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, parseErr)
		files = append(files, file)
	}
	require.NotEmpty(t, files, "no production source parsed")
	return files
}

// peerMapSources are the objects that name the peer map of an instance: the
// peers fields of Reactor and instanceBGPConfig, and the peerMapLocked method.
func peerMapSources(t *testing.T, pkg *types.Package) map[types.Object]bool {
	t.Helper()
	require.NotNil(t, pkg)
	sources := map[types.Object]bool{
		peersField(t, pkg, "Reactor"):           true,
		peersField(t, pkg, "instanceBGPConfig"): true,
	}
	reactor, ok := pkg.Scope().Lookup("Reactor").Type().(*types.Named)
	require.True(t, ok, "Reactor is not a named type")
	for method := range reactor.Methods() {
		if method.Name() == peerMapAccessor {
			sources[method] = true
			return sources
		}
	}
	require.FailNow(t, "Reactor has no method "+peerMapAccessor)
	return nil
}

// peersField is the peers field of the package's struct typeName.
func peersField(t *testing.T, pkg *types.Package, typeName string) *types.Var {
	t.Helper()
	object := pkg.Scope().Lookup(typeName)
	require.NotNil(t, object, "the package declares no %s", typeName)
	structure, ok := object.Type().Underlying().(*types.Struct)
	require.True(t, ok, "%s is not a struct", typeName)
	for field := range structure.Fields() {
		if field.Name() == "peers" {
			return field
		}
	}
	require.FailNow(t, typeName+" has no peers field")
	return nil
}

// declName is "<receiver type>.<name>" for a function or method declaration,
// and "" for any other declaration.
func declName(decl ast.Decl) string {
	fn, ok := decl.(*ast.FuncDecl)
	if !ok {
		return ""
	}
	if fn.Recv == nil {
		return "." + fn.Name.Name
	}
	if len(fn.Recv.List) != 1 {
		return "?." + fn.Name.Name
	}
	receiver := fn.Recv.List[0].Type
	if star, isStar := receiver.(*ast.StarExpr); isStar {
		receiver = star.X
	}
	if ident, isIdent := receiver.(*ast.Ident); isIdent {
		return ident.Name + "." + fn.Name.Name
	}
	return "?." + fn.Name.Name
}

// peerMapWrites returns the position of every write to a peer map inside decl.
// sources are the objects that name one (peerMapSources). A local variable
// assigned from one names it too, from that assignment on.
func peerMapWrites(decl ast.Decl, info *types.Info, sources map[types.Object]bool) []token.Pos {
	aliases := make(map[types.Object]bool)
	isMap := func(expr ast.Expr) bool {
		expr = ast.Unparen(expr)
		if call, isCall := expr.(*ast.CallExpr); isCall {
			expr = ast.Unparen(call.Fun)
		}
		switch e := expr.(type) {
		case *ast.SelectorExpr:
			selection := info.Selections[e]
			return selection != nil && sources[selection.Obj()]
		case *ast.Ident:
			return aliases[info.ObjectOf(e)]
		}
		return false
	}
	noteAliases := func(assign *ast.AssignStmt) {
		if len(assign.Lhs) != len(assign.Rhs) {
			return
		}
		for i, value := range assign.Rhs {
			name, isIdent := assign.Lhs[i].(*ast.Ident)
			if !isIdent {
				continue
			}
			if object := info.ObjectOf(name); object != nil && isMap(value) {
				aliases[object] = true
			}
		}
	}
	var writes []token.Pos
	ast.Inspect(decl, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			for _, target := range n.Lhs {
				target = ast.Unparen(target)
				if _, isLocal := target.(*ast.Ident); isLocal {
					continue // A local variable that names another map writes none.
				}
				if index, isIndex := target.(*ast.IndexExpr); isIndex {
					target = index.X
				}
				if isMap(target) {
					writes = append(writes, target.Pos())
				}
			}
			noteAliases(n)
		case *ast.CallExpr:
			if len(n.Args) > 0 && isMap(n.Args[0]) && mutatesFirstArgument(n.Fun) {
				writes = append(writes, n.Pos())
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND && isMap(n.X) {
				writes = append(writes, n.Pos())
			}
		case *ast.KeyValueExpr:
			if key, isIdent := n.Key.(*ast.Ident); isIdent && sources[info.Uses[key]] {
				writes = append(writes, key.Pos())
			}
		}
		return true
	})
	return writes
}

// mutatesFirstArgument reports whether a call through fun changes the map it
// gets first: the delete and clear builtins, and the maps functions that write.
func mutatesFirstArgument(fun ast.Expr) bool {
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return f.Name == "delete" || f.Name == "clear"
	case *ast.SelectorExpr:
		pkg, isIdent := f.X.(*ast.Ident)
		if !isIdent || pkg.Name != "maps" {
			return false
		}
		return f.Sel.Name == "Copy" || f.Sel.Name == "DeleteFunc" || f.Sel.Name == "Insert"
	}
	return false
}
