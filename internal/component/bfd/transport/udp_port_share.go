// Design: docs/architecture/bfd.md -- one port, one socket per network instance
// Related: udp.go -- UDP.Start binds through boundPorts.bind
// Related: udp_linux.go -- setPortSharing, the socket option behind a shared bind

package transport

import (
	"errors"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"syscall"
)

// PortSharedCode is the doctor code of a BFD port that stays open to other programs, because
// Ze could not clear SO_REUSEADDR after a shared bind. The bfd plugin describes it and
// registers it as an event code.
const PortSharedCode = "doctor-bfd-port-shared"

// portSharedFix opens every BFD socket again, without the option.
const portSharedFix = "ze request restart"

// errNoIssueReporter answers a raise of a transport that got no IssueReporter.
var errNoIssueReporter = errors.New("bfd: no report-bus reporter is installed on the transport")

// IssueReporter takes the error events of a transport. An engine.IssueReporter is one.
type IssueReporter interface {
	RaiseError(code, subject, message, fix string, failed func(error)) error
}

// warnPortShared logs and raises that a socket on port kept SO_REUSEADDR.
func warnPortShared(issues IssueReporter, port uint16, cause error) {
	const effect = "a second BFD daemon on this host can take packets of this one without an error"
	number := strconv.Itoa(int(port))
	raiseErr := errNoIssueReporter
	if issues != nil {
		raiseErr = issues.RaiseError(PortSharedCode, "udp port "+number,
			"BFD UDP port "+number+" stays open to other programs, so "+effect+": "+cause.Error(), portSharedFix,
			func(err error) {
				transportLog().Warn("bfd: the daemon did not take the report of a UDP port that stays open to other programs",
					"port", port, "err", err, "fix", portSharedFix, "code", PortSharedCode)
			})
	}
	report := slog.String("report", "queued")
	if raiseErr != nil {
		report = slog.Any("report-error", raiseErr)
	}
	transportLog().Warn("bfd: UDP port stays open to other programs that share it",
		"port", port, "err", cause, "effect", effect, "fix", portSharedFix, "code", PortSharedCode, report)
}

// boundPort is what two sockets of this process can contend for: one UDP port
// of one address family.
type boundPort struct {
	v6   bool
	port uint16
}

// portTable records the open sockets of every UDP transport in this process.
//
// The kernel refuses a bind when a socket bound to no device holds the port,
// and refuses one bound to no device when any socket holds it. So a loop of the
// default network instance and a loop of a named one exclude each other, unless
// both sockets carry SO_REUSEADDR while the second one binds. The kernel then
// hands a packet of a named instance only to the socket bound to its device.
//
// The option stays off otherwise: a second ze, or another BFD daemon, on the
// same port must still fail to start and say so.
type portTable struct {
	mu   sync.Mutex
	held map[boundPort]map[*UDP]*net.UDPConn
}

var boundPorts = portTable{held: make(map[boundPort]map[*UDP]*net.UDPConn)}

// port answers the table key of u.
func (u *UDP) port() boundPort {
	addr := u.Bind.Addr()
	return boundPort{v6: addr.Is6() && !addr.Is4In6(), port: u.Bind.Port()}
}

// bind opens the socket of u with listen and records it. listen gets true when
// the socket has to carry SO_REUSEADDR. That happens only after a bind without
// it was refused, and only when this process holds the port for other devices.
func (t *portTable) bind(u *UDP, listen func(share bool) (*net.UDPConn, error)) (*net.UDPConn, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	key := u.port()
	conn, err := listen(false)
	if err != nil {
		if !errors.Is(err, syscall.EADDRINUSE) {
			return nil, err
		}
		if !t.heldForOtherDevices(key, u.Device) {
			return nil, err
		}
		conn, err = t.bindShared(u, listen)
		if err != nil {
			return nil, err
		}
	}
	if t.held[key] == nil {
		t.held[key] = make(map[*UDP]*net.UDPConn)
	}
	t.held[key][u] = conn
	return conn, nil
}

// heldForOtherDevices reports whether this process holds key, and only for
// devices other than device. Two sockets on one device would split the packets
// of one instance between them, so that bind stays refused.
func (t *portTable) heldForOtherDevices(key boundPort, device string) bool {
	for u := range t.held[key] {
		if u.Device == device {
			return false
		}
	}
	return len(t.held[key]) > 0
}

// bindShared runs listen(true), which opens the socket of u, while every socket
// this process holds on that port carries SO_REUSEADDR too, and takes the option
// off all of them afterwards. The caller MUST hold u.mu.
func (t *portTable) bindShared(u *UDP, listen func(share bool) (*net.UDPConn, error)) (conn *net.UDPConn, err error) {
	key := u.port()
	var shared []*net.UDPConn
	defer func() {
		if conn != nil {
			shared = append(shared, conn)
		}
		for _, held := range shared {
			if resetErr := sharePort(held, false); resetErr != nil {
				warnPortShared(u.issues, key.port, resetErr)
			}
		}
	}()
	for _, held := range t.held[key] {
		if err := sharePort(held, true); err != nil {
			return nil, err
		}
		shared = append(shared, held)
	}
	return listen(true)
}

// release forgets the socket of u. The caller closes it after this returns.
func (t *portTable) release(u *UDP) {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := u.port()
	delete(t.held[key], u)
	if len(t.held[key]) == 0 {
		delete(t.held, key)
	}
}

// sharePort sets or clears SO_REUSEADDR on an open socket.
func sharePort(conn *net.UDPConn, on bool) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	return setPortSharing(raw, on)
}
