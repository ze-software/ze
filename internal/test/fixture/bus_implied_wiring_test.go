package fixture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

const (
	wiringTestAlert     = "acme:alert"
	wiringTestUpdate    = "bgp:update"
	wiringTestState     = "bgp:state"
	wiringTestAlerter   = "/bus/endpoint/alerter"
	wiringTestPlugin    = "ddos-flowspec"
	wiringTestInDaemon  = "/bus/endpoint/ddos-flowspec"
	wiringTestAliased   = "/bus/endpoint/my-ddos"
	wiringTestNoSender  = "no sender registered for message"
	wiringTestOtherNode = "/bus/endpoint/other"
)

// VALIDATES: every word of a delivery-edge call reaches its field.
// PREVENTS: a misspelled word that is dropped, which would leave a check weaker
// than the .ci line reads.
func TestParseDeliveryEdgeQuery(t *testing.T) {
	base := deliveryEdgeQuery{receiver: impliedPathCol, message: wiringTestAlert, wantOrigin: config.ImpliedOriginRegistered}
	withSender := base
	withSender.sender = wiringTestAlerter
	onlyOrigin := base
	onlyOrigin.only = true
	both := withSender
	both.only = true

	accepted := []struct {
		name  string
		extra []string
		want  deliveryEdgeQuery
	}{
		{"three words", nil, base},
		{"from", []string{"from", wiringTestAlerter}, withSender},
		{"only", []string{"only"}, onlyOrigin},
		{"from and only", []string{"from", wiringTestAlerter, "only"}, both},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseDeliveryEdgeQuery(append([]string{impliedPathCol, wiringTestAlert, config.ImpliedOriginRegistered}, tc.extra...))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	refused := [][]string{
		nil,
		{impliedPathCol, wiringTestAlert},
		{impliedPathCol, wiringTestAlert, config.ImpliedOriginRegistered, "from"},
		{impliedPathCol, wiringTestAlert, config.ImpliedOriginRegistered, "onlyy"},
		{impliedPathCol, wiringTestAlert, config.ImpliedOriginRegistered, "only", "from", wiringTestAlerter},
	}
	for _, args := range refused {
		_, err := parseDeliveryEdgeQuery(args)
		assert.ErrorContains(t, err, "usage: plugin/bus-assert-implied delivery-edge", "args %q", args)
	}
}

// VALIDATES: delivery-edge needs an edge of that message, receiver, sender and
// origin, and `only` refuses any other origin beside it.
// PREVENTS: a stale dormant edge that stays after the sender arrived and passes.
func TestJudgeDeliveryEdge(t *testing.T) {
	registered := busDeliveryEdgeView{
		SenderPath: wiringTestAlerter, ReceiverPath: impliedPathCol,
		Message: wiringTestAlert, Origin: config.ImpliedOriginRegistered,
	}
	dormant := busDeliveryEdgeView{
		ReceiverPath: impliedPathCol, Message: wiringTestAlert, Origin: config.ImpliedOriginDormant,
	}
	otherReceiver := dormant
	otherReceiver.ReceiverPath = wiringTestOtherNode
	otherMessage := dormant
	otherMessage.Message = wiringTestState
	grouped := busDeliveryEdgeView{
		SenderPath: wiringTestAlerter, Destinations: []string{impliedPathCol, wiringTestOtherNode},
		Message: wiringTestAlert, Origin: config.ImpliedOriginRegistered,
	}

	wantRegistered := deliveryEdgeQuery{
		receiver: impliedPathCol, message: wiringTestAlert,
		wantOrigin: config.ImpliedOriginRegistered, sender: wiringTestAlerter,
	}
	wantRegisteredOnly := wantRegistered
	wantRegisteredOnly.only = true
	wantDormant := deliveryEdgeQuery{receiver: impliedPathCol, message: wiringTestAlert, wantOrigin: config.ImpliedOriginDormant}
	wantDormantOnly := wantDormant
	wantDormantOnly.only = true

	tests := []struct {
		name    string
		edges   []busDeliveryEdgeView
		query   deliveryEdgeQuery
		wantErr string
	}{
		{"the dormant edge", []busDeliveryEdgeView{otherReceiver, dormant}, wantDormant, ""},
		{"no edge at all", nil, wantDormant, "no edge of acme:alert"},
		{"dormant for another receiver", []busDeliveryEdgeView{otherReceiver}, wantDormant, "no edge of acme:alert"},
		{"dormant for another message", []busDeliveryEdgeView{otherMessage}, wantDormant, "no edge of acme:alert"},
		{"registered, dormant wanted", []busDeliveryEdgeView{registered}, wantDormant, "no edge of acme:alert"},
		{"the registered edge alone", []busDeliveryEdgeView{registered, otherReceiver, otherMessage}, wantRegisteredOnly, ""},
		{"a dormant edge beside it", []busDeliveryEdgeView{registered, dormant}, wantRegisteredOnly, `origin "dormant"`},
		{"a dormant edge beside it, not asked", []busDeliveryEdgeView{registered, dormant}, wantRegistered, ""},
		{"another sender", []busDeliveryEdgeView{{
			SenderPath: wiringTestOtherNode, ReceiverPath: impliedPathCol,
			Message: wiringTestAlert, Origin: config.ImpliedOriginRegistered,
		}}, wantRegistered, "no edge of acme:alert"},
		{"a row of several destinations names no receiver", []busDeliveryEdgeView{grouped}, wantRegistered, "no edge of acme:alert"},
		{"only reads the destinations of such a row", []busDeliveryEdgeView{dormant, grouped}, wantDormantOnly, `origin "registered"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := judgeDeliveryEdge(tc.edges, tc.query)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func wiringTestParticipant(path string) config.ImpliedParticipant {
	return config.ImpliedParticipant{
		Path: path,
		Send: []config.ImpliedDirectionRule{{
			Message: wiringTestUpdate, Origin: config.ImpliedOriginRegistered, Allowed: true,
			Source: "registration of " + path, Targets: []string{impliedPeerEdge1, impliedPeerLab},
		}},
		Receive: []config.ImpliedDirectionRule{{
			Message: wiringTestState, Origin: config.ImpliedOriginRegistered, Allowed: true,
			Source: "registration of " + path, Targets: []string{impliedPeerEdge1},
		}},
	}
}

// VALIDATES: same-wiring compares message, origin and targets of both
// directions in any order, ignores the source, and needs the required send.
// PREVENTS: two reports that hold no rule and pass as equal.
func TestJudgeSameWiring(t *testing.T) {
	tests := []struct {
		name     string
		change   func(p *config.ImpliedParticipant)
		required string
		wantErr  string
	}{
		{"another source and target order", func(p *config.ImpliedParticipant) {
			p.Send[0].Targets = []string{impliedPeerLab, impliedPeerEdge1}
		}, wiringTestUpdate, ""},
		{"a missing send target", func(p *config.ImpliedParticipant) {
			p.Send[0].Targets = []string{impliedPeerEdge1}
		}, wiringTestUpdate, "send rules differ"},
		{"another send origin", func(p *config.ImpliedParticipant) {
			p.Send[0].Origin = config.ImpliedOriginWritten
		}, wiringTestUpdate, "send rules differ"},
		{"another receive message", func(p *config.ImpliedParticipant) {
			p.Receive[0].Message = wiringTestUpdate
		}, wiringTestUpdate, "receive rules differ"},
		{"no receive rule", func(p *config.ImpliedParticipant) { p.Receive = nil }, wiringTestUpdate, "receive rules differ"},
		{"the required message is only received", func(*config.ImpliedParticipant) {}, wiringTestState, "has no send rule for bgp:state"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			baseline, aliased := wiringTestParticipant(wiringTestInDaemon), wiringTestParticipant(wiringTestAliased)
			tc.change(&aliased)
			err := judgeSameWiring(&baseline, &aliased, tc.required)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}

	// Two rules that share message and origin are told apart by their targets.
	ordered, swapped := wiringTestParticipant(wiringTestInDaemon), wiringTestParticipant(wiringTestAliased)
	second := ordered.Receive[0]
	second.Targets = []string{impliedPeerLab}
	ordered.Receive = append(ordered.Receive, second)
	swapped.Receive = []config.ImpliedDirectionRule{second, swapped.Receive[0]}
	require.NoError(t, judgeSameWiring(&ordered, &swapped, wiringTestUpdate))

	empty := config.ImpliedParticipant{Path: wiringTestAliased}
	require.ErrorContains(t, judgeSameWiring(&empty, &empty, wiringTestUpdate), "has no send rule for bgp:update")
}

// VALIDATES: same-wiring reads the two files and the two paths it is given.
// PREVENTS: a participant absent from a snapshot that counts as wiring.
func TestBusAssertSameWiringFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, path string) string {
		content, err := json.Marshal(config.ImpliedEnvelope{Implied: config.ImpliedReport{
			Participants: []config.ImpliedParticipant{wiringTestParticipant(path)},
		}})
		require.NoError(t, err)
		file := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(file, content, 0o600))
		return file
	}
	baseline := write("baseline.json", wiringTestInDaemon)
	aliased := write("aliased.json", wiringTestAliased)

	require.NoError(t, busAssertSameWiring([]string{
		baseline, wiringTestInDaemon, aliased, wiringTestAliased, "requires-send", wiringTestUpdate,
	}))
	require.ErrorContains(t, busAssertSameWiring([]string{
		baseline, wiringTestInDaemon, baseline, wiringTestAliased, "requires-send", wiringTestUpdate,
	}), "not found in implied.participants")
	require.ErrorContains(t, busAssertSameWiring([]string{
		baseline, wiringTestInDaemon, aliased, wiringTestAliased, "requires", wiringTestUpdate,
	}), "usage:")
	require.ErrorContains(t, busAssertSameWiring([]string{
		baseline, wiringTestInDaemon, aliased, wiringTestAliased,
	}), "usage:")
}

// VALIDATES: endpoint accepts the endpoint's name and its compiled-in plugin.
// PREVENTS: an empty report, or a name that is only part of another, passing.
func TestJudgeImpliedEndpoint(t *testing.T) {
	named := []config.ImpliedEndpoint{{Name: "other"}, {Name: wiringTestPlugin}}
	compiled := []config.ImpliedEndpoint{{Name: "my-ddos", CompiledPlugin: wiringTestPlugin}}
	require.NoError(t, judgeImpliedEndpoint(named, wiringTestPlugin))
	require.NoError(t, judgeImpliedEndpoint(compiled, wiringTestPlugin))
	require.ErrorContains(t, judgeImpliedEndpoint(nil, wiringTestPlugin), "not found in implied.endpoints")
	require.ErrorContains(t, judgeImpliedEndpoint(named, "ddos"), "not found in implied.endpoints")
}

// VALIDATES: rule --dormant needs the dormant flag and a reason, and a rule
// query without the flag reads neither.
// PREVENTS: a rule whose origin says dormant while its reason is empty passing
// as a reception the operator can act on.
func TestJudgeImpliedRuleDormant(t *testing.T) {
	q, err := parseImpliedRuleQuery([]string{
		impliedPathCol, impliedDirReceive, wiringTestAlert, config.ImpliedOriginDormant, impliedFlagDormant,
	})
	require.NoError(t, err)
	assert.True(t, q.wantDormant)
	assert.Empty(t, q.wantTargets)

	tests := []struct {
		name    string
		dormant bool
		reason  string
		wantErr string
	}{
		{"dormant with a reason", true, wiringTestNoSender, ""},
		{"not dormant", false, wiringTestNoSender, "is not dormant"},
		{"dormant with no reason", true, "", "gives no reason"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			participants := []config.ImpliedParticipant{{
				Path: impliedPathCol,
				Receive: []config.ImpliedDirectionRule{{
					Message: wiringTestAlert, Origin: config.ImpliedOriginDormant,
					Dormant: tc.dormant, DormantReason: tc.reason,
				}},
			}}
			unflagged := q
			unflagged.wantDormant = false
			require.NoError(t, judgeImpliedRule(participants, unflagged))

			err := judgeImpliedRule(participants, q)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
