// Design: docs/architecture/iface/management.md -- VPP interface monitor look worker and announced-link record
// Overview: ifacevpp.go -- vppBackendImpl and shared backendState
// Related: monitor.go -- event dispatch, withdrawal, recovery, and adoption
// Related: query.go -- detailsIsUp and dumpAllRaw
// Related: channels.go -- sendDump with connection-generation gating

package ifacevpp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/pipe"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// vppIsWithdrawn reads the process-wide VPP withdrawal state. Unit tests
// override this seam to drive post-withdrawal monitor startup without a live
// VPPManager.
var vppIsWithdrawn = vppcomp.IsWithdrawn

type announcedState uint8

const (
	announcedNone announcedState = iota
	announcedDown
	announcedUp
)

type lifecycleOp uint8

const (
	lifecycleOpWithdrawn lifecycleOp = iota + 1
	lifecycleOpRecovered
)

type lookEntry struct {
	idx     uint32
	up      bool
	vppName string
}

func (m *monitor) setConnGen(gen uint64) {
	m.connMu.Lock()
	m.connGen = gen
	m.hasConnGen = true
	m.connMu.Unlock()
}

func (m *monitor) allowConn(generation uint64) error {
	m.connMu.Lock()
	has := m.hasConnGen
	own := m.connGen
	m.connMu.Unlock()
	if has && generation != own {
		return fmt.Errorf("ifacevpp: monitor connection %d retired in favor of %d: %w", own, generation, iface.ErrBackendNotConnected)
	}
	return nil
}

func (m *monitor) sendMulti(msg api.Message) api.MultiRequestCtx {
	if set, ok := m.b.ch.(*channelSet); ok {
		return set.sendDump(msg, m.allowConn)
	}
	return m.b.ch.SendMultiRequest(msg)
}

func (m *monitor) dumpAllBound() ([]interfaces.SwInterfaceDetails, error) {
	req := &interfaces.SwInterfaceDump{SwIfIndex: ^interface_types.InterfaceIndex(0)}
	ctx := m.sendMulti(req)
	var out []interfaces.SwInterfaceDetails
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwInterfaceDump: %w", err)
		}
		if last {
			break
		}
		out = append(out, *details)
	}
	return out, nil
}

func (m *monitor) dumpByIndexOptionalBound(idx interface_types.InterfaceIndex) (*interfaces.SwInterfaceDetails, error) {
	ctx := m.sendMulti(&interfaces.SwInterfaceDump{SwIfIndex: idx})
	var found *interfaces.SwInterfaceDetails
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: SwInterfaceDump(index %d): %w", idx, err)
		}
		if last {
			break
		}
		if details.SwIfIndex == idx {
			found = details
		}
	}
	if found == nil {
		return nil, iface.ErrInterfaceNotFound
	}
	return found, nil
}

func (m *monitor) pipeParentsForDetailsBound(details []interfaces.SwInterfaceDetails, sawPipe bool) (map[interface_types.InterfaceIndex]bool, error) {
	if !sawPipe {
		for i := range details {
			if isPipeDetails(&details[i]) {
				sawPipe = true
				break
			}
		}
	}
	if !sawPipe {
		return make(map[interface_types.InterfaceIndex]bool), nil
	}
	ctx := m.sendMulti(&pipe.PipeDump{})
	var parents map[interface_types.InterfaceIndex]bool
	for {
		pd := &pipe.PipeDetails{}
		last, err := ctx.ReceiveReply(pd)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: PipeDump: %w", err)
		}
		if last {
			break
		}
		if parents == nil {
			parents = make(map[interface_types.InterfaceIndex]bool)
		}
		parents[pd.SwIfIndex] = true
	}
	return parents, nil
}

func (m *monitor) readAddressesMapBound(details []interfaces.SwInterfaceDetails, pipeParents map[interface_types.InterfaceIndex]bool) (map[addressKey]addrEventPayload, error) {
	out := make(map[addressKey]addrEventPayload)
	for i := range details {
		d := &details[i]
		if shouldSkipMonitorDetails(d, pipeParents) {
			continue
		}
		addrs, err := m.readInterfaceAddressesBound(d.SwIfIndex)
		if err != nil {
			return nil, err
		}
		name := m.interfaceName(uint32(d.SwIfIndex), trimCString(d.InterfaceName))
		parent, unit := splitUnit(name)
		tableID := m.b.instanceTableForEmit(d.SwIfIndex)
		for _, address := range addrs {
			ipAddr, err := netip.ParseAddr(address.Address)
			if err != nil {
				return nil, err
			}
			ipAddr = ipAddr.Unmap()
			if ipAddr.IsUnspecified() {
				continue
			}
			if ipAddr.IsMulticast() {
				continue
			}
			prefix := netip.PrefixFrom(ipAddr, address.PrefixLength)
			if !prefix.IsValid() {
				return nil, fmt.Errorf("ifacevpp: invalid address prefix %q/%d in interface dump", address.Address, address.PrefixLength)
			}
			out[addressKey{index: d.SwIfIndex, prefix: prefix}] = addrEventPayload{
				Name: parent, Unit: unit, Index: int(d.SwIfIndex),
				Address: ipAddr.String(), PrefixLength: prefix.Bits(), Family: address.Family,
				TableID: tableID,
			}
		}
	}
	return out, nil
}

func (m *monitor) readInterfaceAddressesBound(index interface_types.InterfaceIndex) ([]iface.AddrInfo, error) {
	var addrs []iface.AddrInfo
	for _, isIPv6 := range [2]bool{false, true} {
		ctx := m.sendMulti(&ip.IPAddressDump{SwIfIndex: index, IsIPv6: isIPv6})
		for {
			details := &ip.IPAddressDetails{}
			last, err := ctx.ReceiveReply(details)
			if err != nil {
				return nil, fmt.Errorf("IPAddressDump(sw_if_index %d, ipv6 %t): %w", index, isIPv6, err)
			}
			if last {
				break
			}
			addr, err := addrInfoOf(details.Prefix)
			if err != nil {
				return nil, fmt.Errorf("IPAddressDump(sw_if_index %d): %w", index, err)
			}
			addrs = append(addrs, addr)
		}
	}
	return addrs, nil
}

func shouldSkipMonitorDetails(d *interfaces.SwInterfaceDetails, pipeParents map[interface_types.InterfaceIndex]bool) bool {
	if pipeParents[d.SwIfIndex] {
		return true
	}
	if isDormantXCPeerTag(d.Tag) {
		return true
	}
	return isPipeBVIPipeTag(d.Tag)
}

func (m *monitor) interfaceName(idx uint32, vppName string) string {
	if name, ok := m.b.names.lookupName(idx); ok {
		return name
	}
	if vppName != "" {
		return vppName
	}
	var tb textbuf.Buffer
	return tb.Str("sw_if_index_").Int(int64(idx)).String()
}

func (m *monitor) signalLookWake() {
	if m.lookWake == nil {
		return
	}
	select {
	case m.lookWake <- struct{}{}:
	default:
	}
}

func (m *monitor) enqueueWithdrawn() {
	m.lookMu.Lock()
	m.lookPending = false
	m.recoveryOwed = false
	m.recoveryWaitWake = false
	filtered := m.lifecycleQueue[:0]
	hasWithdrawn := false
	for _, op := range m.lifecycleQueue {
		if op == lifecycleOpRecovered {
			continue
		}
		if op == lifecycleOpWithdrawn {
			hasWithdrawn = true
		}
		filtered = append(filtered, op)
	}
	m.lifecycleQueue = filtered
	if !hasWithdrawn {
		m.lifecycleQueue = append(m.lifecycleQueue, lifecycleOpWithdrawn)
	}
	m.lookMu.Unlock()
	m.signalLookWake()
}

func (m *monitor) enqueueRecovered() {
	m.lookMu.Lock()
	m.recoveryWaitWake = false
	n := len(m.lifecycleQueue)
	if n == 0 || m.lifecycleQueue[n-1] != lifecycleOpRecovered {
		m.lifecycleQueue = append(m.lifecycleQueue, lifecycleOpRecovered)
	}
	m.lookMu.Unlock()
	m.signalLookWake()
}

func (m *monitor) requestLook() {
	m.lookMu.Lock()
	m.lookPending = true
	m.recoveryWaitWake = false
	m.lookMu.Unlock()
	m.signalLookWake()
}

func (m *monitor) takePendingWithdrawn() bool {
	m.lookMu.Lock()
	defer m.lookMu.Unlock()
	for i, op := range m.lifecycleQueue {
		if op == lifecycleOpWithdrawn {
			m.lifecycleQueue = slices.Delete(m.lifecycleQueue, i, i+1)
			return true
		}
	}
	return false
}

func (m *monitor) nextLookWork() (hasLifecycle bool, op lifecycleOp, doRecovery, doLook bool) {
	m.lookMu.Lock()
	defer m.lookMu.Unlock()
	if len(m.lifecycleQueue) > 0 {
		op = m.lifecycleQueue[0]
		copy(m.lifecycleQueue, m.lifecycleQueue[1:])
		m.lifecycleQueue = m.lifecycleQueue[:len(m.lifecycleQueue)-1]
		return true, op, false, false
	}
	if m.recoveryOwed && !m.recoveryWaitWake {
		return false, 0, true, false
	}
	if m.lookPending {
		m.lookPending = false
		return false, 0, false, true
	}
	return false, 0, false, false
}

func (m *monitor) keepRecoveryOwed(err error) {
	m.lookMu.Lock()
	defer m.lookMu.Unlock()
	if slices.Contains(m.lifecycleQueue, lifecycleOpWithdrawn) {
		m.recoveryOwed = false
		m.recoveryWaitWake = false
		return
	}
	m.recoveryOwed = true
	m.recoveryWaitWake = !errors.Is(err, iface.ErrBackendTimeout)
}

func (m *monitor) clearRecoveryOwed() {
	m.lookMu.Lock()
	m.recoveryOwed = false
	m.recoveryWaitWake = false
	m.lookMu.Unlock()
}

func (m *monitor) reportLookFailure(what string, err error) {
	m.lookMu.Lock()
	already := m.lookWarned
	m.lookWarned = true
	m.lookMu.Unlock()
	if already {
		return
	}
	logger().Warn("ifacevpp monitor: could not read VPP; "+what+" unknown until a read succeeds",
		"what", what, "why", err, "err", err,
		"fix", fixVPPMonitorEmit, "code", codeDoctorVPPMonitorEmit)
}

func (m *monitor) clearLookFailure() {
	m.lookMu.Lock()
	m.lookWarned = false
	m.lookMu.Unlock()
}

func (m *monitor) runLook() {
	defer close(m.lookDone)
	for {
		select {
		case <-m.stopped:
			if m.takePendingWithdrawn() {
				m.publishWithdrawn(true)
			}
			return
		default:
		}
		hasLifecycle, op, doRecovery, doLook := m.nextLookWork()
		if !hasLifecycle && !doRecovery && !doLook {
			select {
			case <-m.stopped:
				if m.takePendingWithdrawn() {
					m.publishWithdrawn(true)
				}
				return
			case <-m.lookWake:
			}
			continue
		}
		if hasLifecycle {
			switch op {
			case lifecycleOpWithdrawn:
				m.publishWithdrawn(false)
			case lifecycleOpRecovered:
				m.runRecoveryPass()
			}
			continue
		}
		if doRecovery {
			m.runRecoveryPass()
			continue
		}
		if doLook {
			if err := m.lookOnce(); err != nil {
				m.reportLookFailure("interface link states", err)
				if errors.Is(err, iface.ErrBackendTimeout) {
					m.requestLook()
				}
				continue
			}
			m.clearLookFailure()
		}
	}
}

func (m *monitor) runRecoveryPass() {
	err := m.publishRecovered()
	if err == nil {
		m.clearRecoveryOwed()
		m.clearLookFailure()
		return
	}
	m.reportLookFailure("interfaces and addresses after VPP recovery", err)
	m.keepRecoveryOwed(err)
}

func (m *monitor) lookOnce() error {
	sawPipe := m.b.hasPipes()
	m.publicationMu.Lock()
	select {
	case <-m.stopped:
		m.publicationMu.Unlock()
		return nil
	default:
	}
	startSeq := m.mutSeq
	m.publicationMu.Unlock()

	details, err := m.dumpAllBound()
	if err != nil {
		return err
	}
	pipeParents, err := m.pipeParentsForDetailsBound(details, sawPipe)
	if err != nil {
		return err
	}
	entries := make([]lookEntry, 0, len(details))
	for i := range details {
		d := &details[i]
		if shouldSkipMonitorDetails(d, pipeParents) {
			continue
		}
		entries = append(entries, lookEntry{
			idx:     uint32(d.SwIfIndex),
			up:      detailsIsUp(d),
			vppName: trimCString(d.InterfaceName),
		})
	}

	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	select {
	case <-m.stopped:
		return nil
	default:
	}
	if m.withdrawn {
		return nil
	}
	if vppIsWithdrawn() {
		return nil
	}
	if m.announced == nil {
		m.announced = make(map[uint32]announcedState)
	}
	for _, entry := range entries {
		if m.indexMutSeq[entry.idx] > startSeq {
			continue
		}
		prev := m.announced[entry.idx]
		if entry.up {
			if prev == announcedUp {
				continue
			}
			m.announced[entry.idx] = announcedUp
			m.emit(ifaceevents.EventUp, stateEventPayload{
				Name:  m.interfaceName(entry.idx, entry.vppName),
				Index: int(entry.idx),
			})
			continue
		}
		if prev != announcedUp {
			continue
		}
		m.announced[entry.idx] = announcedDown
		m.emit(ifaceevents.EventDown, stateEventPayload{
			Name:  m.interfaceName(entry.idx, entry.vppName),
			Index: int(entry.idx),
		})
	}
	return nil
}

func (b *vppBackendImpl) noteMonitorIndexMutated(idx uint32) {
	b.monMu.Lock()
	m := b.mon
	b.monMu.Unlock()
	if m == nil {
		return
	}
	m.noteIndexMutated(idx)
}

func (m *monitor) noteIndexMutated(idx uint32) {
	m.publicationMu.Lock()
	m.noteIndexMutatedLocked(idx)
	m.publicationMu.Unlock()
}

func (m *monitor) noteIndexMutatedLocked(idx uint32) {
	delete(m.announced, idx)
	m.mutSeq++
	if m.indexMutSeq == nil {
		m.indexMutSeq = make(map[uint32]uint64)
	}
	m.indexMutSeq[idx] = m.mutSeq
}
