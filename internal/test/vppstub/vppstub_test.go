package vppstub

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/classify"
	"go.fd.io/govpp/binapi/ethernet_types"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_neighbor"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/pipe"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"
)

func TestVPPStubNegotiatesRegisteredMessagesOverTheRealFrameProtocol(t *testing.T) {
	state, err := newVPPStubState(filepath.Join(t.TempDir(), "stub.jsonl"), false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup
	client, server := net.Pipe()
	defer client.Close() //nolint:errcheck // test cleanup
	go func() {
		_ = serveVPPClient(state, server)
		_ = server.Close()
	}()

	request := make([]byte, 6)
	binary.BigEndian.PutUint16(request, sockCreateMessageID)
	binary.BigEndian.PutUint32(request[2:6], 77)
	if err := writeVPPFrame(client, request); err != nil {
		t.Fatalf("write create frame: %v", err)
	}
	reply, err := readVPPFrame(bufio.NewReader(client))
	if err != nil {
		t.Fatalf("read create reply: %v", err)
	}
	message := state.messages["sockclnt_create_reply"]
	if got := binary.BigEndian.Uint16(reply); got != message.id {
		t.Fatalf("reply id = %d, want %d", got, message.id)
	}
	if got := binary.BigEndian.Uint32(reply[6:10]); got != 77 {
		t.Fatalf("reply context = %d, want 77", got)
	}
	count := int(binary.BigEndian.Uint16(reply[18:20]))
	if count != len(state.messages) {
		t.Fatalf("message table count = %d, want %d", count, len(state.messages))
	}
	last := reply[20+66*(count-1) : 20+66*count]
	if !strings.HasPrefix(strings.TrimRight(string(last[2:]), "\x00"), "sockclnt_delete_") {
		t.Fatalf("last message table entry = %q, want sockclnt_delete request", last[2:])
	}
}

func TestVPPStubAllocatesDistinctLoopbacksAndClassifyTables(t *testing.T) {
	state, err := newVPPStubState(filepath.Join(t.TempDir(), "stub.jsonl"), false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup
	classifyReq, err := (&classify.ClassifyAddDelTable{IsAdd: true, TableIndex: ^uint32(0)}).Marshal(nil)
	if err != nil {
		t.Fatalf("marshal classify_add_del_table: %v", err)
	}
	cases := []struct {
		name string
		body []byte
	}{
		{name: "create_loopback", body: []byte{1, 2, 3, 4, 5, 6}},
		{name: "classify_add_del_table", body: classifyReq},
	}
	for _, tc := range cases {
		first, _, _, err := state.handle(tc.name, 1, tc.body)
		if err != nil {
			t.Fatalf("first %s: err=%v", tc.name, err)
		}
		second, _, _, err := state.handle(tc.name, 2, tc.body)
		if err != nil {
			t.Fatalf("second %s: err=%v", tc.name, err)
		}
		if bytes.Equal(first, second) {
			t.Fatalf("%s returned the same allocated index twice", tc.name)
		}
	}
}

// VALIDATES: spec-fib-depth AC-5 -- VPP stub multipath ip_route_add_del_v2 decoding logs every path while preserving path-0 top-level fields.
// PREVENTS: stub decoding dropping secondary ECMP paths or breaking existing single-path stub log consumers.
func TestVPPStubDecodesMultipathIPRouteV2(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup

	prefix := ip_types.Prefix{
		Address: ip_types.Address{Af: ip_types.ADDRESS_IP4},
		Len:     24,
	}
	prefix.Address.Un.SetIP4(ip_types.IP4Address{10, 20, 0, 0})

	pathA := fib_types.FibPath{
		SwIfIndex: ^uint32(0),
		Weight:    2,
		Proto:     fib_types.FIB_API_PATH_NH_PROTO_IP4,
		NLabels:   1,
	}
	pathA.Nh.Address.SetIP4(ip_types.IP4Address{192, 0, 2, 1})
	pathA.LabelStack[0].Label = 16001

	pathB := fib_types.FibPath{
		SwIfIndex: ^uint32(0),
		Weight:    5,
		Proto:     fib_types.FIB_API_PATH_NH_PROTO_IP4,
	}
	pathB.Nh.Address.SetIP4(ip_types.IP4Address{192, 0, 2, 2})

	req := &ip.IPRouteAddDelV2{
		IsAdd:       true,
		IsMultipath: true,
		Route: ip.IPRouteV2{
			TableID: 0,
			Prefix:  prefix,
			NPaths:  2,
			Src:     vppStubFibSourceID,
			Paths:   []fib_types.FibPath{pathA, pathB},
		},
	}
	body, err := req.Marshal(nil)
	if err != nil {
		t.Fatalf("marshal ip_route_add_del_v2: %v", err)
	}

	_, _, _, err = state.handle("ip_route_add_del_v2", 7, body)
	if errors.Is(err, errVPPStubUnhandled) {
		t.Fatal("ip_route_add_del_v2 was not handled")
	}
	if err != nil {
		t.Fatalf("handle ip_route_add_del_v2: %v", err)
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read stub log: %v", err)
	}
	var logged struct {
		Msg    string         `json:"msg"`
		Fields map[string]any `json:"fields"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &logged); err != nil {
		t.Fatalf("unmarshal stub log: %v", err)
	}
	if logged.Msg != "ip_route_add_del_v2" {
		t.Fatalf("msg = %q, want ip_route_add_del_v2", logged.Msg)
	}
	if logged.Fields["is_add"] != true {
		t.Fatalf("is_add = %v, want true", logged.Fields["is_add"])
	}
	if logged.Fields["is_multipath"] != true {
		t.Fatalf("is_multipath = %v, want true", logged.Fields["is_multipath"])
	}
	if logged.Fields["prefix"] != "10.20.0.0/24" {
		t.Fatalf("prefix = %v, want 10.20.0.0/24", logged.Fields["prefix"])
	}
	if logged.Fields["n_paths"] != float64(2) {
		t.Fatalf("n_paths = %v, want 2", logged.Fields["n_paths"])
	}
	if logged.Fields["next_hop"] != "192.0.2.1" {
		t.Fatalf("top-level next_hop = %v, want 192.0.2.1", logged.Fields["next_hop"])
	}
	topLabels, ok := logged.Fields["labels"].([]any)
	if !ok {
		t.Fatalf("top-level labels = %T, want []any", logged.Fields["labels"])
	}
	if !slices.Equal(topLabels, []any{float64(16001)}) {
		t.Fatalf("top-level labels = %v, want [16001]", topLabels)
	}

	paths, ok := logged.Fields["paths"].([]any)
	if !ok {
		t.Fatalf("paths = %T, want []any", logged.Fields["paths"])
	}
	if len(paths) != 2 {
		t.Fatalf("len(paths) = %d, want 2", len(paths))
	}
	first, ok := paths[0].(map[string]any)
	if !ok {
		t.Fatalf("paths[0] = %T, want map[string]any", paths[0])
	}
	if first["next_hop"] != "192.0.2.1" {
		t.Fatalf("paths[0].next_hop = %v, want 192.0.2.1", first["next_hop"])
	}
	if first["weight"] != float64(2) {
		t.Fatalf("paths[0].weight = %v, want 2", first["weight"])
	}
	firstLabels, ok := first["labels"].([]any)
	if !ok {
		t.Fatalf("paths[0].labels = %T, want []any", first["labels"])
	}
	if !slices.Equal(firstLabels, []any{float64(16001)}) {
		t.Fatalf("paths[0].labels = %v, want [16001]", firstLabels)
	}

	second, ok := paths[1].(map[string]any)
	if !ok {
		t.Fatalf("paths[1] = %T, want map[string]any", paths[1])
	}
	if second["next_hop"] != "192.0.2.2" {
		t.Fatalf("paths[1].next_hop = %v, want 192.0.2.2", second["next_hop"])
	}
	if second["weight"] != float64(5) {
		t.Fatalf("paths[1].weight = %v, want 5", second["weight"])
	}
	if _, hasLabels := second["labels"]; hasLabels {
		t.Fatalf("paths[1].labels = %v, want absent when n_labels is 0", second["labels"])
	}

	// Truncated second path must stay bounded by remaining body length.
	truncated := decodeIPRoute(body[:ipRoutePathsV2+fibPathSize+10], ipRoutePathsV2)
	truncatedPaths, ok := truncated["paths"].([]map[string]any)
	if !ok {
		t.Fatalf("truncated paths = %T, want []map[string]any", truncated["paths"])
	}
	if len(truncatedPaths) != 1 {
		t.Fatalf("len(truncated paths) = %d, want 1", len(truncatedPaths))
	}
	if truncatedPaths[0]["next_hop"] != "192.0.2.1" {
		t.Fatalf("truncated paths[0].next_hop = %v, want 192.0.2.1", truncatedPaths[0]["next_hop"])
	}
}

func handleVPPStubRouteLog(t *testing.T, msgName string, body []byte) map[string]any {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	_, _, _, handleErr := state.handle(msgName, 1, body)
	closeErr := state.log.Close()
	if handleErr != nil {
		t.Fatalf("handle %s: %v", msgName, handleErr)
	}
	if closeErr != nil {
		t.Fatalf("close stub log: %v", closeErr)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read stub log: %v", err)
	}
	var logged struct {
		Msg    string         `json:"msg"`
		Fields map[string]any `json:"fields"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &logged); err != nil {
		t.Fatalf("unmarshal stub log: %v", err)
	}
	if logged.Msg != msgName {
		t.Fatalf("msg = %q, want %q", logged.Msg, msgName)
	}
	return logged.Fields
}

// VALIDATES: spec-fib-nexthop-objects-vpp-metric AC-11, AC-12 -- decodeFIBPath and decodeIPRoute log exact preference (offset 13) and FibPathType name (offsets 14..18) for normal, drop, and backup paths.
// PREVENTS: stub JSONL route logs omitting path preference or path type when marshaled via real fib_types.FibPath wire frames.
func TestVPPStubDecodesFIBPathPreferenceAndType(t *testing.T) {
	prefix := ip_types.Prefix{
		Address: ip_types.Address{Af: ip_types.ADDRESS_IP4},
		Len:     24,
	}
	prefix.Address.Un.SetIP4(ip_types.IP4Address{203, 0, 113, 0})

	primaryPath := fib_types.FibPath{
		SwIfIndex:  ^uint32(0),
		Weight:     1,
		Preference: 0,
		Type:       fib_types.FIB_API_PATH_TYPE_NORMAL,
		Proto:      fib_types.FIB_API_PATH_NH_PROTO_IP4,
	}
	primaryPath.Nh.Address.SetIP4(ip_types.IP4Address{10, 0, 0, 1})

	backupPath := fib_types.FibPath{
		SwIfIndex:  ^uint32(0),
		Weight:     1,
		Preference: 1,
		Type:       fib_types.FIB_API_PATH_TYPE_NORMAL,
		Proto:      fib_types.FIB_API_PATH_NH_PROTO_IP4,
		NLabels:    1,
	}
	backupPath.Nh.Address.SetIP4(ip_types.IP4Address{10, 0, 0, 2})
	backupPath.LabelStack[0] = fib_types.FibMplsLabel{IsUniform: 1, Label: 24001}

	dropPath := fib_types.FibPath{
		SwIfIndex:  ^uint32(0),
		Weight:     1,
		Preference: 0,
		Type:       fib_types.FIB_API_PATH_TYPE_DROP,
		Proto:      fib_types.FIB_API_PATH_NH_PROTO_IP4,
	}

	unreachPath := fib_types.FibPath{
		SwIfIndex:  ^uint32(0),
		Weight:     1,
		Preference: 255,
		Type:       fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH,
		Proto:      fib_types.FIB_API_PATH_NH_PROTO_IP4,
	}

	prohibitPath := fib_types.FibPath{
		SwIfIndex:  ^uint32(0),
		Weight:     1,
		Preference: 7,
		Type:       fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT,
		Proto:      fib_types.FIB_API_PATH_NH_PROTO_IP4,
	}

	localPath := fib_types.FibPath{
		SwIfIndex:  ^uint32(0),
		Weight:     1,
		Preference: 0,
		Type:       fib_types.FIB_API_PATH_TYPE_LOCAL,
		Proto:      fib_types.FIB_API_PATH_NH_PROTO_IP4,
	}

	unknownPath := fib_types.FibPath{
		SwIfIndex:  ^uint32(0),
		Weight:     1,
		Preference: 42,
		Type:       fib_types.FibPathType(99),
		Proto:      fib_types.FIB_API_PATH_NH_PROTO_IP4,
	}

	type wantPath struct {
		nextHop    string
		weight     float64
		preference float64
		pathType   string
		labels     []any
	}
	cases := []struct {
		name  string
		v1    bool
		paths []fib_types.FibPath
		want  []wantPath
	}{
		{
			name:  "normal primary and backup path with repair label",
			paths: []fib_types.FibPath{primaryPath, backupPath},
			want: []wantPath{
				{nextHop: "10.0.0.1", weight: 1, preference: 0, pathType: "FIB_API_PATH_TYPE_NORMAL"},
				{nextHop: "10.0.0.2", weight: 1, preference: 1, pathType: "FIB_API_PATH_TYPE_NORMAL", labels: []any{float64(24001)}},
			},
		},
		{
			name:  "drop path",
			paths: []fib_types.FibPath{dropPath},
			want: []wantPath{
				{nextHop: "0.0.0.0", weight: 1, preference: 0, pathType: "FIB_API_PATH_TYPE_DROP"},
			},
		},
		{
			name:  "v1 route with local unreach prohibit and unknown types",
			v1:    true,
			paths: []fib_types.FibPath{localPath, unreachPath, prohibitPath, unknownPath},
			want: []wantPath{
				{nextHop: "0.0.0.0", weight: 1, preference: 0, pathType: "FIB_API_PATH_TYPE_LOCAL"},
				{nextHop: "0.0.0.0", weight: 1, preference: 255, pathType: "FIB_API_PATH_TYPE_ICMP_UNREACH"},
				{nextHop: "0.0.0.0", weight: 1, preference: 7, pathType: "FIB_API_PATH_TYPE_ICMP_PROHIBIT"},
				{nextHop: "0.0.0.0", weight: 1, preference: 42, pathType: "FibPathType(99)"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				msgName string
				body    []byte
				err     error
			)
			if tc.v1 {
				msgName = "ip_route_add_del"
				req := &ip.IPRouteAddDel{
					IsAdd: true,
					Route: ip.IPRoute{
						Prefix: prefix,
						NPaths: uint8(len(tc.paths)), //nolint:gosec // test slices contain at most 4 elements
						Paths:  tc.paths,
					},
				}
				body, err = req.Marshal(nil)
			} else {
				msgName = "ip_route_add_del_v2"
				req := &ip.IPRouteAddDelV2{
					IsAdd: true,
					Route: ip.IPRouteV2{
						Prefix: prefix,
						NPaths: uint8(len(tc.paths)), //nolint:gosec // test slices contain at most 4 elements
						Src:    vppStubFibSourceID,
						Paths:  tc.paths,
					},
				}
				body, err = req.Marshal(nil)
			}
			if err != nil {
				t.Fatalf("marshal %s: %v", msgName, err)
			}

			fields := handleVPPStubRouteLog(t, msgName, body)
			if fields[vppStubFieldPreference] != tc.want[0].preference {
				t.Fatalf("top-level %s = %v, want %v", vppStubFieldPreference, fields[vppStubFieldPreference], tc.want[0].preference)
			}
			if fields[vppStubFieldType] != tc.want[0].pathType {
				t.Fatalf("top-level %s = %v, want %q", vppStubFieldType, fields[vppStubFieldType], tc.want[0].pathType)
			}
			gotPaths, ok := fields["paths"].([]any)
			if !ok {
				t.Fatalf("paths = %T, want []any", fields["paths"])
			}
			if len(gotPaths) != len(tc.want) {
				t.Fatalf("len(paths) = %d, want %d", len(gotPaths), len(tc.want))
			}
			for i, want := range tc.want {
				got, isMap := gotPaths[i].(map[string]any)
				if !isMap {
					t.Fatalf("paths[%d] = %T, want map[string]any", i, gotPaths[i])
				}
				if got["next_hop"] != want.nextHop {
					t.Fatalf("paths[%d].next_hop = %v, want %q", i, got["next_hop"], want.nextHop)
				}
				if got["weight"] != want.weight {
					t.Fatalf("paths[%d].weight = %v, want %v", i, got["weight"], want.weight)
				}
				if got[vppStubFieldPreference] != want.preference {
					t.Fatalf("paths[%d].%s = %v, want %v", i, vppStubFieldPreference, got[vppStubFieldPreference], want.preference)
				}
				if got[vppStubFieldType] != want.pathType {
					t.Fatalf("paths[%d].%s = %v, want %q", i, vppStubFieldType, got[vppStubFieldType], want.pathType)
				}
				if len(want.labels) > 0 {
					gotLabels, hasLabels := got["labels"].([]any)
					if !hasLabels || !slices.Equal(gotLabels, want.labels) {
						t.Fatalf("paths[%d].labels = %v, want %v", i, got["labels"], want.labels)
					}
				}
			}
		})
	}

	if _, ok := decodeFIBPath(make([]byte, fibPathAddrEnd-1), 0); ok {
		t.Fatal("decodeFIBPath accepted short buffer, want false")
	}
	if _, ok := decodeFIBPath(make([]byte, fibPathSize), -1); ok {
		t.Fatal("decodeFIBPath accepted negative offset, want false")
	}
}

// VALIDATES: spec-vpp-loopback-mac AC-7 -- VPP stub sw_interface_set_mac_address updates details.L2Address verbatim, logs sw_if_index and mac_address, returns INVALID_SW_IF_INDEX for unknown indices without mutating other interfaces, and rejects truncated bodies.
// PREVENTS: sw_interface_set_mac_address falling through to errVPPStubUnhandled and leaving sw_interface_dump stale during MAC override and restore functional tests.
func TestVPPStubSetMACAddress(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "stub.jsonl")
	state, err := newVPPStubState(logPath, false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	t.Cleanup(func() { state.log.Close() }) //nolint:errcheck // test owns the log

	swIdx1 := vppStubNativeCreate(t, state)
	swIdx2 := vppStubNativeCreate(t, state)
	wantSecondDefault := ethernet_types.MacAddress{0xde, 0xad, 0x00, 0x00, 0x00, byte(swIdx2 - 1)}

	dumpMACs := func() map[interface_types.InterfaceIndex]ethernet_types.MacAddress {
		t.Helper()
		frames, dumpErr := vppStubNativeExchange(t, state,
			vppStubNativeRequest{message: &interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 100},
			vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 101},
		)
		if dumpErr != nil {
			t.Fatalf("sw_interface_dump: %v", dumpErr)
		}
		got := make(map[interface_types.InterfaceIndex]ethernet_types.MacAddress)
		for _, frame := range frames {
			if frame.name != "sw_interface_details" {
				continue
			}
			var details interfaces.SwInterfaceDetails
			if unmarshalErr := details.Unmarshal(frame.body); unmarshalErr != nil {
				t.Fatalf("unmarshal sw_interface_details: %v", unmarshalErr)
			}
			got[details.SwIfIndex] = details.L2Address
		}
		return got
	}

	// (a) Valid update on existing loopback is visible in sw_interface_dump and logged.
	updatedMAC := ethernet_types.MacAddress{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0xee}
	frames, err := vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &interfaces.SwInterfaceSetMacAddress{SwIfIndex: swIdx1, MacAddress: updatedMAC},
		context: 1,
	})
	if err != nil {
		t.Fatalf("sw_interface_set_mac_address valid: %v", err)
	}
	if len(frames) != 1 || frames[0].name != "sw_interface_set_mac_address_reply" {
		t.Fatalf("valid set mac frames = %+v, want [sw_interface_set_mac_address_reply]", frames)
	}
	var setReply interfaces.SwInterfaceSetMacAddressReply
	if err := setReply.Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal set mac reply: %v", err)
	}
	if setReply.Retval != 0 {
		t.Fatalf("valid set mac retval = %d, want 0", setReply.Retval)
	}
	macs := dumpMACs()
	if macs[swIdx1] != updatedMAC {
		t.Fatalf("sw_if_index %d L2Address = %v, want %v", swIdx1, macs[swIdx1], updatedMAC)
	}
	if macs[swIdx2] != wantSecondDefault {
		t.Fatalf("sw_if_index %d L2Address = %v, want unchanged %v", swIdx2, macs[swIdx2], wantSecondDefault)
	}

	// Verbatim copy: VPP v26.06 loopbacks copy MacAddress without multicast refusal.
	verbatimMAC := ethernet_types.MacAddress{0x01, 0x22, 0x33, 0x44, 0x55, 0x66}
	frames, err = vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &interfaces.SwInterfaceSetMacAddress{SwIfIndex: swIdx1, MacAddress: verbatimMAC},
		context: 2,
	})
	if err != nil {
		t.Fatalf("sw_interface_set_mac_address verbatim: %v", err)
	}
	setReply = interfaces.SwInterfaceSetMacAddressReply{}
	if err := setReply.Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal verbatim set mac reply: %v", err)
	}
	if setReply.Retval != 0 {
		t.Fatalf("verbatim set mac retval = %d, want 0", setReply.Retval)
	}
	macs = dumpMACs()
	if macs[swIdx1] != verbatimMAC {
		t.Fatalf("sw_if_index %d verbatim L2Address = %v, want %v", swIdx1, macs[swIdx1], verbatimMAC)
	}

	// (b) Unknown sw_if_index returns INVALID_SW_IF_INDEX (-6) without mutating live interfaces.
	unknownIdx := interface_types.InterfaceIndex(999)
	frames, err = vppStubNativeExchange(t, state, vppStubNativeRequest{
		message: &interfaces.SwInterfaceSetMacAddress{
			SwIfIndex:  unknownIdx,
			MacAddress: ethernet_types.MacAddress{0x02, 0x99, 0x88, 0x77, 0x66, 0x55},
		},
		context: 3,
	})
	if err != nil {
		t.Fatalf("sw_interface_set_mac_address unknown index: %v", err)
	}
	setReply = interfaces.SwInterfaceSetMacAddressReply{}
	if err := setReply.Unmarshal(frames[0].body); err != nil {
		t.Fatalf("unmarshal unknown-index reply: %v", err)
	}
	if setReply.Retval != int32(api.INVALID_SW_IF_INDEX) {
		t.Fatalf("unknown-index retval = %d, want %d", setReply.Retval, int32(api.INVALID_SW_IF_INDEX))
	}
	macs = dumpMACs()
	if macs[swIdx1] != verbatimMAC {
		t.Fatalf("unknown index mutated sw_if_index %d: got %v, want %v", swIdx1, macs[swIdx1], verbatimMAC)
	}
	if macs[swIdx2] != wantSecondDefault {
		t.Fatalf("unknown index mutated sw_if_index %d: got %v, want %v", swIdx2, macs[swIdx2], wantSecondDefault)
	}

	// Verify structured JSONL log fields match create_loopback's field names.
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read stub log: %v", err)
	}
	foundUpdatedLog := false
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var entry struct {
			Msg    string         `json:"msg"`
			Fields map[string]any `json:"fields"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("unmarshal log line %q: %v", line, err)
		}
		if entry.Msg != "sw_interface_set_mac_address" {
			continue
		}
		if entry.Fields["sw_if_index"] == float64(swIdx1) && entry.Fields["mac_address"] == "02:aa:bb:cc:dd:ee" {
			foundUpdatedLog = true
		}
	}
	if !foundUpdatedLog {
		t.Fatalf("stub log missing sw_interface_set_mac_address entry for sw_if_index=%d mac_address=02:aa:bb:cc:dd:ee:\n%s", swIdx1, raw)
	}

	// (c) Truncated request body returns a decode error before unmarshaling.
	_, _, _, shortErr := state.handle("sw_interface_set_mac_address", 4, []byte{0, 0, 0, 1, 0x02, 0xaa, 0xbb, 0xcc, 0xdd})
	if shortErr == nil {
		t.Fatal("truncated sw_interface_set_mac_address body returned nil error, want decode error")
	}
	if !strings.Contains(shortErr.Error(), "short sw_interface_set_mac_address body") {
		t.Fatalf("truncated body error = %q, want short sw_interface_set_mac_address body", shortErr.Error())
	}
}

// VALIDATES: spec-finish-vpp-stub AC-3, AC-5, AC-9 -- readVPPFrame rejects 0,
// 1, and >16 MiB frame headers before allocating; want_interface_events emits
// sw_interface_event only after arming; routes, neighbors, MPLS interfaces,
// MTUs, VRFs, and DAD round-trip through stateful readback.
func TestVPPStubRoutesAndInterfaceEvents(t *testing.T) {
	// readVPPFrame bounds checks before allocation.
	for _, length := range []uint32{0, 1, maxVPPFrameSize + 1} {
		hdr := make([]byte, 16)
		binary.BigEndian.PutUint32(hdr[8:12], length)
		if _, err := readVPPFrame(bufio.NewReader(bytes.NewReader(hdr))); err == nil {
			t.Fatalf("readVPPFrame accepted length %d, want error", length)
		}
	}

	state, err := newVPPStubState(filepath.Join(t.TempDir(), "routes-events.jsonl"), false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup

	// Open a live client connection to test want_interface_events on the same socket.
	client, server := net.Pipe()
	defer client.Close() //nolint:errcheck // test cleanup
	go func() {
		_ = serveVPPClient(state, server)
		_ = server.Close()
	}()
	reader := bufio.NewReader(client)

	sendReq := func(ctx uint32, msg interface {
		api.Message
		Marshal([]byte) ([]byte, error)
	}) []byte {
		t.Helper()
		meta, ok := state.messages[msg.GetMessageName()]
		if !ok {
			t.Fatalf("unregistered %s", msg.GetMessageName())
		}
		body, err := msg.Marshal(nil)
		if err != nil {
			t.Fatalf("marshal %s: %v", msg.GetMessageName(), err)
		}
		req := make([]byte, 10+len(body))
		binary.BigEndian.PutUint16(req, meta.id)
		binary.BigEndian.PutUint32(req[6:10], ctx)
		copy(req[10:], body)
		if err := writeVPPFrame(client, req); err != nil {
			t.Fatalf("write %s: %v", msg.GetMessageName(), err)
		}
		reply, err := readVPPFrame(reader)
		if err != nil {
			t.Fatalf("read %s reply: %v", msg.GetMessageName(), err)
		}
		return reply
	}

	createReplyRaw := sendReq(1, &interfaces.CreateLoopback{})
	var createReply interfaces.CreateLoopbackReply
	if err := createReply.Unmarshal(createReplyRaw[6:]); err != nil {
		t.Fatal(err)
	}
	swIdx := createReply.SwIfIndex

	// Pre-arm: sw_interface_set_flags does NOT push sw_interface_event.
	_ = sendReq(2, &interfaces.SwInterfaceSetFlags{SwIfIndex: swIdx, Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})

	// Arm want_interface_events, then toggle flags down -> expect reply then sw_interface_event.
	_ = sendReq(3, &interfaces.WantInterfaceEvents{EnableDisable: 1, PID: 4242})
	_ = sendReq(4, &interfaces.SwInterfaceSetFlags{SwIfIndex: swIdx, Flags: 0})
	eventFrame, err := readVPPFrame(reader)
	if err != nil {
		t.Fatalf("read sw_interface_event: %v", err)
	}
	eventID := binary.BigEndian.Uint16(eventFrame[:2])
	if state.names[eventID] != "sw_interface_event" {
		t.Fatalf("pushed frame = %q, want sw_interface_event", state.names[eventID])
	}
	var ev interfaces.SwInterfaceEvent
	if err := ev.Unmarshal(eventFrame[6:]); err != nil {
		t.Fatalf("unmarshal sw_interface_event: %v", err)
	}
	if ev.SwIfIndex != swIdx || ev.PID != 4242 || ev.Flags != 0 || ev.Deleted {
		t.Fatalf("unexpected sw_interface_event: %+v", ev)
	}

	// Interface MTU, table, clear stats, MPLS, and DAD round-trip.
	_ = sendReq(5, &interfaces.HwInterfaceSetMtu{SwIfIndex: swIdx, Mtu: 9000})
	_ = sendReq(6, &interfaces.SwInterfaceSetMtu{SwIfIndex: swIdx, Mtu: []uint32{1500, 1500, 1500, 1500}})
	missingTableRaw := sendReq(61, &interfaces.SwInterfaceSetTable{SwIfIndex: swIdx, IsIPv6: false, VrfID: 99})
	var missingTableReply interfaces.SwInterfaceSetTableReply
	if err := missingTableReply.Unmarshal(missingTableRaw[6:]); err != nil {
		t.Fatal(err)
	}
	if missingTableReply.Retval != int32(api.NO_SUCH_FIB) {
		t.Fatalf("SwInterfaceSetTable to absent table retval = %d, want NO_SUCH_FIB (%d)",
			missingTableReply.Retval, api.NO_SUCH_FIB)
	}
	_ = sendReq(62, &ip.IPTableAddDel{IsAdd: true, Table: ip.IPTable{TableID: 7, IsIP6: false, Name: "vrf7"}})
	addrPfx := ip_types.AddressWithPrefix{Address: ip_types.Address{Af: ip_types.ADDRESS_IP4}, Len: 24}
	addrPfx.Address.Un.SetIP4(ip_types.IP4Address{10, 0, 7, 1})
	_ = sendReq(63, &interfaces.SwInterfaceAddDelAddress{SwIfIndex: swIdx, IsAdd: true, Prefix: addrPfx})
	addrBlockedRaw := sendReq(64, &interfaces.SwInterfaceSetTable{SwIfIndex: swIdx, IsIPv6: false, VrfID: 7})
	var addrBlockedReply interfaces.SwInterfaceSetTableReply
	if err := addrBlockedReply.Unmarshal(addrBlockedRaw[6:]); err != nil {
		t.Fatal(err)
	}
	if addrBlockedReply.Retval != int32(api.ADDRESS_FOUND_FOR_INTERFACE) {
		t.Fatalf("SwInterfaceSetTable with address present retval = %d, want ADDRESS_FOUND_FOR_INTERFACE (%d)",
			addrBlockedReply.Retval, api.ADDRESS_FOUND_FOR_INTERFACE)
	}
	_ = sendReq(65, &interfaces.SwInterfaceAddDelAddress{SwIfIndex: swIdx, IsAdd: false, Prefix: addrPfx})
	_ = sendReq(7, &interfaces.SwInterfaceSetTable{SwIfIndex: swIdx, IsIPv6: false, VrfID: 7})
	tableReplyRaw := sendReq(8, &interfaces.SwInterfaceGetTable{SwIfIndex: swIdx, IsIPv6: false})
	var tableReply interfaces.SwInterfaceGetTableReply
	if err := tableReply.Unmarshal(tableReplyRaw[6:]); err != nil {
		t.Fatal(err)
	}
	if tableReply.Retval != 0 || tableReply.VrfID != 7 {
		t.Fatalf("SwInterfaceGetTableReply = %+v, want VrfID=7", tableReply)
	}
	_ = sendReq(9, &interfaces.SwInterfaceClearStats{SwIfIndex: swIdx})
	_ = sendReq(10, &mpls.SwInterfaceSetMplsEnable{SwIfIndex: swIdx, Enable: true})
	_ = sendReq(11, &ip6_dad.IP6DadEnableDisable{Enable: true, DadTransmits: 2, DadRetransmitDelay: 1.5})
	_ = sendReq(12, &ip6_dad.WantIP6DadEvents{EnableDisable: true, PID: 4242})

	_ = client.Close()

	// Route add/dump/lookup/delete & FIB source & neighbor dump.
	srcFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &fib.FibSourceAdd{Src: fib.FibSource{Name: "ze-bgp", Priority: 1}}, context: 20},
		vppStubNativeRequest{message: &fib.FibSourceDump{}, context: 21},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 22},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcFrames) != 3 || srcFrames[1].name != "fib_source_details" {
		t.Fatalf("fib source frames = %+v, want add reply + details + ping", srcFrames)
	}

	pfx := ip_types.Prefix{Address: ip_types.Address{Af: ip_types.ADDRESS_IP4}, Len: 24}
	pfx.Address.Un.SetIP4(ip_types.IP4Address{198, 51, 100, 0})
	path := fib_types.FibPath{SwIfIndex: uint32(swIdx), Weight: 1, Proto: fib_types.FIB_API_PATH_NH_PROTO_IP4}
	path.Nh.Address.SetIP4(ip_types.IP4Address{192, 0, 2, 10})

	routeFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{
			message: &ip.IPRouteAddDelV2{IsAdd: true, Route: ip.IPRouteV2{TableID: 0, Prefix: pfx, NPaths: 1, Src: vppStubFibSourceID, Paths: []fib_types.FibPath{path}}},
			context: 30,
		},
		vppStubNativeRequest{
			message: &ip.IPRouteV2Dump{Src: vppStubFibSourceID, Table: ip.IPTable{TableID: 0}},
			context: 31,
		},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 32},
		vppStubNativeRequest{message: &ip.IPRouteLookupV2{TableID: 0, Exact: 1, Prefix: pfx}, context: 33},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(routeFrames) != 4 || routeFrames[1].name != "ip_route_v2_details" {
		t.Fatalf("route frames = %+v, want add + v2_details + ping + lookup", routeFrames)
	}
	var lookupReply ip.IPRouteLookupV2Reply
	if err := lookupReply.Unmarshal(routeFrames[3].body); err != nil {
		t.Fatal(err)
	}
	if lookupReply.Retval != 0 || lookupReply.Route.Prefix != pfx {
		t.Fatalf("lookupReply = %+v, want stored prefix %+v", lookupReply, pfx)
	}

	// Neighbor add + dump and MPLS interface dump.
	var nbrAddr ip_types.Address
	nbrAddr.Af = ip_types.ADDRESS_IP4
	nbrAddr.Un.SetIP4(ip_types.IP4Address{192, 0, 2, 10})
	miscFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{
			message: &ip_neighbor.IPNeighborAddDel{IsAdd: true, Neighbor: ip_neighbor.IPNeighbor{SwIfIndex: swIdx, IPAddress: nbrAddr, MacAddress: ethernet_types.MacAddress{0, 1, 2, 3, 4, 5}}},
			context: 40,
		},
		vppStubNativeRequest{message: &ip_neighbor.IPNeighborDump{SwIfIndex: swIdx, Af: ip_types.ADDRESS_IP4}, context: 41},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 42},
		vppStubNativeRequest{message: &mpls.MplsInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 43},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 44},
		vppStubNativeRequest{
			message: &ip.IPRouteAddDelV2{IsAdd: false, Route: ip.IPRouteV2{TableID: 0, Prefix: pfx, Src: vppStubFibSourceID}},
			context: 45,
		},
		vppStubNativeRequest{message: &ip.IPRouteV2Dump{Src: vppStubFibSourceID, Table: ip.IPTable{TableID: 0}}, context: 46},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 47},
	)
	if err != nil {
		t.Fatal(err)
	}
	if miscFrames[1].name != "ip_neighbor_details" || miscFrames[3].name != "mpls_interface_details" {
		t.Fatalf("unexpected neighbor/mpls frames: %+v", miscFrames)
	}
	if miscFrames[6].name != "control_ping_reply" {
		t.Fatalf("after route delete, expected empty ip_route_v2_dump ending at control_ping_reply, got %s", miscFrames[6].name)
	}
}

// VALIDATES: spec-vrf Phase C (AC-9): vppStubInterfaceTable supports round-trip
// pipe_create, pipe_dump, sw_interface_dump (pipe<N>, pipe<N>.0, pipe<N>.1),
// parent-up admin flags enforcement on pipe ends, and atomic pipe_delete
// removing the parent and both ends.
// PREVENTS: stub/real-VPP divergence for VPP cross-connect binapi messages.
func TestVPPStubPipeRoundTrip(t *testing.T) {
	state, err := newVPPStubState(filepath.Join(t.TempDir(), "stub.jsonl"), false)
	if err != nil {
		t.Fatalf("new stub state: %v", err)
	}
	defer state.log.Close() //nolint:errcheck // test cleanup

	createFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &pipe.PipeCreate{IsSpecified: false}, context: 1},
		vppStubNativeRequest{message: &pipe.PipeDump{}, context: 2},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 3},
	)
	if err != nil {
		t.Fatalf("pipe_create/pipe_dump: %v", err)
	}
	var createReply pipe.PipeCreateReply
	if err := createReply.Unmarshal(createFrames[0].body); err != nil {
		t.Fatal(err)
	}
	if createReply.Retval != 0 || createReply.SwIfIndex == 0 ||
		createReply.PipeSwIfIndex[0] == 0 || createReply.PipeSwIfIndex[1] == 0 {
		t.Fatalf("unexpected create reply: %+v", createReply)
	}
	if createFrames[1].name != "pipe_details" {
		t.Fatalf("frame[1] = %s, want pipe_details", createFrames[1].name)
	}
	var dumpDetails pipe.PipeDetails
	if err := dumpDetails.Unmarshal(createFrames[1].body); err != nil {
		t.Fatal(err)
	}
	if dumpDetails.SwIfIndex != createReply.SwIfIndex || dumpDetails.PipeSwIfIndex != createReply.PipeSwIfIndex {
		t.Fatalf("pipe_details = %+v, want parent=%d ends=%v", dumpDetails, createReply.SwIfIndex, createReply.PipeSwIfIndex)
	}

	// Pipe ends require parent pipe<N> admin-up before accepting ADMIN_UP, matching VPP v26.06.
	endDownBeforeParent, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{
			message: &interfaces.SwInterfaceSetFlags{
				SwIfIndex: createReply.PipeSwIfIndex[0],
				Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
			},
			context: 4,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	var flagsReply interfaces.SwInterfaceSetFlagsReply
	if err := flagsReply.Unmarshal(endDownBeforeParent[0].body); err != nil {
		t.Fatal(err)
	}
	if flagsReply.Retval == 0 {
		t.Fatalf("expected non-zero retval when raising pipe end before parent pipe is admin up")
	}

	// Bring parent and both ends up, inspect SwInterfaceDump names, then delete atomically.
	upAndDump, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{
			message: &interfaces.SwInterfaceSetFlags{
				SwIfIndex: createReply.SwIfIndex,
				Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
			},
			context: 5,
		},
		vppStubNativeRequest{
			message: &interfaces.SwInterfaceSetFlags{
				SwIfIndex: createReply.PipeSwIfIndex[0],
				Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
			},
			context: 6,
		},
		vppStubNativeRequest{
			message: &interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)},
			context: 7,
		},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 8},
	)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := flagsReply.Unmarshal(upAndDump[i].body); err != nil {
			t.Fatal(err)
		}
		if flagsReply.Retval != 0 {
			t.Fatalf("flag step %d retval = %d, want 0", i, flagsReply.Retval)
		}
	}
	var gotNames []string
	for _, fr := range upAndDump[2 : len(upAndDump)-1] {
		var d interfaces.SwInterfaceDetails
		if err := d.Unmarshal(fr.body); err != nil {
			t.Fatal(err)
		}
		gotNames = append(gotNames, strings.TrimRight(d.InterfaceName, "\x00"))
	}
	for _, want := range []string{"pipe0", "pipe0.0", "pipe0.1"} {
		if !slices.Contains(gotNames, want) {
			t.Fatalf("SwInterfaceDump names %v missing %q", gotNames, want)
		}
	}

	delFrames, err := vppStubNativeExchange(t, state,
		vppStubNativeRequest{message: &pipe.PipeDelete{SwIfIndex: createReply.SwIfIndex}, context: 9},
		vppStubNativeRequest{message: &pipe.PipeDump{}, context: 10},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 11},
		vppStubNativeRequest{message: &interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}, context: 12},
		vppStubNativeRequest{message: &memclnt.ControlPing{}, context: 13},
	)
	if err != nil {
		t.Fatal(err)
	}
	var delReply pipe.PipeDeleteReply
	if err := delReply.Unmarshal(delFrames[0].body); err != nil {
		t.Fatal(err)
	}
	if delReply.Retval != 0 {
		t.Fatalf("pipe_delete retval = %d, want 0", delReply.Retval)
	}
	if delFrames[1].name != "control_ping_reply" {
		t.Fatalf("expected empty pipe_dump after pipe_delete, got %s", delFrames[1].name)
	}
	for _, fr := range delFrames[2 : len(delFrames)-1] {
		var d interfaces.SwInterfaceDetails
		if err := d.Unmarshal(fr.body); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(d.InterfaceName, "pipe") {
			t.Fatalf("pipe interface %q survived pipe_delete", d.InterfaceName)
		}
	}
}

// VALIDATES: spec-vpp-failure-lifecycle Phase 2 -- DropActiveConnection drops the
// API client socket while preserving listener and in-memory interface state.
// PREVENTS: SIGUSR1 dropping stub forwarding state or killing the listener.
func TestVPPStubDropActiveConnectionKeepsState(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "api.sock")
	logPath := filepath.Join(dir, "stub.jsonl")
	srv, err := Start(t.Context(), Options{SocketPath: sock, LogPath: logPath})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close() //nolint:errcheck // test cleanup

	dialer := &net.Dialer{}
	conn1, err := dialer.DialContext(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn1.Close() //nolint:errcheck // test cleanup

	createReq := make([]byte, 6)
	binary.BigEndian.PutUint16(createReq, sockCreateMessageID)
	binary.BigEndian.PutUint32(createReq[2:6], 1)
	if err := writeVPPFrame(conn1, createReq); err != nil {
		t.Fatal(err)
	}
	if _, err := readVPPFrame(bufio.NewReader(conn1)); err != nil {
		t.Fatal(err)
	}
	lbMsg := srv.state.messages["create_loopback"]
	lbReq := make([]byte, 16)
	binary.BigEndian.PutUint16(lbReq, lbMsg.id)
	binary.BigEndian.PutUint32(lbReq[6:10], 2)
	if err := writeVPPFrame(conn1, lbReq); err != nil {
		t.Fatal(err)
	}
	if _, err := readVPPFrame(bufio.NewReader(conn1)); err != nil {
		t.Fatal(err)
	}

	srv.DropActiveConnection()

	// Reconnect on the same socket and verify loop0 survived.
	conn2, err := dialer.DialContext(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close() //nolint:errcheck // test cleanup
	if err := writeVPPFrame(conn2, createReq); err != nil {
		t.Fatal(err)
	}
	if _, err := readVPPFrame(bufio.NewReader(conn2)); err != nil {
		t.Fatal(err)
	}
	dumpMsg := srv.state.messages["sw_interface_dump"]
	dumpReq, err := (&interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}).Marshal(nil)
	if err != nil {
		t.Fatal(err)
	}
	dumpFrame := make([]byte, 10+len(dumpReq))
	binary.BigEndian.PutUint16(dumpFrame, dumpMsg.id)
	binary.BigEndian.PutUint32(dumpFrame[6:10], 3)
	copy(dumpFrame[10:], dumpReq)
	if err := writeVPPFrame(conn2, dumpFrame); err != nil {
		t.Fatal(err)
	}
	fr, err := readVPPFrame(bufio.NewReader(conn2))
	if err != nil {
		t.Fatal(err)
	}
	if id := binary.BigEndian.Uint16(fr); id == srv.state.messages["control_ping_reply"].id {
		t.Fatal("expected loopback details before control_ping_reply after DropActiveConnection")
	}
}

// VALIDATES: spec-vpp-failure-lifecycle AC-40 -- --late-iface stays absent from
// sw_interface_dump until its trigger file exists, then appears with valid
// SwIfIndex, MAC, and case-insensitive NameFilter matching.
func TestVPPStubLateIface(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "api.sock")
	logPath := filepath.Join(dir, "stub.jsonl")
	trigger := filepath.Join(dir, "late.ready")

	srv, err := Start(t.Context(), Options{
		SocketPath: sock,
		LogPath:    logPath,
		LateIfaces: []string{"GigabitEthernet0/4/0:when=" + trigger},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close() //nolint:errcheck // test cleanup

	conn, err := (&net.Dialer{}).DialContext(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // test cleanup

	createReq := make([]byte, 6)
	binary.BigEndian.PutUint16(createReq, sockCreateMessageID)
	binary.BigEndian.PutUint32(createReq[2:6], 1)
	if err := writeVPPFrame(conn, createReq); err != nil {
		t.Fatal(err)
	}
	if _, err := readVPPFrame(bufio.NewReader(conn)); err != nil {
		t.Fatal(err)
	}

	reader := bufio.NewReader(conn)
	dumpOnce := func(filter string) []interfaces.SwInterfaceDetails {
		dumpMsg := srv.state.messages["sw_interface_dump"]
		req := interfaces.SwInterfaceDump{
			SwIfIndex:       ^interface_types.InterfaceIndex(0),
			NameFilterValid: filter != "",
			NameFilter:      filter,
		}
		body, marshalErr := req.Marshal(nil)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		frame := make([]byte, 10+len(body))
		binary.BigEndian.PutUint16(frame, dumpMsg.id)
		binary.BigEndian.PutUint32(frame[6:10], 2)
		copy(frame[10:], body)
		if writeErr := writeVPPFrame(conn, frame); writeErr != nil {
			t.Fatal(writeErr)
		}

		pingMsg := srv.state.messages["control_ping"]
		pingFrame := make([]byte, 10)
		binary.BigEndian.PutUint16(pingFrame, pingMsg.id)
		binary.BigEndian.PutUint32(pingFrame[6:10], 3)
		if writeErr := writeVPPFrame(conn, pingFrame); writeErr != nil {
			t.Fatal(writeErr)
		}

		var out []interfaces.SwInterfaceDetails
		pingReplyID := srv.state.messages["control_ping_reply"].id
		for {
			replyFrame, readErr := readVPPFrame(reader)
			if readErr != nil {
				t.Fatal(readErr)
			}
			msgID := binary.BigEndian.Uint16(replyFrame)
			if msgID == pingReplyID {
				return out
			}
			var d interfaces.SwInterfaceDetails
			if unmarshalErr := d.Unmarshal(replyFrame[6:]); unmarshalErr != nil {
				t.Fatal(unmarshalErr)
			}
			out = append(out, d)
		}
	}

	if got := dumpOnce(""); len(got) != 0 {
		t.Fatalf("expected 0 interfaces before trigger file, got %d", len(got))
	}
	if err := os.WriteFile(trigger, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := dumpOnce("gigabitethernet0/4/0")
	if len(got) != 1 {
		t.Fatalf("expected 1 filtered interface after trigger, got %d", len(got))
	}
	if got[0].InterfaceName != "GigabitEthernet0/4/0" {
		t.Fatalf("InterfaceName = %q, want GigabitEthernet0/4/0", got[0].InterfaceName)
	}
	if got[0].SwIfIndex == 0 {
		t.Fatal("SwIfIndex = 0, want > 0")
	}
	if got[0].L2Address == [6]uint8{} {
		t.Fatal("expected non-zero L2Address on materialized late interface")
	}
}
