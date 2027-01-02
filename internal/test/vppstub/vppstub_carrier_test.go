package vppstub

import (
	"bufio"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/memclnt"
)

// VALIDATES: spec-vpp-link-follows-the-cable AC-16 -- --no-carrier updates port and VLAN link-up flags in dumps and emits true VPP event flags.
// PREVENTS: stub reporting stale link-up flags, bogus admin-up event flags, or duplicate-flag events.
func TestVPPStubCarrierSwitch(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "api.sock")
	logPath := filepath.Join(dir, "stub.jsonl")
	portReady := filepath.Join(dir, "port.ready")
	carrierFile := filepath.Join(dir, "no-carrier")
	if err := os.WriteFile(portReady, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	srv, err := Start(t.Context(), Options{
		SocketPath: sock,
		LogPath:    logPath,
		LateIfaces: []string{"uplink:when=" + portReady},
		NoCarriers: []string{"uplink:while=" + carrierFile},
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
	reader := bufio.NewReader(conn)

	sendRaw := func(id uint16, ctx uint32, body []byte) {
		t.Helper()
		frame := make([]byte, 10+len(body))
		binary.BigEndian.PutUint16(frame, id)
		binary.BigEndian.PutUint32(frame[6:10], ctx)
		copy(frame[10:], body)
		if wErr := writeVPPFrame(conn, frame); wErr != nil {
			t.Fatalf("write frame: %v", wErr)
		}
	}

	createReq := make([]byte, 6)
	binary.BigEndian.PutUint16(createReq, sockCreateMessageID)
	binary.BigEndian.PutUint32(createReq[2:6], 1)
	if wErr := writeVPPFrame(conn, createReq); wErr != nil {
		t.Fatal(wErr)
	}
	if _, rErr := readVPPFrame(reader); rErr != nil {
		t.Fatal(rErr)
	}

	type rawMsg interface {
		api.Message
		Marshal([]byte) ([]byte, error)
	}
	eventID := srv.state.messages["sw_interface_event"].id
	pingID := srv.state.messages["control_ping"].id
	pingReplyID := srv.state.messages["control_ping_reply"].id

	var pendingEvents []interfaces.SwInterfaceEvent
	readReply := func(wantID uint16) []byte {
		t.Helper()
		for {
			frame, rErr := readVPPFrame(reader)
			if rErr != nil {
				t.Fatalf("read frame: %v", rErr)
			}
			gotID := binary.BigEndian.Uint16(frame)
			if gotID == eventID {
				var ev interfaces.SwInterfaceEvent
				if uErr := ev.Unmarshal(frame[6:]); uErr != nil {
					t.Fatalf("unmarshal event: %v", uErr)
				}
				pendingEvents = append(pendingEvents, ev)
				continue
			}
			if gotID != wantID {
				t.Fatalf("got msg %q (%d), want %q (%d)", srv.state.names[gotID], gotID, srv.state.names[wantID], wantID)
			}
			return frame[6:]
		}
	}

	call := func(ctx uint32, req rawMsg) []byte {
		t.Helper()
		meta := srv.state.messages[req.GetMessageName()]
		body, mErr := req.Marshal(nil)
		if mErr != nil {
			t.Fatal(mErr)
		}
		sendRaw(meta.id, ctx, body)
		return readReply(srv.state.messages[req.GetMessageName()+"_reply"].id)
	}

	flushEvents := func() []interfaces.SwInterfaceEvent {
		t.Helper()
		sendRaw(pingID, 999, nil)
		_ = readReply(pingReplyID)
		out := pendingEvents
		pendingEvents = nil
		return out
	}

	dumpAll := func() map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails {
		t.Helper()
		body, mErr := (&interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}).Marshal(nil)
		if mErr != nil {
			t.Fatal(mErr)
		}
		sendRaw(srv.state.messages["sw_interface_dump"].id, 200, body)
		sendRaw(pingID, 201, nil)
		detailsID := srv.state.messages["sw_interface_details"].id
		out := make(map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails)
		for {
			frame, rErr := readVPPFrame(reader)
			if rErr != nil {
				t.Fatal(rErr)
			}
			gotID := binary.BigEndian.Uint16(frame)
			if gotID == pingReplyID {
				return out
			}
			if gotID == eventID {
				var ev interfaces.SwInterfaceEvent
				if uErr := ev.Unmarshal(frame[6:]); uErr != nil {
					t.Fatal(uErr)
				}
				pendingEvents = append(pendingEvents, ev)
				continue
			}
			if gotID != detailsID {
				t.Fatalf("unexpected dump frame %q", srv.state.names[gotID])
			}
			var d interfaces.SwInterfaceDetails
			if uErr := d.Unmarshal(frame[6:]); uErr != nil {
				t.Fatal(uErr)
			}
			out[d.SwIfIndex] = d
		}
	}

	// Arm events first so creation events are observed.
	_ = call(2, &interfaces.WantInterfaceEvents{EnableDisable: 1, PID: 77})
	initial := dumpAll()
	var uplinkIdx interface_types.InterfaceIndex
	for idx, d := range initial {
		if strings.TrimRight(d.InterfaceName, "\x00") == "uplink" {
			uplinkIdx = idx
		}
	}
	if uplinkIdx == 0 {
		t.Fatal("uplink not found in initial dump")
	}

	// New loopback and new VLAN each emit an event with flags 0.
	lbRaw := call(3, &interfaces.CreateLoopback{})
	var lbReply interfaces.CreateLoopbackReply
	if uErr := lbReply.Unmarshal(lbRaw); uErr != nil {
		t.Fatal(uErr)
	}
	if evs := flushEvents(); len(evs) != 1 || evs[0].SwIfIndex != lbReply.SwIfIndex || evs[0].Flags != 0 {
		t.Fatalf("create_loopback events = %+v, want 1 event for %d with flags 0", evs, lbReply.SwIfIndex)
	}

	vlanRaw := call(4, &interfaces.CreateVlanSubif{SwIfIndex: uplinkIdx, VlanID: 100})
	var vlanReply interfaces.CreateVlanSubifReply
	if uErr := vlanReply.Unmarshal(vlanRaw); uErr != nil {
		t.Fatal(uErr)
	}
	vlanIdx := vlanReply.SwIfIndex
	if evs := flushEvents(); len(evs) != 1 || evs[0].SwIfIndex != vlanIdx || evs[0].Flags != 0 {
		t.Fatalf("create_vlan_subif events = %+v, want 1 event for %d with flags 0", evs, vlanIdx)
	}

	// Bring uplink up, then set it admin up a second time (must emit no event).
	const adminUp = interface_types.IF_STATUS_API_FLAG_ADMIN_UP
	const linkUp = interface_types.IF_STATUS_API_FLAG_LINK_UP
	_ = call(5, &interfaces.SwInterfaceSetFlags{SwIfIndex: uplinkIdx, Flags: adminUp})
	if evs := flushEvents(); len(evs) != 1 || evs[0].SwIfIndex != uplinkIdx || evs[0].Flags != (adminUp|linkUp) {
		t.Fatalf("uplink admin up events = %+v, want ADMIN_UP|LINK_UP", evs)
	}
	_ = call(6, &interfaces.SwInterfaceSetFlags{SwIfIndex: uplinkIdx, Flags: adminUp})
	if evs := flushEvents(); len(evs) != 0 {
		t.Fatalf("redundant uplink admin up emitted %+v, want none", evs)
	}

	// Bring VLAN up -> event with ADMIN_UP alone.
	_ = call(7, &interfaces.SwInterfaceSetFlags{SwIfIndex: vlanIdx, Flags: adminUp})
	if evs := flushEvents(); len(evs) != 1 || evs[0].SwIfIndex != vlanIdx || evs[0].Flags != adminUp {
		t.Fatalf("vlan admin up events = %+v, want ADMIN_UP alone (%v)", evs, adminUp)
	}

	// Pull cable: carrier file exists -> port and VLAN lose LINK_UP in dump; one event (flags 0) for port alone.
	if wErr := os.WriteFile(carrierFile, []byte("down\n"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	var ev interfaces.SwInterfaceEvent
	frame, rErr := readVPPFrame(reader)
	if rErr != nil {
		t.Fatal(rErr)
	}
	if binary.BigEndian.Uint16(frame) != eventID {
		t.Fatalf("unexpected frame %q while waiting for carrier loss", srv.state.names[binary.BigEndian.Uint16(frame)])
	}
	if uErr := ev.Unmarshal(frame[6:]); uErr != nil {
		t.Fatal(uErr)
	}
	if ev.SwIfIndex != uplinkIdx || ev.Flags != 0 {
		t.Fatalf("carrier loss event = %+v, want port %d flags 0", ev, uplinkIdx)
	}
	if evs := flushEvents(); len(evs) != 0 {
		t.Fatalf("extra events on carrier loss = %+v, want none (no VLAN event)", evs)
	}
	afterLoss := dumpAll()
	if afterLoss[uplinkIdx].Flags != adminUp {
		t.Fatalf("uplink dump flags after loss = %v, want %v", afterLoss[uplinkIdx].Flags, adminUp)
	}
	if afterLoss[vlanIdx].Flags != adminUp {
		t.Fatalf("vlan dump flags after loss = %v, want %v", afterLoss[vlanIdx].Flags, adminUp)
	}

	// Restore cable: remove carrier file -> LINK_UP returns on port and VLAN; one event (LINK_UP alone) for port alone.
	if rErr := os.Remove(carrierFile); rErr != nil {
		t.Fatal(rErr)
	}
	frame2, rErr2 := readVPPFrame(reader)
	if rErr2 != nil {
		t.Fatal(rErr2)
	}
	if binary.BigEndian.Uint16(frame2) != eventID {
		t.Fatalf("unexpected frame %q while waiting for carrier return", srv.state.names[binary.BigEndian.Uint16(frame2)])
	}
	if uErr := ev.Unmarshal(frame2[6:]); uErr != nil {
		t.Fatal(uErr)
	}
	if ev.SwIfIndex != uplinkIdx || ev.Flags != linkUp {
		t.Fatalf("carrier return event = %+v, want port %d LINK_UP alone (%v)", ev, uplinkIdx, linkUp)
	}
	if evs := flushEvents(); len(evs) != 0 {
		t.Fatalf("extra events on carrier return = %+v, want none (no VLAN event)", evs)
	}
	afterReturn := dumpAll()
	if afterReturn[uplinkIdx].Flags != (adminUp | linkUp) {
		t.Fatalf("uplink dump flags after return = %v, want %v", afterReturn[uplinkIdx].Flags, adminUp|linkUp)
	}
	if afterReturn[vlanIdx].Flags != (adminUp | linkUp) {
		t.Fatalf("vlan dump flags after return = %v, want %v", afterReturn[vlanIdx].Flags, adminUp|linkUp)
	}

	// Turn port off, toggle cable -> no event.
	_ = call(8, &interfaces.SwInterfaceSetFlags{SwIfIndex: uplinkIdx, Flags: 0})
	if evs := flushEvents(); len(evs) != 1 || evs[0].SwIfIndex != uplinkIdx || evs[0].Flags != 0 {
		t.Fatalf("uplink admin down events = %+v, want flags 0", evs)
	}
	waitCarrierObserved := func(wantDown bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			srv.state.interfaces.mu.Lock()
			got := srv.state.interfaces.noCarrierDown["uplink"]
			srv.state.interfaces.mu.Unlock()
			if got == wantDown {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("stub never observed carrier down=%t", wantDown)
	}
	if wErr := os.WriteFile(carrierFile, []byte("down\n"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	waitCarrierObserved(true)
	if rErr := os.Remove(carrierFile); rErr != nil {
		t.Fatal(rErr)
	}
	waitCarrierObserved(false)
	// Confirm unused ping type import works with vppStubNativeExchange style too.
	_ = (&memclnt.ControlPing{}).GetMessageName()
	if evs := flushEvents(); len(evs) != 0 {
		t.Fatalf("admin-down port carrier toggle emitted %+v, want none", evs)
	}
}
