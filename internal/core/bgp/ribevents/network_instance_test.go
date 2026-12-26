package ribevents

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: AC-1, AC-4, and boundary tests — BestChangeBatch, ReplayPage,
// ValidationRoute, RecoveryRequest, FlowSpecChange, SelectionDeferredEvent, and
// SelectionCompleteEvent omit network-instance in JSON for default and
// round-trip named VRFs ("red"); ValidationRoute fits a 15-byte label inside
// JSONSizeBound and refuses a 16-byte label before serialization;
// AppendRecoveryArgs/ParseRecoveryArgs round-trip default and named instances
// and refuse empty/over-length instances; selection deferral tracks each
// network instance independently.
// PREVENTS: VRF identity loss across RIB event wire payloads, buffer-bound
// underestimates for max-length VRF labels, or cross-VRF deferral collisions.
func TestRIBEventsNetworkInstanceAndBounds(t *testing.T) {
	t.Run("BestChangeBatch default omits and red round-trips", func(t *testing.T) {
		defBatch := BestChangeBatch{Protocol: "bgp", Family: family.IPv4Unicast, Changes: []BestChangeEntry{}}
		defWire, err := json.Marshal(&defBatch)
		if err != nil {
			t.Fatalf("marshal default BestChangeBatch: %v", err)
		}
		if strings.Contains(string(defWire), `"network-instance"`) {
			t.Errorf("default BestChangeBatch must omit network-instance: %s", defWire)
		}

		redBatch := BestChangeBatch{Protocol: "bgp", NetworkInstance: "red", Family: family.IPv4Unicast, Changes: []BestChangeEntry{}}
		redWire, err := json.Marshal(&redBatch)
		if err != nil {
			t.Fatalf("marshal red BestChangeBatch: %v", err)
		}
		if !strings.Contains(string(redWire), `"network-instance":"red"`) {
			t.Errorf("red BestChangeBatch missing network-instance=red: %s", redWire)
		}
		var decoded BestChangeBatch
		if err := json.Unmarshal(redWire, &decoded); err != nil {
			t.Fatalf("unmarshal red BestChangeBatch: %v", err)
		}
		if decoded.NetworkInstance != "red" {
			t.Errorf("decoded NetworkInstance = %q, want red", decoded.NetworkInstance)
		}
	})

	t.Run("ReplayPage default omits and red round-trips", func(t *testing.T) {
		defWire, err := json.Marshal(ReplayPage{LastIndex: 1})
		if err != nil {
			t.Fatalf("marshal default ReplayPage: %v", err)
		}
		if strings.Contains(string(defWire), `"network-instance"`) {
			t.Errorf("default ReplayPage must omit network-instance: %s", defWire)
		}

		redWire, err := json.Marshal(ReplayPage{NetworkInstance: "red", LastIndex: 2})
		if err != nil {
			t.Fatalf("marshal red ReplayPage: %v", err)
		}
		if !strings.Contains(string(redWire), `"network-instance":"red"`) {
			t.Errorf("red ReplayPage missing network-instance=red: %s", redWire)
		}
		var decoded ReplayPage
		if err := json.Unmarshal(redWire, &decoded); err != nil {
			t.Fatalf("unmarshal red ReplayPage: %v", err)
		}
		if decoded.NetworkInstance != "red" {
			t.Errorf("decoded ReplayPage.NetworkInstance = %q, want red", decoded.NetworkInstance)
		}
	})

	t.Run("ValidationRoute JSONSizeBound 15-byte fits and 16-byte refused", func(t *testing.T) {
		defRoute := ValidationRoute{
			Peer:   netip.MustParseAddr("192.0.2.2"),
			Family: family.IPv4Unicast,
			Prefix: netip.MustParsePrefix("203.0.113.0/24"),
		}
		defWire, err := json.Marshal(defRoute)
		if err != nil {
			t.Fatalf("marshal default ValidationRoute: %v", err)
		}
		if strings.Contains(string(defWire), `"network-instance"`) {
			t.Errorf("default ValidationRoute must omit network-instance: %s", defWire)
		}

		maxLabel := strings.Repeat("a", networkinstance.MaxNameLen)
		maxRoute := ValidationRoute{
			NetworkInstance: maxLabel,
			Peer:            netip.MustParseAddr("2001:db8::2"),
			PeerOwner:       77,
			ConnectionID:    88,
			Family:          family.IPv6Unicast,
			Prefix:          netip.MustParsePrefix("2001:db8:1::/48"),
			PathID:          9,
		}
		maxWire, err := json.Marshal(maxRoute)
		if err != nil {
			t.Fatalf("marshal 15-byte ValidationRoute: %v", err)
		}
		if len(maxWire) > maxRoute.JSONSizeBound() {
			t.Fatalf("encoded 15-byte route length %d exceeds JSONSizeBound %d", len(maxWire), maxRoute.JSONSizeBound())
		}
		var decoded ValidationRoute
		if err := json.Unmarshal(maxWire, &decoded); err != nil {
			t.Fatalf("unmarshal 15-byte ValidationRoute: %v", err)
		}
		if decoded != maxRoute {
			t.Errorf("decoded 15-byte route = %+v, want %+v", decoded, maxRoute)
		}

		// 16-byte label refused before serialization and on decode.
		overLabel := strings.Repeat("a", networkinstance.MaxNameLen+1)
		overRoute := maxRoute
		overRoute.NetworkInstance = overLabel
		if _, err := json.Marshal(overRoute); err == nil {
			t.Fatalf("expected 16-byte network-instance %q to be refused on marshal", overLabel)
		}
		var badDecode ValidationRoute
		badWire := `{"network-instance":"` + overLabel + `","peer-address":"192.0.2.2","peer-owner":1,"connection-id":"1","family":"ipv4/unicast","prefix":"10.0.0.0/8","path-id":0}`
		if err := json.Unmarshal([]byte(badWire), &badDecode); err == nil {
			t.Fatalf("expected 16-byte network-instance %q to be refused on unmarshal", overLabel)
		}
	})

	t.Run("RecoveryRequest args and JSON round-trip with bounds", func(t *testing.T) {
		key := RecoveryKey{NLRI: []byte{24, 198, 51, 100}}
		defReq := RecoveryRequest{
			Destination:      netip.MustParseAddr("192.0.2.2"),
			DestinationOwner: 10,
			Family:           family.IPv4Unicast,
			Keys:             []RecoveryKey{key},
		}
		defArgs := AppendRecoveryArgs(nil, &defReq)
		if slices.Contains(defArgs, recoveryInstanceKeyword) {
			t.Errorf("default RecoveryRequest args must omit network-instance: %q", defArgs)
		}
		parsedDef, err := ParseRecoveryArgs(defArgs)
		if err != nil {
			t.Fatalf("ParseRecoveryArgs(default): %v", err)
		}
		if parsedDef.NetworkInstance != "" {
			t.Errorf("parsed default NetworkInstance = %q, want empty", parsedDef.NetworkInstance)
		}

		redReq := defReq
		redReq.NetworkInstance = "red"
		redReq.Limit = 2
		redArgs := AppendRecoveryArgs(nil, &redReq)
		if !slices.Contains(redArgs, recoveryInstanceKeyword) {
			t.Errorf("red RecoveryRequest args missing network-instance: %q", redArgs)
		}
		parsedRed, err := ParseRecoveryArgs(redArgs)
		if err != nil {
			t.Fatalf("ParseRecoveryArgs(red): %v", err)
		}
		if parsedRed.NetworkInstance != "red" || parsedRed.Limit != 2 {
			t.Errorf("parsed red = {inst:%q limit:%d}, want {red 2}", parsedRed.NetworkInstance, parsedRed.Limit)
		}

		// Empty and >15-byte network-instance refused.
		badEmpty := []string{"192.0.2.2", "10", "ipv4/unicast", "false", "false", "network-instance", "", "18c63364="}
		if _, err := ParseRecoveryArgs(badEmpty); err == nil {
			t.Error("expected empty network-instance in recovery args to be refused")
		}
		badOver := []string{"192.0.2.2", "10", "ipv4/unicast", "false", "false", "network-instance", strings.Repeat("b", networkinstance.MaxNameLen+1), "18c63364="}
		if _, err := ParseRecoveryArgs(badOver); err == nil {
			t.Error("expected 16-byte network-instance in recovery args to be refused")
		}
	})

	t.Run("FlowSpecChange and selection deferral events and map isolation", func(t *testing.T) {
		defFS, err := json.Marshal(&FlowSpecChange{Family: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}})
		if err != nil {
			t.Fatalf("marshal default FlowSpecChange: %v", err)
		}
		if strings.Contains(string(defFS), `"network-instance"`) {
			t.Errorf("default FlowSpecChange must omit network-instance: %s", defFS)
		}
		redFS, err := json.Marshal(&FlowSpecChange{NetworkInstance: "red", Family: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}})
		if err != nil {
			t.Fatalf("marshal red FlowSpecChange: %v", err)
		}
		if !strings.Contains(string(redFS), `"network-instance":"red"`) {
			t.Errorf("red FlowSpecChange missing network-instance=red: %s", redFS)
		}

		defDefer, err := json.Marshal(&SelectionDeferredEvent{MaxDelay: 5 * time.Second})
		if err != nil {
			t.Fatalf("marshal default SelectionDeferredEvent: %v", err)
		}
		if strings.Contains(string(defDefer), `"network-instance"`) {
			t.Errorf("default SelectionDeferredEvent must omit network-instance: %s", defDefer)
		}
		redDefer, err := json.Marshal(&SelectionDeferredEvent{NetworkInstance: "red", MaxDelay: 5 * time.Second})
		if err != nil {
			t.Fatalf("marshal red SelectionDeferredEvent: %v", err)
		}
		if !strings.Contains(string(redDefer), `"network-instance":"red"`) {
			t.Errorf("red SelectionDeferredEvent missing network-instance=red: %s", redDefer)
		}

		defDone, err := json.Marshal(&SelectionCompleteEvent{})
		if err != nil {
			t.Fatalf("marshal default SelectionCompleteEvent: %v", err)
		}
		if strings.Contains(string(defDone), `"network-instance"`) {
			t.Errorf("default SelectionCompleteEvent must omit network-instance: %s", defDone)
		}
		redDone, err := json.Marshal(&SelectionCompleteEvent{NetworkInstance: "red"})
		if err != nil {
			t.Fatalf("marshal red SelectionCompleteEvent: %v", err)
		}
		if !strings.Contains(string(redDone), `"network-instance":"red"`) {
			t.Errorf("red SelectionCompleteEvent missing network-instance=red: %s", redDone)
		}

		ClearSelectionDeferred()
		ClearSelectionDeferredInInstance("red")
		t.Cleanup(func() {
			ClearSelectionDeferred()
			ClearSelectionDeferredInInstance("red")
		})

		NoteSelectionDeferred(3 * time.Second)
		NoteSelectionDeferredInInstance("red", 7*time.Second)
		if got := ActiveSelectionDeferral(); got != 3*time.Second {
			t.Errorf("ActiveSelectionDeferral() = %v, want 3s", got)
		}
		if got := ActiveSelectionDeferralInInstance("default"); got != 3*time.Second {
			t.Errorf("ActiveSelectionDeferralInInstance(default) = %v, want 3s", got)
		}
		if got := ActiveSelectionDeferralInInstance("red"); got != 7*time.Second {
			t.Errorf("ActiveSelectionDeferralInInstance(red) = %v, want 7s", got)
		}
		ClearSelectionDeferredInInstance("red")
		if got := ActiveSelectionDeferralInInstance("red"); got != 0 {
			t.Errorf("red deferral after clear = %v, want 0", got)
		}
		if got := ActiveSelectionDeferral(); got != 3*time.Second {
			t.Errorf("default deferral after clearing red = %v, want 3s", got)
		}
	})
}
