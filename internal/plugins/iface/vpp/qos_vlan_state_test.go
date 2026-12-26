// VPP backend VLAN QoS: the state VPP is left with, on a model of VPP's record,
// egress map and mark.
package ifacevpp

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/qos"

	"github.com/ze-software/ze/internal/component/iface"
)

// qosVPP is a parentChannel that holds the QoS state VPP would: the count of
// record enables (qos_record_enable adds one each time, and the record stops
// only at zero), the egress rows by map id, and the map each mark uses. marking
// holds the indexes whose output features run: qos_mark_enable turns them on
// only for an index with no mark, and deleting an interface turns them off and
// clears its record while its mark and rows stay. refused names one request
// VPP fails once. Not safe for concurrent use.
type qosVPP struct {
	*parentChannel
	records map[interface_types.InterfaceIndex]int
	rows    map[uint32][]byte
	marks   map[uint32]uint32
	marking map[uint32]bool
	refused qosStep
}

var _ api.Channel = (*qosVPP)(nil)

func newQoSVPP() *qosVPP {
	return &qosVPP{
		parentChannel: newQoSRefusingChannel(qosStepUnspecified, false).parentChannel,
		records:       map[interface_types.InterfaceIndex]int{},
		rows:          map[uint32][]byte{},
		marks:         map[uint32]uint32{},
		marking:       map[uint32]bool{},
	}
}

func (c *qosVPP) SendRequest(msg api.Message) api.RequestCtx {
	return &qosVPPReqCtx{ch: c, req: msg, inner: c.parentChannel.SendRequest(msg)}
}

func (c *qosVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if _, ok := msg.(*qos.QosRecordDump); !ok {
		return c.parentChannel.SendMultiRequest(msg)
	}
	return &qosRecordRows{indexes: slices.Sorted(maps.Keys(c.records))}
}

type qosRecordRows struct {
	indexes []interface_types.InterfaceIndex
}

func (r *qosRecordRows) ReceiveReply(msg api.Message) (bool, error) {
	if len(r.indexes) == 0 {
		return true, nil
	}
	if dst, ok := msg.(*qos.QosRecordDetails); ok {
		dst.Record = qos.QosRecord{SwIfIndex: r.indexes[0], InputSource: qos.QOS_API_SOURCE_VLAN}
	}
	r.indexes = r.indexes[1:]
	return false, nil
}

type qosVPPReqCtx struct {
	ch    *qosVPP
	req   api.Message
	inner api.RequestCtx
}

func (r *qosVPPReqCtx) ReceiveReply(msg api.Message) error {
	step := (&qosRefusingReqCtx{req: r.req}).step()
	if step != qosStepUnspecified && step == r.ch.refused {
		r.ch.refused = qosStepUnspecified
		return api.INVALID_VALUE
	}
	switch req := r.req.(type) {
	case *interfaces.DeleteSubif:
		delete(r.ch.records, req.SwIfIndex)
		delete(r.ch.marking, uint32(req.SwIfIndex))
	case *qos.QosRecordEnableDisable:
		idx := req.Record.SwIfIndex
		if req.Enable {
			r.ch.records[idx]++
			return nil
		}
		if r.ch.records[idx] == 0 {
			return api.VALUE_EXIST
		}
		r.ch.records[idx]--
		if r.ch.records[idx] == 0 {
			delete(r.ch.records, idx)
		}
		return nil
	case *qos.QosEgressMapUpdate:
		r.ch.rows[req.Map.ID] = req.Map.Rows[qos.QOS_API_SOURCE_VLAN].Outputs
		return nil
	case *qos.QosEgressMapDelete:
		delete(r.ch.rows, req.ID)
		return nil
	case *qos.QosMarkEnableDisable:
		if req.Enable {
			if _, held := r.ch.rows[req.Mark.MapID]; !held {
				return api.NO_SUCH_TABLE
			}
			if _, marked := r.ch.marks[req.Mark.SwIfIndex]; !marked {
				r.ch.marking[req.Mark.SwIfIndex] = true
			}
			r.ch.marks[req.Mark.SwIfIndex] = req.Mark.MapID
			return nil
		}
		if _, held := r.ch.marks[req.Mark.SwIfIndex]; !held {
			return api.VALUE_EXIST
		}
		delete(r.ch.marks, req.Mark.SwIfIndex)
		delete(r.ch.marking, req.Mark.SwIfIndex)
		return nil
	}
	return r.inner.ReceiveReply(msg)
}

// TestVPPVLANQoSMapsAddedLaterMatchACreate proves a VLAN given its maps by a
// reload ends with the QoS state of a VLAN created with them, and holds none
// of it once the maps are removed.
// VALIDATES: the record, egress rows and mark are the same on both paths, and
// all three are gone after the removal.
// PREVENTS: the reload path leaving the record off, so the mark never acts on
// a frame, and a second reload raising VPP's enable count, so the removal
// leaves the record on.
// Method: create xe0.100 (index 7) with the maps on one modeled VPP; on
// another create it without, write the maps twice, compare the two states,
// then remove them. The record on index 9 is another interface's and must
// survive.
func TestVPPVLANQoSMapsAddedLaterMatchACreate(t *testing.T) {
	cases := []struct {
		name    string
		ingress map[uint32]uint32
		egress  map[uint32]uint32
	}{
		{"both maps", map[uint32]uint32{3: 3}, map[uint32]uint32{0: 1, 5: 5}},
		{"egress only", nil, map[uint32]uint32{5: 3}},
		{"ingress only", map[uint32]uint32{3: 3}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			create := func(ingress, egress map[uint32]uint32) (*vppBackendImpl, *qosVPP) {
				ch := newQoSVPP()
				ch.records[9] = 1
				b := newParentBackend(ch.parentChannel)
				b.ch = ch
				if err := b.CreateVLAN(iface.VLANSpec{
					Parent: "xe0", VLANID: 100, IngressQoSMap: ingress, EgressQoSMap: egress,
				}); err != nil {
					t.Fatalf("CreateVLAN: %v", err)
				}
				return b, ch
			}
			_, created := create(c.ingress, c.egress)
			if created.records[7] != 1 {
				t.Fatalf("record count after a create with maps = %d, want 1", created.records[7])
			}
			_, marked := created.marks[7]
			if want := len(c.egress) > 0; marked != want {
				t.Fatalf("mark held after a create = %t, want %t", marked, want)
			}
			if want := len(c.egress) > 0; (len(created.rows[7]) == 256) != want {
				t.Fatalf("egress row after a create has %d entries, want a 256-entry row: %t", len(created.rows[7]), want)
			}
			for prio, pcp := range c.egress {
				if got := created.rows[7][prio<<1]; uint32(got) != pcp<<1 {
					t.Fatalf("egress row[%d] after a create = %d, want %d", prio<<1, got, pcp<<1)
				}
				if got := created.rows[7][prio<<1|1]; uint32(got) != pcp<<1|1 {
					t.Fatalf("egress row[%d] after a create = %d, want %d", prio<<1|1, got, pcp<<1|1)
				}
			}

			b, reloaded := create(nil, nil)
			for range 2 {
				if err := b.UpdateVLANQoSMap("xe0.100", c.ingress, c.egress); err != nil {
					t.Fatalf("UpdateVLANQoSMap: %v", err)
				}
			}
			if !reflect.DeepEqual(reloaded.records, created.records) {
				t.Errorf("records after a reload = %v, after a create = %v", reloaded.records, created.records)
			}
			if !reflect.DeepEqual(reloaded.rows, created.rows) {
				t.Errorf("egress rows after a reload = %v, after a create = %v", reloaded.rows, created.rows)
			}
			if !reflect.DeepEqual(reloaded.marks, created.marks) {
				t.Errorf("marks after a reload = %v, after a create = %v", reloaded.marks, created.marks)
			}

			if err := b.UpdateVLANQoSMap("xe0.100", nil, nil); err != nil {
				t.Fatalf("UpdateVLANQoSMap with no maps: %v", err)
			}
			want := map[interface_types.InterfaceIndex]int{9: 1}
			if !reflect.DeepEqual(reloaded.records, want) {
				t.Errorf("records after the maps were removed = %v, want %v", reloaded.records, want)
			}
			if len(reloaded.rows) != 0 {
				t.Errorf("egress rows after the maps were removed = %v, want none", reloaded.rows)
			}
			if len(reloaded.marks) != 0 {
				t.Errorf("marks after the maps were removed = %v, want none", reloaded.marks)
			}
		})
	}
}

// TestVPPVLANQoSOnAReusedIndex proves a VLAN VPP gives a deleted VLAN's index
// starts with no mark and no egress map, and marks frames once it has maps.
// VALIDATES: after a delete and a create on the same index, a VLAN with no
// maps holds none, and one with maps has its output features running, whether
// the maps come with the create or by a reload.
// PREVENTS: VPP keeping the deleted VLAN's mark, so the new mark answers
// success, turns no feature on and no frame is marked.
// Method: create xe0.100 (index 7) with an egress map, delete it, create it
// again on index 7, and read the modeled state.
func TestVPPVLANQoSOnAReusedIndex(t *testing.T) {
	egress := map[uint32]uint32{5: 5}
	recreate := func(t *testing.T, again map[uint32]uint32) (*vppBackendImpl, *qosVPP) {
		t.Helper()
		ch := newQoSVPP()
		b := newParentBackend(ch.parentChannel)
		b.ch = ch
		if err := b.CreateVLAN(iface.VLANSpec{Parent: "xe0", VLANID: 100, EgressQoSMap: egress}); err != nil {
			t.Fatalf("first CreateVLAN: %v", err)
		}
		if err := b.DeleteInterface("xe0.100"); err != nil {
			t.Fatalf("DeleteInterface: %v", err)
		}
		if ch.marking[7] {
			t.Fatal("the model kept the output features of a deleted VLAN")
		}
		if err := b.CreateVLAN(iface.VLANSpec{Parent: "xe0", VLANID: 100, EgressQoSMap: again}); err != nil {
			t.Fatalf("second CreateVLAN: %v", err)
		}
		return b, ch
	}

	t.Run("created with maps", func(t *testing.T) {
		if _, ch := recreate(t, egress); !ch.marking[7] {
			t.Fatal("the new VLAN's mark is held and marks no frame")
		}
	})
	t.Run("created without, maps added by a reload", func(t *testing.T) {
		b, ch := recreate(t, nil)
		if len(ch.marks) != 0 || len(ch.rows) != 0 {
			t.Fatalf("a VLAN with no maps holds marks %v and rows %v", ch.marks, ch.rows)
		}
		if err := b.UpdateVLANQoSMap("xe0.100", nil, egress); err != nil {
			t.Fatalf("UpdateVLANQoSMap: %v", err)
		}
		if !ch.marking[7] {
			t.Fatal("the reloaded VLAN's mark is held and marks no frame")
		}
	})
}

// TestVPPVLANQoSFailedReloadKeepsTheRecord proves a reload VPP refuses partway
// leaves the record as it was, so the config that stays active still matches.
// VALIDATES: a refused map or mark turns off a record the call turned on, and
// a refused mark disable turns back on a record the call turned off.
// PREVENTS: a failed commit, which journals no undo for the step that failed,
// leaving VPP with a mark and no record until the maps are next edited.
func TestVPPVLANQoSFailedReloadKeepsTheRecord(t *testing.T) {
	egress := map[uint32]uint32{5: 5}
	cases := []struct {
		name          string
		before, after map[uint32]uint32
		refused       qosStep
		wantRecord    int
	}{
		{"map refused while adding", nil, egress, qosStepEgressMap, 0},
		{"mark refused while adding", nil, egress, qosStepMarkEnable, 0},
		{"mark disable refused while removing", egress, nil, qosStepMarkDisable, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ch := newQoSVPP()
			b := newParentBackend(ch.parentChannel)
			b.ch = ch
			if err := b.CreateVLAN(iface.VLANSpec{Parent: "xe0", VLANID: 100, EgressQoSMap: c.before}); err != nil {
				t.Fatalf("CreateVLAN: %v", err)
			}
			ch.refused = c.refused
			if err := b.UpdateVLANQoSMap("xe0.100", nil, c.after); err == nil {
				t.Fatal("UpdateVLANQoSMap with a refused step returned nil")
			}
			if got := ch.records[7]; got != c.wantRecord {
				t.Fatalf("record count after the failed reload = %d, want %d", got, c.wantRecord)
			}
		})
	}
}
