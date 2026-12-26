// Design: docs/architecture/bfd.md -- a listener follows the VRF device of its instance
// Related: listener_open.go -- openListener, noteWaiting, refuseAbsentDevice
// Related: listener_set_test.go -- requireZeBanner, requireRefused and freePort

package ssh

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	corenetwork "github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// inMgmt is the listener of these tests in the network instance mgmt. The host of the test has
// no such address: vrfHost opens a loopback socket for it.
const inMgmt = "192.0.2.10:22"

// defaultListeners names each address in the default network instance.
func defaultListeners(addrs ...string) []vrfnet.Endpoint {
	return corenetwork.DefaultInstanceEndpoints(addrs)
}

// mgmtListener is a listener at address in the network instance mgmt.
func mgmtListener(t *testing.T, address string) vrfnet.Endpoint {
	t.Helper()
	scope, err := networkinstance.NamedScope("mgmt")
	require.NoError(t, err)
	endpoint, err := vrfnet.NewEndpoint(scope, address)
	require.NoError(t, err)
	return endpoint
}

// instanceLog collects the log. The worker of the follower writes to it too.
type instanceLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *instanceLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

// linesWith answers each line of the log that holds text.
func (l *instanceLog) linesWith(text string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var found []string
	for line := range strings.SplitSeq(l.text.String(), "\n") {
		if strings.Contains(line, text) {
			found = append(found, line)
		}
	}
	return found
}

// instanceSocket is a loopback socket that says it has the address that was asked for.
type instanceSocket struct {
	net.Listener
	address netip.AddrPort
}

func (s instanceSocket) Addr() net.Addr { return net.TCPAddrFromAddrPort(s.address) }

// vrfHost is a host with one VRF device, mgmt, which a test makes. A socket in mgmt is a
// loopback socket on a port that the system chose, and opened gets its address.
type vrfHost struct {
	follower *vrffollow.Follower
	opened   chan string

	mu    sync.Mutex
	index int // of mgmt, 0 while it does not exist
}

func newVRFHost(t *testing.T, index int) *vrfHost {
	t.Helper()
	h := &vrfHost{opened: make(chan string, 16), index: index}
	h.follower = vrffollow.NewFollower(vrffollow.FollowerInputs{
		Clock:  clock.RealClock{},
		Links:  h.links,
		Looked: func(error) {},
		Unread: func(error) {},
	})
	t.Cleanup(h.follower.Start())
	return h
}

func (h *vrfHost) links() (map[string]int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.index == 0 {
		return map[string]int{}, nil
	}
	return map[string]int{"mgmt": h.index}, nil
}

// makeDevice gives mgmt an index and tells the follower to look.
func (h *vrfHost) makeDevice(index int) {
	h.mu.Lock()
	h.index = index
	h.mu.Unlock()
	h.follower.Look()
}

func (h *vrfHost) open(ctx context.Context, device, network, address string) (net.Listener, error) {
	if device == "" {
		return vrfnet.Listen(ctx, device, network, address)
	}
	asked, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	socket, err := (&net.ListenConfig{}).Listen(ctx, network, "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h.opened <- socket.Addr().String()
	return instanceSocket{Listener: socket, address: asked}, nil
}

// dialable answers where the next socket in mgmt can be reached.
func (h *vrfHost) dialable(t *testing.T) string {
	t.Helper()
	select {
	case address := <-h.opened:
		return address
	case <-time.After(10 * time.Second):
		t.Fatal("no socket was opened in the network instance mgmt")
		return ""
	}
}

// startServer starts a server with these listeners on h, and stops it at cleanup.
func (h *vrfHost) startServer(t *testing.T, endpoints ...vrfnet.Endpoint) (*Server, *instanceLog) {
	t.Helper()
	srv, err := NewServer(Config{
		Listeners: endpoints, Follower: h.follower,
		HostKeyPath: filepath.Join(t.TempDir(), "host-key"),
	})
	require.NoError(t, err)
	log := &instanceLog{}
	srv.logger = slog.New(slog.NewTextHandler(log, nil))
	srv.openSocket = h.open
	require.NoError(t, srv.Start(context.Background(), nil, nil))
	t.Cleanup(func() { assert.NoError(t, srv.Stop(context.Background())) })
	return srv, log
}

// VALIDATES: a start whose VRF device does not exist starts the server. The listener in the
// default instance answers, and the other one is reported as a listener that does not answer,
// with its instance. When the device is made, that listener answers.
// PREVENTS: a router that is unreachable because one VRF device came late, and a log that says
// a listener without a socket is listening.
//
// MUTATION: give openListeners the plain ctx in Start, and the start is refused. Drop the test
// of s.waiting.has in serveOpened, and the log says that the waiting listener listens. Drop the
// one of ListeningOn, and it answers the listener that waits.
func TestStartWaitsForItsDevice(t *testing.T) {
	host := newVRFHost(t, 0)
	main := net.JoinHostPort("127.0.0.1", freePort(t, false))
	oob := mgmtListener(t, inMgmt)
	srv, log := host.startServer(t, oob, defaultListeners(main)[0])

	requireZeBanner(t, main)
	assert.Equal(t, []string{inMgmt + " in network instance mgmt", main}, servedAddresses(srv))
	first, answers := srv.ListeningOn()
	assert.True(t, answers)
	assert.Equal(t, main, first)

	waiting := log.linesWith("SSH listener does not answer")
	require.Len(t, waiting, 1)
	assert.Contains(t, waiting[0], oob.String())
	listening := log.linesWith("SSH server listening")
	require.Len(t, listening, 1)
	assert.Contains(t, listening[0], main)

	host.makeDevice(7)
	requireZeBanner(t, host.dialable(t))
}

// VALIDATES: AC-5b, server half: a commit that adds a listener in an instance whose VRF device
// does not exist is refused. The error holds the endpoint, and its text names the address, the
// instance and the device. The server keeps the listener it had.
// PREVENTS: a commit that succeeds while nobody can reach the listener it moved, and an
// operator who loses the only access to the router.
//
// MUTATION: give vrffollow.Listen a context of vrffollow.WithWait in openListener, and the
// commit is accepted.
func TestCommitRefusesAbsentDevice(t *testing.T) {
	host := newVRFHost(t, 0)
	main := net.JoinHostPort("127.0.0.1", freePort(t, false))
	srv, _ := host.startServer(t, defaultListeners(main)...)

	err := srv.Reconfigure(t.Context(), []vrfnet.Endpoint{mgmtListener(t, inMgmt)})
	require.ErrorIs(t, err, vrffollow.ErrNoDevice)
	require.ErrorContains(t, err, inMgmt+" in network instance mgmt")
	require.ErrorContains(t, err, "VRF device mgmt does not exist")
	assert.Equal(t, []string{main}, servedAddresses(srv))
	requireZeBanner(t, main)
}

// VALIDATES: a commit that changes another listener leaves the one that waits for its device
// alone: it is accepted, and the waiting listener answers when the device is made.
// PREVENTS: a router whose VRF device is lost that refuses every change of its SSH listeners,
// and a listener that no device ever opens again after such a commit.
//
// MUTATION: open every endpoint of target in Reconfigure, the kept ones too, and the commit is
// refused because the device does not exist.
func TestReloadKeepsWaitingListener(t *testing.T) {
	host := newVRFHost(t, 0)
	before := net.JoinHostPort("127.0.0.1", freePort(t, false))
	oob := mgmtListener(t, inMgmt)
	srv, _ := host.startServer(t, oob, defaultListeners(before)[0])
	after := net.JoinHostPort("127.0.0.1", freePort(t, false))

	require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{oob, defaultListeners(after)[0]}))
	assert.Equal(t, []string{oob.String(), after}, servedAddresses(srv))
	requireZeBanner(t, after)
	requireRefused(t, before)

	host.makeDevice(7)
	requireZeBanner(t, host.dialable(t))
}

// VALIDATES: AC-6, server half: a listener that keeps its address and changes its instance
// moves, to a named instance and back. After each move only the new one answers.
// PREVENTS: a commit that leaves SSH open in the instance it was taken out of.
//
// MUTATION: in Reconfigure do not close what remains in current, and the listener of the old
// instance still answers.
func TestListenerMovesBetweenInstances(t *testing.T) {
	host := newVRFHost(t, 7)
	address := net.JoinHostPort("127.0.0.1", freePort(t, false))
	srv, _ := host.startServer(t, defaultListeners(address)...)

	require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{mgmtListener(t, address)}))
	assert.Equal(t, []string{address + " in network instance mgmt"}, servedAddresses(srv))
	inInstance := host.dialable(t)
	requireZeBanner(t, inInstance)
	requireRefused(t, address)

	require.NoError(t, srv.Reconfigure(t.Context(), defaultListeners(address)))
	assert.Equal(t, []string{address}, servedAddresses(srv))
	requireZeBanner(t, address)
	requireRefused(t, inInstance)
}

// VALIDATES: AC-5a -- a waiting SSH listener whose VRF device is absent raises
// doctor-listener-instance-device on the report bus with the shared
// networkinstance.MissingDeviceFix(), and clears the finding both when the
// device returns and when the server stops while still waiting.
// PREVENTS: a lost VRF device failing to appear in `ze show doctor` / `show
// warnings`, disagreeing with doctor-instance-device on the fix text, or
// leaving a stale report-bus warning after recovery or shutdown.
func TestWaitingListenerRaisesAndClearsReportBus(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	host := newVRFHost(t, 0)
	oob := mgmtListener(t, inMgmt)
	_, log := host.startServer(t, oob)

	// Missing device raises doctor-listener-instance-device with MissingDeviceFix.
	warnings := report.Warnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, componentSSH, warnings[0].Source)
	assert.Equal(t, "mgmt", warnings[0].NetworkInstance)
	assert.Equal(t, vrffollow.CodeListenerInstanceDevice, warnings[0].Code)
	assert.Equal(t, networkinstance.MissingDeviceFix(), warnings[0].Fix)
	assert.Contains(t, warnings[0].Message, "VRF device mgmt does not exist")
	assert.Contains(t, warnings[0].Message, "never answers in the main router")

	// AC-20: starting SSH in named network instances only logs doctor-ssh-no-default-listener.
	noDefault := log.linesWith(CodeSSHNoDefaultListener)
	require.Len(t, noDefault, 1)
	assert.Contains(t, noDefault[0], fixSSHDefaultListener)

	// Device returns: socket opens and report-bus finding clears.
	host.makeDevice(7)
	requireZeBanner(t, host.dialable(t))
	require.Eventually(t, func() bool {
		return len(report.Warnings()) == 0
	}, 5*time.Second, 10*time.Millisecond, "waiting warning should clear once VRF device returns")

	// Closing a server while a listener is still waiting also clears the finding.
	host2 := newVRFHost(t, 0)
	srv2, err := NewServer(Config{
		Listeners:   []vrfnet.Endpoint{oob},
		Follower:    host2.follower,
		HostKeyPath: filepath.Join(t.TempDir(), "host-key"),
	})
	require.NoError(t, err)
	srv2.openSocket = host2.open
	require.NoError(t, srv2.Start(context.Background(), nil, nil))
	require.Len(t, report.Warnings(), 1)
	require.NoError(t, srv2.Stop(context.Background()))
	assert.Empty(t, report.Warnings())
}
