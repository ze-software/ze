package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bfd/yang" // Register the BFD YANG: single-hop-session is keyed `peer network-instance interface`.
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/zefs"
)

// twoLinkSessionsConfig is the AC-2 config of spec-bfd-link-local-peer-zone:
// one link-local peer on two links, each entry with its own profile.
const twoLinkSessionsConfig = `bfd {
	single-hop-session fe80::b {
		interface zbl0
		profile p0
	}
	single-hop-session fe80::b {
		interface zbl1
		profile p1
	}
}
`

// sessionList returns the bfd single-hop-session entries of tree.
func sessionList(t *testing.T, tree *config.Tree) map[string]*config.Tree {
	t.Helper()
	bfd := tree.GetContainer("bfd")
	require.NotNil(t, bfd, "bfd container")
	return bfd.GetList("single-hop-session")
}

// TestWebWalkAddressesMultiLeafKeyEntry is AC-13 of
// spec-bfd-link-local-peer-zone.
//
// GOAL: the web editor reaches the second entry of the AC-2 tree by its
// address as path segments. METHOD: walk the schema and the tree, build the
// context heading and the list table over the registered BFD YANG.
//
// VALIDATES: `.../single-hop-session/fe80::b/interface/zbl1` resolves to the
// zbl1 entry (never zbl0); the heading names one single-hop-session entry
// keyed `fe80::b interface zbl1`, never a list named `interface`; the list
// table heads its key column `peer` and links each row to its own address.
// PREVENTS: the walkers reading `interface` as a child name after a one-word
// key, which addressed the zbl0 entry or nothing.
func TestWebWalkAddressesMultiLeafKeyEntry(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(twoLinkSessionsConfig)
	require.NoError(t, err)

	zbl1Path := []string{"bfd", "single-hop-session", "fe80::b", "interface", "zbl1"}
	entry := walkTree(tree, schema, zbl1Path)
	require.NotNil(t, entry, "the zbl1 entry is reached by its address segments")
	profile, _ := entry.Get("profile")
	assert.Equal(t, "p1", profile, "the walk reaches the zbl1 entry, never the zbl0 one")
	zbl0 := walkTree(tree, schema, []string{"bfd", "single-hop-session", "fe80::b", "interface", "zbl0"})
	require.NotNil(t, zbl0)
	profile, _ = zbl0.Get("profile")
	assert.Equal(t, "p0", profile)
	assert.Nil(t, walkTree(tree, schema, []string{"bfd", "single-hop-session", "fe80::b"}),
		"the address with no interface is the separate entry fe80::b, absent here")

	assert.True(t, isListEntryPath(schema, zbl1Path), "the path ends at an entry address")
	node, err := walkSchema(schema, append(append([]string{}, zbl1Path...), "profile"))
	require.NoError(t, err)
	_, isLeaf := node.(*config.LeafNode)
	assert.True(t, isLeaf, "profile after the address is the entry's leaf")

	assert.Equal(t, []ContextEntry{{ListName: "single-hop-session", Key: "fe80::b interface zbl1"}},
		buildContextHeading(schema, zbl1Path))

	listPath := []string{"bfd", "single-hop-session"}
	listNode, ok := findListNode(schema, listPath)
	require.True(t, ok)
	keys := collectListKeys(tree, schema, listPath)
	table := buildListTable(tree, schema, listPath, listNode, keys, nil, "/show/bfd/single-hop-session/")
	require.NotEmpty(t, table.Columns)
	assert.Equal(t, "peer", table.Columns[0].Name, "the key column is headed by the first key leaf")
	urls := make(map[string]string, len(table.Rows))
	for _, row := range table.Rows {
		urls[row.KeyValue] = row.URL
	}
	assert.Equal(t, map[string]string{
		"fe80::b interface zbl0": "/show/bfd/single-hop-session/fe80::b/interface/zbl0/",
		"fe80::b interface zbl1": "/show/bfd/single-hop-session/fe80::b/interface/zbl1/",
	}, urls, "each row links to its own address segments")

	view, err := buildConfigViewData(schema, tree, listPath)
	require.NoError(t, err)
	require.Len(t, view.KeyLinks, 2)
	keyURLs := make(map[string]string, len(view.KeyLinks))
	for _, link := range view.KeyLinks {
		keyURLs[link.Name] = link.URL
	}
	assert.Equal(t, urls, keyURLs, "the CLI view carries the same complete entry addresses")
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	html := renderer.renderComponent("multi-key CLI links", configViewBody(view))
	for _, link := range view.KeyLinks {
		assert.Contains(t, html, `href="`+link.URL+`"`)
		assert.Contains(t, html, `>`+link.Name+`</a>`)
	}
}

// TestWebRenameOfMultiLeafKeyEntryChangesOnlyTheFirstValue is the web half of
// AC-18 of spec-bfd-link-local-peer-zone.
//
// GOAL: the web rename form and the web terminal move a multi-leaf-key entry
// by its first value only. METHOD: build the AC-2 entries in an
// EditorManager, then POST /config/rename/ and the actual terminal endpoint.
//
// VALIDATES: a rename to `fe80::c` moves the zbl0 entry to
// `fe80::c interface zbl0`, which still holds `interface zbl0`; a destination
// changing `interface` is refused on both routes naming the list and the leaf,
// and nothing changes; a destination equal to the source after carry-over is
// refused with "new key must differ from current key".
// PREVENTS: the form storing the entry under a key whose body disagrees with
// it, or reporting a usage error that names neither the list nor the leaf.
func TestWebRenameOfMultiLeafKeyEntryChangesOnlyTheFirstValue(t *testing.T) {
	mgr, schema := newHandlerTestManager(t)
	for _, link := range []string{"zbl0", "zbl1"} {
		require.NoError(t, mgr.SetValue("alice", []string{"bfd", "single-hop-session", "fe80::b", "interface", link}, "profile", "p-"+link))
	}
	handler := handleConfigRename(mgr, schema)
	post := func(newKey string) *httptest.ResponseRecorder {
		req := postConfigRequest(t, "/config/rename/bfd/single-hop-session/fe80::b/interface/zbl0/", url.Values{"new-key": {newKey}}, "alice")
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := post("fe80::b interface zbl2")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "rename refused: interface is part of the key of single-hop-session")
	assert.Contains(t, rec.Body.String(), "delete bfd single-hop-session fe80::b interface zbl0")
	assert.Contains(t, rec.Body.String(), "set bfd single-hop-session fe80::b interface zbl2")

	rec = post("fe80::b")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "new key must differ from current key")
	assert.Len(t, sessionList(t, mgr.snapshotTree("alice")), 2, "the refusals change nothing")

	before := config.Serialize(mgr.snapshotTree("alice"), schema)
	out := terminalAsUser(t, mgr, "alice", nil,
		"copy bfd single-hop-session fe80::b interface zbl1 to fe80::b interface zbl2").Output
	assert.Contains(t, out, "copy refused: interface is part of the key of single-hop-session")
	assert.Len(t, sessionList(t, mgr.snapshotTree("alice")), 2, "the terminal refusal changes nothing")
	assert.Equal(t, before, config.Serialize(mgr.snapshotTree("alice"), schema))

	rec = post("fe80::c")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	sessions := sessionList(t, mgr.snapshotTree("alice"))
	assert.Nil(t, sessions["fe80::b interface zbl0"])
	moved := sessions["fe80::c interface zbl0"]
	require.NotNil(t, moved, "the rename changes only the first value: %v", sessions)
	link, _ := moved.Get("interface")
	assert.Equal(t, "zbl0", link, "the key leaf carries over into the body")
	profile, _ := sessions["fe80::b interface zbl1"].Get("profile")
	assert.Equal(t, "p-zbl1", profile, "the zbl1 entry is untouched")
}

// TestWebRenameAndTerminalRefuseAKeylessListEntry is the web half of AC-19 of
// spec-bfd-link-local-peer-zone.
//
// GOAL: the web rename form and the web terminal refuse a rename or copy of
// a keyless list's entry, and of a keyed entry under one, with the CLI's
// message. METHOD: POST /config/rename/ and actual terminal requests over a
// schema holding a keyless list with a keyed list under it.
//
// VALIDATES: each route answers "<verb> refused: rule has no key, so its
// entries cannot be renamed or copied." and no mutation is staged or written.
// PREVENTS: the terminal renaming a keyless entry (it had no check), and the
// form answering with a message that names no list.
func TestWebRenameAndTerminalRefuseAKeylessListEntry(t *testing.T) {
	const module = `module ze-web-keyless-refusal-conf {
  yang-version 1.1;
  namespace "urn:ze:web-keyless-refusal";
  prefix probe;
  import ze-policy-conf { prefix policy; }
  augment "/policy:policy" {
    list rule {
      config false;
      leaf action { type string; }
      list match { key "name"; leaf name { type string; } leaf value { type string; } }
    }
  }
}`
	t.Cleanup(yangtest.UseModule(t, "ze-web-keyless-refusal-conf.yang", module))
	mgr, schema := newHandlerTestManager(t)
	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	before := config.Serialize(mgr.snapshotTree("alice"), schema)
	beforeDirty := us.editor.Dirty()
	historyKey := zefs.KeyHistory.Key("alice", cli.ModeConfig.String())
	var writes atomic.Int64
	var historyWrites atomic.Int64
	mgr.store.SetWriteObserver(func(key string) {
		if key == historyKey {
			historyWrites.Add(1)
			return
		}
		writes.Add(1)
	})
	t.Cleanup(func() {
		assert.NoError(t, mgr.Close())
		mgr.store.SetWriteObserver(nil)
	})
	handler := handleConfigRename(mgr, schema)
	var history []string

	for _, path := range [][]string{
		{"policy", "rule", "1"},
		{"policy", "rule", "1", "match", "m1"},
	} {
		req := postConfigRequest(t, "/config/rename/"+strings.Join(path, "/")+"/", url.Values{"new-key": {"2"}}, "alice")
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%v", path)
		assert.Contains(t, rec.Body.String(), "rename refused: rule has no key, so its entries cannot be renamed or copied.", "%v", path)

		for _, verb := range []string{"rename", "copy"} {
			line := verb + " " + strings.Join(path, " ") + " to 2"
			history = append(history, line)
			out := terminalAsUser(t, mgr, "alice", nil, line).Output
			assert.Equal(t, "error: "+verb+" refused: rule has no key, so its entries cannot be renamed or copied.", out, "%v", path)
		}
		assert.Equal(t, before, config.Serialize(mgr.snapshotTree("alice"), schema), "the refused paths preserve the candidate")
		assert.Equal(t, beforeDirty, us.editor.Dirty(), "the refusals stage no mutation")
	}
	assert.Zero(t, writes.Load(), "a refused rename or copy never writes a mutation to the editor store")
	accepted := terminalAsUser(t, mgr, "alice", nil, "set bgp router-id 192.0.2.71")
	require.NotContains(t, accepted.Output, "error:")
	assert.Positive(t, writes.Load(), "the observer must see a valid mutation through the acquired write guard")

	// AC-40 records submitted commands even when execution refuses them.
	// Join publication before checking its bytes or removing the observer.
	require.NoError(t, mgr.Close())
	assert.Positive(t, historyWrites.Load(), "the exact recall key must receive an accepted publication")
	recalled, err := mgr.store.ReadKey(historyKey)
	require.NoError(t, err)
	history = append(history, "set bgp router-id 192.0.2.71")
	assert.Equal(t, strings.Join(history, "\n"), string(recalled), "drained recall contains every submitted command")
}

// TestWebAddKeepsTheCaseOfTheFirstKeyValue is AC-20 of
// spec-bfd-link-local-peer-zone, with the multi-leaf address the add form
// builds from its posted key leaves.
//
// GOAL: the web add form stores an entry under the key the operator typed.
// METHOD: POST /config/add/ for a single-key list with `name` `Eth0` and its
// required fields, then
// for single-hop-session with `name` `fe80::b` and `field:interface` `zbl1`.
//
// VALIDATES: the peer entry is stored under `Eth0`, never `eth0`; the session
// is stored under `fe80::b interface zbl1` and holds `interface zbl1`.
// PREVENTS: HandleConfigAddWithAuthorizer lowercasing the first key value,
// and a multi-leaf entry being created under its first value alone.
func TestWebAddKeepsTheCaseOfTheFirstKeyValue(t *testing.T) {
	mgr, schema := newHandlerTestManager(t)
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	handler := handleConfigAdd(mgr, schema, renderer)
	add := func(urlPath string, form url.Values) *httptest.ResponseRecorder {
		req := postConfigRequest(t, urlPath, form, "alice")
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := add("/config/add/bgp/peer/", url.Values{
		"name":                       {"Eth0"},
		"field:connection/remote/ip": {"10.0.0.7"},
		"field:session/asn/local":    {"65000"},
		"field:session/asn/remote":   {"65001"},
	})
	require.Less(t, rec.Code, http.StatusBadRequest, rec.Body.String())
	require.NotNil(t, mgr.snapshotTree("alice"), "the add reached the editor: %s", rec.Body.String())
	peers := mgr.snapshotTree("alice").GetContainer("bgp").GetList("peer")
	assert.NotNil(t, peers["Eth0"], "the first key value keeps its case: %v", peers)
	assert.Nil(t, peers["eth0"])

	rec = add("/config/add/bfd/single-hop-session/", url.Values{"name": {"fe80::b"}, "field:interface": {"zbl1"}})
	require.Less(t, rec.Code, http.StatusBadRequest, rec.Body.String())
	assert.Equal(t, showPathPrefix+"bfd/single-hop-session/", rec.Header().Get("HX-Redirect"),
		"a list with no table to swap reloads its list view")
	sessions := sessionList(t, mgr.snapshotTree("alice"))
	entry := sessions["fe80::b interface zbl1"]
	require.NotNil(t, entry, "the posted key leaf completes the address: %v", sessions)
	link, _ := entry.Get("interface")
	assert.Equal(t, "zbl1", link)
	assert.Nil(t, sessions["fe80::b"], "never created under the first value alone")
}

// TestWebAddRefusesASecondCreateOfOneMultiLeafAddress is the create half of
// AC-14 of spec-bfd-link-local-peer-zone.
//
// GOAL: an absent key leaf compares as its YANG default, so a second create
// that spells the default out names the entry the first one made. METHOD: add
// `fe80::b interface zbl0`, then add it again posting `network-instance default`.
//
// VALIDATES: the second add is refused with "already exists" naming the
// canonical key `fe80::b interface zbl0`, and the list still holds one entry.
// PREVENTS: a create that differs only by a key leaf at its default being
// read as a new entry, or silently editing the existing one.
func TestWebAddRefusesASecondCreateOfOneMultiLeafAddress(t *testing.T) {
	mgr, schema := newHandlerTestManager(t)
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	handler := handleConfigAdd(mgr, schema, renderer)
	add := func(form url.Values) *httptest.ResponseRecorder {
		req := postConfigRequest(t, "/config/add/bfd/single-hop-session/", form, "alice")
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := add(url.Values{"name": {"fe80::b"}, "field:interface": {"zbl0"}})
	require.Less(t, rec.Code, http.StatusBadRequest, rec.Body.String())
	require.NotNil(t, sessionList(t, mgr.snapshotTree("alice"))["fe80::b interface zbl0"], rec.Body.String())

	rec = add(url.Values{"name": {"fe80::b"}, "field:interface": {"zbl0"}, "field:network-instance": {"default"}})
	assert.Contains(t, rec.Body.String(), `entry &#34;fe80::b interface zbl0&#34; already exists`,
		"the second create is refused as the entry the first one made")
	sessions := sessionList(t, mgr.snapshotTree("alice"))
	assert.Len(t, sessions, 1, "one entry, never two: %v", sessions)
	_, vrfWritten := sessions["fe80::b interface zbl0"].Get("network-instance")
	assert.False(t, vrfWritten, "the refused create wrote nothing into the existing entry")
}
