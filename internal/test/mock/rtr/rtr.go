// Design: docs/architecture/testing/ci-format.md -- mock RTR cache server for RPKI testing

package rtr

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/stringsx"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/commandflag"
)

const (
	rtrMockPDUSerialQuery = 1
	rtrMockPDUResetQuery  = 2
	rtrMockPDUCacheResp   = 3
	rtrMockPDUIPv4Prefix  = 4
	rtrMockPDUIPv6Prefix  = 6
	rtrMockPDUEndOfData   = 7
	rtrMockPDUASPA        = 11

	rtrMockVersion2  = 2
	rtrMockHeaderLen = 8
)

type vrpFlag struct {
	prefix    net.IPNet
	maxLength uint8
	asn       uint32
}

type vrpList []vrpFlag

func (v *vrpList) String() string { return textbuf.IntStr(int64(len(*v)), " VRPs") }

func (v *vrpList) Set(s string) error {
	parts := strings.SplitN(s, ",", 3)
	if len(parts) != 3 {
		return fmt.Errorf("expected prefix,maxlen,asn got %q", s)
	}

	_, ipnet, err := net.ParseCIDR(parts[0])
	if err != nil {
		return fmt.Errorf("invalid prefix %q: %w", parts[0], err)
	}

	maxLen, err := strconv.ParseUint(parts[1], 10, 8)
	if err != nil {
		return fmt.Errorf("invalid maxlen %q: %w", parts[1], err)
	}

	asn, err := strconv.ParseUint(parts[2], 10, 32)
	if err != nil {
		return fmt.Errorf("invalid ASN %q: %w", parts[2], err)
	}

	*v = append(*v, vrpFlag{
		prefix:    *ipnet,
		maxLength: uint8(maxLen), //nolint:gosec // range checked by ParseUint
		asn:       uint32(asn),   //nolint:gosec // range checked by ParseUint
	})
	return nil
}

type aspaFlag struct {
	customerAS uint32
	providers  []uint32
}

type aspaList []aspaFlag

func (a *aspaList) String() string { return textbuf.IntStr(int64(len(*a)), " ASPAs") }

func (a *aspaList) Set(s string) error {
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return fmt.Errorf("expected customer:provider1,provider2,... got %q", s)
	}

	customer, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return fmt.Errorf("invalid customer AS %q: %w", parts[0], err)
	}

	provStrs, count := stringsx.SplitCount(parts[1], ",")
	providers := make([]uint32, 0, count)
	for _, ps := range provStrs {
		p, err := strconv.ParseUint(strings.TrimSpace(ps), 10, 32)
		if err != nil {
			return fmt.Errorf("invalid provider AS %q: %w", ps, err)
		}
		providers = append(providers, uint32(p)) //nolint:gosec // range checked
	}

	*a = append(*a, aspaFlag{
		customerAS: uint32(customer), //nolint:gosec // range checked
		providers:  providers,
	})
	return nil
}

// Run serves the cache until the process ends. A lone "help" word prints the flags and returns 0;
// any other word that is not a flag is refused.
func Run(args []string) int {
	var (
		port  int
		vrps  vrpList
		aspas aspaList
	)

	fs := flag.NewFlagSet("le mock rtr", flag.ContinueOnError)
	// Ze keys a cache-server entry by its address, so two mock caches in one test differ by
	// address (127.0.0.1 and 127.0.0.2), never by port alone.
	addressFlag := fs.String("address", "127.0.0.1", "IP address to listen on")
	fs.IntVar(&port, "port", 0, "TCP listen port (0 = auto)")
	fs.Var(&vrps, "vrp", "VRP entry: prefix,maxlen,asn (repeatable)")
	fs.Var(&aspas, "aspa", "ASPA record: customer:provider1,provider2,... (repeatable)")
	serialFlag := fs.Uint("serial", 1, "initial serial number")
	vrpFile := fs.String("vrp-file", "", "complete snapshot file: nonzero serial line, then prefix,maxlen,asn lines (64 KiB maximum)")
	// The observer releases this barrier only after it sees the initial
	// NotFound route. Host scheduling cannot move the first sync ahead of it.
	syncRelease := fs.String("sync-release", "", "wait for this file before answering a query")
	refresh := fs.Uint("refresh", 3600, "Refresh Interval in seconds, sent in End of Data")
	retry := fs.Uint("retry", 600, "Retry Interval in seconds, sent in End of Data")
	// An outage is driven by files the test observer writes, never by a count or a clock, so the
	// observer decides when the cache goes down from the state it has already seen: the listener
	// closes once the start file exists, and listens again once the release file exists.
	outageStart := fs.String("outage-start", "", "close the listener once this file exists")
	outageRelease := fs.String("outage-release", "", "listen again once this file exists")
	connLog := fs.String("conn-log", "", "optional file path to append one line per accepted client connection")

	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: le mock rtr [flags]\n\n"+ //nolint:errcheck // help text: a failed terminal write has no one to report to
			"Mock RTR cache server for RPKI testing. In fixed mode every query is\n"+
			"answered with the whole set: Cache Response, the --vrp and --aspa records, and\n"+
			"End of Data carrying --serial, --refresh and --retry.\n"+
			"With --vrp-file, changed serials receive Cache Reset before a full replacement.\n\n"+
			"An outage (--outage-start START --outage-release RELEASE) closes the listener\n"+
			"once START exists, so the router's next connection is refused, and listens again\n"+
			"on the same address and port once RELEASE exists. Each file is waited for at\n"+
			"most 30 seconds.\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := commandflag.Parse(fs, args); err != nil {
		return err.ExitCode()
	}
	if fs.NArg() == 1 && fs.Arg(0) == "help" {
		fs.SetOutput(os.Stdout)
		fs.Usage()
		return 0
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "error: le mock rtr takes only flags, got", strings.Join(fs.Args(), " ")+": run le mock rtr help")
		return 1
	}
	address, err := netip.ParseAddr(*addressFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: --address", *addressFlag, "is not an IP address:", err)
		return 1
	}
	if *outageStart != "" && *outageRelease == "" {
		fmt.Fprintln(os.Stderr, "error: --outage-start needs --outage-release, the file that ends the outage")
		return 1
	}
	if *outageRelease != "" && *outageStart == "" {
		fmt.Fprintln(os.Stderr, "error: --outage-release needs --outage-start, the file that begins the outage")
		return 1
	}
	if *vrpFile != "" {
		if len(vrps) != 0 {
			fmt.Fprintln(os.Stderr, "error: --vrp-file cannot be combined with --vrp")
			return 1
		}
		if len(aspas) != 0 {
			fmt.Fprintln(os.Stderr, "error: --vrp-file cannot be combined with --aspa")
			return 1
		}
		if _, _, err := rtrMockReadVRPs(*vrpFile); err != nil {
			fmt.Fprintln(os.Stderr, "error: --vrp-file:", err)
			return 1
		}
	}
	cache := &rtrMockCache{
		vrps:        vrps,
		aspas:       aspas,
		serial:      uint32(*serialFlag), //nolint:gosec // serial number fits uint32
		refresh:     uint32(*refresh),    //nolint:gosec // an interval in seconds fits uint32
		retry:       uint32(*retry),      //nolint:gosec // an interval in seconds fits uint32
		syncRelease: *syncRelease,
		vrpFile:     *vrpFile,
		connLog:     *connLog,
	}

	ln, err := rtrMockListen(netip.AddrPortFrom(address, uint16(port))) //nolint:gosec // a port flag outside 0-65535 fails to bind
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: listen:", err)
		return 1
	}
	bound := ln.Addr().String()
	fmt.Fprintln(os.Stderr, "le mock rtr: listening on", bound, "with", len(vrps), "VRPs,", len(aspas), "ASPAs")

	if *outageStart != "" {
		if ln, err = rtrMockOutage(ln, cache, *outageStart, *outageRelease); err != nil {
			fmt.Fprintln(os.Stderr, "error: outage:", err)
			return 1
		}
		fmt.Fprintln(os.Stderr, "le mock rtr: listening again on", bound)
	}

	rtrMockServe(ln, cache)
	return 0
}

// rtrMockOutage serves on ln until the start file exists, closes ln, waits for the release
// file, and answers a new listener on the same address and port. The caller MUST serve or
// close the listener it returns.
func rtrMockOutage(ln net.Listener, cache *rtrMockCache, start, release string) (net.Listener, error) {
	bound, err := netip.ParseAddrPort(ln.Addr().String())
	if err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("listening address %s: %w", ln.Addr(), err)
	}
	go rtrMockServe(ln, cache)
	if err := rtrMockWaitRelease(start); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("wait for the outage start %s: %w", start, err)
	}
	_ = ln.Close()
	fmt.Fprintln(os.Stderr, "le mock rtr: down until", release, "exists")
	if err := rtrMockWaitRelease(release); err != nil {
		return nil, fmt.Errorf("wait for the outage release %s: %w", release, err)
	}
	again, err := rtrMockListen(bound)
	if err != nil {
		return nil, fmt.Errorf("listen again on %s: %w", bound, err)
	}
	return again, nil
}

// rtrMockCache is what the mock answers every query with. Safe for concurrent use: the
// handlers only read configuration fields and serialize writes to connLog via connLogMu.
type rtrMockCache struct {
	vrps        vrpList
	aspas       aspaList
	serial      uint32
	refresh     uint32
	retry       uint32
	syncRelease string
	vrpFile     string // Optional complete current snapshot; all handlers only read this path.
	connLog     string
	connLogMu   sync.Mutex
}

func (c *rtrMockCache) logConn(remote net.Addr) {
	if c.connLog == "" {
		return
	}
	if remote == nil {
		return
	}
	remoteIP := remote.String()
	if ap, err := netip.ParseAddrPort(remoteIP); err == nil {
		remoteIP = ap.Addr().Unmap().String()
	}
	var line textbuf.Buffer
	line.Str("CONN FROM ").Str(remoteIP).Byte('\n')

	c.connLogMu.Lock()
	defer c.connLogMu.Unlock()
	f, err := os.OpenFile(c.connLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // test mock log path from CLI flag
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.WriteString(line.String())
}

func rtrMockListen(addrPort netip.AddrPort) (net.Listener, error) {
	lc := &net.ListenConfig{}
	return lc.Listen(context.Background(), "tcp", addrPort.String())
}

// rtrMockServe accepts connections until the listener closes, then returns. The caller MUST
// close the listener to stop it.
func rtrMockServe(ln net.Listener, cache *rtrMockCache) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		cache.logConn(conn.RemoteAddr())
		go rtrMockHandleConn(conn, cache)
	}
}

func rtrMockHandleConn(conn net.Conn, cache *rtrMockCache) {
	defer func() { _ = conn.Close() }()

	header := make([]byte, rtrMockHeaderLen)
	for {
		if _, err := io.ReadFull(conn, header); err != nil {
			return
		}

		clientVersion := header[0]
		pduType := header[1]
		pduLen := binary.BigEndian.Uint32(header[4:8])

		// File snapshots answer only complete query forms. Validate their declared
		// size before body parsing: a missing serial is not serial zero.
		if cache.vrpFile != "" {
			switch pduType {
			case rtrMockPDUSerialQuery:
				if pduLen != rtrMockHeaderLen+4 {
					return
				}
			case rtrMockPDUResetQuery:
				if pduLen != rtrMockHeaderLen {
					return
				}
			default:
				// Other wire PDU types keep the existing mock handling below.
			}
		}

		remaining := int(pduLen) - rtrMockHeaderLen
		if remaining < 0 {
			return
		}
		var querySerial uint32
		if remaining > 4096 {
			return
		}
		if remaining > 0 {
			discard := make([]byte, remaining)
			if _, err := io.ReadFull(conn, discard); err != nil {
				return
			}
			if pduType == rtrMockPDUSerialQuery {
				if remaining != 4 {
					return
				}
				querySerial = binary.BigEndian.Uint32(discard)
			}
		}

		switch pduType {
		case rtrMockPDUResetQuery, rtrMockPDUSerialQuery:
			if err := rtrMockWaitRelease(cache.syncRelease); err != nil {
				fmt.Fprintln(os.Stderr, "error: wait for RTR sync release:", err)
				return
			}
			if cache.vrpFile != "" {
				if pduType == rtrMockPDUResetQuery {
					if remaining != 0 {
						return
					}
				}
				if err := rtrMockFileQuery(conn, cache, clientVersion, pduType, querySerial); err != nil {
					fmt.Fprintln(os.Stderr, "error: current VRP snapshot:", err)
					return
				}
				continue
			}
			if err := rtrMockSendResponse(conn, cache, clientVersion); err != nil {
				return
			}
		default:
		}
	}
}

func rtrMockWaitRelease(path string) error {
	if path == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	// The timeout bounds a fixture whose observer failed before releasing it.
	for {
		_, err := os.Stat(path)
		if err == nil {
			return nil
		}
		if !os.IsNotExist(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func rtrMockSendResponse(conn io.Writer, cache *rtrMockCache, version uint8) error {
	vrps, aspas, serial := cache.vrps, cache.aspas, cache.serial
	sessionID := uint16(1)

	cr := make([]byte, rtrMockHeaderLen)
	cr[0] = version
	cr[1] = rtrMockPDUCacheResp
	binary.BigEndian.PutUint16(cr[2:4], sessionID)
	binary.BigEndian.PutUint32(cr[4:8], rtrMockHeaderLen)
	if _, err := conn.Write(cr); err != nil {
		return err
	}

	for _, vrp := range vrps {
		if err := rtrMockSendPrefixPDU(conn, vrp, version); err != nil {
			return err
		}
	}

	if version >= rtrMockVersion2 {
		for _, aspa := range aspas {
			if err := rtrMockSendASPAPDU(conn, aspa); err != nil {
				return err
			}
		}
	}

	eod := make([]byte, 24)
	eod[0] = version
	eod[1] = rtrMockPDUEndOfData
	binary.BigEndian.PutUint16(eod[2:4], sessionID)
	binary.BigEndian.PutUint32(eod[4:8], 24)
	binary.BigEndian.PutUint32(eod[8:12], serial)
	binary.BigEndian.PutUint32(eod[12:16], cache.refresh)
	binary.BigEndian.PutUint32(eod[16:20], cache.retry)
	binary.BigEndian.PutUint32(eod[20:24], 7200)
	if _, err := conn.Write(eod); err != nil {
		return err
	}

	return nil
}

func rtrMockSendPrefixPDU(conn io.Writer, vrp vrpFlag, version uint8) error {
	ip4 := vrp.prefix.IP.To4()
	if ip4 != nil {
		pdu := make([]byte, 20)
		pdu[0] = version
		pdu[1] = rtrMockPDUIPv4Prefix
		binary.BigEndian.PutUint32(pdu[4:8], 20)
		pdu[8] = 1
		prefixLen, _ := vrp.prefix.Mask.Size()
		pdu[9] = byte(prefixLen) //nolint:gosec // prefixLen 0-32
		pdu[10] = vrp.maxLength
		copy(pdu[12:16], ip4)
		binary.BigEndian.PutUint32(pdu[16:20], vrp.asn)
		_, err := conn.Write(pdu)
		return err
	}

	ip6 := vrp.prefix.IP.To16()
	pdu := make([]byte, 32)
	pdu[0] = version
	pdu[1] = rtrMockPDUIPv6Prefix
	binary.BigEndian.PutUint32(pdu[4:8], 32)
	pdu[8] = 1
	prefixLen, _ := vrp.prefix.Mask.Size()
	pdu[9] = byte(prefixLen) //nolint:gosec // prefixLen 0-128
	pdu[10] = vrp.maxLength
	copy(pdu[12:28], ip6)
	binary.BigEndian.PutUint32(pdu[28:32], vrp.asn)
	_, err := conn.Write(pdu)
	return err
}

func rtrMockSendASPAPDU(conn io.Writer, aspa aspaFlag) error {
	pduLen := 12 + 4*len(aspa.providers)
	pdu := make([]byte, pduLen)
	pdu[0] = rtrMockVersion2
	pdu[1] = rtrMockPDUASPA
	binary.BigEndian.PutUint32(pdu[4:8], uint32(pduLen)) //nolint:gosec // bounded by provider count
	pdu[2] = 1
	binary.BigEndian.PutUint32(pdu[8:12], aspa.customerAS)
	for i, p := range aspa.providers {
		binary.BigEndian.PutUint32(pdu[12+i*4:12+i*4+4], p)
	}
	_, err := conn.Write(pdu)
	return err
}
