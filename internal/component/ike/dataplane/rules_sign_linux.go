// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "The sign that an engine uses the rules"
// Overview: rules_sign.go -- what the sign says, and who holds it

//go:build linux

package dataplane

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// rulesSignName is an abstract socket name ("@" stands for the zero octet). The kernel
	// keeps such a name for each network namespace, as it keeps the policies, and frees it
	// when the process ends, however it ends. It MUST stay the same in later releases.
	rulesSignName = "@ze-ipsec-kernel-rules"
	// kernelBackend is the name that register.go gives the backend whose rules need the sign.
	kernelBackend = "kernel"
	// rulesSignPause is the time between two tries while somebody waits for the answer.
	rulesSignPause = 50 * time.Millisecond
	// rulesSignRetry is the time between two tries of an engine that runs without the sign. It
	// MUST stay well below RulesWatch.
	rulesSignRetry = time.Second
	// zeServiceUser is the user that the packages make and that ze.service names
	// (internal/plugins/systemd/unit.go).
	zeServiceUser = "ze"
)

// RulesSign is the sign, held, or wanted by an engine that did not get it. The process that holds
// the name listens on it, because the kernel tells a program that connects who listens.
//
// It owns one goroutine, which Close ends and waits for. Without the name the goroutine tries
// for it every second. With it, it accepts and closes: a connection that nobody accepts stays in
// the queue of the socket, and a full queue would hide the holder.
type RulesSign struct {
	quit chan struct{}
	done chan struct{}

	// mu guards listener, which is nil until the name is taken.
	mu       sync.Mutex
	listener *net.UnixListener
}

func newRulesSign(listener *net.UnixListener) *RulesSign {
	return &RulesSign{quit: make(chan struct{}), done: make(chan struct{}), listener: listener}
}

func listenOnRulesSign() (*net.UnixListener, error) {
	return net.ListenUnix("unix", &net.UnixAddr{Name: rulesSignName, Net: "unix"})
}

// takeRulesSign takes the sign, and tries again until wait is over. It answers a
// RulesInUseError when another process holds it then.
func takeRulesSign(wait time.Duration) (*RulesSign, error) {
	deadline := time.Now().Add(wait)
	for {
		listener, err := listenOnRulesSign()
		if err == nil {
			s := newRulesSign(listener)
			go s.run()
			return s, nil
		}
		if !errors.Is(err, unix.EADDRINUSE) {
			return nil, fmt.Errorf("listen on the name %s: %w", rulesSignName, err)
		}
		if !time.Now().Before(deadline) {
			holder, held := findRulesHolder()
			if !held {
				// The name was given free, or is not listened on yet.
				holder = RulesHolder{}
			}
			return nil, &RulesInUseError{Holder: holder}
		}
		time.Sleep(rulesSignPause)
	}
}

// watchRulesSign answers the process that takes the sign within wait, and takes nothing.
func watchRulesSign(wait time.Duration) (holder RulesHolder, held bool) {
	deadline := time.Now().Add(wait)
	for {
		if holder, held := findRulesHolder(); held {
			return holder, true
		}
		if !time.Now().Before(deadline) {
			return RulesHolder{}, false
		}
		time.Sleep(rulesSignPause)
	}
}

// run is the goroutine of the sign.
func (s *RulesSign) run() {
	defer close(s.done)
	listener := s.listening()
	if listener == nil {
		listener = s.seek()
	}
	if listener == nil {
		return
	}
	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			// The process is out of descriptors, for example. The sign stays either way.
			time.Sleep(rulesSignPause)
			continue
		}
		conn.Close() //nolint:errcheck // nothing was written, and the caller has its answer
	}
}

func (s *RulesSign) listening() *net.UnixListener {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listener
}

// seek tries for the name until it has it, or answers nil once Close ends the sign.
func (s *RulesSign) seek() *net.UnixListener {
	ticker := time.NewTicker(rulesSignRetry)
	defer ticker.Stop()
	for {
		select {
		case <-s.quit:
			return nil
		case <-ticker.C:
		}
		if s.take() {
			return s.listening()
		}
	}
}

// take tries for the name once, and reports whether this process has it. After Close, and on a
// nil sign, it takes nothing. The goroutine listens on what another caller took within a second,
// and until then the kernel keeps those that connect in the queue of the socket.
func (s *RulesSign) take() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return true
	}
	select {
	case <-s.quit:
		return false
	default:
	}
	listener, err := listenOnRulesSign()
	// refuse-by-default: guards rulesInUseLocked -- false is "not ours", and the caller asks who has it. AwaitRulesSign logged why, once
	if err != nil {
		return false
	}
	s.listener = listener
	slogutil.Logger("ike.dataplane").Info("ike: Ze has the sign that it uses the kernel's IPsec rules, so no command takes them out")
	return true
}

// Close gives the sign back, or ends the tries for it, and returns when the goroutine has ended.
// It does nothing on nil. It MUST be called once.
func (s *RulesSign) Close() {
	if s == nil {
		return
	}
	// Before the lock, so that take sees it when this finds no listener yet.
	close(s.quit)
	if listener := s.listening(); listener != nil {
		listener.Close() //nolint:errcheck // the kernel frees the name with the descriptor
	}
	<-s.done
}

// findRulesHolder asks who holds the sign, and takes nothing.
func findRulesHolder() (holder RulesHolder, held bool) {
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(context.Background(), "unix", rulesSignName)
	if errors.Is(err, unix.ECONNREFUSED) {
		return RulesHolder{}, false
	}
	// refuse-by-default: guards takeRulesSign -- somebody has the name and does not answer, which is a holder that nobody can name
	if err != nil {
		return RulesHolder{}, true
	}
	defer conn.Close() //nolint:errcheck // the answer was read
	cred, err := peerCredentials(conn)
	// refuse-by-default: guards takeRulesSign -- a holder that the kernel does not name is still a holder, and the zero RulesHolder says that nobody can name it
	if err != nil {
		return RulesHolder{}, true
	}
	return describeHolder(int(cred.Pid), cred.Uid), true
}

// peerCredentials asks the kernel which process and user listen at the other end.
func peerCredentials(conn net.Conn) (*unix.Ucred, error) {
	stream, ok := conn.(*net.UnixConn)
	if !ok {
		panic("BUG: a dial of a unix socket answered another connection")
	}
	raw, err := stream.SyscallConn()
	if err != nil {
		return nil, err
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return nil, err
	}
	return cred, credErr
}

func describeHolder(pid int, uid uint32) RulesHolder {
	var number textbuf.Buffer
	h := RulesHolder{PID: pid, User: number.Uint32(uid).String()}
	if u, err := user.LookupId(h.User); err == nil {
		h.User = u.Username
	}
	if pid > 0 {
		if name, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm"); err == nil {
			h.Process = strings.TrimSpace(string(name))
		}
	}
	switch {
	case uid == 0, int(uid) == os.Geteuid(), h.User == zeServiceUser:
		h.Trusted = true
	case h.User == privilege.DropConfigFromEnv().User:
		h.Trusted = true
	}
	return h
}

// AwaitRulesSign takes the sign for an engine that is about to load backend, and waits up to
// wait for another holder. When that one still has it, the answer is a sign that goes on trying
// by itself, and the log says so. It answers nil when the rules of backend need no sign. The
// caller MUST give the sign to the backend, or close it.
func AwaitRulesSign(backend string, wait time.Duration) *RulesSign {
	if backend != kernelBackend {
		return nil
	}
	sign, err := takeRulesSign(wait)
	if err == nil {
		return sign
	}
	// Beside another Ze the takeover waits, and says so itself (rulesInUseLocked).
	inUse, held := errors.AsType[*RulesInUseError](err)
	if !held || !inUse.Holder.Trusted {
		slogutil.Logger("ike.dataplane").Warn(
			"ike: Ze runs IPsec without the sign that it uses the kernel's IPsec rules, because another process has it or the host refuses it. "+
				"The tunnels work, and Ze tries for the sign every second until it has it. Stop that process if it is no Ze",
			"code", codeDoctorIPsecOldRulesKept, "error", err, "fix", "ze doctor")
	}
	sign = newRulesSign(nil)
	go sign.run()
	return sign
}

// taken reports whether this process has the name. A nil sign has none.
func (s *RulesSign) taken() bool { return s != nil && s.listening() != nil }

// SignRules implements RulesSigner.
func (b *xfrmBackend) SignRules(sign *RulesSign) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sign = sign
}
