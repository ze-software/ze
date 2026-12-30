// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper plugin lifecycle
// Related: register.go -- runPlugin, whose config handlers these tests drive
// Related: owned_rates_test.go -- startPlugin and the session helpers

package l2tpshaper

import (
	"context"
	"encoding/json"
	"testing"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func shaperPolicySection(policy string) rpc.ConfigSection {
	return rpc.ConfigSection{Root: configRootPolicyShaper, Data: `{"policy":{"shaper":` + policy + `}}`}
}

func shaperSection(l2tp string) rpc.ConfigSection {
	return rpc.ConfigSection{Root: configRootL2TP, Data: `{"l2tp":` + l2tp + `}`}
}

// callShaper sends one config callback to the running plugin, which MUST accept it.
func callShaper(t *testing.T, bridge *rpc.DirectBridge, callback string, input any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), ownedWait)
	defer cancel()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := bridge.SendCallback(ctx, "ze-plugin-callback:"+callback, raw)
	if err != nil {
		t.Fatalf("%s: %v", callback, err)
	}
	if len(answer) == 0 {
		return
	}
	var status rpc.ConfigApplyOutput
	if err := json.Unmarshal(answer, &status); err != nil {
		t.Fatalf("decode the answer of %s: %v", callback, err)
	}
	if status.Error != "" {
		t.Fatalf("%s: %s", callback, status.Error)
	}
}

func applyShaper(t *testing.T, bridge *rpc.DirectBridge, sections ...rpc.ConfigSection) {
	t.Helper()
	callShaper(t, bridge, "config-verify", &rpc.ConfigVerifyInput{Sections: sections})
	diffs := make([]rpc.ConfigDiffSection, 0, len(sections))
	for _, sec := range sections {
		diffs = append(diffs, rpc.ConfigDiffSection{Root: sec.Root})
	}
	callShaper(t, bridge, "config-apply", &rpc.ConfigApplyInput{Sections: diffs})
}

// commitShaper takes sections through the whole transaction, as an accepted commit does.
func commitShaper(t *testing.T, bridge *rpc.DirectBridge, sections ...rpc.ConfigSection) {
	t.Helper()
	applyShaper(t, bridge, sections...)
	callShaper(t, bridge, "config-committed", map[string]string{"transaction-id": "tx-1"})
}

func otherSessionDown(owner *shaperPlugin) {
	owner.onSessionDown(l2tpSessionDown(l2tpevents.SessionDownPayload{
		SubscriberID: ownedOtherSubscriber, TunnelID: 1, SessionID: 200,
	}))
}

// startShaper runs the registered shaper at 10 Mbit/s with one session up, over a
// backend that accepts every rate.
func startShaper(t *testing.T) (*rpc.DirectBridge, *doctorBackend) {
	t.Helper()
	_, backend := newDoctorOwner(t)
	t.Cleanup(func() { shaperInstance.cfgPtr.Store(nil) })
	bridge, _, err := startPlugin(t, Name,
		shaperPolicySection(`{"default":{"mode":"tbf","download-rate":"10mbit"}}`),
		shaperSection(`{"shaper":"default"}`))
	if err != nil {
		t.Fatalf("start of the shaper: %v", err)
	}
	doctorSessionUp(shaperInstance, doctorTestSubscriber)
	t.Cleanup(func() {
		doctorSessionDown(shaperInstance)
		otherSessionDown(shaperInstance)
	})
	return bridge, backend
}

// VALIDATES: after a commit that changes `policy shaper` and `l2tp shaper`, a new session gets the new rate
// and the one that is up keeps its own.
// PREVENTS: a commit that succeeds and changes nothing until the plugin restarts.
func TestShaperCommitChangesTheRateOfNewSessions(t *testing.T) {
	bridge, backend := startShaper(t)

	commitShaper(t, bridge,
		shaperPolicySection(`{"fast":{"mode":"tbf","download-rate":"20mbit","upload-rate":"8mbit"}}`),
		shaperSection(`{"shaper":"fast"}`))
	otherSessionUp(shaperInstance)
	mustLimit(t, backend.mockBackend, ownedOtherInterface, 20_000_000, 8_000_000)
	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 10_000_000)
}

// VALIDATES: a session that comes up between the apply and the rollback of a refused
// commit gets the running rate, and so does one that comes up after the rollback.
// PREVENTS: a session with the settings of a refused commit, which is no limit at all
// when that commit deleted `l2tp shaper`.
func TestShaperRefusedCommitReachesNoSession(t *testing.T) {
	for name, sections := range map[string][]rpc.ConfigSection{
		"deletes the block": {shaperPolicySection(`{"default":{"mode":"tbf","download-rate":"10mbit"}}`), shaperSection(`{}`)},
		"changes the rate":  {shaperPolicySection(`{"default":{"mode":"tbf","download-rate":"20mbit"}}`), shaperSection(`{"shaper":"default"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			bridge, backend := startShaper(t)

			applyShaper(t, bridge, sections...)
			otherSessionUp(shaperInstance)
			callShaper(t, bridge, "config-rollback", map[string]string{"transaction-id": "tx-1"})
			mustLimit(t, backend.mockBackend, ownedOtherInterface, 10_000_000, 10_000_000)

			otherSessionDown(shaperInstance)
			otherSessionUp(shaperInstance)
			mustLimit(t, backend.mockBackend, ownedOtherInterface, 10_000_000, 10_000_000)
		})
	}
}

// VALIDATES: after a commit that deletes `l2tp shaper`, a new session gets no limit and
// the one that is up keeps its own.
// PREVENTS: a deleted rate that still limits every new subscriber.
func TestShaperCommitThatDeletesTheBlockLimitsNoNewSession(t *testing.T) {
	bridge, backend := startShaper(t)

	commitShaper(t, bridge, shaperPolicySection(`{}`), shaperSection(`{}`))
	otherSessionUp(shaperInstance)

	if _, found := backend.getApplied(ownedOtherInterface); found {
		t.Fatalf("%s is limited by a block that was deleted", ownedOtherInterface)
	}
	mustLimit(t, backend.mockBackend, doctorTestInterface, 10_000_000, 10_000_000)
}
