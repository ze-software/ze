//go:build ze_bgp

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/config" // Register BGP peer validator for commit validation tests.
	"github.com/ze-software/ze/internal/component/config"
)

// TestAddPeerFormFields verifies AC-39 on the Add Peer form: the entry key is
// NOT written as a `name` leaf, and a blank connection/local/ip stays absent
// rather than inventing "auto". Without a group stating local ip the commit is
// refused; inside a group stating local ip the form shows the group's value,
// and clearing it leaves the peer leaf absent so the peer inherits it and
// commits cleanly.
//
// VALIDATES: AC-39 -- blank local ip stays absent (no name leaf; no invented auto).
// PREVENTS: the add form emitting a key-as-leaf or silently writing "auto".
func TestAddPeerFormFields(t *testing.T) {
	t.Run("standalone_blank_local_ip_stays_absent_and_commit_refuses", func(t *testing.T) {
		mgr, _ := newCommitTestManager(t)
		schema, err := config.YANGSchema()
		require.NoError(t, err)
		renderer, err := newHubRenderer()
		require.NoError(t, err)
		handler := handleConfigAdd(mgr, schema, renderer)

		form := url.Values{
			"name":                       {"lab-peer"},
			"_workbench":                 {"1"},
			"field:connection/remote/ip": {"192.0.2.1"},
			"field:session/asn/local":    {"65000"},
			"field:session/asn/remote":   {"65001"},
			"field:connection/local/ip":  {""},
		}
		req := postConfigRequest(t, "/config/add/bgp/peer/", form, "alice")
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)

		peers := mgr.snapshotTree("alice").GetContainer("bgp").GetList("peer")
		peer := peers["lab-peer"]
		require.NotNil(t, peer, "peer entry must be created")

		// F8 part 1: the key must not be duplicated as a `name` leaf.
		_, hasName := peer.Get("name")
		assert.False(t, hasName, "entry key must not be written as a name leaf")

		// AC-39: blank connection/local/ip must stay absent (never defaulted to auto).
		if conn := peer.GetContainer("connection"); conn != nil {
			if local := conn.GetContainer("local"); local != nil {
				_, hasIP := local.Get("ip")
				assert.False(t, hasIP, "blank local ip must stay absent")
			}
		}

		// Commit refuses the peer because it states and inherits no local ip.
		_, commitErr := commitNow(mgr, "alice")
		require.Error(t, commitErr, "UI-created peer with no local ip must be refused at commit")
		assert.Contains(t, commitErr.Error(), "local ip is required")
		assert.Contains(t, commitErr.Error(), "auto")
	})

	t.Run("grouped_peer_shows_group_local_ip_and_cleared_field_inherits", func(t *testing.T) {
		mgr, _ := newCommitTestManager(t)
		schema, err := config.YANGSchema()
		require.NoError(t, err)
		renderer, err := newHubRenderer()
		require.NoError(t, err)

		require.NoError(t, mgr.CreateEntry("alice", []string{"bgp", "group", "edge"}))
		require.NoError(t, mgr.SetValue("alice", []string{"bgp", "group", "edge", "connection", "local"}, "ip", "192.0.2.10"))

		// The add-entry overlay must pre-fill the group's local ip.
		formHandler := HandleConfigAddForm(mgr, schema, renderer)
		getReq := httptest.NewRequestWithContext(withUsername(t.Context(), "alice"), http.MethodGet, "/config/add-form/bgp/group/edge/peer/", http.NoBody)
		getRec := httptest.NewRecorder()
		formHandler.ServeHTTP(getRec, getReq)
		require.Equal(t, http.StatusOK, getRec.Code)
		assert.Contains(t, getRec.Body.String(), `value="192.0.2.10"`)

		// Clearing the field and posting blank leaves connection/local/ip absent
		// on the peer entry so it inherits the group's value and commits cleanly.
		addHandler := handleConfigAdd(mgr, schema, renderer)
		form := url.Values{
			"name":                       {"edge-peer"},
			"_workbench":                 {"1"},
			"field:connection/remote/ip": {"192.0.2.2"},
			"field:session/asn/local":    {"65000"},
			"field:session/asn/remote":   {"65002"},
			"field:connection/local/ip":  {""},
		}
		postReq := postConfigRequest(t, "/config/add/bgp/group/edge/peer/", form, "alice")
		postReq.Header.Set("HX-Request", "true")
		postRec := httptest.NewRecorder()
		addHandler.ServeHTTP(postRec, postReq)
		require.Equal(t, http.StatusOK, postRec.Code)

		group := mgr.snapshotTree("alice").GetContainer("bgp").GetList("group")["edge"]
		require.NotNil(t, group)
		peer := group.GetList("peer")["edge-peer"]
		require.NotNil(t, peer, "peer entry must be created inside group")

		_, hasName := peer.Get("name")
		assert.False(t, hasName, "entry key must not be written as a name leaf")
		if conn := peer.GetContainer("connection"); conn != nil {
			if local := conn.GetContainer("local"); local != nil {
				_, hasIP := local.Get("ip")
				assert.False(t, hasIP, "cleared local ip must stay absent so the peer inherits the group's value")
			}
		}

		result, commitErr := commitNow(mgr, "alice")
		require.NoError(t, commitErr, "grouped peer inherits local ip from group and commits cleanly")
		assert.Empty(t, result.conflicts)
	})
}
