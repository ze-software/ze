// Design: docs/architecture/config/environment.md -- structured logging utilities and multi-host syslog
// Related: ring.go -- shared bounded LogRing and per-target pending cursors
// Related: system_config.go -- system log syslog configuration and target building

package slogutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"log/syslog"
	"maps"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network/source"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// envKeySyslogFacility is the facility every syslog record goes out on unless
// a ze.log.syslog.<subsystem> key names another one for its subsystem.
const envKeySyslogFacility = "ze.log.syslog.facility"

// envPrefixSyslog is the prefix of the per-subsystem facility keys. The
// config container system/log/syslog maps onto it: the facility leaf to
// envKeySyslogFacility, and each subsystem entry to ze.log.syslog.<subsystem>.
const envPrefixSyslog = "ze.log.syslog."

// syslogFacilityDefault is the facility used while no key names one.
const syslogFacilityDefault = "daemon"

const (
	syslogLocalTargetID    = "local"
	syslogStreamStdout     = "stdout"
	syslogStreamStderr     = "stderr"
	syslogStreamSyslog     = "syslog"
	syslogFlushBatchSize   = 128
	syslogFlushPassesMax   = 64
	syslogRetryBackoffInit = 100 * time.Millisecond
	syslogRetryBackoffMax  = 30 * time.Second
	syslogDialTimeout      = 5 * time.Second
	syslogDefaultHostname  = "localhost"
)

// ErrSyslogHostnameUnresolved is returned when a syslog host specifies a
// hostname rather than an IP literal and Ze's shared lookup cannot resolve it
// yet (no DNS server configured/learned or DNS lookup failed). Records remain
// buffered in LogRing until online.
var ErrSyslogHostnameUnresolved = errors.New("syslog hostname unresolved; records buffered until Ze DNS resolves it")

// ErrSyslogDeviceAbsent is returned when a syslog host targets a named network
// instance whose VRF device does not currently exist, leaving log records
// buffered in the shared ring without falling back to the default instance.
var ErrSyslogDeviceAbsent = errors.New("syslog VRF device absent; records buffered until VRF device appears")

// SyslogPendingState classifies why a configured syslog target currently has
// buffered entries waiting to flush.
type SyslogPendingState uint8

const (
	// SyslogPendingUnspecified means the target is healthy and caught up.
	SyslogPendingUnspecified SyslogPendingState = iota
	// SyslogPendingDNS means a remote syslog hostname awaits DNS resolution through Ze's DNS client.
	SyslogPendingDNS
	// SyslogPendingConnect means the collector socket or write failed and awaits reconnection.
	SyslogPendingConnect
	// SyslogPendingDevice means a named VRF device is absent and awaits creation through vrffollow.
	SyslogPendingDevice
)

// SyslogTargetPendingStatus describes one syslog collector currently pending
// DNS resolution, VRF device creation, or connection.
type SyslogTargetPendingStatus struct {
	Target          string
	Host            string
	NetworkInstance string
	State           SyslogPendingState
	NoDNSServer     bool
	PendingCount    int
	DroppedCount    uint64
	LastError       string
	Fix             string
}

type syslogPendingRecord struct {
	host            string
	networkInstance string
	state           SyslogPendingState
	noDNSServer     bool
	lastError       string
	fix             string
}

var (
	syslogPendingHookMu sync.RWMutex
	syslogPendingHookFn func([]SyslogTargetPendingStatus)
)

// SetSyslogPendingHook installs a callback invoked whenever a syslog collector
// enters, updates, or clears a pending DNS/connection state, and returns a
// one-shot restore function. Passing nil clears the hook. Callbacks MUST NOT
// log through slogutil synchronously. Safe for concurrent use.
func SetSyslogPendingHook(fn func([]SyslogTargetPendingStatus)) func() {
	syslogPendingHookMu.Lock()
	prev := syslogPendingHookFn
	syslogPendingHookFn = fn
	syslogPendingHookMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			syslogPendingHookMu.Lock()
			syslogPendingHookFn = prev
			syslogPendingHookMu.Unlock()
		})
	}
}

func notifySyslogPendingHook() {
	syslogPendingHookMu.RLock()
	fn := syslogPendingHookFn
	syslogPendingHookMu.RUnlock()
	if fn == nil {
		return
	}
	fn(PendingSyslogTargets())
}

// PendingSyslogTargets returns a sorted snapshot of every syslog collector
// currently pending DNS resolution or connection, populated with live buffered
// and dropped counts from GlobalLogRing. Safe for concurrent use.
func PendingSyslogTargets() []SyslogTargetPendingStatus {
	globalSyslogMu.Lock()
	disp := globalSyslogDisp
	globalSyslogMu.Unlock()
	if disp == nil {
		return nil
	}
	return disp.pendingSnapshot()
}

// WakePendingSyslogDNS resets retry backoff on DNS-pending syslog collectors
// and triggers an immediate non-blocking flush pass once Ze's DNS client has
// servers ready. Safe for concurrent use.
func WakePendingSyslogDNS() {
	globalSyslogMu.Lock()
	disp := globalSyslogDisp
	globalSyslogMu.Unlock()
	if disp == nil {
		return
	}
	disp.wakeDNS()
}

// WakePendingSyslogInstance closes any stale sockets bound to an old ifindex,
// resets retry backoff on syslog collectors targeting instance, and triggers
// an immediate non-blocking flush pass once the VRF device arrives. Safe for
// concurrent use.
func WakePendingSyslogInstance(instance string) {
	norm := NormalizeSyslogNetworkInstance(instance)
	if norm == "" {
		return
	}
	globalSyslogMu.Lock()
	disp := globalSyslogDisp
	globalSyslogMu.Unlock()
	if disp == nil {
		return
	}
	disp.wakeInstance(norm)
}

var (
	_ = env.MustRegister(env.EnvEntry{Key: envKeySyslogFacility, Type: envTypeString, Default: syslogFacilityDefault, Description: "Syslog facility for every subsystem no ze.log.syslog.<subsystem> key maps, one of " + strings.Join(FacilityNames(), ", ")})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.syslog.<subsystem>", Type: envTypeString, Description: "Syslog facility for one subsystem and its children (e.g. ze.log.syslog.bgp=local7)", Private: true})
)

// syslogFacilities is the one place Go names the syslog facilities an
// operator can choose: each word selects the facility bits of the priority
// the syslog writer sends. The system/log/syslog/facility leaf of
// ze-system-conf.yang offers the same words.
var syslogFacilities = map[string]syslog.Priority{
	"kern":     syslog.LOG_KERN,
	"user":     syslog.LOG_USER,
	"mail":     syslog.LOG_MAIL,
	"daemon":   syslog.LOG_DAEMON,
	"auth":     syslog.LOG_AUTH,
	"syslog":   syslog.LOG_SYSLOG,
	"lpr":      syslog.LOG_LPR,
	"news":     syslog.LOG_NEWS,
	"uucp":     syslog.LOG_UUCP,
	"cron":     syslog.LOG_CRON,
	"authpriv": syslog.LOG_AUTHPRIV,
	"ftp":      syslog.LOG_FTP,
	"local0":   syslog.LOG_LOCAL0,
	"local1":   syslog.LOG_LOCAL1,
	"local2":   syslog.LOG_LOCAL2,
	"local3":   syslog.LOG_LOCAL3,
	"local4":   syslog.LOG_LOCAL4,
	"local5":   syslog.LOG_LOCAL5,
	"local6":   syslog.LOG_LOCAL6,
	"local7":   syslog.LOG_LOCAL7,
}

// FacilityNames answers every syslog facility name, sorted: the words a
// refusal names, and the words a description of ze.log.syslog.facility lists.
func FacilityNames() []string {
	return slices.Sorted(maps.Keys(syslogFacilities))
}

// parseFacility parses a facility word, case-insensitive. ok is false for a
// word that names no facility.
func parseFacility(s string) (syslog.Priority, bool) {
	facility, ok := syslogFacilities[strings.ToLower(s)]
	return facility, ok
}

// validateFacility refuses a word that names no syslog facility.
func validateFacility(value string) error {
	if _, ok := parseFacility(value); ok {
		return nil
	}
	return fmt.Errorf("invalid syslog facility %q (must be one of %s)", value, strings.Join(FacilityNames(), "/"))
}

// facilityForSubsystem walks ze.log.syslog.<subsystem> from the most specific
// name to the shortest without falling back to ze.log.syslog.facility.
func facilityForSubsystem(subsystem string) (syslog.Priority, bool) {
	if subsystem == "" {
		return 0, false
	}
	parts := strings.Split(subsystem, ".")
	var tb textbuf.Buffer
	for i := len(parts); i > 0; i-- {
		key := tb.Reset().Str(envPrefixSyslog).Join(parts[:i], ".").String()
		if facility, ok := facilityFromEnv(key); ok {
			return facility, true
		}
	}
	return 0, false
}

// facilityFor answers the facility a subsystem's records go out on. It walks
// ze.log.syslog.<subsystem> from the most specific name to the shortest, the
// way getLogEnv walks levels, so bgp covers bgp.server until bgp.server is
// named too, and answers ze.log.syslog.facility when no name matches.
func facilityFor(subsystem string) syslog.Priority {
	if facility, ok := facilityForSubsystem(subsystem); ok {
		return facility
	}
	if facility, ok := facilityFromEnv(envKeySyslogFacility); ok {
		return facility
	}
	return syslog.LOG_DAEMON
}

// facilityForTarget selects the syslog facility for a record sent to a target:
// per-subsystem override wins if present, then per-host facility override, then
// global syslog facility (ze.log.syslog.facility), then daemon.
func facilityForTarget(subsystem string, hostOverride syslog.Priority, hasHostOverride bool) syslog.Priority {
	if facility, ok := facilityForSubsystem(subsystem); ok {
		return facility
	}
	if hasHostOverride {
		return hostOverride
	}
	if facility, ok := facilityFromEnv(envKeySyslogFacility); ok {
		return facility
	}
	return syslog.LOG_DAEMON
}

// facilityFromEnv reads one facility key. ok is false while the key is unset
// or holds a word that names no facility, which is warned about on stderr.
func facilityFromEnv(key string) (syslog.Priority, bool) {
	value := env.Get(key)
	if value == "" {
		return 0, false
	}
	facility, ok := parseFacility(value)
	if !ok {
		writeWarn(os.Stderr, "warning: %s=%q names no syslog facility (must be one of %s), ignoring it\n",
			key, value, strings.Join(FacilityNames(), "/"))
	}
	return facility, ok
}

// SyslogDestinationKind classifies a configured syslog destination string.
type SyslogDestinationKind uint8

const (
	// SyslogDestLocal selects the local syslog daemon over its default Unix socket.
	SyslogDestLocal SyslogDestinationKind = iota
	// SyslogDestUnix selects an explicit Unix socket path starting with '/'.
	SyslogDestUnix
	// SyslogDestIgnore names a stream or keyword (stdout, stderr, syslog) that opens no socket.
	SyslogDestIgnore
	// SyslogDestHost selects a remote or loopback host:port destination requiring a source address.
	SyslogDestHost
)

// ClassifySyslogDestination classifies addr without dialing.
// Empty selects the local daemon, a leading '/' selects a Unix socket,
// "stdout", "stderr", and "syslog" open no socket, and everything else is a
// host destination requiring ze.log.source-address.
func ClassifySyslogDestination(addr string) SyslogDestinationKind {
	if addr == "" {
		return SyslogDestLocal
	}
	if addr[0] == '/' {
		return SyslogDestUnix
	}
	switch addr {
	case syslogStreamStdout, syslogStreamStderr, syslogStreamSyslog:
		return SyslogDestIgnore
	default:
		return SyslogDestHost
	}
}

// ParseSyslogSource parses raw as an outbound source address for a host syslog
// destination. It rejects unstated, unspecified, invalid, and listener values.
func ParseSyslogSource(raw string) (source.SourceAddress, error) {
	src, err := source.ParseSourceAddress(raw)
	if err != nil {
		return source.SourceAddress{}, err
	}
	if src.IsListener() {
		return source.SourceAddress{}, errors.New("syslog has no listener to reuse; use an IP address or auto")
	}
	return src, nil
}

// SyslogUDPWriter sends syslog datagrams to a host destination using a socket
// bound through source.DialUDP with an explicit SourceAddress. It reconnects
// once after a failed write using the same source. Safe for concurrent use.
type SyslogUDPWriter struct {
	addr     string
	src      source.SourceAddress
	priority syslog.Priority
	tag      string
	hostname string
	pid      int
	dial     func(addr string, src source.SourceAddress) (net.Conn, error)

	mu   sync.Mutex
	conn net.Conn
}

// DialSyslogUDP opens a UDP syslog writer bound according to src. It returns
// an error without opening a socket when src is unstated, invalid, unspecified,
// listener, or incompatible with addr's family.
func DialSyslogUDP(addr string, src source.SourceAddress, priority syslog.Priority, tag string) (*SyslogUDPWriter, error) {
	if !src.IsStated() {
		return nil, source.ErrUnstatedSource
	}
	if src.IsListener() {
		return nil, source.ErrListenerSourceUnresolved
	}
	conn, err := dialSyslogUDPConn(addr, src)
	if err != nil {
		return nil, err
	}
	hostname, err := os.Hostname()
	if err != nil {
		hostname = syslogDefaultHostname
	}
	return &SyslogUDPWriter{
		addr:     addr,
		src:      src,
		priority: priority,
		tag:      tag,
		hostname: hostname,
		pid:      os.Getpid(),
		dial:     dialSyslogUDPConn,
		conn:     conn,
	}, nil
}

// Debug sends a debug-severity syslog datagram.
func (w *SyslogUDPWriter) Debug(m string) error {
	return w.write(syslog.LOG_DEBUG, m)
}

// Info sends an info-severity syslog datagram.
func (w *SyslogUDPWriter) Info(m string) error {
	return w.write(syslog.LOG_INFO, m)
}

// Warning sends a warning-severity syslog datagram.
func (w *SyslogUDPWriter) Warning(m string) error {
	return w.write(syslog.LOG_WARNING, m)
}

// Err sends an error-severity syslog datagram.
func (w *SyslogUDPWriter) Err(m string) error {
	return w.write(syslog.LOG_ERR, m)
}

// Crit sends a critical-severity syslog datagram.
func (w *SyslogUDPWriter) Crit(m string) error {
	return w.write(syslog.LOG_CRIT, m)
}

// Close closes the underlying UDP socket if open.
func (w *SyslogUDPWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn == nil {
		return nil
	}
	err := w.conn.Close()
	w.conn = nil
	return err
}

func (w *SyslogUDPWriter) write(severity syslog.Priority, msg string) error {
	pri := (w.priority &^ 7) | (severity & 7)
	return w.writePacket(pri, msg)
}

func (w *SyslogUDPWriter) writePacket(pri syslog.Priority, msg string) error {
	packet := formatRFC3164Packet(pri, time.Now(), w.hostname, w.tag, w.pid, msg)

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn != nil {
		if _, err := w.conn.Write(packet); err == nil {
			return nil
		}
		_ = w.conn.Close()
		w.conn = nil
	}
	conn, err := w.dial(w.addr, w.src)
	if err != nil {
		return err
	}
	w.conn = conn
	if _, err := w.conn.Write(packet); err != nil {
		_ = w.conn.Close()
		w.conn = nil
		return err
	}
	return nil
}

func formatRFC3164Packet(pri syslog.Priority, ts time.Time, hostname, tag string, pid int, msg string) []byte {
	if ts.IsZero() {
		ts = time.Now()
	}
	var tb textbuf.Buffer
	tb.Byte('<').Int(int64(pri)).Byte('>').
		Str(ts.Format(time.Stamp)).Byte(' ').
		Str(hostname).Byte(' ').
		Str(tag).Byte('[').Int(int64(pid)).Str("]: ").
		Str(msg)
	if !strings.HasSuffix(msg, "\n") {
		tb.Byte('\n')
	}
	return []byte(tb.String())
}

type (
	syslogHostDialerFn  func(addr string, src source.SourceAddress, instance string) (net.Conn, error)
	syslogDeviceIndexFn func(device string) (int, error)
)

var (
	syslogTestOpsMu     sync.RWMutex
	syslogTestDialHost  syslogHostDialerFn
	syslogTestDeviceIdx syslogDeviceIndexFn
)

func setSyslogTestOps(dial syslogHostDialerFn, idx syslogDeviceIndexFn) func() {
	syslogTestOpsMu.Lock()
	prevDial, prevIdx := syslogTestDialHost, syslogTestDeviceIdx
	syslogTestDialHost = dial
	syslogTestDeviceIdx = idx
	syslogTestOpsMu.Unlock()
	return func() {
		syslogTestOpsMu.Lock()
		syslogTestDialHost = prevDial
		syslogTestDeviceIdx = prevIdx
		syslogTestOpsMu.Unlock()
	}
}

const defaultMissingSyslogDeviceFix = "ze request restart"

type syslogVRFDialUDPFn func(ctx context.Context, device, nw string, laddr, raddr *net.UDPAddr) (*net.UDPConn, error)

var (
	syslogVRFHooksMu   sync.RWMutex
	syslogVRFDialUDP   syslogVRFDialUDPFn
	syslogVRFDeviceIdx syslogDeviceIndexFn
	syslogVRFFix       string
)

// RegisterSyslogVRFSupport installs the vrfnet and networkinstance hooks used by
// named-instance syslog targets without introducing a core package import cycle.
func RegisterSyslogVRFSupport(
	dialUDP func(ctx context.Context, device, nw string, laddr, raddr *net.UDPAddr) (*net.UDPConn, error),
	deviceIndex func(device string) (int, error),
	missingDeviceFix string,
) {
	syslogVRFHooksMu.Lock()
	if dialUDP != nil {
		syslogVRFDialUDP = dialUDP
	}
	if deviceIndex != nil {
		syslogVRFDeviceIdx = deviceIndex
	}
	if missingDeviceFix != "" {
		syslogVRFFix = missingDeviceFix
	}
	syslogVRFHooksMu.Unlock()
}

func defaultSyslogDeviceIndex(device string) (int, error) {
	syslogVRFHooksMu.RLock()
	fn := syslogVRFDeviceIdx
	syslogVRFHooksMu.RUnlock()
	if fn != nil {
		return fn(device)
	}
	if NormalizeSyslogNetworkInstance(device) == "" {
		return 0, nil
	}
	return 0, ErrSyslogDeviceAbsent
}

func missingDeviceFixText() string {
	syslogVRFHooksMu.RLock()
	fix := syslogVRFFix
	syslogVRFHooksMu.RUnlock()
	if fix != "" {
		return fix
	}
	return defaultMissingSyslogDeviceFix
}

func dialSyslogUDPConn(addr string, src source.SourceAddress) (net.Conn, error) {
	return dialSyslogUDPConnInDeviceWith(addr, src, "", defaultSyslogDeviceIndex)
}

func dialSyslogUDPConnInDeviceWith(addr string, src source.SourceAddress, instance string, deviceIndex syslogDeviceIndexFn) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("syslog destination %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, fmt.Errorf("syslog destination %q: invalid port %q: %w", addr, portText, err)
	}
	if port < 1 {
		return nil, fmt.Errorf("syslog destination %q: port %d out of range", addr, port)
	}
	if port > 65535 {
		return nil, fmt.Errorf("syslog destination %q: port %d out of range", addr, port)
	}

	normInstance := NormalizeSyslogNetworkInstance(instance)
	if normInstance != "" {
		if _, devErr := deviceIndex(normInstance); devErr != nil {
			return nil, fmt.Errorf("syslog destination %q (instance %s): %w: %w", addr, normInstance, ErrSyslogDeviceAbsent, devErr)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), syslogDialTimeout)
	defer cancel()

	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		if normInstance == "" {
			return source.DialUDPContext(ctx, "udp", src, addr)
		}
		if famErr := source.CheckSourceFamily(src, addr); famErr != nil {
			return nil, fmt.Errorf("syslog destination %q: %w", addr, famErr)
		}
		return dialVRFUDPTarget(ctx, normInstance, ip.Unmap(), port, src)
	}

	addrs, err := source.LookupHost(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("syslog destination %q: %w: %w", addr, ErrSyslogHostnameUnresolved, err)
	}
	candidates, err := source.FilterAddrsForSource(host, "udp", src.Addr(), addrs)
	if err != nil {
		return nil, fmt.Errorf("syslog destination %q: %w", addr, err)
	}
	target := candidates[0].Unmap()
	if normInstance == "" {
		dialNW := "udp6"
		if target.Is4() {
			dialNW = "udp4"
		}
		return source.DialUDPContext(ctx, dialNW, src, net.JoinHostPort(target.String(), portText))
	}
	if _, devErr := deviceIndex(normInstance); devErr != nil {
		return nil, fmt.Errorf("syslog destination %q (instance %s): %w: %w", addr, normInstance, ErrSyslogDeviceAbsent, devErr)
	}
	return dialVRFUDPTarget(ctx, normInstance, target, port, src)
}

func dialVRFUDPTarget(ctx context.Context, device string, target netip.Addr, port int, src source.SourceAddress) (*net.UDPConn, error) {
	laddr, err := resolveVRFUDPLocalAddr(target, src)
	if err != nil {
		return nil, err
	}
	nw := "udp6"
	if target.Is4() {
		nw = "udp4"
	}
	raddr := &net.UDPAddr{IP: target.AsSlice(), Port: port}
	syslogVRFHooksMu.RLock()
	dialUDP := syslogVRFDialUDP
	syslogVRFHooksMu.RUnlock()
	if dialUDP == nil {
		return nil, fmt.Errorf("syslog device %s: %w: VRF socket hook unavailable", device, ErrSyslogDeviceAbsent)
	}
	return dialUDP(ctx, device, nw, laddr, raddr)
}

func resolveVRFUDPLocalAddr(target netip.Addr, src source.SourceAddress) (*net.UDPAddr, error) {
	tcpAddr, err := src.LocalTCPAddr()
	if err != nil {
		return nil, err
	}
	if tcpAddr == nil {
		return nil, nil //nolint:nilnil // SourceAuto lets the OS pick the local address inside the bound VRF.
	}
	srcIP := src.Addr().Unmap()
	if srcIP.IsValid() && srcIP.Is4() != target.Is4() {
		return nil, fmt.Errorf("%w: source-address %s and target %s have different address families",
			source.ErrSourceFamilyMismatch, srcIP, target)
	}
	return &net.UDPAddr{IP: tcpAddr.IP}, nil
}

// syslogSeverityWriter is implemented by both *syslog.Writer and *SyslogUDPWriter.
type syslogSeverityWriter interface {
	Debug(m string) error
	Info(m string) error
	Warning(m string) error
	Err(m string) error
}

// newSyslogHandler creates a direct syslog handler for one subsystem from
// ze.log.destination and ze.log.source-address. It opens no network socket for
// a host destination without a usable source and falls back to stderr when
// dialing fails or the source is unusable.
func newSyslogHandler(opts *slog.HandlerOptions, subsystem string) slog.Handler {
	addr := getSpecialEnv("destination")
	prio := syslog.LOG_INFO | facilityFor(subsystem)

	var w syslogSeverityWriter
	var err error
	switch ClassifySyslogDestination(addr) {
	case SyslogDestLocal:
		w, err = syslog.Dial("", "", prio, "ze")
	case SyslogDestUnix:
		w, err = syslog.Dial("unix", addr, prio, "ze")
	case SyslogDestIgnore:
		return slog.NewTextHandler(os.Stderr, opts)
	case SyslogDestHost:
		rawSrc := getSpecialEnv("source-address")
		src, srcErr := ParseSyslogSource(rawSrc)
		if srcErr != nil {
			writeWarn(os.Stderr, "warning: syslog destination %q requires a usable ze.log.source-address (%v); falling back to stderr\n", addr, srcErr)
			return slog.NewTextHandler(os.Stderr, opts)
		}
		w, err = DialSyslogUDP(addr, src, prio, "ze")
	}
	if err != nil {
		return slog.NewTextHandler(os.Stderr, opts)
	}

	return newSeverityHandler(w, opts)
}

// severityHandler sends each record at the syslog severity of its slog level.
// Safe for concurrent use.
type severityHandler struct {
	debug slog.Handler
	info  slog.Handler
	warn  slog.Handler
	err   slog.Handler
}

// newSeverityHandler builds the four text handlers over w.
func newSeverityHandler(w syslogSeverityWriter, opts *slog.HandlerOptions) severityHandler {
	return severityHandler{
		debug: slog.NewTextHandler(severityWriter(w.Debug), opts),
		info:  slog.NewTextHandler(severityWriter(w.Info), opts),
		warn:  slog.NewTextHandler(severityWriter(w.Warning), opts),
		err:   slog.NewTextHandler(severityWriter(w.Err), opts),
	}
}

// severityWriter adapts one syslog writer method to io.Writer.
type severityWriter func(m string) error

func (f severityWriter) Write(p []byte) (int, error) {
	if err := f(string(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// handlerFor answers the text handler of the syslog severity a slog level
// maps to: below info is debug, below warn is info, below error is warning,
// and error or above is err.
func (h severityHandler) handlerFor(level slog.Level) slog.Handler {
	if level < slog.LevelInfo {
		return h.debug
	}
	if level < slog.LevelWarn {
		return h.info
	}
	if level < slog.LevelError {
		return h.warn
	}
	return h.err
}

func (h severityHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.handlerFor(level).Enabled(ctx, level)
}

func (h severityHandler) Handle(ctx context.Context, r slog.Record) error { //nolint:gocritic // slog.Handler requires the record by value.
	return h.handlerFor(r.Level).Handle(ctx, r)
}

func (h severityHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return severityHandler{
		debug: h.debug.WithAttrs(attrs),
		info:  h.info.WithAttrs(attrs),
		warn:  h.warn.WithAttrs(attrs),
		err:   h.err.WithAttrs(attrs),
	}
}

func (h severityHandler) WithGroup(name string) slog.Handler {
	return severityHandler{
		debug: h.debug.WithGroup(name),
		info:  h.info.WithGroup(name),
		warn:  h.warn.WithGroup(name),
		err:   h.err.WithGroup(name),
	}
}

// =============================================================================
// Multi-host buffered syslog dispatcher
// =============================================================================

type syslogTargetKind uint8

const (
	syslogTargetLocal syslogTargetKind = iota
	syslogTargetSocket
	syslogTargetHost
)

type syslogTargetSpec struct {
	id                  string
	kind                syslogTargetKind
	path                string
	host                string
	hostKey             string
	port                uint16
	src                 source.SourceAddress
	networkInstance     string
	facilityOverride    syslog.Priority
	hasFacilityOverride bool
}

type syslogTargetRuntime struct {
	spec             syslogTargetSpec
	udpConn          net.Conn
	boundDeviceIndex int
	unixConn         net.Conn
	localSock        *syslog.Writer
	backoff          time.Duration
	nextRetry        time.Time
	lastPri          syslog.Priority
	hasLastPri       bool
}

func (t *syslogTargetRuntime) closeConn() {
	if t.udpConn != nil {
		_ = t.udpConn.Close()
		t.udpConn = nil
		t.boundDeviceIndex = 0
	}
	if t.unixConn != nil {
		_ = t.unixConn.Close()
		t.unixConn = nil
	}
	if t.localSock != nil {
		_ = t.localSock.Close()
		t.localSock = nil
		t.hasLastPri = false
	}
}

// syslogDispatcher runs one long-lived worker goroutine that drains pending
// entries from a LogRing to every configured syslog target (`local`, `socket`,
// `host[*]`) in chronological order with bounded exponential backoff on failure.
//
// Lifecycle: Start MUST be called once after creation; Stop MUST be called to
// shut down the worker and close sockets before discarding the dispatcher.
// Safe for concurrent use.
type syslogDispatcher struct {
	ring         *LogRing
	hostname     string
	pid          int
	retryInit    time.Duration
	retryMax     time.Duration
	dialHost     syslogHostDialerFn
	deviceIndex  syslogDeviceIndexFn
	targets      []*syslogTargetRuntime
	notify       chan struct{}
	dnsWake      chan struct{}
	instanceWake chan struct{}
	flushReq     chan chan struct{}
	stop         chan struct{}
	done         chan struct{}
	stopOnce     sync.Once
	started      atomic.Bool

	wakeInstancesMu sync.Mutex
	wakeInstances   map[string]struct{}

	statusMu sync.Mutex
	pending  map[string]syslogPendingRecord
}

func newSyslogDispatcher(ring *LogRing, specs []syslogTargetSpec) *syslogDispatcher {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = syslogDefaultHostname
	}
	syslogTestOpsMu.RLock()
	testDial := syslogTestDialHost
	testIdx := syslogTestDeviceIdx
	syslogTestOpsMu.RUnlock()

	devIdx := defaultSyslogDeviceIndex
	if testIdx != nil {
		devIdx = testIdx
	}
	dialFn := func(addr string, src source.SourceAddress, instance string) (net.Conn, error) {
		return dialSyslogUDPConnInDeviceWith(addr, src, instance, devIdx)
	}
	if testDial != nil {
		dialFn = testDial
	}

	targets := make([]*syslogTargetRuntime, 0, len(specs))
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		targets = append(targets, &syslogTargetRuntime{spec: spec})
		ids = append(ids, spec.id)
	}
	ring.syncSyslogTargets(ids)
	return &syslogDispatcher{
		ring:          ring,
		hostname:      hostname,
		pid:           os.Getpid(),
		retryInit:     syslogRetryBackoffInit,
		retryMax:      syslogRetryBackoffMax,
		dialHost:      dialFn,
		deviceIndex:   devIdx,
		targets:       targets,
		notify:        make(chan struct{}, 1),
		dnsWake:       make(chan struct{}, 1),
		instanceWake:  make(chan struct{}, 1),
		flushReq:      make(chan chan struct{}, 1),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
		wakeInstances: make(map[string]struct{}),
		pending:       make(map[string]syslogPendingRecord),
	}
}

// Start launches the single long-lived worker goroutine. MUST be paired with Stop.
func (d *syslogDispatcher) Start() {
	if !d.started.CompareAndSwap(false, true) {
		return
	}
	d.ring.setOnAppend(d.Notify)
	go d.run()
	d.Notify()
}

// Notify wakes the worker without blocking the logging hot path.
func (d *syslogDispatcher) Notify() {
	select {
	case d.notify <- struct{}{}:
	default:
	}
}

// wakeDNS triggers an immediate retry of DNS-pending targets without blocking.
func (d *syslogDispatcher) wakeDNS() {
	select {
	case d.dnsWake <- struct{}{}:
	default:
	}
}

// wakeInstance schedules immediate retry and stale-socket teardown for every
// target belonging to the named VRF instance.
func (d *syslogDispatcher) wakeInstance(instance string) {
	d.wakeInstancesMu.Lock()
	d.wakeInstances[instance] = struct{}{}
	d.wakeInstancesMu.Unlock()
	select {
	case d.instanceWake <- struct{}{}:
	default:
	}
}

func (d *syslogDispatcher) drainWakeInstances() map[string]struct{} {
	d.wakeInstancesMu.Lock()
	defer d.wakeInstancesMu.Unlock()
	if len(d.wakeInstances) == 0 {
		return nil
	}
	out := d.wakeInstances
	d.wakeInstances = make(map[string]struct{})
	return out
}

func (d *syslogDispatcher) pendingSnapshot() []SyslogTargetPendingStatus {
	d.statusMu.Lock()
	if len(d.pending) == 0 {
		d.statusMu.Unlock()
		return nil
	}
	copied := maps.Clone(d.pending)
	d.statusMu.Unlock()

	ids := slices.Sorted(maps.Keys(copied))
	out := make([]SyslogTargetPendingStatus, 0, len(ids))
	for _, id := range ids {
		rec := copied[id]
		pendingCount, droppedCount, _ := d.ring.targetStats(id)
		out = append(out, SyslogTargetPendingStatus{
			Target:          id,
			Host:            rec.host,
			NetworkInstance: rec.networkInstance,
			State:           rec.state,
			NoDNSServer:     rec.noDNSServer,
			PendingCount:    pendingCount,
			DroppedCount:    droppedCount,
			LastError:       rec.lastError,
			Fix:             rec.fix,
		})
	}
	return out
}

func (d *syslogDispatcher) setTargetPending(target *syslogTargetRuntime, err error) {
	state := SyslogPendingConnect
	if errors.Is(err, ErrSyslogDeviceAbsent) {
		state = SyslogPendingDevice
	} else if errors.Is(err, ErrSyslogHostnameUnresolved) {
		state = SyslogPendingDNS
	}
	noDNS := errors.Is(err, source.ErrNoDNSServer)
	fix := ""
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		fix = opErr.Fix()
		// source.LookupHost returns a structured *opererr.Error only for
		// no-DNS-server refusals (not for NXDOMAIN, SERVFAIL, or timeouts).
		if state == SyslogPendingDNS {
			noDNS = true
		}
	}
	if state == SyslogPendingDevice && fix == "" {
		fix = missingDeviceFixText()
	}
	host := target.spec.hostKey
	if host == "" {
		host = target.spec.id
	}
	rec := syslogPendingRecord{
		host:            host,
		networkInstance: target.spec.networkInstance,
		state:           state,
		noDNSServer:     noDNS,
		lastError:       err.Error(),
		fix:             fix,
	}
	d.statusMu.Lock()
	d.pending[target.spec.id] = rec
	d.statusMu.Unlock()
	notifySyslogPendingHook()
}

func (d *syslogDispatcher) clearTargetPending(targetID string) {
	d.statusMu.Lock()
	_, existed := d.pending[targetID]
	if existed {
		delete(d.pending, targetID)
	}
	d.statusMu.Unlock()
	if existed {
		notifySyslogPendingHook()
	}
}

func (d *syslogDispatcher) resetDNSRetryTimers() {
	d.statusMu.Lock()
	dnsTargets := make(map[string]bool, len(d.pending))
	for id, rec := range d.pending {
		if rec.state == SyslogPendingDNS {
			dnsTargets[id] = true
		}
	}
	d.statusMu.Unlock()

	for _, target := range d.targets {
		if dnsTargets[target.spec.id] {
			target.backoff = 0
			target.nextRetry = time.Time{}
		}
	}
}

func (d *syslogDispatcher) resetInstanceRetryTimers(instances map[string]struct{}) {
	if len(instances) == 0 {
		return
	}
	for _, target := range d.targets {
		if _, ok := instances[target.spec.networkInstance]; ok {
			target.closeConn()
			target.backoff = 0
			target.nextRetry = time.Time{}
		}
	}
}

// flushNow triggers an immediate flush pass across all targets (ignoring retry
// timers for targets that are now reachable) and waits for it to finish.
func (d *syslogDispatcher) flushNow(ctx context.Context) error {
	if !d.started.Load() {
		return nil
	}
	reply := make(chan struct{})
	select {
	case d.flushReq <- reply:
	case <-d.stop:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-reply:
		return nil
	case <-d.stop:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Stop signals the worker goroutine to exit and waits until all target sockets
// are closed. MUST be called after Start.
func (d *syslogDispatcher) Stop() {
	d.stopOnce.Do(func() {
		d.ring.setOnAppend(nil)
		close(d.stop)
		if d.started.Load() {
			<-d.done
		}
	})
}

func (d *syslogDispatcher) run() {
	defer close(d.done)
	defer d.closeAllTargets()

	timer := time.NewTimer(d.retryMax)
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	defer timer.Stop()

	resetTimer := func(wait time.Duration) {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		if wait > 0 {
			timer.Reset(wait)
		}
	}

	for {
		select {
		case <-d.stop:
			return
		case <-d.notify:
			wait := d.flushAll(false)
			resetTimer(wait)
		case <-d.dnsWake:
			d.resetDNSRetryTimers()
			wait := d.flushAll(false)
			resetTimer(wait)
		case <-d.instanceWake:
			d.resetInstanceRetryTimers(d.drainWakeInstances())
			wait := d.flushAll(false)
			resetTimer(wait)
		case <-timer.C:
			wait := d.flushAll(false)
			resetTimer(wait)
		case reply := <-d.flushReq:
			wait := d.flushAll(true)
			close(reply)
			resetTimer(wait)
		}
	}
}

func (d *syslogDispatcher) closeAllTargets() {
	for _, target := range d.targets {
		target.closeConn()
	}
}

func (d *syslogDispatcher) flushAll(forceRetry bool) time.Duration {
	now := time.Now()
	var soonest time.Duration
	for _, target := range d.targets {
		if !forceRetry && !target.nextRetry.IsZero() && now.Before(target.nextRetry) {
			rem := target.nextRetry.Sub(now)
			if soonest == 0 || rem < soonest {
				soonest = rem
			}
			continue
		}
		if err := d.flushTarget(target, now); err != nil {
			if errors.Is(err, ErrUnknownSyslogTarget) {
				continue
			}
			rem := max(target.nextRetry.Sub(now), d.retryInit)
			if soonest == 0 || rem < soonest {
				soonest = rem
			}
		}
	}
	return soonest
}

func (d *syslogDispatcher) flushTarget(target *syslogTargetRuntime, now time.Time) error {
	if target.spec.kind == syslogTargetHost && target.spec.networkInstance != "" {
		idx, err := d.checkHostDevice(target)
		if err != nil {
			target.closeConn()
			d.recordTargetFailure(target, now)
			d.setTargetPending(target, err)
			return err
		}
		target.boundDeviceIndex = idx
	}
	for range syslogFlushPassesMax {
		entries, ok := d.ring.PendingFor(target.spec.id, syslogFlushBatchSize)
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownSyslogTarget, target.spec.id)
		}
		if len(entries) == 0 {
			d.clearTargetPending(target.spec.id)
			return nil
		}
		for i := range entries {
			if err := d.sendEntry(target, &entries[i]); err != nil {
				target.closeConn()
				d.recordTargetFailure(target, now)
				d.setTargetPending(target, err)
				return err
			}
			target.backoff = 0
			target.nextRetry = time.Time{}
			d.ring.AdvanceCursor(target.spec.id, entries[i].Seq)
		}
		if len(entries) < syslogFlushBatchSize {
			d.clearTargetPending(target.spec.id)
			return nil
		}
	}
	return nil
}

func (d *syslogDispatcher) recordTargetFailure(target *syslogTargetRuntime, now time.Time) {
	if target.backoff <= 0 {
		target.backoff = d.retryInit
	} else {
		target.backoff *= 2
		if target.backoff > d.retryMax {
			target.backoff = d.retryMax
		}
	}
	target.nextRetry = now.Add(target.backoff)
}

func (d *syslogDispatcher) sendEntry(target *syslogTargetRuntime, entry *LogEntry) error {
	sev := syslogSeverityForLevel(entry.Level)
	fac := facilityForTarget(entry.Component, target.spec.facilityOverride, target.spec.hasFacilityOverride)
	pri := (fac &^ 7) | (sev & 7)
	msg := formatSyslogEntry(entry)

	switch target.spec.kind {
	case syslogTargetLocal:
		return d.sendLocal(target, pri, sev, msg)
	case syslogTargetSocket:
		return d.sendSocket(target, pri, entry.Timestamp, msg)
	case syslogTargetHost:
		return d.sendHost(target, pri, entry.Timestamp, msg)
	}
	panic("BUG: slogutil: unknown syslogTargetKind")
}

func (d *syslogDispatcher) sendLocal(target *syslogTargetRuntime, pri, sev syslog.Priority, msg string) error {
	fac := pri &^ 7
	if target.localSock == nil || !target.hasLastPri || target.lastPri != fac {
		target.closeConn()
		w, err := syslog.Dial("", "", syslog.LOG_INFO|fac, "ze")
		if err != nil {
			return err
		}
		target.localSock = w
		target.lastPri = fac
		target.hasLastPri = true
	}
	return writeSeverity(target.localSock, sev, msg)
}

func (d *syslogDispatcher) sendSocket(target *syslogTargetRuntime, pri syslog.Priority, ts time.Time, msg string) error {
	packet := formatRFC3164Packet(pri, ts, d.hostname, "ze", d.pid, msg)
	if target.unixConn == nil {
		conn, err := dialUnixSyslogSocket(target.spec.path)
		if err != nil {
			return err
		}
		target.unixConn = conn
	}
	if _, err := target.unixConn.Write(packet); err != nil {
		target.closeConn()
		conn, dialErr := dialUnixSyslogSocket(target.spec.path)
		if dialErr != nil {
			return dialErr
		}
		target.unixConn = conn
		if _, retryErr := target.unixConn.Write(packet); retryErr != nil {
			target.closeConn()
			return retryErr
		}
	}
	return nil
}

func dialUnixSyslogSocket(path string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(context.Background(), "unixgram", path)
	if err == nil {
		return conn, nil
	}
	return dialer.DialContext(context.Background(), "unix", path)
}

func (d *syslogDispatcher) sendHost(target *syslogTargetRuntime, pri syslog.Priority, ts time.Time, msg string) error {
	packet := formatRFC3164Packet(pri, ts, d.hostname, "ze", d.pid, msg)
	if target.udpConn == nil {
		conn, err := d.dialHost(target.spec.id, target.spec.src, target.spec.networkInstance)
		if err != nil {
			return d.wrapHostError(target, err)
		}
		target.udpConn = conn
	}
	if _, err := target.udpConn.Write(packet); err != nil {
		target.closeConn()
		conn, dialErr := d.dialHost(target.spec.id, target.spec.src, target.spec.networkInstance)
		if dialErr != nil {
			return d.wrapHostError(target, dialErr)
		}
		target.udpConn = conn
		if _, retryErr := target.udpConn.Write(packet); retryErr != nil {
			target.closeConn()
			return d.wrapHostError(target, retryErr)
		}
	}
	return nil
}

func (d *syslogDispatcher) checkHostDevice(target *syslogTargetRuntime) (int, error) {
	idx, err := d.deviceIndex(target.spec.networkInstance)
	if err != nil {
		return 0, fmt.Errorf("syslog target %s (instance %s): %w: %w",
			target.spec.id, target.spec.networkInstance, ErrSyslogDeviceAbsent, err)
	}
	if target.udpConn != nil && target.boundDeviceIndex != 0 && target.boundDeviceIndex != idx {
		// VRF device was recreated under a new ifindex; close stale socket so sendHost redials.
		target.closeConn()
	}
	return idx, nil
}

func (d *syslogDispatcher) wrapHostError(target *syslogTargetRuntime, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrSyslogDeviceAbsent) {
		return err
	}
	if target.spec.networkInstance == "" {
		return err
	}
	if isSyslogDeviceMissingErr(err) {
		return fmt.Errorf("syslog target %s (instance %s): %w: %w",
			target.spec.id, target.spec.networkInstance, ErrSyslogDeviceAbsent, err)
	}
	if _, idxErr := d.deviceIndex(target.spec.networkInstance); idxErr != nil {
		return fmt.Errorf("syslog target %s (instance %s): %w: %w",
			target.spec.id, target.spec.networkInstance, ErrSyslogDeviceAbsent, err)
	}
	return err
}

func isSyslogDeviceMissingErr(err error) bool {
	if errors.Is(err, syscall.ENODEV) {
		return true
	}
	if errors.Is(err, syscall.ENETDOWN) {
		return true
	}
	return errors.Is(err, syscall.ENXIO)
}

func writeSeverity(w syslogSeverityWriter, sev syslog.Priority, msg string) error {
	// Only the four slog severities (debug, info, warning, err) are emitted.
	//exhaustive:ignore
	switch sev {
	case syslog.LOG_DEBUG:
		return w.Debug(msg)
	case syslog.LOG_INFO:
		return w.Info(msg)
	case syslog.LOG_WARNING:
		return w.Warning(msg)
	default:
		return w.Err(msg)
	}
}

func syslogSeverityForLevel(level string) syslog.Priority {
	switch strings.ToLower(level) {
	case levelDebug:
		return syslog.LOG_DEBUG
	case levelInfo:
		return syslog.LOG_INFO
	case levelWarn, levelWarning:
		return syslog.LOG_WARNING
	default:
		return syslog.LOG_ERR
	}
}

func formatSyslogEntry(entry *LogEntry) string {
	var tb textbuf.Buffer
	if !entry.Timestamp.IsZero() {
		tb.Str("time=").Str(entry.Timestamp.UTC().Format(time.RFC3339)).Byte(' ')
	}
	tb.Str("level=").Str(strings.ToUpper(entry.Level))
	tb.Str(" msg=").Str(strconv.Quote(entry.Message))
	attrs, err := entry.Attributes()
	if err == nil && len(attrs) > 0 {
		for _, k := range slices.Sorted(maps.Keys(attrs)) {
			tb.Byte(' ').Str(k).Byte('=').Str(formatAttrScalar(attrs[k]))
		}
	} else if entry.Component != "" {
		tb.Str(" subsystem=").Str(entry.Component)
	}
	return tb.String()
}

func formatAttrScalar(v any) string {
	switch val := v.(type) {
	case string:
		if strings.ContainsAny(val, " \t\n\"=") {
			return strconv.Quote(val)
		}
		return val
	default:
		return fmt.Sprint(val)
	}
}

// =============================================================================
// Global syslog dispatcher lifecycle
// =============================================================================

var (
	globalSyslogMu         sync.Mutex
	globalSyslogDisp       *syslogDispatcher
	globalBootstrapDest    string
	globalBootstrapSrc     string
	globalBootstrapApplied bool
)

func reconcileSyslogDispatcher(cfg *SystemLogConfig, warnWriter io.Writer) {
	specs := buildSyslogTargets(cfg, warnWriter)
	globalSyslogMu.Lock()
	old := globalSyslogDisp
	globalSyslogDisp = nil
	globalBootstrapDest = strings.TrimSpace(getSpecialEnv("destination"))
	globalBootstrapSrc = strings.TrimSpace(getSpecialEnv("source-address"))
	globalBootstrapApplied = true
	if len(specs) > 0 {
		next := newSyslogDispatcher(globalLogRing, specs)
		globalSyslogDisp = next
		globalSyslogMu.Unlock()
		if old != nil {
			old.Stop()
			notifySyslogPendingHook()
		}
		next.Start()
		return
	}
	globalLogRing.syncSyslogTargets(nil)
	globalSyslogMu.Unlock()
	if old != nil {
		old.Stop()
	}
	notifySyslogPendingHook()
}

// reconcileBootstrapSyslog ensures a CLI/env ze.log.destination override works
// even before ApplySystemLogConfig is called (for early boot and unit tests).
func reconcileBootstrapSyslog() {
	dest := strings.TrimSpace(getSpecialEnv("destination"))
	src := strings.TrimSpace(getSpecialEnv("source-address"))

	globalSyslogMu.Lock()
	if globalBootstrapApplied && dest == globalBootstrapDest && src == globalBootstrapSrc {
		globalSyslogMu.Unlock()
		return
	}
	cfg := activeLogConfig.Load()
	globalSyslogMu.Unlock()

	if dest == "" && (cfg == nil || !cfg.Syslog.Enabled) {
		return
	}
	reconcileSyslogDispatcher(cfg, os.Stderr)
}

// FlushSyslogNow forces an immediate flush pass on the global syslog
// dispatcher and waits for completion. Safe for concurrent use.
func FlushSyslogNow(ctx context.Context) error {
	globalSyslogMu.Lock()
	disp := globalSyslogDisp
	globalSyslogMu.Unlock()
	// refuse-by-default: guards ApplySystemLogConfig -- when no syslog target is configured there is no active dispatcher and nothing queued to flush.
	if disp == nil {
		return nil
	}
	return disp.flushNow(ctx)
}

// StopSyslogDispatcher cleanly stops the global syslog dispatcher and closes
// its sockets. Safe for concurrent use.
func StopSyslogDispatcher() {
	globalSyslogMu.Lock()
	old := globalSyslogDisp
	globalSyslogDisp = nil
	globalBootstrapDest = ""
	globalBootstrapSrc = ""
	globalBootstrapApplied = false
	globalSyslogMu.Unlock()
	if old != nil {
		old.Stop()
	}
	globalLogRing.syncSyslogTargets(nil)
	notifySyslogPendingHook()
}
