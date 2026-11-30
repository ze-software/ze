// Design: docs/architecture/testing/interop.md -- ordinary origin and enhanced refresh against FRR.
package bgp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	routeRefreshScenario = "bgp-route-refresh-frr"
	refreshRepeatStart   = "/tmp/bgp-refresh-repeat"
	refreshRepeatSettled = "/tmp/bgp-refresh-settled"
)

var refreshCapture = packetCapture{base: "/tmp/bgp-refresh", filter: bgpIPv4CaptureFilter, seconds: 180, packets: delayOpenPacketLimit}

// runRefreshOrigins runs inside the authenticated plugin. Origin intake waits for
// the deciding RIB's destination writer before returning the selected admission.
func runRefreshOrigins(ctx context.Context, plugin *sdk.Plugin, updates []announcement) error {
	budget, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	local, _, err := interoplab.Wait(budget, interoplab.WaitOptions{Timeout: 90 * time.Second, Interval: 250 * time.Millisecond, Description: "peer1 established and initial EOR sent"}, func(probe context.Context) (string, error) {
		row, err := peerDetail(probe, plugin, "peer1")
		if err != nil {
			return "", err
		}
		sent, ok := number(row["eor-sent"])
		if !ok {
			return "", errors.New("peer detail is missing its numeric eor-sent counter")
		}
		if sent < 1 {
			return "", nil
		}
		if row[fieldState] != peerStateEstablished {
			return "", nil
		}
		address, _ := row["local-ip"].(string)
		_, err = netip.ParseAddr(address)
		return address, err
	}, func(address string) bool { return address != "" })
	if err != nil {
		return err
	}

	var first rpc.RouteAdmission
	for index, update := range updates {
		if err := sleepContext(budget, update.delay); err != nil {
			return err
		}
		receipt, err := refreshOriginAdmission(budget, plugin, update, local)
		if err != nil {
			return err
		}
		if index == 0 {
			target := nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(injectPrefixFirst), 0, false)
			if !bytes.Equal(receipt.KeyNLRI, target.Bytes()) {
				return fmt.Errorf("first selected admission names %x, expected %s", receipt.KeyNLRI, injectPrefixFirst)
			}
			first = receipt
		}
	}
	// FRR has reported all three routes when the checker creates this file.
	_, _, err = interoplab.Wait(budget, interoplab.WaitOptions{Timeout: 60 * time.Second, Interval: 100 * time.Millisecond, Description: "FRR observed initial advertisements"}, func(context.Context) (bool, error) {
		_, err := os.Stat(refreshRepeatStart)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return err == nil, err
	}, func(present bool) bool { return present })
	if err != nil {
		return err
	}
	repeat, err := refreshOriginAdmission(budget, plugin, updates[0], local)
	if err != nil {
		return err
	}
	if repeat.PeerOwner != first.PeerOwner {
		return errors.New("reissued origin belongs to a different peer owner")
	}
	if repeat.Destination != first.Destination {
		return errors.New("reissued origin was admitted for a different destination")
	}
	if !bytes.Equal(repeat.KeyNLRI, first.KeyNLRI) {
		return errors.New("reissued origin was admitted for a different NLRI")
	}
	if repeat.Generation <= first.Generation {
		return errors.New("reissued origin reused its admission generation")
	}
	return writeJSON(refreshRepeatSettled, []rpc.RouteAdmission{first, repeat})
}

func refreshOriginAdmission(ctx context.Context, plugin *sdk.Plugin, update announcement, local string) (rpc.RouteAdmission, error) {
	command := strings.ReplaceAll(update.command, zeLabAddress, local)
	answer, err := plugin.UpdateRouteResult(ctx, update.selector, command)
	if err != nil {
		return rpc.RouteAdmission{}, err
	}
	if answer.Failure != "" {
		return rpc.RouteAdmission{}, errors.New(answer.Failure)
	}
	if len(answer.Admissions) != 1 {
		return rpc.RouteAdmission{}, fmt.Errorf("origin %q has %d admissions, want one", command, len(answer.Admissions))
	}
	if answer.Announced != 1 {
		return rpc.RouteAdmission{}, fmt.Errorf("origin %q settled %d announcements, want one", command, answer.Announced)
	}
	if answer.Withdrawn != 0 {
		return rpc.RouteAdmission{}, fmt.Errorf("origin %q settled %d withdrawals, want zero", command, answer.Withdrawn)
	}
	receipt := answer.Admissions[0]
	if err := receipt.Validate(); err != nil {
		return rpc.RouteAdmission{}, err
	}
	if receipt.Family != zeIPv4Unicast {
		return rpc.RouteAdmission{}, fmt.Errorf("origin %q was admitted for family %q", command, receipt.Family)
	}
	if receipt.Outcome != rpc.RouteAdmissionRetained {
		return rpc.RouteAdmission{}, fmt.Errorf("origin %q was not retained: %+v", command, receipt)
	}
	if receipt.Disposition != rpc.RouteAdmissionSelected {
		return rpc.RouteAdmission{}, fmt.Errorf("origin %q was not selected: %+v", command, receipt)
	}
	return receipt, nil
}

func checkRouteRefreshFRR(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("refresh lab has no selected IPv4 network")
	}
	ze := networkHostAddress(check.Network, 2)
	frr := netip.MustParseAddr(networkHostAddress(check.Network, 3))
	routes := func() error {
		for _, prefix := range []string{injectPrefixFirst, injectPrefixSecond, injectPrefixThird} {
			if err := waitFRRRoute(ctx, check.Lab, prefix, "", 30*time.Second, true); err != nil {
				return err
			}
		}
		return nil
	}
	session := operation{kind: opFRRSession, argument: ze}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return err
	}
	if err := routes(); err != nil {
		return err
	}
	if _, err := check.Lab.Exec(ctx, "ze", []string{"touch", refreshRepeatStart}, nil); err != nil {
		return err
	}
	if err := waitContains(ctx, check.Lab, "ze", []string{cmdCat, refreshRepeatSettled}, 30*time.Second, frr.String()); err != nil {
		return err
	}
	if _, err := check.Lab.Exec(ctx, peerFRR, []string{cmdVtysh, "-c", "clear bgp ipv4 unicast " + ze + " soft in"}, nil); err != nil {
		return err
	}

	readHistory := func(probe context.Context) (*delayOpenConnection, error) {
		text, err := check.Lab.Query(probe, "ze", []string{cmdBase64, refreshCapture.file()}, nil)
		if err != nil {
			return nil, err
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
		if err != nil {
			return nil, err
		}
		history, err := delayOpenHistory(raw, netip.MustParseAddr(ze))
		if err != nil {
			return nil, err
		}
		if len(history) != 1 {
			return nil, fmt.Errorf("refresh capture has %d TCP connections", len(history))
		}
		connection := history[0]
		if connection.Flow.TargetAddr != frr {
			return nil, fmt.Errorf("refresh session connected to %s, want FRR at %s", connection.Flow.TargetAddr, frr)
		}
		if !connection.Closed.IsZero() {
			return nil, fmt.Errorf("refresh session closed at %s", connection.Closed)
		}
		return connection, requireRefreshExchange(connection.Ze, connection.FRR)
	}
	// Observe the response before stopping tcpdump. Only the joined capture
	// below can establish the absence of an ordinary duplicate or withdrawal.
	_, _, probeErr := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: 20 * time.Second, Interval: 500 * time.Millisecond, Description: "FRR refresh response captured"}, readHistory, func(connection *delayOpenConnection) bool { return connection != nil })
	if _, err := check.Lab.Exec(ctx, "ze", []string{"pkill", tcpdumpInterruptFlag, "-x", cmdTcpdump}, nil); err != nil {
		return errors.Join(probeErr, err)
	}
	if err := refreshCapture.waitCompleted(ctx, check.Lab, "ze", "0", 5*time.Second); err != nil {
		return errors.Join(probeErr, err)
	}
	log, err := check.Lab.Query(ctx, "ze", []string{cmdCat, refreshCapture.log()}, nil)
	if err != nil {
		return err
	}
	packets, err := packetCaptureComplete(log, refreshCapture.packets)
	if err != nil {
		return err
	}
	connection, err := readHistory(ctx)
	if err != nil {
		return errors.Join(probeErr, err)
	}
	if connection.Packets != packets {
		return fmt.Errorf("capture reported %d packets but native history contains %d", packets, connection.Packets)
	}
	if err := routes(); err != nil {
		return err
	}
	return runOperation(ctx, check.Network, check.Lab, &session)
}

func requireRefreshExchange(ze, frr []delayOpenMessage) error {
	offers := func(frames []delayOpenMessage) ([]capability.Capability, error) {
		if len(frames) < 2 {
			return nil, errors.New("missing initial OPEN/KEEPALIVE in refresh exchange")
		}
		if frames[0].Type != bgpOpen {
			return nil, errors.New("first refresh session frame is not OPEN")
		}
		if frames[1].Type != bgpKeepalive {
			return nil, errors.New("second refresh session frame is not KEEPALIVE")
		}
		for _, frame := range frames[2:] {
			if frame.Type == bgpOpen {
				return nil, errors.New("unexpected second OPEN within refresh session")
			}
			if frame.Type == bgpNotification {
				return nil, errors.New("unexpected NOTIFICATION within refresh session")
			}
		}
		open, err := message.UnpackOpen(frames[0].Body)
		if err != nil {
			return nil, err
		}
		return capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	}
	local, err := offers(ze)
	if err != nil {
		return err
	}
	remote, err := offers(frr)
	if err != nil {
		return err
	}
	session := capability.Negotiate(local, remote, capability.PeerIdentity{LocalASN: 65001, PeerASN: 65002})
	if !session.RouteRefresh {
		return errors.New("both OPENs must advertise Route Refresh")
	}
	if !session.EnhancedRouteRefresh {
		return errors.New("both OPENs must advertise Enhanced Route Refresh")
	}
	var request delayOpenMessage
	for _, frame := range frr {
		if frame.Type != 5 {
			continue
		}
		kind, err := refreshSubtype(frame)
		if err != nil {
			return err
		}
		if kind != message.RouteRefreshNormal {
			return fmt.Errorf("expected FRR normal request, got subtype %d", kind)
		}
		if !request.First.IsZero() {
			return errors.New("duplicate FRR normal request")
		}
		request = frame
	}
	if request.First.IsZero() {
		return errors.New("no FRR normal request")
	}

	addPath := session.AddPathMode(family.IPv4Unicast)&capability.AddPathSend != 0
	var before, inside int
	var initialEOR, began, ended bool
	for _, frame := range ze[2:] {
		switch frame.Type {
		case 5:
			kind, err := refreshSubtype(frame)
			if err != nil {
				return err
			}
			if !frame.First.After(request.Complete) {
				return errors.New("refresh marker from Ze precedes the completed FRR request")
			}
			switch kind {
			case message.RouteRefreshBoRR:
				if began {
					return errors.New("duplicate BoRR")
				}
				began = true
			case message.RouteRefreshEoRR:
				if !began {
					return errors.New("EoRR preceded BoRR")
				}
				if ended {
					return errors.New("duplicate EoRR")
				}
				ended = true
			case message.RouteRefreshNormal:
				return errors.New("unexpected Ze normal request")
			default:
				return fmt.Errorf("unknown refresh subtype %d", kind)
			}
		case bgpUpdate:
			update, err := message.UnpackUpdate(frame.Body)
			if err != nil {
				return err
			}
			if update.IsEndOfRIB() && frame.Complete.Before(request.First) {
				initialEOR = true
			}
			count, err := refreshTargets(update, addPath)
			if err != nil {
				return err
			}
			if count == 0 {
				continue
			}
			if frame.Complete.Before(request.First) {
				before += count
				continue
			}
			if !frame.First.After(request.Complete) {
				return errors.New("target announcement overlapped the FRR request")
			}
			if !began {
				return errors.New("target announcement outside refresh bracket, before BoRR")
			}
			if ended {
				return errors.New("target announcement outside refresh bracket, after EoRR")
			}
			inside += count
		}
	}
	if !initialEOR {
		return errors.New("missing initial IPv4 unicast End-of-RIB before request")
	}
	if before != 1 {
		return fmt.Errorf("%d target announcements before request, want one", before)
	}
	if !ended {
		return errors.New("missing Ze EoRR")
	}
	if inside != 1 {
		return fmt.Errorf("%d target announcements inside refresh bracket, want one", inside)
	}
	return nil
}

func refreshSubtype(frame delayOpenMessage) (message.RouteRefreshSubtype, error) {
	value, err := message.UnpackRouteRefresh(frame.Body)
	if err != nil {
		return 0, err
	}
	if value.AFI != family.AFIIPv4 {
		return 0, fmt.Errorf("unexpected refresh address family %d, want IPv4", value.AFI)
	}
	if value.SAFI != family.SAFIUnicast {
		return 0, fmt.Errorf("unexpected refresh subsequent address family %d, want unicast", value.SAFI)
	}
	return value.Subtype, nil
}

// refreshTargets counts target occurrences in both NLRI encodings and rejects
// a target withdrawal anywhere on the original connection.
func refreshTargets(update *message.Update, addPath bool) (int, error) {
	target := netip.MustParsePrefix(injectPrefixFirst)
	total := 0
	count := func(section []byte, withdraw bool) error {
		for len(section) > 0 {
			route, rest, err := nlri.ParseINET(family.AFIIPv4, family.SAFIUnicast, section, addPath)
			if err != nil {
				return err
			}
			inet, ok := route.(*nlri.INET)
			if !ok {
				return fmt.Errorf("parsed IPv4 unicast NLRI has unexpected type %T", route)
			}
			if inet.Prefix() == target {
				if withdraw {
					return errors.New("received a withdrawal from Ze for the refresh target")
				}
				total++
			}
			section = rest
		}
		return nil
	}
	if err := count(update.WithdrawnRoutes, true); err != nil {
		return 0, err
	}
	if err := count(update.NLRI, false); err != nil {
		return 0, err
	}
	attrs := attribute.NewAttrIterator(update.PathAttributes)
	for attrs.Remaining() > 0 {
		code, _, value, ok := attrs.Next()
		if !ok {
			return 0, errors.New("invalid path attributes in refresh UPDATE")
		}
		// Only multiprotocol attributes carry additional NLRI.
		//exhaustive:ignore
		switch code {
		case attribute.AttrMPReachNLRI:
			reach, err := wireu.NewMPReachWire(value)
			if err != nil {
				return 0, err
			}
			if reach.Family() == family.IPv4Unicast {
				if err := count(reach.NLRIBytes(), false); err != nil {
					return 0, err
				}
			}
		case attribute.AttrMPUnreachNLRI:
			if len(value) < 3 {
				return 0, errors.New("short MP_UNREACH in refresh UPDATE")
			}
			unreach := wireu.MPUnreachWire(value)
			if unreach.Family() == family.IPv4Unicast {
				if err := count(unreach.WithdrawnBytes(), true); err != nil {
					return 0, err
				}
			}
		}
	}
	return total, nil
}
