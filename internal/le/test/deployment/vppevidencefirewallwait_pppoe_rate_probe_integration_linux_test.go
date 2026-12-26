//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- PPPoE subscriber and AC-14 rate-limit probes
// Overview: vppevidencefirewallwait_probe_integration_linux_test.go -- main probe entrypoint and flags
// Related: vppevidencefirewallwait_advanced.go -- Row 10 PPPoE AC-15 and R-7 runner
// Related: vppevidencelimitrate.go -- AC-14 limit-rate runner
package testdeployment

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // RFC 1994 CHAP-MD5 requires MD5
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const (
	pppoeEthDisc  uint16 = 0x8863
	pppoeEthSess  uint16 = 0x8864
	pppProtoIPv4  uint16 = 0x0021
	pppProtoLCP   uint16 = 0xc021
	pppProtoCHAP  uint16 = 0xc223
	pppProtoIPCP  uint16 = 0x8021
	pppoeCodePADI byte   = 0x09
	pppoeCodePADO byte   = 0x07
	pppoeCodePADR byte   = 0x19
	pppoeCodePADS byte   = 0x65
	pppoeCodePADT byte   = 0xa7

	pppoeTagService  uint16 = 0x0101
	pppoeTagHostUniq uint16 = 0x0103
	pppoeTagACCookie uint16 = 0x0104
)

type fwWaitPPPoESession struct {
	index        int
	mac          [6]byte
	hostUniq     [4]byte
	serverMAC    [6]byte
	cookie       []byte
	sid          uint16
	magic        [4]byte
	lcpSent      bool
	lcpAcked     bool
	lcpPeerAcked bool
	chapDone     bool
	ipcpSent     bool
	ipcpAcked    bool
	ipcpPeerAck  bool
	ipcpReqID    byte
	assignedIP   [4]byte
	pppUpNs      int64
	lastAction   time.Time
	seq          uint64
	sentDenied   uint64
	sentPermit   uint64
}

func openRawPacketSocket(ifName string, ethType uint16, promisc bool) (int, int, net.HardwareAddr, error) {
	iface, err := net.InterfaceByName(ifName)
	if err != nil {
		return -1, 0, nil, err
	}
	proto := htons16(ethType)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, int(proto))
	if err != nil {
		return -1, 0, nil, err
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: proto, Ifindex: iface.Index}); err != nil {
		_ = unix.Close(fd)
		return -1, 0, nil, err
	}
	if promisc {
		mreq := &unix.PacketMreq{Ifindex: int32(iface.Index), Type: unix.PACKET_MR_PROMISC}
		if err := unix.SetsockoptPacketMreq(fd, unix.SOL_PACKET, unix.PACKET_ADD_MEMBERSHIP, mreq); err != nil {
			_ = unix.Close(fd)
			return -1, 0, nil, err
		}
	}
	return fd, iface.Index, iface.HardwareAddr, nil
}

func sendRawEth(fd, ifIndex int, ethType uint16, dst, src [6]byte, payload []byte) error {
	frame := make([]byte, 14+len(payload))
	copy(frame[0:6], dst[:])
	copy(frame[6:12], src[:])
	binary.BigEndian.PutUint16(frame[12:14], ethType)
	copy(frame[14:], payload)
	var hw [8]byte
	copy(hw[:6], dst[:])
	return unix.Sendto(fd, frame, 0, &unix.SockaddrLinklayer{
		Protocol: htons16(ethType),
		Ifindex:  ifIndex,
		Halen:    6,
		Addr:     hw,
	})
}

func runFWWaitPPPoEClient(t *testing.T) {
	t.Helper()
	if *vppFWWaitIfName == "" {
		t.Fatal("missing -vpp-fwwait-if")
	}
	dstIP := net.ParseIP(*vppFWWaitDst).To4()
	if dstIP == nil {
		t.Fatalf("invalid -vpp-fwwait-dst %q", *vppFWWaitDst)
	}
	var dst4 [4]byte
	copy(dst4[:], dstIP)

	count := *vppFWWaitSessions
	if count < 1 || count > 200 {
		t.Fatalf("invalid -vpp-fwwait-sessions %d (want 1..200)", count)
	}

	discFD, ifIndex, _, err := openRawPacketSocket(*vppFWWaitIfName, pppoeEthDisc, true)
	if err != nil {
		t.Fatalf("open discovery socket on %s: %v", *vppFWWaitIfName, err)
	}
	defer func() { _ = unix.Close(discFD) }()

	sessFD, _, _, err := openRawPacketSocket(*vppFWWaitIfName, pppoeEthSess, true)
	if err != nil {
		t.Fatalf("open session socket on %s: %v", *vppFWWaitIfName, err)
	}
	defer func() { _ = unix.Close(sessFD) }()

	sessions := make([]*fwWaitPPPoESession, count)
	byMAC := make(map[[6]byte]*fwWaitPPPoESession, count)
	for i := range count {
		s := &fwWaitPPPoESession{
			index:     i,
			mac:       [6]byte{0x02, 0xfe, 0x61, 0x00, byte((i + 1) >> 8), byte(i + 1)},
			hostUniq:  [4]byte{0x5a, 0x45, byte((i + 1) >> 8), byte(i + 1)},
			magic:     [4]byte{0x13, 0x37, byte((i + 1) >> 8), byte(i + 1)},
			ipcpReqID: 1,
		}
		sessions[i] = s
		byMAC[s.mac] = s
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	runDur := *vppFWWaitDuration
	if runDur <= 0 {
		runDur = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, runDur)
	defer cancel()

	// Send initial PADIs for all sessions.
	broadcast := [6]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	sendPADI := func(s *fwWaitPPPoESession) {
		padi := buildPPPoEDiscovery(pppoeCodePADI, 0, s.hostUniq[:], nil)
		_ = sendRawEth(discFD, ifIndex, pppoeEthDisc, broadcast, s.mac, padi)
		s.lastAction = time.Now()
	}
	for _, s := range sessions {
		sendPADI(s)
	}

	sendInterval := time.Millisecond
	if count > 10 {
		sendInterval = 5 * time.Millisecond
	}
	sendTicker := time.NewTicker(sendInterval)
	defer sendTicker.Stop()
	retryTicker := time.NewTicker(400 * time.Millisecond)
	defer retryTicker.Stop()

	var frameBuf [2048]byte
	for {
		select {
		case <-ctx.Done():
			// Send PADT for every opened session before reporting.
			for _, s := range sessions {
				if s.sid != 0 {
					padt := []byte{0x11, pppoeCodePADT, byte(s.sid >> 8), byte(s.sid), 0, 0}
					_ = sendRawEth(discFD, ifIndex, pppoeEthDisc, s.serverMAC, s.mac, padt)
				}
			}
			emitPPPoEReport(sessions)
			return
		case <-retryTicker.C:
			now := time.Now()
			for _, s := range sessions {
				if s.pppUpNs != 0 {
					continue
				}
				if now.Sub(s.lastAction) < 700*time.Millisecond {
					continue
				}
				if s.sid == 0 && len(s.cookie) == 0 {
					sendPADI(s)
				} else if s.sid == 0 && len(s.cookie) > 0 {
					padr := buildPPPoEDiscovery(pppoeCodePADR, 0, s.hostUniq[:], s.cookie)
					_ = sendRawEth(discFD, ifIndex, pppoeEthDisc, s.serverMAC, s.mac, padr)
					s.lastAction = now
				} else if !s.lcpAcked {
					sendLCPConfReq(sessFD, ifIndex, s)
					s.lastAction = now
				} else if s.chapDone && !s.ipcpAcked {
					sendIPCPConfReq(sessFD, ifIndex, s)
					s.lastAction = now
				}
			}
		case <-sendTicker.C:
			for _, s := range sessions {
				if s.pppUpNs == 0 {
					continue
				}
				s.seq++
				deniedPkt := buildIPv4UDPPacket(s.assignedIP, dst4, uint16(45000+s.index), uint16(*vppFWWaitDeniedPort), s.seq, "DENY")
				if err := sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoIPv4, deniedPkt); err == nil {
					s.sentDenied++
				}
				permitPkt := buildIPv4UDPPacket(s.assignedIP, dst4, uint16(46000+s.index), uint16(*vppFWWaitPermitPort), s.seq, "PERM")
				if err := sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoIPv4, permitPkt); err == nil {
					s.sentPermit++
				}
			}
		default:
			pollFds := []unix.PollFd{
				{Fd: int32(discFD), Events: unix.POLLIN},
				{Fd: int32(sessFD), Events: unix.POLLIN},
			}
			nReady, pollErr := unix.Poll(pollFds, 1)
			if pollErr != nil || nReady <= 0 {
				continue
			}
			if pollFds[0].Revents&unix.POLLIN != 0 {
				for range 64 {
					n, _, readErr := unix.Recvfrom(discFD, frameBuf[:], 0)
					if readErr != nil || n < 20 {
						break
					}
					handlePPPoEDiscoveryFrame(discFD, sessFD, ifIndex, frameBuf[:n], byMAC)
				}
			}
			if pollFds[1].Revents&unix.POLLIN != 0 {
				for range 256 {
					n, _, readErr := unix.Recvfrom(sessFD, frameBuf[:], 0)
					if readErr != nil || n < 22 {
						break
					}
					handlePPPoESessionFrame(sessFD, ifIndex, frameBuf[:n], byMAC, *vppFWWaitPPPoEUser, *vppFWWaitPPPoEPass)
				}
			}
		}
	}
}

func emitPPPoEReport(sessions []*fwWaitPPPoESession) {
	rep := fwWaitPPPoEReport{
		Requested: len(sessions),
		Sessions:  make([]fwWaitPPPoESessionReport, 0, len(sessions)),
	}
	for _, s := range sessions {
		if s.pppUpNs != 0 {
			rep.Opened++
		}
		ipStr := ""
		if s.assignedIP != [4]byte{} {
			ipStr = net.IP(s.assignedIP[:]).String()
		}
		rep.Sessions = append(rep.Sessions, fwWaitPPPoESessionReport{
			Index:         s.index,
			MAC:           net.HardwareAddr(s.mac[:]).String(),
			SID:           s.sid,
			IP:            ipStr,
			PPPUpUnixNs:   s.pppUpNs,
			SentDenied:    s.sentDenied,
			SentPermitted: s.sentPermit,
		})
	}
	data, _ := json.Marshal(rep)
	writeFWWaitLine(fwWaitPPPoEResultPre + string(data))
}

func buildPPPoEDiscovery(code byte, sid uint16, hostUniq, cookie []byte) []byte {
	var tags []byte
	// Service-Name = "internet"
	svc := "internet"
	tags = append(tags, byte(pppoeTagService>>8), byte(pppoeTagService), 0, byte(len(svc)))
	tags = append(tags, svc...)
	if len(hostUniq) > 0 {
		tags = append(tags, byte(pppoeTagHostUniq>>8), byte(pppoeTagHostUniq), 0, byte(len(hostUniq)))
		tags = append(tags, hostUniq...)
	}
	if len(cookie) > 0 {
		tags = append(tags, byte(pppoeTagACCookie>>8), byte(pppoeTagACCookie), byte(len(cookie)>>8), byte(len(cookie)))
		tags = append(tags, cookie...)
	}
	pkt := make([]byte, 6+len(tags))
	pkt[0] = 0x11
	pkt[1] = code
	binary.BigEndian.PutUint16(pkt[2:4], sid)
	binary.BigEndian.PutUint16(pkt[4:6], uint16(len(tags)))
	copy(pkt[6:], tags)
	return pkt
}

func parsePPPoETags(raw []byte) map[uint16][]byte {
	out := make(map[uint16][]byte, 4)
	for len(raw) >= 4 {
		tagType := binary.BigEndian.Uint16(raw[0:2])
		tagLen := int(binary.BigEndian.Uint16(raw[2:4]))
		if 4+tagLen > len(raw) {
			break
		}
		cp := make([]byte, tagLen)
		copy(cp, raw[4:4+tagLen])
		out[tagType] = cp
		raw = raw[4+tagLen:]
	}
	return out
}

func handlePPPoEDiscoveryFrame(discFD, sessFD, ifIndex int, frame []byte, byMAC map[[6]byte]*fwWaitPPPoESession) {
	if binary.BigEndian.Uint16(frame[12:14]) != pppoeEthDisc {
		return
	}
	var dstMAC, srcMAC [6]byte
	copy(dstMAC[:], frame[0:6])
	copy(srcMAC[:], frame[6:12])
	s, ok := byMAC[dstMAC]
	if !ok {
		return
	}
	pkt := frame[14:]
	if len(pkt) < 6 || pkt[0] != 0x11 {
		return
	}
	code := pkt[1]
	sid := binary.BigEndian.Uint16(pkt[2:4])
	length := int(binary.BigEndian.Uint16(pkt[4:6]))
	if 6+length > len(pkt) {
		return
	}
	tags := parsePPPoETags(pkt[6 : 6+length])
	if hu, has := tags[pppoeTagHostUniq]; has && !bytes.Equal(hu, s.hostUniq[:]) {
		return
	}
	switch code {
	case pppoeCodePADO:
		if s.sid != 0 || len(s.cookie) > 0 {
			return
		}
		s.serverMAC = srcMAC
		s.cookie = tags[pppoeTagACCookie]
		padr := buildPPPoEDiscovery(pppoeCodePADR, 0, s.hostUniq[:], s.cookie)
		_ = sendRawEth(discFD, ifIndex, pppoeEthDisc, s.serverMAC, s.mac, padr)
		s.lastAction = time.Now()
	case pppoeCodePADS:
		if s.sid != 0 || sid == 0 {
			return
		}
		s.sid = sid
		s.serverMAC = srcMAC
		sendLCPConfReq(sessFD, ifIndex, s)
		s.lcpSent = true
		s.lastAction = time.Now()
	}
}

func sendPPPoESessionFrame(sessFD, ifIndex int, s *fwWaitPPPoESession, proto uint16, payload []byte) error {
	pppLen := 2 + len(payload)
	buf := make([]byte, 6+pppLen)
	buf[0] = 0x11
	buf[1] = 0x00
	binary.BigEndian.PutUint16(buf[2:4], s.sid)
	binary.BigEndian.PutUint16(buf[4:6], uint16(pppLen))
	binary.BigEndian.PutUint16(buf[6:8], proto)
	copy(buf[8:], payload)
	return sendRawEth(sessFD, ifIndex, pppoeEthSess, s.serverMAC, s.mac, buf)
}

func sendLCPConfReq(sessFD, ifIndex int, s *fwWaitPPPoESession) {
	// Code=1 (Conf-Req), ID=1, Len=14: MRU=1492, Magic-Number
	body := []byte{
		1, 1, 0, 14,
		1, 4, 0x05, 0xd4,
		5, 6, s.magic[0], s.magic[1], s.magic[2], s.magic[3],
	}
	_ = sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoLCP, body)
}

func sendIPCPConfReq(sessFD, ifIndex int, s *fwWaitPPPoESession) {
	// Code=1 (Conf-Req), ID=s.ipcpReqID, Len=10: IP-Address option (type=3, len=6)
	body := []byte{
		1, s.ipcpReqID, 0, 10,
		3, 6, s.assignedIP[0], s.assignedIP[1], s.assignedIP[2], s.assignedIP[3],
	}
	_ = sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoIPCP, body)
}

func handlePPPoESessionFrame(sessFD, ifIndex int, frame []byte, byMAC map[[6]byte]*fwWaitPPPoESession, user, pass string) {
	if binary.BigEndian.Uint16(frame[12:14]) != pppoeEthSess {
		return
	}
	var dstMAC [6]byte
	copy(dstMAC[:], frame[0:6])
	s, ok := byMAC[dstMAC]
	if !ok {
		return
	}
	pkt := frame[14:]
	if len(pkt) < 8 || pkt[0] != 0x11 || pkt[1] != 0x00 {
		return
	}
	sid := binary.BigEndian.Uint16(pkt[2:4])
	if s.sid == 0 || sid != s.sid {
		return
	}
	length := int(binary.BigEndian.Uint16(pkt[4:6]))
	if 6+length > len(pkt) || length < 6 {
		return
	}
	proto := binary.BigEndian.Uint16(pkt[6:8])
	body := pkt[8 : 6+length]
	code := body[0]
	id := body[1]
	cpLen := int(binary.BigEndian.Uint16(body[2:4]))
	if cpLen > len(body) || cpLen < 4 {
		return
	}
	data := body[4:cpLen]

	switch proto {
	case pppProtoLCP:
		switch code {
		case 1: // Configure-Request -> Ack
			ack := make([]byte, cpLen)
			copy(ack, body[:cpLen])
			ack[0] = 2
			_ = sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoLCP, ack)
			s.lcpPeerAcked = true
			if !s.lcpSent {
				sendLCPConfReq(sessFD, ifIndex, s)
				s.lcpSent = true
			}
			s.lastAction = time.Now()
		case 2: // Configure-Ack
			s.lcpAcked = true
			s.lastAction = time.Now()
		case 9: // Echo-Request -> Echo-Reply
			rep := make([]byte, cpLen)
			copy(rep, body[:cpLen])
			rep[0] = 10
			if len(rep) >= 8 {
				copy(rep[4:8], s.magic[:])
			}
			_ = sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoLCP, rep)
		}
	case pppProtoCHAP:
		switch code {
		case 1: // Challenge -> Response
			if len(data) < 1 {
				return
			}
			valLen := int(data[0])
			if 1+valLen > len(data) {
				return
			}
			challenge := data[1 : 1+valLen]
			h := md5.New() //nolint:gosec // RFC 1994 CHAP-MD5
			_, _ = h.Write([]byte{id})
			_, _ = h.Write([]byte(pass))
			_, _ = h.Write(challenge)
			digest := h.Sum(nil)
			respLen := 4 + 1 + len(digest) + len(user)
			resp := make([]byte, respLen)
			resp[0] = 2
			resp[1] = id
			binary.BigEndian.PutUint16(resp[2:4], uint16(respLen))
			resp[4] = byte(len(digest))
			copy(resp[5:5+len(digest)], digest)
			copy(resp[5+len(digest):], user)
			_ = sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoCHAP, resp)
			s.lastAction = time.Now()
		case 3: // Success
			s.chapDone = true
			if !s.ipcpSent {
				sendIPCPConfReq(sessFD, ifIndex, s)
				s.ipcpSent = true
			}
			s.lastAction = time.Now()
		}
	case pppProtoIPCP:
		switch code {
		case 1: // Configure-Request -> Ack
			ack := make([]byte, cpLen)
			copy(ack, body[:cpLen])
			ack[0] = 2
			_ = sendPPPoESessionFrame(sessFD, ifIndex, s, pppProtoIPCP, ack)
			s.ipcpPeerAck = true
			if !s.ipcpSent {
				sendIPCPConfReq(sessFD, ifIndex, s)
				s.ipcpSent = true
			}
			markPPPoEUpIfReady(s)
		case 3: // Configure-Nak -> adopt offered IP
			for off := 0; off+2 <= len(data); {
				optType := data[off]
				optLen := int(data[off+1])
				if optLen < 2 || off+optLen > len(data) {
					break
				}
				if optType == 3 && optLen == 6 {
					copy(s.assignedIP[:], data[off+2:off+6])
				}
				off += optLen
			}
			s.ipcpReqID++
			sendIPCPConfReq(sessFD, ifIndex, s)
			s.lastAction = time.Now()
		case 2: // Configure-Ack
			s.ipcpAcked = true
			markPPPoEUpIfReady(s)
		}
	}
}

func markPPPoEUpIfReady(s *fwWaitPPPoESession) {
	if s.pppUpNs != 0 {
		return
	}
	if s.ipcpAcked && s.ipcpPeerAck && s.assignedIP != [4]byte{} {
		s.pppUpNs = time.Now().UnixNano()
	}
}

// --- IPv4 / UDP / Fragment / VLAN-0 packet builders & AC-14 rate probes ---

func ipv4HeaderChecksum(hdr []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(hdr); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(hdr[i : i+2]))
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func buildIPv4UDPPacket(src, dst [4]byte, srcPort, dstPort uint16, seq uint64, tag string) []byte {
	const payloadLen = 32
	udpLen := 8 + payloadLen
	ipLen := 20 + udpLen
	pkt := make([]byte, ipLen)
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], uint16(ipLen))
	binary.BigEndian.PutUint16(pkt[4:6], uint16(seq))
	pkt[8] = 64
	pkt[9] = 17 // UDP
	copy(pkt[12:16], src[:])
	copy(pkt[16:20], dst[:])
	binary.BigEndian.PutUint16(pkt[10:12], ipv4HeaderChecksum(pkt[:20]))

	binary.BigEndian.PutUint16(pkt[20:22], srcPort)
	binary.BigEndian.PutUint16(pkt[22:24], dstPort)
	binary.BigEndian.PutUint16(pkt[24:26], uint16(udpLen))
	copy(pkt[28:32], tag)
	binary.BigEndian.PutUint64(pkt[32:40], seq)
	return pkt
}

func buildIPv4SizedUDPPacket(src, dst [4]byte, srcPort, dstPort uint16, ipTotalLen int, seq uint64) []byte {
	if ipTotalLen < 40 {
		ipTotalLen = 40
	}
	udpLen := ipTotalLen - 20
	pkt := make([]byte, ipTotalLen)
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], uint16(ipTotalLen))
	binary.BigEndian.PutUint16(pkt[4:6], uint16(seq))
	pkt[8] = 64
	pkt[9] = 17 // UDP
	copy(pkt[12:16], src[:])
	copy(pkt[16:20], dst[:])
	binary.BigEndian.PutUint16(pkt[10:12], ipv4HeaderChecksum(pkt[:20]))

	binary.BigEndian.PutUint16(pkt[20:22], srcPort)
	binary.BigEndian.PutUint16(pkt[22:24], dstPort)
	binary.BigEndian.PutUint16(pkt[24:26], uint16(udpLen))
	binary.BigEndian.PutUint64(pkt[28:36], seq)
	return pkt
}

// buildIPv4LaterFragment builds a non-first IPv4 UDP fragment (fragOffset=10 ->
// byte offset 80, MF=0, carrying no UDP header) of total IPv4 length ipTotalLen.
func buildIPv4LaterFragment(src, dst [4]byte, ipTotalLen int, seq uint64) []byte {
	if ipTotalLen < 40 {
		ipTotalLen = 40
	}
	pkt := make([]byte, ipTotalLen)
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], uint16(ipTotalLen))
	binary.BigEndian.PutUint16(pkt[4:6], uint16(seq))
	// Flags=0, Fragment Offset=10 (80 bytes) -> later fragment.
	binary.BigEndian.PutUint16(pkt[6:8], 10)
	pkt[8] = 64
	pkt[9] = 17 // UDP
	copy(pkt[12:16], src[:])
	copy(pkt[16:20], dst[:])
	binary.BigEndian.PutUint16(pkt[10:12], ipv4HeaderChecksum(pkt[:20]))
	binary.BigEndian.PutUint64(pkt[20:28], seq)
	return pkt
}

func buildEthFrame(dst, src [6]byte, vlan0 bool, ipPkt []byte) []byte {
	if !vlan0 {
		frame := make([]byte, 14+len(ipPkt))
		copy(frame[0:6], dst[:])
		copy(frame[6:12], src[:])
		binary.BigEndian.PutUint16(frame[12:14], 0x0800)
		copy(frame[14:], ipPkt)
		return frame
	}
	frame := make([]byte, 18+len(ipPkt))
	copy(frame[0:6], dst[:])
	copy(frame[6:12], src[:])
	binary.BigEndian.PutUint16(frame[12:14], 0x8100) // 802.1Q TPID
	binary.BigEndian.PutUint16(frame[14:16], 0x0000) // VLAN ID 0 (priority-tagged)
	binary.BigEndian.PutUint16(frame[16:18], 0x0800)
	copy(frame[18:], ipPkt)
	return frame
}

func runFWWaitRateSender(t *testing.T) {
	t.Helper()
	if *vppFWWaitIfName == "" {
		t.Fatal("missing -vpp-fwwait-if")
	}
	dstMAC, err := net.ParseMAC(*vppFWWaitDstMAC)
	if err != nil || len(dstMAC) != 6 {
		t.Fatalf("invalid -vpp-fwwait-dst-mac %q", *vppFWWaitDstMAC)
	}
	srcIP := net.ParseIP(*vppFWWaitLocal).To4()
	dstIP := net.ParseIP(*vppFWWaitDst).To4()
	if srcIP == nil || dstIP == nil {
		t.Fatalf("invalid local %q or dst %q", *vppFWWaitLocal, *vppFWWaitDst)
	}
	var src4, dst4, extraSrc4 [4]byte
	copy(src4[:], srcIP)
	copy(dst4[:], dstIP)
	if *vppFWWaitExtraSrc != "" {
		if ip := net.ParseIP(*vppFWWaitExtraSrc).To4(); ip != nil {
			copy(extraSrc4[:], ip)
		}
	}

	fd, ifIndex, ifaceMAC, err := openRawPacketSocket(*vppFWWaitIfName, unix.ETH_P_ALL, false)
	if err != nil {
		t.Fatalf("open AF_PACKET sender on %s: %v", *vppFWWaitIfName, err)
	}
	defer func() { _ = unix.Close(fd) }()

	var dstMAC6, srcMAC6 [6]byte
	copy(dstMAC6[:], dstMAC)
	copy(srcMAC6[:], ifaceMAC)
	var hw [8]byte
	copy(hw[:6], dstMAC6[:])
	sa := &unix.SockaddrLinklayer{
		Protocol: htons16(unix.ETH_P_ALL),
		Ifindex:  ifIndex,
		Halen:    6,
		Addr:     hw,
	}

	dur := *vppFWWaitDuration
	if dur <= 0 {
		dur = 6 * time.Second
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, dur)
	defer cancel()

	const pktIPBytes = 1000
	sendPaced := func(rateBPS uint64, build func(seq uint64) []byte) {
		if rateBPS == 0 {
			return
		}
		start := time.Now()
		var sentBytes uint64
		var seq uint64
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			elapsed := time.Since(start)
			targetBytes := uint64(elapsed.Seconds() * float64(rateBPS))
			if sentBytes > targetBytes {
				time.Sleep(time.Millisecond)
				continue
			}
			// Send up to a small burst (4 packets) per catch-up step.
			for range 4 {
				if sentBytes > targetBytes {
					break
				}
				seq++
				frame := build(seq)
				_ = unix.Sendto(fd, frame, 0, sa)
				sentBytes += pktIPBytes
			}
		}
	}

	switch *vppFWWaitRateKind {
	case rateKindFlood:
		var wg sync.WaitGroup
		wg.Go(func() {
			sendPaced(*vppFWWaitRateBPS, func(seq uint64) []byte {
				ipPkt := buildIPv4SizedUDPPacket(extraSrc4, dst4, 42001, uint16(*vppFWWaitDeniedPort), pktIPBytes, seq)
				return buildEthFrame(dstMAC6, srcMAC6, false, ipPkt)
			})
		})
		wg.Go(func() {
			sendPaced(*vppFWWaitPermitBPS, func(seq uint64) []byte {
				ipPkt := buildIPv4SizedUDPPacket(src4, dst4, 42002, uint16(*vppFWWaitPermitPort), pktIPBytes, seq)
				return buildEthFrame(dstMAC6, srcMAC6, false, ipPkt)
			})
		})
		wg.Wait()
	case rateKindFragments:
		sendPaced(*vppFWWaitRateBPS, func(seq uint64) []byte {
			ipPkt := buildIPv4LaterFragment(src4, dst4, pktIPBytes, seq)
			return buildEthFrame(dstMAC6, srcMAC6, false, ipPkt)
		})
	case rateKindVLAN0:
		sendPaced(*vppFWWaitRateBPS, func(seq uint64) []byte {
			ipPkt := buildIPv4SizedUDPPacket(src4, dst4, 42004, uint16(*vppFWWaitPermitPort), pktIPBytes, seq)
			return buildEthFrame(dstMAC6, srcMAC6, true, ipPkt)
		})
	case rateKindClassifyMs:
		sendPaced(*vppFWWaitRateBPS, func(seq uint64) []byte {
			ipPkt := buildIPv4SizedUDPPacket(src4, dst4, 42005, uint16(*vppFWWaitMissPort), pktIPBytes, seq)
			return buildEthFrame(dstMAC6, srcMAC6, false, ipPkt)
		})
	default:
		t.Fatalf("unknown -vpp-fwwait-rate-kind %q", *vppFWWaitRateKind)
	}
}

func runFWWaitRateReceiver(t *testing.T) {
	t.Helper()
	if *vppFWWaitIfName == "" {
		t.Fatal("missing -vpp-fwwait-if")
	}
	fd, _, _, err := openRawPacketSocket(*vppFWWaitIfName, unix.ETH_P_ALL, false)
	if err != nil {
		t.Fatalf("open AF_PACKET receiver on %s: %v", *vppFWWaitIfName, err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.SetsockoptInt(fd, unix.SOL_PACKET, unix.PACKET_AUXDATA, 1); err != nil {
		t.Fatalf("enable PACKET_AUXDATA on %s: %v", *vppFWWaitIfName, err)
	}

	warmup := *vppFWWaitWarmup
	measure := *vppFWWaitMeasure
	if measure <= 0 {
		measure = 4 * time.Second
	}

	writeFWWaitLine(fwWaitRateRecvReady)
	start := time.Now()
	measureStart := start.Add(warmup)
	deadline := measureStart.Add(measure)

	var stats fwWaitRateStats
	var buf [4096]byte
	var oob [256]byte
	deniedPort := uint16(*vppFWWaitDeniedPort)
	permitPort := uint16(*vppFWWaitPermitPort)
	missPort := uint16(*vppFWWaitMissPort)

	for {
		now := time.Now()
		if !now.Before(deadline) {
			break
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if _, err := unix.Poll(poll, 20); err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			t.Fatalf("poll %s: %v", *vppFWWaitIfName, err)
		}
		for range 128 {
			n, oobn, _, from, err := unix.Recvmsg(fd, buf[:], oob[:], 0)
			if errors.Is(err, unix.EAGAIN) {
				break
			}
			if err != nil {
				t.Fatalf("recvmsg %s: %v", *vppFWWaitIfName, err)
			}
			link, ok := from.(*unix.SockaddrLinklayer)
			if !ok || link.Pkttype == unix.PACKET_OUTGOING {
				continue
			}
			rxTime := time.Now()
			if rxTime.Before(measureStart) || !rxTime.Before(deadline) {
				continue
			}
			frame := buf[:n]
			if tpid, tci, hasVLAN := parsePacketAuxVLAN(oob[:oobn]); hasVLAN {
				frame = reconstructAuxVLANFrame(frame, tpid, tci)
			}
			ipOff, ethType := 14, uint16(0)
			if len(frame) < 14 {
				continue
			}
			ethType = binary.BigEndian.Uint16(frame[12:14])
			if ethType == 0x8100 {
				if len(frame) < 18 {
					continue
				}
				ipOff = 18
				ethType = binary.BigEndian.Uint16(frame[16:18])
			}
			if ethType != 0x0800 || len(frame) < ipOff+20 {
				continue
			}
			ip := frame[ipOff:]
			if ip[0]>>4 != 4 || ip[9] != 17 {
				continue
			}
			ipTotal := uint64(binary.BigEndian.Uint16(ip[2:4]))
			fragField := binary.BigEndian.Uint16(ip[6:8])
			fragOff := fragField & 0x1fff
			if fragOff > 0 {
				stats.FragmentPackets++
				stats.FragmentBytes += ipTotal
				continue
			}
			ihl := int(ip[0]&0x0f) * 4
			if len(ip) < ihl+8 {
				continue
			}
			dstPort := binary.BigEndian.Uint16(ip[ihl+2 : ihl+4])
			switch dstPort {
			case deniedPort:
				stats.DeniedPackets++
				stats.DeniedBytes += ipTotal
			case permitPort:
				stats.LimitedPackets++
				stats.LimitedBytes += ipTotal
			case missPort:
				stats.MissPackets++
				stats.MissBytes += ipTotal
			}
		}
	}

	secs := measure.Seconds()
	stats.MeasureMs = measure.Milliseconds()
	stats.LimitedBPS = float64(stats.LimitedBytes) / secs
	stats.FragmentBPS = float64(stats.FragmentBytes) / secs
	stats.MissBPS = float64(stats.MissBytes) / secs
	data, _ := json.Marshal(stats)
	writeFWWaitLine(fwWaitRateStatsPref + string(data))
}
