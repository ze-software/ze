// VALIDATES: VPP lifecycle event constants and typed JSON payload contracts.
// PREVENTS: drift in JSON field names or missing event/cause constants across publishers and subscribers.
package events

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEventPayloadsJSONContract(t *testing.T) {
	lost := LostPayload{Cause: LossCauseAliveTest}
	raw, err := json.Marshal(lost)
	if err != nil {
		t.Fatalf("marshal LostPayload: %v", err)
	}
	if got := string(raw); got != `{"cause":"alive-test"}` {
		t.Fatalf("LostPayload without outside-unit = %s, want {\"cause\":\"alive-test\"}", got)
	}

	lostOutside := LostPayload{Cause: LossCauseTransport, OutsideUnit: true}
	rawOutside, err := json.Marshal(lostOutside)
	if err != nil {
		t.Fatalf("marshal LostPayload (outside-unit): %v", err)
	}
	if !strings.Contains(string(rawOutside), `"outside-unit":true`) {
		t.Fatalf("LostPayload missing outside-unit:true: %s", rawOutside)
	}

	withdrawn := WithdrawnPayload{Reason: WithdrawReasonCrashLoop, Restarts: 3}
	rawWithdrawn, err := json.Marshal(withdrawn)
	if err != nil {
		t.Fatalf("marshal WithdrawnPayload: %v", err)
	}
	if got := string(rawWithdrawn); got != `{"reason":"crash-loop","restarts":3}` {
		t.Fatalf("WithdrawnPayload = %s, want {\"reason\":\"crash-loop\",\"restarts\":3}", got)
	}
}
