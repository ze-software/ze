package events

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

func TestBestChangeEntryJSON_BackwardsCompatible(t *testing.T) {
	entry := BestChangeEntry{
		Action:   routeaction.Add,
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:  netip.MustParseAddr("192.168.1.1"),
		Protocol: "bgp",
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(data)
	if contains(s, "route-type") {
		t.Error("zero RouteType should be omitted from JSON")
	}
	if contains(s, "metric") {
		t.Error("zero Metric should be omitted from JSON")
	}
	if contains(s, "table-id") {
		t.Error("zero TableID should be omitted from JSON")
	}
	if contains(s, "ecmp-paths") {
		t.Error("nil ECMPPaths should be omitted from JSON")
	}
	if contains(s, "srv6-sid") {
		t.Error("zero SRv6SID should be omitted from JSON")
	}
}

func TestBestChangeEntryJSON_RichFields(t *testing.T) {
	entry := BestChangeEntry{
		Action:    routeaction.Add,
		Prefix:    netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:   netip.MustParseAddr("192.168.1.1"),
		Protocol:  "bgp",
		RouteType: RouteTypeUnicast,
		Metric:    100,
		TableID:   42,
		ECMPPaths: []ECMPPath{
			{NextHop: netip.MustParseAddr("192.168.1.1"), Weight: 1},
			{NextHop: netip.MustParseAddr("192.168.1.2"), Weight: 1},
		},
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(data)
	if !contains(s, `"route-type":1`) {
		t.Errorf("expected route-type:1 in %s", s)
	}
	if !contains(s, `"metric":100`) {
		t.Errorf("expected metric:100 in %s", s)
	}
	if !contains(s, `"table-id":42`) {
		t.Errorf("expected table-id:42 in %s", s)
	}
	if !contains(s, `"ecmp-paths"`) {
		t.Errorf("expected ecmp-paths in %s", s)
	}

	var decoded BestChangeEntry
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.RouteType != RouteTypeUnicast {
		t.Errorf("RouteType = %d, want %d", decoded.RouteType, RouteTypeUnicast)
	}
	if decoded.Metric != 100 {
		t.Errorf("Metric = %d, want 100", decoded.Metric)
	}
	if decoded.TableID != 42 {
		t.Errorf("TableID = %d, want 42", decoded.TableID)
	}
	if len(decoded.ECMPPaths) != 2 {
		t.Fatalf("ECMPPaths len = %d, want 2", len(decoded.ECMPPaths))
	}
	if decoded.ECMPPaths[0].Weight != 1 {
		t.Errorf("ECMPPaths[0].Weight = %d, want 1", decoded.ECMPPaths[0].Weight)
	}
}

func TestBestChangeEntryJSON_Blackhole(t *testing.T) {
	entry := BestChangeEntry{
		Action:    routeaction.Add,
		Prefix:    netip.MustParsePrefix("192.0.2.0/24"),
		Protocol:  "static",
		RouteType: RouteTypeBlackhole,
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded BestChangeEntry
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.RouteType != RouteTypeBlackhole {
		t.Errorf("RouteType = %d, want %d (blackhole)", decoded.RouteType, RouteTypeBlackhole)
	}
	if decoded.NextHop.IsValid() {
		t.Error("blackhole route should have zero next-hop")
	}
}

func TestBestChangeEntryJSON_ECMPWithLabels(t *testing.T) {
	entry := BestChangeEntry{
		Action:   routeaction.Add,
		Prefix:   netip.MustParsePrefix("10.1.0.0/16"),
		Protocol: "bgp",
		ECMPPaths: []ECMPPath{
			{NextHop: netip.MustParseAddr("10.0.0.1"), Weight: 2, Labels: []uint32{100, 200}},
			{NextHop: netip.MustParseAddr("10.0.0.2"), Weight: 1, Labels: []uint32{300}},
		},
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded BestChangeEntry
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded.ECMPPaths) != 2 {
		t.Fatalf("ECMPPaths len = %d, want 2", len(decoded.ECMPPaths))
	}
	if len(decoded.ECMPPaths[0].Labels) != 2 {
		t.Errorf("ECMPPaths[0].Labels len = %d, want 2", len(decoded.ECMPPaths[0].Labels))
	}
	if decoded.ECMPPaths[0].Labels[0] != 100 || decoded.ECMPPaths[0].Labels[1] != 200 {
		t.Errorf("ECMPPaths[0].Labels = %v, want [100, 200]", decoded.ECMPPaths[0].Labels)
	}
}

// TestReplayBatchJSONTagsStable pins the external JSON contract for the replay
// marker on (system-rib, best-change): a full-table replay batch marshals
// `"replay":true`, and an incremental batch omits the key entirely. It is
// round-trip based (decode a fixed wire literal, re-encode) so it holds both
// before and after the Replay-bool -> token-derived-marker migration
// (spec-unify-replay, A-4/AC-7). FIB backends running as external plugin
// processes decode this wire, so the tag must never move.
func TestReplayBatchJSONTagsStable(t *testing.T) {
	// Replay batch: "replay":true survives a decode/encode round-trip.
	const replayWire = `{"family":"ipv4/unicast","replay":true,"changes":[]}`
	var rb BestChangeBatch
	if err := json.Unmarshal([]byte(replayWire), &rb); err != nil {
		t.Fatalf("unmarshal replay: %v", err)
	}
	out, err := json.Marshal(&rb)
	if err != nil {
		t.Fatalf("marshal replay: %v", err)
	}
	if !contains(string(out), `"replay":true`) {
		t.Errorf("replay batch must marshal \"replay\":true, got %s", out)
	}

	// Incremental batch: no "replay" key on the wire.
	const incWire = `{"family":"ipv4/unicast","changes":[]}`
	var ib BestChangeBatch
	if err := json.Unmarshal([]byte(incWire), &ib); err != nil {
		t.Fatalf("unmarshal incremental: %v", err)
	}
	out2, err := json.Marshal(&ib)
	if err != nil {
		t.Fatalf("marshal incremental: %v", err)
	}
	if contains(string(out2), `"replay"`) {
		t.Errorf("incremental batch must omit \"replay\", got %s", out2)
	}
}

func contains(s, substr string) bool {
	return strings.Contains(s, substr)
}

// VALIDATES: BestChangeEntry omits zero Distance and round-trips non-zero
// Distance as "distance" in JSON for external FIB plugins.
// PREVENTS: External FIB processes losing administrative distance on the wire.
func TestBestChangeEntryJSON_Distance(t *testing.T) {
	plain := BestChangeEntry{
		Action:   routeaction.Add,
		Prefix:   netip.MustParsePrefix("::/0"),
		NextHop:  netip.MustParseAddr("2001:db8::1"),
		Protocol: "bgp",
	}
	rawPlain, err := json.Marshal(plain)
	if err != nil {
		t.Fatalf("marshal plain: %v", err)
	}
	if contains(string(rawPlain), `"distance"`) {
		t.Errorf("zero Distance must be omitted from JSON, got %s", rawPlain)
	}

	withDist := plain
	withDist.Distance = 20
	rawDist, err := json.Marshal(withDist)
	if err != nil {
		t.Fatalf("marshal with distance: %v", err)
	}
	if !contains(string(rawDist), `"distance":20`) {
		t.Errorf("expected \"distance\":20 in %s", rawDist)
	}
	var decoded BestChangeEntry
	if err := json.Unmarshal(rawDist, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Distance != 20 {
		t.Errorf("Distance = %d, want 20", decoded.Distance)
	}
}

// VALIDATES: BestChangeEntry omits zero PathMTU and round-trips non-zero
// PathMTU as "path-mtu" in JSON for external FIB plugins.
// PREVENTS: External FIB processes losing RSVP-TE ingress PathMTU on the wire.
func TestBestChangeEntryJSON_PathMTU(t *testing.T) {
	plain := BestChangeEntry{
		Action:   routeaction.Add,
		Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
		NextHop:  netip.MustParseAddr("192.0.2.1"),
		Protocol: "rsvp-te",
	}
	rawPlain, err := json.Marshal(plain)
	if err != nil {
		t.Fatalf("marshal plain: %v", err)
	}
	if contains(string(rawPlain), `"path-mtu"`) {
		t.Errorf("zero PathMTU must be omitted from JSON, got %s", rawPlain)
	}

	withMTU := plain
	withMTU.Labels = []uint32{200}
	withMTU.PathMTU = 1400
	rawMTU, err := json.Marshal(withMTU)
	if err != nil {
		t.Fatalf("marshal with path-mtu: %v", err)
	}
	if !contains(string(rawMTU), `"path-mtu":1400`) {
		t.Errorf("expected \"path-mtu\":1400 in %s", rawMTU)
	}
	var decoded BestChangeEntry
	if err := json.Unmarshal(rawMTU, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.PathMTU != 1400 {
		t.Errorf("PathMTU = %d, want 1400", decoded.PathMTU)
	}
}
