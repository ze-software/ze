// Design: docs/architecture/config/environment.md — structured logging utilities
// Related: slogutil.go — createHandler selects this handler for backend syslog

package slogutil

import (
	"context"
	"errors"
	"fmt"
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
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network/source"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// envKeySyslogFacility is the facility every syslog record goes out on unless
// a ze.log.syslog.<subsystem> key names another one for its subsystem.
const envKeySyslogFacility = "ze.log.syslog.facility"

// envPrefixSyslog is the prefix of the per-subsystem facility keys. The
// config container environment/log/syslog maps onto it: the facility leaf to
// envKeySyslogFacility, and any other name to ze.log.syslog.<subsystem>.
const envPrefixSyslog = "ze.log.syslog."

// syslogFacilityDefault is the facility used while no key names one.
const syslogFacilityDefault = "daemon"

var (
	_ = env.MustRegister(env.EnvEntry{Key: envKeySyslogFacility, Type: envTypeString, Default: syslogFacilityDefault, Description: "Syslog facility for every subsystem no ze.log.syslog.<subsystem> key maps, one of " + strings.Join(FacilityNames(), ", ")})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.log.syslog.<subsystem>", Type: envTypeString, Description: "Syslog facility for one subsystem and its children (e.g. ze.log.syslog.bgp=local7)", Private: true})
)

// syslogFacilities is the one place Go names the syslog facilities an
// operator can choose: each word selects the facility bits of the priority
// the syslog writer sends. The environment/log/syslog/facility leaf of
// ze-hub-conf.yang offers the same words, and internal/component/config holds
// the two together in TestLogSyslogFacilityLeafMatchesSlogutil, because this
// package sits under the model and cannot read it (ai/rules/principles.md).
// enumeration: gated by internal/component/config:TestLogSyslogFacilityLeafMatchesSlogutil.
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

// facilityFor answers the facility a subsystem's records go out on. It walks
// ze.log.syslog.<subsystem> from the most specific name to the shortest, the
// way getLogEnv walks levels, so bgp covers bgp.server until bgp.server is
// named too, and answers ze.log.syslog.facility when no name matches. A word
// ApplyLogConfig would refuse can still arrive from the OS environment: the
// warning names it and the walk goes on to the next, shorter key.
func facilityFor(subsystem string) syslog.Priority {
	parts := strings.Split(subsystem, ".")
	var tb textbuf.Buffer
	for i := len(parts); i > 0; i-- {
		key := tb.Reset().Str(envPrefixSyslog).Join(parts[:i], ".").String()
		if facility, ok := facilityFromEnv(key); ok {
			return facility
		}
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
	case backendStdout, backendStderr, backendSyslog:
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
		hostname = "localhost"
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
	var tb textbuf.Buffer
	tb.Byte('<').Int(int64(pri)).Byte('>').
		Str(time.Now().Format(time.Stamp)).Byte(' ').
		Str(w.hostname).Byte(' ').
		Str(w.tag).Byte('[').Int(int64(w.pid)).Str("]: ").
		Str(msg)
	if !strings.HasSuffix(msg, "\n") {
		tb.Byte('\n')
	}
	packet := []byte(tb.String())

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

func dialSyslogUDPConn(addr string, src source.SourceAddress) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("syslog destination %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		var r net.Resolver
		port, err = r.LookupPort(context.Background(), "udp", portText)
		if err != nil {
			return nil, fmt.Errorf("syslog destination %q: invalid port %q: %w", addr, portText, err)
		}
	}
	if port < 1 {
		return nil, fmt.Errorf("syslog destination %q: port %d out of range", addr, port)
	}
	if port > 65535 {
		return nil, fmt.Errorf("syslog destination %q: port %d out of range", addr, port)
	}

	if dst, parseErr := netip.ParseAddr(host); parseErr == nil {
		unmapped := dst.Unmap()
		if err := source.CheckSourceFamily(src, unmapped.String()); err != nil {
			return nil, err
		}
		nw := "udp4"
		if unmapped.Is6() {
			nw = "udp6"
		}
		return source.DialUDP(nw, src, &net.UDPAddr{IP: unmapped.AsSlice(), Port: port})
	}

	ips, err := net.DefaultResolver.LookupIPAddr(context.Background(), host)
	if err != nil {
		return nil, fmt.Errorf("syslog destination %q: resolve %q: %w", addr, host, err)
	}
	var lastErr error
	matched := 0
	for _, resolved := range ips {
		dst, ok := netip.AddrFromSlice(resolved.IP)
		if !ok {
			continue
		}
		unmapped := dst.Unmap()
		if err := source.CheckSourceFamily(src, unmapped.String()); err != nil {
			continue
		}
		matched++
		nw := "udp4"
		if unmapped.Is6() {
			nw = "udp6"
		}
		conn, dialErr := source.DialUDP(nw, src, &net.UDPAddr{IP: unmapped.AsSlice(), Port: port})
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if matched == 0 {
		return nil, fmt.Errorf("%w: syslog destination %q resolved no addresses matching source-address %s",
			source.ErrSourceFamilyMismatch, addr, src)
	}
	return nil, lastErr
}

// syslogSeverityWriter is implemented by both *syslog.Writer and *SyslogUDPWriter.
type syslogSeverityWriter interface {
	Debug(m string) error
	Info(m string) error
	Warning(m string) error
	Err(m string) error
}

// newSyslogHandler creates the syslog handler for one subsystem. It reads
// ze.log.destination for the address, ze.log.source-address for a host
// destination, and facilityFor for the facility, and gives each record the
// syslog severity of its slog level. It opens no network socket for a host
// destination without a usable source and falls back to stderr when dialing
// fails or the source is unusable.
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
		// Fall back to stderr on error.
		return slog.NewTextHandler(os.Stderr, opts)
	}

	return newSeverityHandler(w, opts)
}

// severityHandler sends each record at the syslog severity of its slog level.
// A syslog writer's Write sends at the one priority it was dialed with, so a
// handler that wrote every record through it reported an error as info, and a
// collector that selects by severity could not tell them apart. It holds one
// text handler per severity, each writing through the writer method of that
// severity, and Handle picks the one for the record's level. Safe for
// concurrent use: each text handler serializes its own writes, and the
// syslog writer serializes the connection.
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
