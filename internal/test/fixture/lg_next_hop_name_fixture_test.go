package fixture

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the row check reads the next-hop cell as the looking glass renders
// it: the address and its name, or the address alone.
// PREVENTS: a name or an address found elsewhere in the row being read as the
// name of the next hop.
func TestJudgeLGNextHopRow(t *testing.T) {
	const (
		named   = `><td>10.60.1.0/24</td><td>192.0.2.7 <span class="next-hop-name">IX</span></td><td>65100</td></tr>`
		unnamed = `><td>10.60.1.0/24</td><td>192.0.2.7</td><td>65100</td></tr>`
	)
	for _, test := range []struct {
		name    string
		row     string
		want    string
		refusal string
	}{
		{name: "named as asked", row: named, want: "IX"},
		{name: "unnamed as asked", row: unnamed, want: lgNextHopNameNone},
		{name: "another name", row: named, want: "Other", refusal: "no cell reads"},
		{name: "a longer name", row: named, want: "I", refusal: "no cell reads"},
		{name: "no name where one is owed", row: unnamed, want: "IX", refusal: "no cell reads"},
		{name: "a name where none is owed", row: named, want: lgNextHopNameNone, refusal: "a name is shown"},
		{
			name: "the name beside another address",
			row:  `><td>192.0.2.7</td><td>192.0.2.8 <span class="next-hop-name">IX</span></td></tr>`,
			want: "IX", refusal: "no cell reads",
		},
		{
			name: "the name in another cell",
			row:  `><td>10.60.1.0/24</td><td>192.0.2.7</td><td>IX</td></tr>`,
			want: lgNextHopNameNone, refusal: "the row holds",
		},
		{
			name: "the name in an attribute",
			row:  `><td title="IX">10.60.1.0/24</td><td>192.0.2.7</td></tr>`,
			want: lgNextHopNameNone, refusal: "the row holds",
		},
		{
			name: "another next hop with no name",
			row:  `><td>10.60.1.0/24</td><td>192.0.2.70</td></tr>`,
			want: lgNextHopNameNone, refusal: "no cell reads",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := judgeLGNextHopRow(test.row, "192.0.2.7", test.want, "IX")
			if test.refusal == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.refusal)
		})
	}
}

// VALIDATES: the node check accepts one name field with the name asked for, or
// no name field at all.
// PREVENTS: a node that carries another name, or two, passing for a named one.
func TestJudgeLGNextHopNode(t *testing.T) {
	node := func(names ...string) []string {
		return append([]string{"node", "192.0.2.7", "layer=2"}, names...)
	}
	require.NoError(t, judgeLGNextHopNode(node("name=IX"), "IX"))
	require.NoError(t, judgeLGNextHopNode(node(), lgNextHopNameNone))
	require.Error(t, judgeLGNextHopNode(node(), "IX"))
	require.Error(t, judgeLGNextHopNode(node("name=IXP"), "IX"))
	require.Error(t, judgeLGNextHopNode(node("name=IX", "name=Other"), "IX"))
	require.Error(t, judgeLGNextHopNode(node("name=IX"), lgNextHopNameNone))
}

// VALIDATES: the driver reads both pages and fails when either of them
// disagrees with the name asked for.
// PREVENTS: a driver that stops at the route table, so a graph that lost its
// names still passes.
func TestLGNextHopNameReadsBothPages(t *testing.T) {
	serve := func(rowName, nodeName string) string {
		mux := http.NewServeMux()
		mux.HandleFunc("POST /lg/search", func(writer http.ResponseWriter, request *http.Request) {
			assert.Equal(t, "2001:db8:60::/48", request.FormValue("prefix"))
			fmt.Fprintf(writer, "<table><tr><th>Prefix</th></tr><tr><td>2001:db8:60::/48</td><td>2001:db8:ff::7%s</td></tr></table>", rowName) //nolint:errcheck // a lost answer fails the client
		})
		mux.HandleFunc("GET /lg/graph", func(writer http.ResponseWriter, request *http.Request) {
			assert.Equal(t, "nexthop", request.FormValue("mode"))
			assert.Equal(t, "text", request.FormValue("format"))
			fmt.Fprintf(writer, "node 2001:db8:ff::7 layer=2%s\n", nodeName) //nolint:errcheck // a lost answer fails the client
		})
		server := httptest.NewServer(mux)
		t.Cleanup(server.Close)
		_, port, err := net.SplitHostPort(server.Listener.Addr().String())
		require.NoError(t, err)
		return port
	}
	const named = ` <span class="next-hop-name">IX</span>`
	ask := func(port string, name ...string) error {
		return lgNextHopName(t.Context(), append([]string{port, "2001:db8:60::/48", "2001:db8:ff::7"}, name...))
	}

	require.NoError(t, ask(serve(named, " name=IX"), "IX"))
	require.NoError(t, ask(serve("", ""), lgNextHopNameNone, "IX"))
	require.ErrorContains(t, ask(serve("", " name=IX"), "IX"), "route table row")
	require.ErrorContains(t, ask(serve(named, ""), "IX"), "graph node")
	require.ErrorContains(t, ask(serve("", " name=IX"), lgNextHopNameNone, "IX"), "graph node")
}

// VALIDATES: a wrong argument is refused with the usage line.
// PREVENTS: a .ci typo that asks something other than what the test names.
func TestLGNextHopNameRefusesWrongArguments(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"8080", "10.60.1.0/24", "192.0.2.7"},
		{"0", "10.60.1.0/24", "192.0.2.7", "IX"},
		{"8080", "10.60.1.0", "192.0.2.7", "IX"},
		{"8080", "10.60.1.0/24", "nowhere", "IX"},
		{"8080", "10.60.1.0/24", "192.0.2.7", ""},
		{"8080", "10.60.1.0/24", "192.0.2.7", "two words"},
		{"8080", "10.60.1.0/24", "192.0.2.7", "IX", "more"},
		{"8080", "10.60.1.0/24", "192.0.2.7", "none"},
		{"8080", "10.60.1.0/24", "192.0.2.7", "none", ""},
		{"8080", "10.60.1.0/24", "192.0.2.7", "none", "IX", "more"},
	} {
		require.ErrorContains(t, lgNextHopName(t.Context(), args), lgNextHopNameUsage)
	}
}
