// Design: docs/architecture/testing/interop.md -- RFC 9069 identity and RFC 7854 Section 5 Loc-RIB dump order on pmacct.
// Related: register_bmp_locrib_pmacct.go -- specialCheckers entry for bmp-locrib-pmacct.
// Related: check_rpki_reload.go -- applyZeReload drives the SIGHUP reload that turns loc-rib on after FRR's route is elected.
package bgp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	bmpLocRIBPrefix       = "10.44.0.0/24"
	bmpLocRIBPeerType     = uint8(3)
	bmpLocRIBPeerTypeName = "Loc-RIB Instance Peer"
	bmpLocRIBGlobalASN    = uint32(65044)
	bmpLocRIBSessionASN   = uint32(65099)
	bmpLocRIBSessionBGPID = "10.99.99.99"
	bmpLocRIBUnknownBGPID = "0.0.0.0"
	bmpLocRIBTableGlobal  = "global"
	bmpLocRIBRIBType      = "Loc-Rib"
	bmpLocRIBLogUpdate    = "update"
	bmpLocRIBLogEndOfRIB  = "end-of-rib"
	bmpLocRIBAFIIPv4      = uint16(1)
	bmpLocRIBAFIIPv6      = uint16(2)
	bmpLocRIBSAFIUnicast  = uint8(1)
	pmacctMsgInitNeedle   = `"bmp_msg_type": "init"`
)

type bmpLocRIBPMACCTRRow struct {
	Sequence    *uint64 `json:"seq"`
	Message     string  `json:"bmp_msg_type"`
	PeerType    *uint8  `json:"peer_type"`
	PeerTypeStr string  `json:"peer_type_str"`
	PeerASN     *uint32 `json:"peer_asn"`
	BGPID       string  `json:"bgp_id"`
	TableName   string  `json:"bmp_peer_up_info_vrf_table_name"`
	RIB         string  `json:"bmp_rib_type"`
	IsLoc       *uint8  `json:"is_loc"`
	LogType     string  `json:"log_type"`
	Prefix      string  `json:"ip_prefix"`
	AFI         *uint16 `json:"afi"`
	SAFI        *uint8  `json:"safi"`
}

// checkBMPLocRIBPMACCT proves both RFC 9069 Loc-RIB identity/teardown and
// RFC 7854 Section 5 Loc-RIB dump order against a real pmacct collector.
//
// ze starts with loc-rib false so FRR establishes and elects 10.44.0.0/24 in
// ze's RIB and pmacct receives BMP Initiation before Loc-RIB monitoring turns
// on. Reloading ze-reload.conf (loc-rib true) triggers a non-empty Loc-RIB
// initial dump on the live collector session, so pmacct decodes Peer Up, the
// dumped 10.44.0.0/24 Route Monitoring message, and the IPv4/IPv6 End-of-RIB
// markers in wire order with monotonically increasing seq numbers.
func checkBMPLocRIBPMACCT(ctx context.Context, check *interoplab.CheckContext) error {
	beforeReload := []operation{
		{kind: opFRRSession, argument: zeLabAddress},
		{
			kind:     opWaitContains,
			peer:     "ze",
			command:  zeCommand(zeShowBGPRIB),
			contains: []string{bmpLocRIBPrefix},
			timeout:  60 * time.Second,
		},
		{
			kind:     opWaitContains,
			peer:     peerPMACCT,
			command:  []string{cmdCat, pmacctMsgLogPath},
			contains: []string{pmacctMsgInitNeedle},
			timeout:  60 * time.Second,
		},
	}
	for index := range beforeReload {
		if err := runOperation(ctx, check.Network, check.Lab, &beforeReload[index]); err != nil {
			return checkerFailure(ctx, check.Lab, scenarioLocRIBPMACCT, index+1, err)
		}
	}

	if err := applyZeReload(ctx, check.Lab, zeMountedReloadConfig); err != nil {
		return fmt.Errorf("reload loc-rib true: %w", err)
	}

	wantBGPID := locRIBExpectedBGPID(check.Network)
	if err := waitBMPLocRIBDumpOrder(ctx, check.Lab, wantBGPID); err != nil {
		return err
	}

	afterDump := []operation{
		{
			kind:    opRequireContains,
			peer:    peerPMACCT,
			command: []string{cmdCat, pmacctMsgLogPath},
			contains: []string{
				pmacctPeerTypeLocRIB, pmacctPeerTypeLocRIBStr,
				pmacctLocRIBPeerAS, pmacctLocRIBBGPID, pmacctTableNameGlobal,
			},
		},
		{
			kind:    opRequireAbsent,
			peer:    peerPMACCT,
			command: []string{cmdCat, pmacctMsgLogPath},
			absent: []string{
				pmacctSessionPeerAS, pmacctSessionBGPID,
				pmacctUnknownPeerAS, pmacctUnknownBGPID,
			},
			proof: []string{pmacctLocRIBPeerAS, pmacctLocRIBBGPID},
		},
		// RFC 9069 Section 5.3: "The Peer Down notification MUST use reason code 6."
		{kind: opSignal, peer: "ze", argument: signalTERM},
		{
			kind:     opWaitContains,
			peer:     peerPMACCT,
			command:  []string{cmdCat, pmacctMsgLogPath},
			contains: []string{pmacctPeerDownReasonSix},
			timeout:  60 * time.Second,
		},
	}
	for index := range afterDump {
		if err := runOperation(ctx, check.Network, check.Lab, &afterDump[index]); err != nil {
			return checkerFailure(ctx, check.Lab, scenarioLocRIBPMACCT, len(beforeReload)+index+2, err)
		}
	}
	return nil
}

func locRIBExpectedBGPID(network interoplab.Network) string {
	if !network.IPv4.IsValid() {
		return zeLabAddress
	}
	octets := network.IPv4.Addr().As4()
	return netip.AddrFrom4([4]byte{octets[0], octets[1], octets[2], 2}).String()
}

func waitBMPLocRIBDumpOrder(ctx context.Context, lab interoplab.CheckerLab, wantBGPID string) error {
	var mismatch error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     90 * time.Second,
		Interval:    2 * time.Second,
		Description: "pmacct Loc-RIB Peer Up, dumped 10.44.0.0/24, and trailing IPv4/IPv6 End-of-RIB",
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, peerPMACCT, []string{cmdCat, pmacctMsgLogPath}, nil)
	}, func(output string) bool {
		mismatch = requireBMPLocRIBDumpOrder(output, wantBGPID)
		return mismatch == nil
	})
	if err != nil {
		if mismatch != nil {
			return fmt.Errorf("%w: %w", err, mismatch)
		}
	}
	return err
}

func requireBMPLocRIBDumpOrder(output, wantBGPID string) error {
	var peerUpSeq, routeSeq, eorV4Seq, eorV6Seq *uint64
	rows := 0
	for line := range strings.SplitSeq(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rows++
		var row bmpLocRIBPMACCTRRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return fmt.Errorf("pmacct row %d is not decoded JSON: %w", rows, err)
		}
		if err := rejectForbiddenLocRIBIdentity(&row, rows); err != nil {
			return err
		}
		if isMatchingLocRIBPeerUp(&row, wantBGPID) {
			if row.Sequence == nil {
				return fmt.Errorf("pmacct Loc-RIB Peer Up row %d has no seq", rows)
			}
			seq := *row.Sequence
			peerUpSeq = &seq
			continue
		}
		if !isLocRIBRouteMonitor(&row) {
			continue
		}
		if row.Sequence == nil {
			return fmt.Errorf("pmacct Loc-RIB route_monitor row %d has no seq", rows)
		}
		seq := *row.Sequence
		if row.LogType == bmpLocRIBLogUpdate && row.Prefix == bmpLocRIBPrefix {
			if routeSeq == nil {
				routeSeq = &seq
			}
			continue
		}
		if row.LogType != bmpLocRIBLogEndOfRIB {
			continue
		}
		if isAFISAFI(&row, bmpLocRIBAFIIPv4, bmpLocRIBSAFIUnicast) {
			if eorV4Seq == nil {
				eorV4Seq = &seq
			}
		}
		if isAFISAFI(&row, bmpLocRIBAFIIPv6, bmpLocRIBSAFIUnicast) {
			if eorV6Seq == nil {
				eorV6Seq = &seq
			}
		}
	}
	if peerUpSeq == nil {
		return errors.New("pmacct has no Loc-RIB Peer Up carrying configured global ASN, router-id, and table name global")
	}
	if routeSeq == nil {
		return errors.New("pmacct has no Loc-RIB Route Monitoring update for 10.44.0.0/24")
	}
	if eorV4Seq == nil {
		return errors.New("pmacct has no Loc-RIB IPv4 End-of-RIB")
	}
	if eorV6Seq == nil {
		return errors.New("pmacct has no Loc-RIB IPv6 End-of-RIB")
	}
	if *routeSeq <= *peerUpSeq {
		return fmt.Errorf("Loc-RIB route %s seq %d did not follow Peer Up seq %d", bmpLocRIBPrefix, *routeSeq, *peerUpSeq)
	}
	if *eorV4Seq <= *routeSeq {
		return fmt.Errorf("Loc-RIB IPv4 End-of-RIB seq %d preceded dumped route %s seq %d", *eorV4Seq, bmpLocRIBPrefix, *routeSeq)
	}
	if *eorV6Seq <= *routeSeq {
		return fmt.Errorf("Loc-RIB IPv6 End-of-RIB seq %d preceded dumped route %s seq %d", *eorV6Seq, bmpLocRIBPrefix, *routeSeq)
	}
	return nil
}

func rejectForbiddenLocRIBIdentity(row *bmpLocRIBPMACCTRRow, rowNum int) error {
	if row.PeerASN != nil {
		if *row.PeerASN == bmpLocRIBSessionASN {
			return fmt.Errorf("pmacct row %d carries session override ASN %d", rowNum, bmpLocRIBSessionASN)
		}
		if *row.PeerASN == 0 {
			return fmt.Errorf("pmacct row %d carries unknown peer ASN 0", rowNum)
		}
	}
	if row.BGPID == bmpLocRIBSessionBGPID {
		return fmt.Errorf("pmacct row %d carries session override BGP ID %s", rowNum, bmpLocRIBSessionBGPID)
	}
	if row.BGPID == bmpLocRIBUnknownBGPID {
		return fmt.Errorf("pmacct row %d carries unknown BGP ID %s", rowNum, bmpLocRIBUnknownBGPID)
	}
	return nil
}

const (
	pmacctBMPPeerUp       = "peer_up"
	pmacctBMPRouteMonitor = "route_monitor"
)

func isMatchingLocRIBPeerUp(row *bmpLocRIBPMACCTRRow, wantBGPID string) bool {
	if row.Message != pmacctBMPPeerUp {
		return false
	}
	if row.PeerType == nil {
		return false
	}
	if *row.PeerType != bmpLocRIBPeerType {
		return false
	}
	if row.PeerTypeStr != bmpLocRIBPeerTypeName {
		return false
	}
	if row.PeerASN == nil {
		return false
	}
	if *row.PeerASN != bmpLocRIBGlobalASN {
		return false
	}
	if row.BGPID != wantBGPID {
		return false
	}
	return row.TableName == bmpLocRIBTableGlobal
}

func isLocRIBRouteMonitor(row *bmpLocRIBPMACCTRRow) bool {
	if row.Message != pmacctBMPRouteMonitor {
		return false
	}
	if row.RIB != bmpLocRIBRIBType {
		return false
	}
	if row.IsLoc == nil {
		return false
	}
	return *row.IsLoc == 1
}

func isAFISAFI(row *bmpLocRIBPMACCTRRow, afi uint16, safi uint8) bool {
	if row.AFI == nil {
		return false
	}
	if *row.AFI != afi {
		return false
	}
	if row.SAFI == nil {
		return false
	}
	return *row.SAFI == safi
}
