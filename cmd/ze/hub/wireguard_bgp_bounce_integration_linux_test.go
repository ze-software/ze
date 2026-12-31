//go:build integration && linux && ze_bgp

// Design: docs/architecture/iface/management.md -- restoring configured IPv6 addresses.
// Related: ../../internal/component/iface/wireguard_address_integration_linux_test.go -- WireGuard address restoration.

package hub

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/doctor"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	wgBounceIfaceName     = "wg142"
	wgBouncePeerIfaceName = "wgpeer"
	wgBounceZeUnderlay    = "10.253.0.1/30"
	wgBouncePeerUnderlay  = "10.253.0.2/30"
	wgBounceZePort        = 51813
	wgBouncePeerPort      = 51814
	wgBounceZeBGPPort     = 17951
	wgBounceZePrefix      = "2001:db8:253:3::/127"
	wgBouncePeerPrefix    = "2001:db8:253:3::1/127"
	wgBounceZeAddr        = "2001:db8:253:3::"
	wgBouncePeerAddr      = "2001:db8:253:3::1"
	wgBounceRoutePrefix   = "2001:db8:51::/48"
)

type wireguardBGPSessionEvent struct {
	remote netip.Addr
	done   <-chan error
}

// VALIDATES: an eBGP session over a Ze-managed WireGuard IPv6 /127 tunnel
// drops when Linux removes the IPv6 address during an administrative down/up
// cycle, and re-establishes with its listener and route advertisement intact
// once Ze restores the static IPv6 address with no SIGHUP or daemon restart.
// PREVENTS: issue #51, where a bounced WireGuard interface left BGP stuck in
// connecting and doctor reporting the missing address and occupied ports.
func TestIntegrationWireguardBGPSessionReestablishesAfterAdminBounce(t *testing.T) {
	if !userns.Enter(t) {
		return
	}

	zeKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate Ze WireGuard key: %v", err)
	}
	peerKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate peer WireGuard key: %v", err)
	}

	peerListener := setupWireguardBGPPeerNamespace(t, zeKey.PublicKey(), peerKey)
	peerTCPAddr, ok := peerListener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("peer BGP listener has address type %T, want *net.TCPAddr", peerListener.Addr())
	}

	peerCtx, cancelPeer := context.WithCancel(t.Context())
	establishedCh, stopPeer := startWireguardBGPRemotePeer(t, peerCtx, peerListener, netip.MustParseAddr(wgBounceZeAddr))
	defer func() {
		cancelPeer()
		stopPeer()
	}()

	configText := fmt.Sprintf(`
interface {
    backend kernel;
    wireguard %s {
        private-key "%s";
        listen-port %d;
        peer remote {
            public-key "%s";
            endpoint {
                ip 10.253.0.2;
                port %d;
            }
            allowed-ips [ %s ];
        }
        unit 0 {
            ipv6 {
                address [ %s ];
            }
        }
    }
}
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65001;
        }
    }
    peer wg-remote {
        connection {
            local {
                ip %s;
                port %d;
            }
            remote {
                ip %s;
                port %d;
            }
        }
        session {
            asn {
                remote 65002;
            }
            family {
                ipv6/unicast {
                    prefix {
                        maximum 1000;
                    }
                }
            }
            capability {
                graceful-restart disable;
            }
        }
        timer {
            receive-hold-time 6;
        }
        filter {
            export {
                final accept;
            }
        }
        update {
            attribute {
                origin igp;
                next-hop self;
            }
            nlri {
                ipv6/unicast add %s;
            }
        }
    }
}
`,
		wgBounceIfaceName, zeKey.String(), wgBounceZePort, peerKey.PublicKey().String(), wgBouncePeerPort,
		wgBounceZePrefix, wgBounceZePrefix,
		wgBounceZeAddr, wgBounceZeBGPPort, wgBouncePeerAddr, peerTCPAddr.Port,
		wgBounceRoutePrefix,
	)

	store := storage.CreateMemory()
	t.Cleanup(func() { _ = store.Close() }) //nolint:errcheck // Test cleanup closes in-memory store.
	if err := store.WriteFile(resolve.DefaultConfigName, []byte(configText), 0o600); err != nil {
		t.Fatalf("write daemon config to memory store: %v", err)
	}
	t.Cleanup(doctor.SetDaemonStore(store))

	bgpReactor := startWireguardBGPHub(t, configText, store)

	wgLink, err := netlink.LinkByName(wgBounceIfaceName)
	if err != nil {
		t.Fatalf("find Ze-configured WireGuard device %s: %v", wgBounceIfaceName, err)
	}
	zePrefix := netip.MustParsePrefix(wgBounceZePrefix)

	awaitWGPrefixUsable(t, wgLink, zePrefix, 10*time.Second)
	first := awaitWGPeerHandshake(t, establishedCh, 20*time.Second, "initial BGP establishment")
	firstPeer := awaitZePeerState(t, bgpReactor, zePlugin.PeerStateEstablished, 10*time.Second)
	awaitKernelTCP6Listener(t, wgBounceZeBGPPort, true, 10*time.Second)
	t.Logf("initial BGP established over %s (connection-id=%d, source=%v)", wgBounceIfaceName, firstPeer.ConnectionID, first.remote)

	// Bounce wg142 administratively down and wait until Linux removes the /127
	// and the active BGP session drops out of Established.
	if err := netlink.LinkSetDown(wgLink); err != nil {
		t.Fatalf("take %s down: %v", wgBounceIfaceName, err)
	}
	if _, present := wgPrefixFlags(t, wgLink, zePrefix); present {
		t.Fatalf("Linux retained %s while %s was down, so restoration was not exercised", zePrefix, wgBounceIfaceName)
	}
	awaitKernelTCP6Listener(t, wgBounceZeBGPPort, false, 10*time.Second)
	awaitZePeerNotEstablished(t, bgpReactor, 15*time.Second)
	select {
	case err := <-first.done:
		t.Logf("initial remote BGP session exited while WireGuard was down: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("remote BGP session did not exit while WireGuard was down")
	}
	if _, present := wgPrefixFlags(t, wgLink, zePrefix); present {
		t.Fatalf("%s returned while %s was still administratively down", zePrefix, wgBounceIfaceName)
	}
	t.Logf("%s down: Linux dropped %s, BGP listener stopped, and initial session exited", wgBounceIfaceName, zePrefix)

	// Bring wg142 back up with no SIGHUP or daemon restart and verify full
	// recovery: IPv6 address, BGP listener, second BGP session, route re-sync,
	// and clean daemon doctor output.
	if err := netlink.LinkSetUp(wgLink); err != nil {
		t.Fatalf("bring %s back up: %v", wgBounceIfaceName, err)
	}
	awaitWGPrefixUsable(t, wgLink, zePrefix, 10*time.Second)
	awaitKernelTCP6Listener(t, wgBounceZeBGPPort, true, 10*time.Second)
	second := awaitWGPeerHandshake(t, establishedCh, 25*time.Second, "BGP re-establishment after link bounce")
	if second.remote != netip.MustParseAddr(wgBounceZeAddr) {
		t.Fatalf("re-established BGP peer source = %v, want %s", second.remote, wgBounceZeAddr)
	}
	secondPeer := awaitZePeerState(t, bgpReactor, zePlugin.PeerStateEstablished, 10*time.Second)
	if secondPeer.ConnectionID != 0 && secondPeer.ConnectionID == firstPeer.ConnectionID {
		t.Fatalf("re-established BGP peer kept initial connection-id %d", firstPeer.ConnectionID)
	}
	t.Logf("BGP re-established over %s without reload (connection-id=%d, source=%v)", wgBounceIfaceName, secondPeer.ConnectionID, second.remote)

	assertDaemonDoctorCleanAfterWireguardBounce(t)
}

// setupWireguardBGPPeerNamespace creates a peer network namespace joined to
// Ze's namespace by a veth underlay, configures the remote WireGuard tunnel
// end with 2001:db8:253:3::1/127, and opens a TCP6 BGP listener inside it.
func setupWireguardBGPPeerNamespace(t *testing.T, zePubKey, peerPrivKey wgtypes.Key) net.Listener {
	t.Helper()
	runtime.LockOSThread()
	zeNS, err := netns.Get()
	if err != nil {
		runtime.UnlockOSThread()
		t.Fatalf("read Ze network namespace: %v", err)
	}
	defer func() {
		if setErr := netns.Set(zeNS); setErr != nil {
			t.Errorf("restore Ze network namespace: %v", setErr)
		}
		if closeErr := zeNS.Close(); closeErr != nil {
			t.Errorf("close Ze network namespace handle: %v", closeErr)
		}
		runtime.UnlockOSThread()
	}()

	peerNS, err := netns.New()
	if err != nil {
		t.Fatalf("create peer network namespace: %v", err)
	}
	t.Cleanup(func() { _ = peerNS.Close() }) //nolint:errcheck // Test cleanup closes peer netns handle.

	// netns.New switched this OS thread into peerNS. Create the veth pair here
	// with the Ze end placed into zeNS.
	veth := &netlink.Veth{
		Name:          "wg-bgp-peer",
		PeerName:      "wg-bgp-ze",
		PeerNamespace: netlink.NsFd(int(zeNS)),
	}
	if err := netlink.LinkAdd(veth); err != nil {
		t.Fatalf("create underlay veth pair: %v", err)
	}
	peerUnderlayLink, err := netlink.LinkByName("wg-bgp-peer")
	if err != nil {
		t.Fatalf("find peer underlay veth: %v", err)
	}
	peerUnderlayAddr, err := netlink.ParseAddr(wgBouncePeerUnderlay)
	if err != nil {
		t.Fatalf("parse peer underlay address: %v", err)
	}
	if err := netlink.AddrAdd(peerUnderlayLink, peerUnderlayAddr); err != nil {
		t.Fatalf("add peer underlay address: %v", err)
	}
	if err := netlink.LinkSetUp(peerUnderlayLink); err != nil {
		t.Fatalf("bring peer underlay up: %v", err)
	}
	loLink, err := netlink.LinkByName("lo")
	if err != nil {
		t.Fatalf("find peer loopback: %v", err)
	}
	if err := netlink.LinkSetUp(loLink); err != nil {
		t.Fatalf("bring peer loopback up: %v", err)
	}

	wgPeer := &netlink.Wireguard{Name: wgBouncePeerIfaceName}
	if err := netlink.LinkAdd(wgPeer); err != nil {
		t.Fatalf("create peer WireGuard device: %v", err)
	}
	wgClient, err := wgctrl.New()
	if err != nil {
		t.Fatalf("open peer wgctrl client: %v", err)
	}
	listenPort := wgBouncePeerPort
	_, allowedNet, err := net.ParseCIDR(wgBounceZePrefix)
	if err != nil {
		_ = wgClient.Close() //nolint:errcheck // Fatal follows immediately.
		t.Fatalf("parse allowed IPv6 prefix: %v", err)
	}
	cfg := wgtypes.Config{
		PrivateKey:   &peerPrivKey,
		ListenPort:   &listenPort,
		ReplacePeers: true,
		Peers: []wgtypes.PeerConfig{{
			PublicKey:         zePubKey,
			Endpoint:          &net.UDPAddr{IP: net.ParseIP("10.253.0.1"), Port: wgBounceZePort},
			AllowedIPs:        []net.IPNet{*allowedNet},
			ReplaceAllowedIPs: true,
		}},
	}
	if err := wgClient.ConfigureDevice(wgBouncePeerIfaceName, cfg); err != nil {
		_ = wgClient.Close() //nolint:errcheck // Fatal follows immediately.
		t.Fatalf("configure peer WireGuard device: %v", err)
	}
	if err := wgClient.Close(); err != nil {
		t.Fatalf("close peer wgctrl client: %v", err)
	}
	wgPeerLink, err := netlink.LinkByName(wgBouncePeerIfaceName)
	if err != nil {
		t.Fatalf("find peer WireGuard link: %v", err)
	}
	peerPrefix := netip.MustParsePrefix(wgBouncePeerPrefix)
	peerAddr := &netlink.Addr{
		IPNet: &net.IPNet{IP: peerPrefix.Addr().AsSlice(), Mask: net.CIDRMask(peerPrefix.Bits(), 128)},
		Flags: unix.IFA_F_NODAD,
	}
	if err := netlink.AddrAdd(wgPeerLink, peerAddr); err != nil {
		t.Fatalf("add peer WireGuard IPv6 address: %v", err)
	}
	if err := netlink.LinkSetUp(wgPeerLink); err != nil {
		t.Fatalf("bring peer WireGuard link up: %v", err)
	}

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp6", net.JoinHostPort(wgBouncePeerAddr, "0"))
	if err != nil {
		t.Fatalf("listen for BGP in peer namespace: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() }) //nolint:errcheck // Test cleanup closes peer listener.

	if err := netns.Set(zeNS); err != nil {
		t.Fatalf("switch back to Ze namespace: %v", err)
	}
	zeUnderlayLink, err := netlink.LinkByName("wg-bgp-ze")
	if err != nil {
		t.Fatalf("find Ze underlay veth: %v", err)
	}
	zeUnderlayAddr, err := netlink.ParseAddr(wgBounceZeUnderlay)
	if err != nil {
		t.Fatalf("parse Ze underlay address: %v", err)
	}
	if err := netlink.AddrAdd(zeUnderlayLink, zeUnderlayAddr); err != nil {
		t.Fatalf("add Ze underlay address: %v", err)
	}
	if err := netlink.LinkSetUp(zeUnderlayLink); err != nil {
		t.Fatalf("bring Ze underlay up: %v", err)
	}
	return listener
}

// startWireguardBGPRemotePeer accepts TCP6 connections on the peer namespace
// listener and runs a real passive BGP Session for each one. It emits an event
// once the session receives Ze's advertised IPv6 prefix over WireGuard.
func startWireguardBGPRemotePeer(
	t *testing.T,
	ctx context.Context,
	listener net.Listener,
	expectedSource netip.Addr,
) (<-chan wireguardBGPSessionEvent, func()) {
	t.Helper()
	events := make(chan wireguardBGPSessionEvent, 8)
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				runWireguardBGPRemoteSession(ctx, conn, expectedSource, events)
			})
		}
	})
	stop := func() {
		_ = listener.Close() //nolint:errcheck // Listener may already be closed by cleanup.
		wg.Wait()
	}
	return events, stop
}

func runWireguardBGPRemoteSession(
	ctx context.Context,
	conn net.Conn,
	expectedSource netip.Addr,
	events chan<- wireguardBGPSessionEvent,
) {
	defer func() { _ = conn.Close() }() //nolint:errcheck // Session may already have closed conn.
	tcpRemote, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return
	}
	source := tcpRemote.AddrPort().Addr().Unmap()
	settings := reactor.NewPeerSettings(expectedSource, 65002, 65001, 0xc0000202)
	settings.Connection = reactor.ConnectionPassive
	settings.ReceiveHoldTime = 6 * time.Second
	settings.Capabilities = []capability.Capability{&capability.Multiprotocol{AFI: 2, SAFI: 1}}

	session := reactor.NewSession(settings)
	done := make(chan error, 1)
	var reported sync.Once
	// 2001:db8:51::/48 encoded as MP_REACH_NLRI prefix length (48 = 0x30) + 6 octets.
	wantPrefix := []byte{0x30, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x51}
	session.SetMessageCallback(func(_ *reactor.Session, _ netip.Addr, kind msgtype.MessageType, body []byte,
		_ *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection,
		_ reactor.BufHandle, _ map[string]any, _ string, _ uint64) bool {
		if direction != rpc.DirectionReceived {
			return false
		}
		if kind != msgtype.TypeUPDATE {
			return false
		}
		if !updateCarriesIPv6Prefix(body, wantPrefix) {
			return false
		}
		reported.Do(func() {
			select {
			case events <- wireguardBGPSessionEvent{remote: source, done: done}:
			case <-ctx.Done():
			}
		})
		return false
	})
	if err := session.Start(); err != nil {
		done <- err
		return
	}
	if err := session.Accept(conn); err != nil {
		done <- err
		return
	}
	done <- session.Run(ctx)
}

func updateCarriesIPv6Prefix(body, wantPrefix []byte) bool {
	if len(body) < 4 {
		return false
	}
	withdrawn := int(binary.BigEndian.Uint16(body[:2]))
	if 4+withdrawn > len(body) {
		return false
	}
	attrLen := int(binary.BigEndian.Uint16(body[2+withdrawn : 4+withdrawn]))
	attrsStart := 4 + withdrawn
	if attrsStart+attrLen > len(body) {
		return false
	}
	attrs := body[attrsStart : attrsStart+attrLen]
	for len(attrs) >= 3 {
		flags := attrs[0]
		code := attrs[1]
		header := 3
		size := int(attrs[2])
		if flags&0x10 != 0 {
			if len(attrs) < 4 {
				return false
			}
			header = 4
			size = int(binary.BigEndian.Uint16(attrs[2:4]))
		}
		if header+size > len(attrs) {
			return false
		}
		val := attrs[header : header+size]
		attrs = attrs[header+size:]
		if code != 14 || len(val) < 5 {
			continue
		}
		// MP_REACH_NLRI: AFI(2)=2 (IPv6), SAFI(1)=1 (unicast), NH len(1), NH, reserved(1), NLRI...
		if val[0] != 0 || val[1] != 2 || val[2] != 1 {
			continue
		}
		nhLen := int(val[3])
		nlriStart := 4 + nhLen + 1
		if nlriStart > len(val) {
			continue
		}
		if bytes.Contains(val[nlriStart:], wantPrefix) {
			return true
		}
	}
	return false
}

func startWireguardBGPHub(t *testing.T, configText string, store storage.Storage) zePlugin.ReactorLifecycle {
	t.Helper()
	loaded, err := zeconfig.LoadConfig(configText, "", nil)
	if err != nil {
		t.Fatalf("load operator config: %v", err)
	}
	pluginTree := loaded.Tree.ToPluginMap()
	coordinator := zePlugin.NewCoordinator(pluginTree)
	coordinator.SetBootstrap(registry.BGPBootstrap{
		Store: store,
	})
	dataPlane, refusal := pluginserver.ConfigDataPlane(loaded.Tree.ToMap())
	if refusal != nil {
		t.Fatalf("read the data plane: %v", refusal)
	}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins:         loaded.Plugins,
		ConfiguredPaths: zeconfig.CollectContainerPaths(loaded.Tree),
		DataPlane:       dataPlane,
		ConfigNeedHolds: zeconfig.ConfigNeedHolds(loaded.Tree.ToMap()),
	}, coordinator)
	if err != nil {
		t.Fatalf("create plugin server: %v", err)
	}
	busCfg, err := zePlugin.ExtractBusConfigFromMap(loaded.Tree.ToMap())
	if err != nil {
		t.Fatalf("extract bus config: %v", err)
	}
	srv.SetBusConfig(busCfg)
	srv.SetBusConfigTree(pluginTree)
	registry.SetPluginServer(srv)
	registry.SetEventBus(srv)
	mgr := pluginmgr.NewManager()
	if err := mgr.StartAll(t.Context(), srv, nil); err != nil {
		t.Fatalf("start plugin manager: %v", err)
	}
	srv.SetProcessSpawner(mgr)
	t.Cleanup(func() {
		srv.Stop()
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Wait(stopCtx); err != nil {
			t.Errorf("stop plugin server: %v", err)
		}
		if raw := mgr.GetProcessManager(); raw != nil {
			if pm, ok := raw.(*process.ProcessManager); ok {
				for _, proc := range pm.AllProcesses() {
					if err := proc.WaitEngine(stopCtx); err != nil {
						t.Errorf("join plugin %s: %v", proc.Name(), err)
					}
				}
			}
		}
		if err := mgr.StopAll(stopCtx); err != nil {
			t.Errorf("stop plugin manager: %v", err)
		}
	})
	if err := srv.StartWithContext(t.Context()); err != nil {
		t.Fatalf("start plugin server: %v", err)
	}
	startCtx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if err := srv.WaitForStartupComplete(startCtx); err != nil {
		t.Fatalf("registered plugin startup: %v", err)
	}
	bgpReactor := coordinator.FullReactor()
	if bgpReactor == nil {
		t.Fatal("coordinator did not register a BGP reactor")
	}
	return bgpReactor
}

func awaitWGPrefixUsable(t *testing.T, link netlink.Link, prefix netip.Prefix, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		flags, present := wgPrefixFlags(t, link, prefix)
		if present {
			if flags&unix.IFA_F_DADFAILED != 0 {
				t.Fatalf("duplicate address detection failed for %s", prefix)
			}
			if flags&unix.IFA_F_TENTATIVE == 0 {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s did not hold usable address %s within %s", link.Attrs().Name, prefix, timeout)
}

func wgPrefixFlags(t *testing.T, link netlink.Link, prefix netip.Prefix) (flags int, present bool) {
	t.Helper()
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V6)
	if err != nil {
		t.Fatalf("list IPv6 addresses on %s: %v", link.Attrs().Name, err)
	}
	for _, addr := range addrs {
		if addr.IPNet.String() == prefix.String() {
			return addr.Flags, true
		}
	}
	return 0, false
}

func awaitWGPeerHandshake(
	t *testing.T,
	ch <-chan wireguardBGPSessionEvent,
	timeout time.Duration,
	stage string,
) wireguardBGPSessionEvent {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(timeout):
		t.Fatalf("remote BGP peer did not observe %s within %s", stage, timeout)
		return wireguardBGPSessionEvent{}
	}
}

func awaitZePeerState(t *testing.T, r zePlugin.ReactorLifecycle, want zePlugin.PeerState, timeout time.Duration) zePlugin.PeerInfo {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		peers := r.Peers()
		if len(peers) == 1 && peers[0].State == want {
			return peers[0]
		}
		time.Sleep(50 * time.Millisecond)
	}
	peers := r.Peers()
	if len(peers) != 1 {
		t.Fatalf("BGP peer count = %d, want 1", len(peers))
	}
	t.Fatalf("Ze BGP peer state = %v (reason=%v detail=%q), want %v within %s",
		peers[0].State, peers[0].StateReason, peers[0].ReasonDetail, want, timeout)
	return zePlugin.PeerInfo{}
}

func awaitZePeerNotEstablished(t *testing.T, r zePlugin.ReactorLifecycle, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		peers := r.Peers()
		if len(peers) == 1 && peers[0].State != zePlugin.PeerStateEstablished {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("Ze BGP peer stayed Established for %s while %s was down", timeout, wgBounceIfaceName)
}

func awaitKernelTCP6Listener(t *testing.T, port uint16, wantListening bool, timeout time.Duration) {
	t.Helper()
	wantPort := fmt.Sprintf(":%04X", port)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		listening, err := hasKernelTCP6Listener(wantPort)
		if err != nil {
			t.Fatalf("read /proc/net/tcp6: %v", err)
		}
		if listening == wantListening {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("kernel TCP6 listener on port %s listening=%v, want %v within %s",
		strconv.Itoa(int(port)), !wantListening, wantListening, timeout)
}

func hasKernelTCP6Listener(portSuffix string) (bool, error) {
	raw, err := os.ReadFile("/proc/net/tcp6")
	if err != nil {
		return false, err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		// Column 1 is local_address (HEXIP:HEXPORT); column 3 is st ("0A" = TCP_LISTEN).
		if fields[3] == "0A" && strings.HasSuffix(fields[1], portSuffix) {
			return true, nil
		}
	}
	return false, nil
}

func assertDaemonDoctorCleanAfterWireguardBounce(t *testing.T) {
	t.Helper()
	answer := doctor.Answer(commandtest.Args(), nil)
	raw, err := json.Marshal(answer.Payload)
	if err != nil {
		t.Fatalf("marshal daemon doctor payload: %v", err)
	}
	var result diagnostic.DoctorResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("unmarshal daemon doctor result: %v", err)
	}
	for i := range result.Diagnostics {
		row := &result.Diagnostics[i]
		if row.Code == "doctor-bgp-listen" {
			t.Errorf("daemon doctor reported missing BGP listen address after WireGuard bounce: %+v", row)
		}
		if row.Code == "doctor-listen-unavailable" && strings.Contains(row.Message, wgBounceIfaceName) {
			t.Errorf("daemon doctor reported WireGuard self-conflict after bounce: %+v", row)
		}
	}
}
