// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP Form-1 presence check and Form-2 recovery-end condition
// Related: link_hold.go -- active pppoeSessions registry; reconcile.go -- retained cleanup state
package vpp

import (
	"context"
	"errors"
	"fmt"
	"slices"

	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// pppoeLifecycleSource and codeDoctorPPPoEBackendLost match
	// internal/component/l2tp/pppoe/register_doctor_codes.go without importing it.
	pppoeLifecycleSource       = "pppoe-lifecycle"
	codeDoctorPPPoEBackendLost = "doctor-pppoe-backend-lost"
)

var dumpPresentInterfacesFn = defaultDumpPresentInterfaces

type expectedSessionInterface struct {
	index uint32
	name  string
}

func snapshotActiveSessionInterfaces() []expectedSessionInterface {
	pppoeSessions.mu.Lock()
	expected := make([]expectedSessionInterface, 0, len(pppoeSessions.byIndex))
	for idx, sess := range pppoeSessions.byIndex {
		if sess == nil {
			continue
		}
		if idx == 0 {
			continue
		}
		sess.mu.Lock()
		name := sess.identity.InterfaceName
		sess.mu.Unlock()
		expected = append(expected, expectedSessionInterface{index: idx, name: name})
	}
	pppoeSessions.mu.Unlock()
	slices.SortFunc(expected, func(a, b expectedSessionInterface) int {
		if a.index < b.index {
			return -1
		}
		if a.index > b.index {
			return 1
		}
		return 0
	})
	return expected
}

func defaultDumpPresentInterfaces(ctx context.Context, conn *vppcomp.Connector) (map[uint32]bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, errors.New("pppoe-vpp: VPP connector unavailable during presence check")
	}
	ch, err := conn.NewChannel()
	if err != nil {
		return nil, fmt.Errorf("pppoe-vpp: open presence channel: %w", err)
	}
	defer ch.Close()
	if limit := vppcomp.ReplyTimeout(); limit > 0 {
		ch.SetReplyTimeout(limit)
	}
	stream := ch.SendMultiRequest(&interfaces.SwInterfaceDump{SwIfIndex: interface_types.InterfaceIndex(noInterface)})
	present := make(map[uint32]bool)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		details := &interfaces.SwInterfaceDetails{}
		last, err := stream.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("pppoe-vpp: SwInterfaceDump: %w", err)
		}
		if last {
			break
		}
		present[uint32(details.SwIfIndex)] = true
	}
	return present, nil
}

// CheckPresence verifies during Form-1 adoption that every active VPP PPPoE
// subscriber session interface still exists in the running VPP process.
func CheckPresence(ctx context.Context, conn *vppcomp.Connector) error {
	expected := snapshotActiveSessionInterfaces()
	// refuse-by-default: guards dumpPresentInterfacesFn -- no active PPPoE VPP sessions owe presence verification
	if len(expected) == 0 {
		return nil
	}
	present, err := dumpPresentInterfacesFn(ctx, conn)
	if err != nil {
		return err
	}
	for _, want := range expected {
		if present[want.index] {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("pppoe-vpp: active session interface ")
		if want.name != "" {
			tb.Quoted(want.name).Str(" ")
		}
		tb.Str("(sw_if_index ").Uint(uint64(want.index)).Str(") is absent in VPP")
		return errors.New(tb.String())
	}
	return nil
}

func pendingSessionReservationCount() int {
	macReservations.Lock()
	defer macReservations.Unlock()
	count := 0
	for _, reservation := range macReservations.held {
		if reservation.pending != nil {
			count++
		}
	}
	return count
}

func pendingControlMapRecovery() (count int, contended bool) {
	select {
	case <-preparedVPPMaps.gate:
		defer func() { preparedVPPMaps.gate <- struct{}{} }()
	default:
		return 0, true
	}
	for _, entry := range preparedVPPMaps.entries {
		switch owner := entry.(type) {
		case *controlMapUnconfirmed:
			count++
		case *controlMapLeaseState:
			if owner.references == 0 && owner.owned {
				count++
			}
		}
	}
	return count, false
}

// CheckRecoveryPending reports whether PPPoE VPP still owes drain, recovery,
// or retained control-map/session cleanup before VPP recovery completes.
func CheckRecoveryPending(_ context.Context) (bool, string) {
	warnings := report.Warnings()
	for i := range warnings {
		issue := &warnings[i]
		if issue.Source == pppoeLifecycleSource && issue.Code == codeDoctorPPPoEBackendLost {
			if issue.Message != "" {
				return true, issue.Message
			}
			return true, "pppoe-vpp backend recovery pending"
		}
	}
	sessCount := pendingSessionReservationCount()
	mapCount, contended := pendingControlMapRecovery()
	if contended {
		return true, "pppoe-vpp control mapping recovery in progress"
	}
	if sessCount > 0 {
		return true, formatRecoveryPending(sessCount, mapCount)
	}
	if mapCount > 0 {
		return true, formatRecoveryPending(sessCount, mapCount)
	}
	return false, ""
}

func formatRecoveryPending(sessCount, mapCount int) string {
	var tb textbuf.Buffer
	return tb.Str("pppoe-vpp cleanup pending: sessions=").Int(int64(sessCount)).Str(" maps=").Int(int64(mapCount)).String()
}
