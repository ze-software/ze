package bridge

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: the bridge answers ExaBGP's `status` with the pinned ExaBGP's bytes.
// PREVENTS: a status line refused, or a peer printed with a state ze never had.

// TestBridgeReadsTheStatusLine holds the two spellings of ExaBGP's daemon
// status: `status` (API 4) and `daemon status` (API 6), with or without the
// trailing `json` (src/exabgp/reactor/api/dispatch/v4.py maps `status` to
// `daemon status`). The bridge performs it itself, so the line carries no
// command.
func TestBridgeReadsTheStatusLine(t *testing.T) {
	for _, line := range []string{"status", "daemon status", "status json", "daemon status json"} {
		translation, err := TranslateLine(line)
		require.NoError(t, err, line)
		assert.Equal(t, LocalStatus, translation.Local, line)
		assert.True(t, translation.Nothing(), line)
	}
}

// TestStatusAnswersInJSONAsExaBGPDecides holds API._answers_in_json at the
// pinned ExaBGP (src/exabgp/reactor/api/__init__.py): a script held to API 6
// always reads JSON, any other only when the line's last word is `json`.
func TestStatusAnswersInJSONAsExaBGPDecides(t *testing.T) {
	assert.True(t, StatusInJSON(APIV6, "daemon status"))
	assert.False(t, StatusInJSON(APIV4, "status"))
	assert.True(t, StatusInJSON(APIV4, "status json"))
	assert.False(t, StatusInJSON(APIVersionAuto, "status"))
	assert.True(t, StatusInJSON(APIVersionAuto, "status   json "))
}

// statusDetail is what `show bgp peer` answers for two peers, the list of peer
// rows cut to the fields the status line reads.
const statusDetail = `[
 {"name":"edge","address":"192.0.2.9","remote-as":65002,"local-as":65001,"router-id":"10.0.0.1","state":"opensent","peer-state":"connecting"},
 {"address":"127.0.0.1","remote-as":65535,"local-as":65535,"router-id":"127.0.0.1","local-ip":"127.0.0.1","state":"established","peer-state":"established"}]`

// TestBridgeStatusUsesThePeerRows proves ExaBGP `status` dispatches
// `show bgp peer` and reads its answer, the list of peer rows, into ExaBGP
// status peers identically.
//
// VALIDATES: StatusPeerCommand is "show bgp peer" and StatusPeers decodes its
// row list into ExaBGP neighbor names and FSM states.
// PREVENTS: ExaBGP `status` dispatching the retired `| extensive` view, which
// the dispatcher refuses, so every status line answered `error`.
func TestBridgeStatusUsesThePeerRows(t *testing.T) {
	assert.Equal(t, "show bgp peer", StatusPeerCommand)

	peers, err := StatusPeers(json.RawMessage(statusDetail))
	require.NoError(t, err)
	assert.Equal(t, []StatusPeer{
		{Name: "neighbor 127.0.0.1 local-ip 127.0.0.1 local-as 65535 peer-as 65535 router-id 127.0.0.1 family-allowed in-open", State: "ESTABLISHED"},
		{Name: "neighbor 192.0.2.9 local-ip auto local-as 65001 peer-as 65002 router-id 10.0.0.1 family-allowed in-open", State: "OPENSENT"},
	}, peers)
}

// TestStatusPeersRefuseAnAnswerThatIsNotTheRowList proves an answer that is not
// the list of peer rows is an error, never an empty peer list: the record that
// once wrapped the rows under "peers", a JSON null, and a scalar.
//
// VALIDATES: StatusPeers refuses every document but the row list.
// PREVENTS: `status` answering "Peers: 0" for a daemon whose peers it could
// not read.
func TestStatusPeersRefuseAnAnswerThatIsNotTheRowList(t *testing.T) {
	for _, detail := range []string{
		`{"peers":[{"address":"127.0.0.1","state":"established"}]}`,
		`null`,
		`"null"`,
		`42`,
	} {
		peers, err := StatusPeers(json.RawMessage(detail))
		require.Error(t, err, detail)
		assert.ErrorIs(t, err, errStatusDetail, detail)
		assert.Nil(t, peers, detail)
	}

	peers, err := StatusPeers(json.RawMessage(`[]`))
	require.NoError(t, err)
	assert.Empty(t, peers, "a daemon with no peer answers [] and lists none")
}

// TestStatusPeersNameEachPeerAsExaBGPDoes holds ExaBGP's peer key and state:
// the key of reactor._peers is Neighbor.name() (src/exabgp/bgp/neighbor/neighbor.py,
// `neighbor {ip} local-ip {local} local-as {as} peer-as {as} router-id {id}
// family-allowed in-open`, `auto` for an unset local address), and the state is
// FSM.name(), the RFC 4271 Section 8.2.2 state in upper case. ze's row list
// does not follow ExaBGP's configuration order, so the peers are ordered by
// address.
func TestStatusPeersNameEachPeerAsExaBGPDoes(t *testing.T) {
	peers, err := StatusPeers(json.RawMessage(statusDetail))
	require.NoError(t, err)
	assert.Equal(t, []StatusPeer{
		{Name: "neighbor 127.0.0.1 local-ip 127.0.0.1 local-as 65535 peer-as 65535 router-id 127.0.0.1 family-allowed in-open", State: "ESTABLISHED"},
		{Name: "neighbor 192.0.2.9 local-ip auto local-as 65001 peer-as 65002 router-id 10.0.0.1 family-allowed in-open", State: "OPENSENT"},
	}, peers)
}

// TestStatusPeersRefuseARowWithoutItsState proves a peer row with no FSM state
// is an error, never a peer printed with an empty or invented state.
func TestStatusPeersRefuseARowWithoutItsState(t *testing.T) {
	_, err := StatusPeers(json.RawMessage(`[{"address":"127.0.0.1","remote-as":1,"local-as":1,"router-id":"1.1.1.1","peer-state":"stopped"}]`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "carries no state")
}

// VALIDATES: The native FSM state supplies all six ExaBGP state names.
// PREVENTS: Using the peer lifecycle, shutdown reason, or an unknown state.
func TestStatusPeersReadsFSMState(t *testing.T) {
	for _, test := range []struct {
		native string
		want   string
	}{
		{"idle", "IDLE"},
		{"connect", "CONNECT"},
		{"active", "ACTIVE"},
		{"opensent", "OPENSENT"},
		{"openconfirm", "OPENCONFIRM"},
		{"established", "ESTABLISHED"},
		{"passive", ""},
		{"ESTABLISHED", ""},
	} {
		t.Run(test.native, func(t *testing.T) {
			detail := json.RawMessage(`[{"address":"127.0.0.1","state":"` + test.native + `"}]`)
			peers, err := StatusPeers(detail)
			if test.want == "" {
				require.ErrorContains(t, err, "unrecognized state")
				return
			}
			require.NoError(t, err)
			require.Len(t, peers, 1)
			assert.Equal(t, test.want, peers[0].State)
		})
	}

	peers, err := StatusPeers(json.RawMessage(`[{"address":"127.0.0.1","state":"idle","peer-state":"idle-hold","state-reason":"operator-shutdown"}]`))
	require.NoError(t, err)
	require.Len(t, peers, 1)
	assert.Equal(t, "IDLE", peers[0].State)
}

// TestStatusReplyUnchangedAcrossStateRename holds the answer reactor.py `status` writes at
// the pinned ExaBGP, in both forms. Text: one processes.write per line.
// JSON: json.dumps with its default separators, start_time a float.
func TestStatusReplyUnchangedAcrossStateRename(t *testing.T) {
	peers, err := StatusPeers(json.RawMessage(`[{"address":"127.0.0.1","remote-as":65535,"local-as":65535,"router-id":"127.0.0.1","local-ip":"127.0.0.1","state":"established","peer-state":"established"}]`))
	require.NoError(t, err)
	start := time.Unix(1760960000, 250000000)
	info := statusInfo{
		uuid:  "0b5c2c8e-7a4e-4f7e-9d2a-3c1e5f6a7b8c",
		pid:   4242,
		start: start,
		now:   start.Add(3*time.Hour + 4*time.Minute + 5*time.Second + 900*time.Millisecond),
		peers: peers,
	}

	var text bytes.Buffer
	info.write(&text, false)
	assert.Equal(t, "ExaBGP Daemon Status\n"+
		"====================\n"+
		"Version: "+Version+"\n"+
		"UUID: 0b5c2c8e-7a4e-4f7e-9d2a-3c1e5f6a7b8c\n"+
		"PID: 4242\n"+
		"Uptime: 3h 4m 5s\n"+
		"Peers: 1\n"+
		"  - neighbor 127.0.0.1 local-ip 127.0.0.1 local-as 65535 peer-as 65535 router-id 127.0.0.1 family-allowed in-open: ESTABLISHED\n",
		text.String())

	// start_time is the nanoseconds as a double divided by 1e9, which is how
	// CPython's time.time() reaches its float, so the digits are Python's own:
	// python3 -c "print(repr(float(1760960000250000000)/1e9))" prints
	// 1760960000.2499998.
	var object bytes.Buffer
	info.write(&object, true)
	assert.Equal(t, `{"version": "`+Version+`", "uuid": "0b5c2c8e-7a4e-4f7e-9d2a-3c1e5f6a7b8c", "pid": 4242, "uptime": 11045, "start_time": 1760960000.2499998, `+
		`"peers": {"neighbor 127.0.0.1 local-ip 127.0.0.1 local-as 65535 peer-as 65535 router-id 127.0.0.1 family-allowed in-open": "ESTABLISHED"}}`+"\n",
		object.String())

	// No peer: the text has no peer line and the JSON an empty object.
	info.peers = nil
	info.start = time.Unix(1760960000, 0)
	object.Reset()
	info.write(&object, true)
	assert.Contains(t, object.String(), `"start_time": 1760960000.0, "peers": {}}`)
	text.Reset()
	info.write(&text, false)
	assert.True(t, bytes.HasSuffix(text.Bytes(), []byte("Peers: 0\n")), text.String())
}

// VALIDATES: ExaBGP status and state events carry their established API vocabulary.
// PREVENTS: Ze peer lifecycle names leaking into an ExaBGP script's output.
func TestBridgeOutputCarriesNoLifecycleName(t *testing.T) {
	for _, state := range []string{"stopped", "connecting", "passive", "idle-hold"} {
		t.Run(state, func(t *testing.T) {
			peers, err := StatusPeers(json.RawMessage(`[{"address":"127.0.0.1","state":"idle","peer-state":"` + state + `"}]`))
			require.NoError(t, err)
			assert.NotContains(t, string(StatusReply(peers, false)), state)
			assert.NotContains(t, string(StatusReply(peers, true)), state)

			const base = `{"type":"bgp","bgp":{` + zePeerJSON + `,"peer-state":"`
			for _, test := range []struct {
				payload string
				state   string
				text    string
			}{
				{`"message":{"type":"connected"}`, "connected", "neighbor 10.0.0.2 connected\n"},
				{`"message":{"type":"state"},"state":"up"`, "up", "neighbor 10.0.0.2 up\n"},
				{`"message":{"type":"state"},"state":"down","reason":"tcp-failure"`, "down", "neighbor 10.0.0.2 down - closing connection\n"},
				{`"message":{"type":"fsm"},"fsm":{"from":"CONNECT","to":"ACTIVE"}`, "ACTIVE", ""},
			} {
				event := readZeLine(t, base+state+`",`+test.payload+`}}`)
				log := slogutil.DiscardLogger()
				assert.Equal(t, test.text, string(event.Line(FormatV4Text, log)))
				for _, format := range []Format{FormatV4JSON, FormatV6JSON} {
					line := string(event.Line(format, log))
					assert.Contains(t, line, `"state": "`+test.state+`"`, "%s: %s", format, test.payload)
					assert.NotContains(t, line, state, "%s: %s", format, test.payload)
				}
			}
		})
	}
}
