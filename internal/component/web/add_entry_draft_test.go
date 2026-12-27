package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const addEntryCommitted = `bgp {
	router-id 1.2.3.4
	peer alpha { connection { remote { ip 192.0.2.1; } } }
}
`

// TestAddJudgesTheConfigurationWithNoDraftOpen adds an entry as the first
// request of an account, and again after a discard, when no draft is open.
//
// VALIDATES: a key and a unique value that the committed configuration holds
// are refused, and the refused add changes nothing.
// PREVENTS: an add that writes its fields into the entry that has that name,
// because there was no open draft to compare with.
// MUTATION: read mgr.snapshotTree(username) in place of mgr.viewTree in
// HandleConfigAddWithAuthorizer.
func TestAddJudgesTheConfigurationWithNoDraftOpen(t *testing.T) {
	for _, c := range []struct {
		name, entry, ip, says string
	}{
		{"a taken name", "alpha", "192.0.2.9", "entry &#34;alpha&#34; already exists"},
		{"a taken address", "beta", "192.0.2.1", "already used by alpha"},
	} {
		for _, discarded := range []bool{false, true} {
			name := c.name + ", first request"
			if discarded {
				name = c.name + ", after a discard"
			}
			t.Run(name, func(t *testing.T) {
				mgr, schema := newPromotingEditorManagerOver(t, addEntryCommitted)
				renderer, err := newHubRenderer()
				require.NoError(t, err)
				if discarded {
					require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "9.9.9.9"))
					require.NoError(t, mgr.Discard("alice"))
				}
				req := postConfigRequest(t, "/config/add/bgp/peer/", url.Values{
					"name": {c.entry}, "field:connection/remote/ip": {c.ip},
					"field:session/asn/local": {"65000"}, "field:session/asn/remote": {"65001"},
				}, "alice")
				req.Header.Set("HX-Request", "true")
				rec := httptest.NewRecorder()
				handleConfigAdd(mgr, schema, renderer).ServeHTTP(rec, req)

				assert.Equal(t, http.StatusOK, rec.Code)
				assert.Contains(t, rec.Body.String(), c.says)
				assert.Zero(t, mgr.ChangeCount("alice"), "the refused add changed the draft")
			})
		}
	}
}
