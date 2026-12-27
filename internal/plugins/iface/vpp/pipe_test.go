// Design: docs/research/vpp-deployment-reference.md -- VPP pipe cross-connect unit tests

package ifacevpp

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/lcp"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/pipe"
	"go.fd.io/govpp/binapi/urpf"

	"github.com/ze-software/ze/internal/component/iface"
)

type pipeMockChannel struct {
	*vrfMockChannel
	nextIdx      interface_types.InterfaceIndex
	nextPipeInst uint32
	pipes        []pipe.PipeDetails
	tagFailOn    string
	parentUpErr  bool
}

func newPipeMockChannel() *pipeMockChannel {
	v := newVRFMockChannel()
	v.swDetails = []interfaces.SwInterfaceDetails{
		{SwIfIndex: 0, SupSwIfIndex: 0, InterfaceName: "local0"},
	}
	return &pipeMockChannel{
		vrfMockChannel: v,
		nextIdx:        1,
	}
}

func (c *pipeMockChannel) findDetails(idx interface_types.InterfaceIndex) *interfaces.SwInterfaceDetails {
	for i := range c.swDetails {
		if c.swDetails[i].SwIfIndex == idx {
			return &c.swDetails[i]
		}
	}
	return nil
}

func (c *pipeMockChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.lastRequest = msg
	c.allRequests = append(c.allRequests, msg)
	switch m := msg.(type) {
	case *pipe.PipeCreate:
		c.rpcSeq = append(c.rpcSeq, "pipe_create")
		inst := c.nextPipeInst
		if m.IsSpecified {
			inst = m.UserInstance
		} else {
			c.nextPipeInst++
		}
		parentIdx := c.nextIdx
		end0Idx := c.nextIdx + 1
		end1Idx := c.nextIdx + 2
		c.nextIdx += 3
		parentName := "pipe" + strconv.FormatUint(uint64(inst), 10)
		c.swDetails = append(c.swDetails,
			interfaces.SwInterfaceDetails{
				SwIfIndex:        parentIdx,
				SupSwIfIndex:     uint32(parentIdx),
				Type:             interface_types.IF_API_TYPE_HARDWARE,
				InterfaceName:    parentName,
				InterfaceDevType: vppDevClassPipe,
			},
			interfaces.SwInterfaceDetails{
				SwIfIndex:        end0Idx,
				SupSwIfIndex:     uint32(parentIdx),
				SubID:            0,
				Type:             interface_types.IF_API_TYPE_SUB,
				InterfaceName:    parentName + ".0",
				InterfaceDevType: vppDevClassPipe,
			},
			interfaces.SwInterfaceDetails{
				SwIfIndex:        end1Idx,
				SupSwIfIndex:     uint32(parentIdx),
				SubID:            1,
				Type:             interface_types.IF_API_TYPE_SUB,
				InterfaceName:    parentName + ".1",
				InterfaceDevType: vppDevClassPipe,
			},
		)
		c.pipes = append(c.pipes, pipe.PipeDetails{
			SwIfIndex:     parentIdx,
			PipeSwIfIndex: [2]interface_types.InterfaceIndex{end0Idx, end1Idx},
			Instance:      inst,
		})
		return &pipeReqCtx{reply: &pipe.PipeCreateReply{
			SwIfIndex:     parentIdx,
			PipeSwIfIndex: [2]interface_types.InterfaceIndex{end0Idx, end1Idx},
		}}
	case *pipe.PipeDelete:
		c.rpcSeq = append(c.rpcSeq, "pipe_delete")
		pos := slices.IndexFunc(c.pipes, func(p pipe.PipeDetails) bool { return p.SwIfIndex == m.SwIfIndex })
		if pos < 0 {
			return &pipeReqCtx{reply: &pipe.PipeDeleteReply{Retval: int32(api.INVALID_SW_IF_INDEX)}}
		}
		removed := c.pipes[pos]
		c.pipes = slices.Delete(c.pipes, pos, pos+1)
		c.swDetails = slices.DeleteFunc(c.swDetails, func(d interfaces.SwInterfaceDetails) bool {
			return d.SwIfIndex == removed.SwIfIndex ||
				d.SwIfIndex == removed.PipeSwIfIndex[0] ||
				d.SwIfIndex == removed.PipeSwIfIndex[1]
		})
		return &pipeReqCtx{reply: &pipe.PipeDeleteReply{}}
	case *interfaces.SwInterfaceSetFlags:
		if c.parentUpErr {
			for i := range c.pipes {
				if c.pipes[i].SwIfIndex == m.SwIfIndex {
					return &pipeReqCtx{reply: &interfaces.SwInterfaceSetFlagsReply{Retval: int32(api.UNSPECIFIED)}}
				}
			}
		}
		if d := c.findDetails(m.SwIfIndex); d != nil {
			d.Flags = m.Flags
		}
		return &pipeReqCtx{reply: &interfaces.SwInterfaceSetFlagsReply{}}
	case *interfaces.SwInterfaceTagAddDel:
		if d := c.findDetails(m.SwIfIndex); d != nil {
			if c.tagFailOn != "" && d.InterfaceName == c.tagFailOn {
				return &pipeReqCtx{reply: &interfaces.SwInterfaceTagAddDelReply{Retval: int32(api.UNSPECIFIED)}}
			}
			if m.IsAdd {
				d.Tag = m.Tag
			} else {
				d.Tag = ""
			}
		}
		return &pipeReqCtx{reply: &interfaces.SwInterfaceTagAddDelReply{}}
	default:
		return c.vrfMockChannel.SendRequest(msg)
	}
}

func (c *pipeMockChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	switch msg.(type) {
	case *pipe.PipeDump:
		c.rpcSeq = append(c.rpcSeq, "pipe_dump")
		return &pipeMultiCtx{items: slices.Clone(c.pipes)}
	case *mpls.MplsInterfaceDump, *urpf.UrpfInterfaceDump, *lcp.LcpItfPairGetV2:
		return &pipeEmptyMultiCtx{}
	default:
		return c.vrfMockChannel.SendMultiRequest(msg)
	}
}

type pipeReqCtx struct{ reply api.Message }

func (r *pipeReqCtx) ReceiveReply(msg api.Message) error {
	switch dst := msg.(type) {
	case *pipe.PipeCreateReply:
		rep, ok := r.reply.(*pipe.PipeCreateReply)
		if !ok {
			return fmt.Errorf("unexpected pipe reply %T", r.reply)
		}
		*dst = *rep
	case *pipe.PipeDeleteReply:
		rep, ok := r.reply.(*pipe.PipeDeleteReply)
		if !ok {
			return fmt.Errorf("unexpected pipe reply %T", r.reply)
		}
		*dst = *rep
	case *interfaces.SwInterfaceSetFlagsReply:
		rep, ok := r.reply.(*interfaces.SwInterfaceSetFlagsReply)
		if !ok {
			return fmt.Errorf("unexpected pipe reply %T", r.reply)
		}
		*dst = *rep
	case *interfaces.SwInterfaceTagAddDelReply:
		rep, ok := r.reply.(*interfaces.SwInterfaceTagAddDelReply)
		if !ok {
			return fmt.Errorf("unexpected pipe reply %T", r.reply)
		}
		*dst = *rep
	}
	return nil
}

type pipeMultiCtx struct {
	items []pipe.PipeDetails
	pos   int
}

func (m *pipeMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.pos >= len(m.items) {
		return true, nil
	}
	dst, ok := msg.(*pipe.PipeDetails)
	if !ok {
		return false, fmt.Errorf("unexpected pipe reply %T", msg)
	}
	*dst = m.items[m.pos]
	m.pos++
	return false, nil
}

type pipeEmptyMultiCtx struct{}

func (e *pipeEmptyMultiCtx) ReceiveReply(_ api.Message) (bool, error) {
	return true, nil
}

func newPipeBackend(ch *pipeMockChannel) *vppBackendImpl {
	b := &vppBackendImpl{
		ch: ch,
		backendState: &backendState{
			names:   newNameMap(),
			chReady: true,
		},
	}
	b.populate.Do(func() {
		b.namesErr = b.populateNameMap()
	})
	return b
}

// VALIDATES: spec-vrf Phase C (AC-9): CreateVeth on VPP uses PipeCreate, raises
// the parent pipe interface, tags both ends, maps TableCreatorIn.CreateVeth to
// each end's target VRF table, reports TypeVeth/PeerIndex while hiding parent
// pipe<N>, and deletes both ends atomically via PipeDelete.
// PREVENTS: orphaned half-pipes, wrong VLAN type classification, or unbound
// pipe ends receiving addresses in table 0.
func TestVPPPipeCrossConnectLifecycleAndTables(t *testing.T) {
	ch := newPipeMockChannel()
	ch.tables[vrfTableKey{tableID: 1001, isIP6: false}] = ip.IPTable{TableID: 1001, IsIP6: false, Name: "red"}
	ch.tables[vrfTableKey{tableID: 1001, isIP6: true}] = ip.IPTable{TableID: 1001, IsIP6: true, Name: "red"}
	ch.tables[vrfTableKey{tableID: 1002, isIP6: false}] = ip.IPTable{TableID: 1002, IsIP6: false, Name: "blue"}
	ch.tables[vrfTableKey{tableID: 1002, isIP6: true}] = ip.IPTable{TableID: 1002, IsIP6: true, Name: "blue"}
	b := newPipeBackend(ch)

	t.Run("rejects invalid port names", func(t *testing.T) {
		require.Error(t, b.CreateVeth("", "xc-b"))
		require.Error(t, b.CreateVeth("xc-a", ""))
		require.Error(t, b.CreateVeth("xc-a", "xc-a"))
	})

	creator := b.TableCreatorIn(0, func(dev string) uint32 {
		switch dev {
		case "xc-a":
			return 1001
		case "xc-b":
			return 1002
		default:
			return 0
		}
	})
	require.NoError(t, creator.CreateVeth("xc-a", "xc-b"))
	require.Len(t, ch.pipes, 1)
	parentIdx := ch.pipes[0].SwIfIndex
	end0 := ch.pipes[0].PipeSwIfIndex[0]
	end1 := ch.pipes[0].PipeSwIfIndex[1]

	// Both ends must be bound to their target VRF tables on IPv4 and IPv6.
	assert.Equal(t, uint32(1001), ch.ifTables[vrfIfKey{swIfIndex: end0, isIP6: false}])
	assert.Equal(t, uint32(1001), ch.ifTables[vrfIfKey{swIfIndex: end0, isIP6: true}])
	assert.Equal(t, uint32(1002), ch.ifTables[vrfIfKey{swIfIndex: end1, isIP6: false}])
	assert.Equal(t, uint32(1002), ch.ifTables[vrfIfKey{swIfIndex: end1, isIP6: true}])

	// ListInterfaces hides internal parent pipe0 and exposes xc-a <-> xc-b as TypeVeth peers.
	infos, err := b.ListInterfaces()
	require.NoError(t, err)
	byName := make(map[string]iface.InterfaceInfo, len(infos))
	for _, info := range infos {
		byName[info.Name] = info
	}
	assert.NotContains(t, byName, "pipe0")
	require.Contains(t, byName, "xc-a")
	require.Contains(t, byName, "xc-b")
	assert.Equal(t, iface.TypeVeth, byName["xc-a"].Type)
	assert.Equal(t, int(end1), byName["xc-a"].PeerIndex)
	assert.Equal(t, "pipe0.0", byName["xc-a"].OsName)
	assert.Equal(t, iface.TypeVeth, byName["xc-b"].Type)
	assert.Equal(t, int(end0), byName["xc-b"].PeerIndex)
	assert.Equal(t, "pipe0.1", byName["xc-b"].OsName)

	// GetInterface populates TypeVeth and PeerIndex on a single-interface lookup.
	infoA, err := b.GetInterface("xc-a")
	require.NoError(t, err)
	assert.Equal(t, iface.TypeVeth, infoA.Type)
	assert.Equal(t, int(end1), infoA.PeerIndex)

	// ListInterfaceTableBindings excludes parent pipe0 and reports end bindings.
	bindings, err := b.ListInterfaceTableBindings()
	require.NoError(t, err)
	bindMap := make(map[string]iface.InterfaceTableBinding, len(bindings))
	for _, bind := range bindings {
		bindMap[bind.Name] = bind
	}
	assert.NotContains(t, bindMap, "pipe0")
	assert.Equal(t, uint32(1001), bindMap["xc-a"].Table4)
	assert.Equal(t, uint32(1002), bindMap["xc-b"].Table4)

	// Reconnect into a fresh vppBackendImpl adopts kept pipe0.0/pipe0.1 cleanly.
	b2 := newPipeBackend(ch)
	_, okA := b2.names.lookupIndex("xc-a")
	_, okB := b2.names.lookupIndex("xc-b")
	assert.True(t, okA)
	assert.True(t, okB)
	_, okParent := b2.names.lookupIndex("pipe0")
	assert.False(t, okParent)

	// Deleting xc-a deletes the parent pipe and cleans up BOTH ends atomically.
	require.NoError(t, b2.DeleteInterface("xc-a"))
	assert.Empty(t, ch.pipes)
	delReq, ok := ch.lastRequest.(*pipe.PipeDelete)
	require.True(t, ok)
	assert.Equal(t, parentIdx, delReq.SwIfIndex)
	err = b2.DeleteInterface("xc-b")
	require.ErrorIs(t, err, iface.ErrInterfaceNotFound)
}

// VALIDATES: spec-vrf Phase C (AC-9): failure during second end table bind or
// tagging rolls back the whole pipe via PipeDelete with zero leaked ends.
// PREVENTS: half-created pipe0 interfaces surviving a failed TableCreatorIn.CreateVeth.
func TestVPPPipeCreateRollbackCleansBothEnds(t *testing.T) {
	t.Run("rolls back via PipeDelete when second end table bind fails", func(t *testing.T) {
		ch := newPipeMockChannel()
		ch.tables[vrfTableKey{tableID: 1001, isIP6: false}] = ip.IPTable{TableID: 1001, IsIP6: false, Name: "red"}
		ch.tables[vrfTableKey{tableID: 1001, isIP6: true}] = ip.IPTable{TableID: 1001, IsIP6: true, Name: "red"}
		// Table 1002 is missing so bindCreated(xc-b) fails with NO_SUCH_FIB.
		b := newPipeBackend(ch)

		creator := b.TableCreatorIn(0, func(dev string) uint32 {
			if dev == "xc-a" {
				return 1001
			}
			return 1002
		})
		err := creator.CreateVeth("xc-a", "xc-b")
		require.Error(t, err)
		assert.Empty(t, ch.pipes)
		_, okA := b.names.lookupIndex("xc-a")
		_, okB := b.names.lookupIndex("xc-b")
		assert.False(t, okA)
		assert.False(t, okB)
	})

	t.Run("rolls back via PipeDelete when tagging second end fails", func(t *testing.T) {
		ch := newPipeMockChannel()
		ch.tagFailOn = "pipe0.1"
		b := newPipeBackend(ch)

		err := b.CreateVeth("xc-a", "xc-b")
		require.Error(t, err)
		assert.Empty(t, ch.pipes)
		_, okA := b.names.lookupIndex("xc-a")
		_, okB := b.names.lookupIndex("xc-b")
		assert.False(t, okA)
		assert.False(t, okB)
	})
}

// VALIDATES: spec-vrf Phase B (AC-3): TableCreatorIn.CreateWireguardDevice does
// not prematurely call SwInterfaceSetTable before ConfigureWireguardDevice
// creates the WireGuard interface in VPP.
// PREVENTS: startup failure ("unknown interface wg0") when a new WireGuard
// interface belongs to a named network instance.
func TestVPPTableCreatorSkipsPrematureWireguardBind(t *testing.T) {
	ch := newPipeMockChannel()
	b := newPipeBackend(ch)
	creator := b.TableCreatorIn(0, func(dev string) uint32 {
		if dev == "wg0" {
			return 1001
		}
		return 0
	})
	require.NoError(t, creator.CreateWireguardDevice("wg0"))
}
