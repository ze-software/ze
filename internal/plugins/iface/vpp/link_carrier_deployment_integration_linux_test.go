//go:build integration && linux && ze_vpp

// Design: docs/research/vpp-deployment-reference.md -- real VPP v26.06 bond/VLAN link-carrier deployment proof
// Related: monitor_look.go -- connection-bound SwInterfaceDump look worker and detailsIsUp

package ifacevpp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/le/interoplab"
)

type carrierRecordedEvent struct {
	Type  string
	Name  string
	Index int
}

type carrierEventRecorder struct {
	bus    *replayEventBus
	mu     sync.Mutex
	events []carrierRecordedEvent
}

func newCarrierEventRecorder(t *testing.T) *carrierEventRecorder {
	t.Helper()
	rec := &carrierEventRecorder{bus: &replayEventBus{}}
	for _, evType := range []string{ifaceevents.EventUp, ifaceevents.EventDown} {
		kind := evType
		unsub := rec.bus.Subscribe(ifaceevents.Namespace, kind, func(payload any) {
			raw, ok := payload.(string)
			if !ok {
				return
			}
			var decoded stateEventPayload
			if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
				return
			}
			rec.mu.Lock()
			rec.events = append(rec.events, carrierRecordedEvent{
				Type:  kind,
				Name:  decoded.Name,
				Index: decoded.Index,
			})
			rec.mu.Unlock()
		})
		t.Cleanup(unsub)
	}
	return rec
}

func (r *carrierEventRecorder) countFrom(start int, kind, name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := 0
	for _, ev := range r.events[start:] {
		if ev.Type == kind && ev.Name == name {
			total++
		}
	}
	return total
}

func (r *carrierEventRecorder) mark() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func (r *carrierEventRecorder) waitForNames(t *testing.T, start int, kind string, names ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		allSeen := true
		for _, name := range names {
			if r.countFrom(start, kind, name) < 1 {
				allSeen = false
				break
			}
		}
		if allSeen {
			return
		}
		// sleep(poll-interval): event bus callback populates recorder asynchronously after look worker emits.
		time.Sleep(10 * time.Millisecond)
	}
	r.mu.Lock()
	snapshot := append([]carrierRecordedEvent(nil), r.events[start:]...)
	r.mu.Unlock()
	t.Fatalf("timed out waiting for %s on %v; got %+v", kind, names, snapshot)
}

func awaitRawInterfaceEvent(t *testing.T, ch <-chan api.Message, wantIdx uint32, requireAdminUp bool, label string) *interfaces.SwInterfaceEvent {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				t.Fatalf("raw event channel closed while waiting for %s", label)
			}
			ev, isIf := msg.(*interfaces.SwInterfaceEvent)
			if !isIf {
				continue
			}
			if uint32(ev.SwIfIndex) != wantIdx {
				continue
			}
			if requireAdminUp && ev.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP == 0 {
				t.Logf("observed raw event on index %d before admin-up (%s): flags=%v (%#x) deleted=%t",
					ev.SwIfIndex, label, ev.Flags, uint32(ev.Flags), ev.Deleted)
				continue
			}
			return ev
		case <-deadline:
			t.Fatalf("timed out waiting for raw SwInterfaceEvent on index %d (%s)", wantIdx, label)
		}
	}
}

func drainRawInterfaceEvents(ch <-chan api.Message) []*interfaces.SwInterfaceEvent {
	var out []*interfaces.SwInterfaceEvent
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return out
			}
			if ev, isIf := msg.(*interfaces.SwInterfaceEvent); isIf {
				out = append(out, ev)
			}
		default:
			return out
		}
	}
}

func requireCarrierState(t *testing.T, b *vppBackendImpl, name, wantState string, wantAdmin iface.AdminState) {
	t.Helper()
	info, err := b.GetInterface(name)
	if err != nil {
		t.Fatalf("GetInterface(%s): %v", name, err)
	}
	if info.State != wantState || info.AdminState != wantAdmin {
		t.Fatalf("GetInterface(%s) = State:%q AdminState:%v, want State:%q AdminState:%v",
			name, info.State, info.AdminState, wantState, wantAdmin)
	}
}

// TestVPPLinkFollowsTheCableDeployment proves against a real VPP v26.06
// container that an active-backup bond and its VLAN lose carrier (`down` state,
// `interface/down` events) while staying `admin up` when all bond members go
// down, and recover (`up` state, `interface/up` events) when a member returns.
// It also captures raw `sw_interface_event` flags for VPP facts verification.
func TestVPPLinkFollowsTheCableDeployment(t *testing.T) {
	docker := interoplab.NewDocker()
	if err := docker.Probe(t.Context()); err != nil {
		t.Fatalf("docker is required for %s: %v", t.Name(), err)
	}
	sockDir := t.TempDir()
	startupPath := filepath.Join(sockDir, "startup.conf")
	settings := &vppcomp.VPPSettings{
		Enabled:   true,
		APISocket: vppcomp.DefaultAPISocket,
		Memory: vppcomp.MemorySettings{
			MainHeap:     "256M",
			HugepageSize: "default",
			Buffers:      16384,
		},
		Stats: vppcomp.StatsSettings{
			SegmentSize:  "64M",
			SocketPath:   vppcomp.DefaultStatsSocket,
			PollInterval: 30,
		},
		Plugins: vppcomp.PluginSettings{
			DPDK:     new(false),
			AFPacket: new(true),
		},
	}
	var startupBuf bytes.Buffer
	if err := vppcomp.GenerateStartupConf(&startupBuf, settings, vppcomp.CPUInventory{}); err != nil {
		t.Fatalf("GenerateStartupConf: %v", err)
	}
	if err := os.WriteFile(startupPath, startupBuf.Bytes(), 0o600); err != nil {
		t.Fatalf("write startup.conf: %v", err)
	}

	ctx := t.Context()
	container := "ze-vpp-carrier-" + strconv.Itoa(os.Getpid())
	t.Cleanup(func() {
		if t.Failed() {
			if logBytes, lErr := os.ReadFile(filepath.Join(sockDir, "vpp.log")); lErr == nil { //nolint:gosec // test-owned log file in t.TempDir()
				t.Logf("vpp.log:\n%s", logBytes)
			}
		}
		rmCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := docker.RemoveContainer(rmCtx, container); err != nil {
			t.Errorf("remove %s: %v", container, err)
		}
	})
	if err := docker.RunDetached(ctx, interoplab.DetachedContainer{
		Name:         container,
		Image:        vppBondDeploymentImage,
		Capabilities: []string{"NET_ADMIN", "SYS_ADMIN", "IPC_LOCK"},
		Devices:      []string{"/dev/net/tun", "/dev/vhost-net"},
		Mounts: []interoplab.Mount{
			{Source: sockDir, Target: vppcomp.DefaultRunDir},
			{Source: sockDir, Target: "/var/log/ze-vpp"},
		},
		Entrypoint: "/usr/bin/vpp",
		Command:    []string{"-c", vppcomp.DefaultRunDir + "/startup.conf"},
	}); err != nil {
		t.Fatalf("start %s: %v. Fix: `./le build vpp deployment` builds the image", vppBondDeploymentImage, err)
	}

	vppctl := func(args ...string) string {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, append([]string{"vppctl", "-s", vppBondCLISocket}, args...), nil)
		if execErr != nil {
			t.Fatalf("vppctl %v: %v (%s)", args, execErr, result.Stdout)
		}
		return result.Stdout
	}
	execShell := func(script string) {
		t.Helper()
		result, execErr := docker.Exec(ctx, container, []string{"sh", "-c", script}, nil)
		if execErr != nil {
			t.Fatalf("container sh %q: %v (%s)", script, execErr, result.Stdout)
		}
	}

	apiSock := filepath.Join(sockDir, "api.sock")
	cliSock := filepath.Join(sockDir, "cli.sock")
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(apiSock); err == nil {
			if _, err := os.Stat(cliSock); err == nil {
				break
			}
		}
		// sleep(poll-interval): wait for VPP container API and CLI sockets to appear.
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(apiSock); err != nil {
		t.Fatalf("VPP api.sock did not appear at %s: %v", apiSock, err)
	}
	execShell("chmod 0666 " + vppcomp.DefaultAPISocket)
	t.Logf("VPP version: %s", strings.TrimSpace(vppctl("show", "version")))

	execShell("ip link add veth0 type veth peer name veth0p && ip link set veth0 up && ip link set veth0p up && ip link add veth1 type veth peer name veth1p && ip link set veth1 up && ip link set veth1p up")
	vppctl("create", "host-interface", "name", "veth0")
	vppctl("create", "host-interface", "name", "veth1")

	conn := vppcomp.NewConnector(apiSock)
	if err := conn.Connect(ctx, 10, 200*time.Millisecond); err != nil {
		t.Fatalf("connect GoVPP: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	ch, err := conn.NewChannel()
	if err != nil {
		t.Fatalf("NewChannel: %v", err)
	}
	t.Cleanup(func() { ch.Close() })

	// Open a separate GoVPP connection to observe raw SwInterfaceEvent flags without interfering with b.StartMonitor.
	obsConn := vppcomp.NewConnector(apiSock)
	if err := obsConn.Connect(ctx, 10, 200*time.Millisecond); err != nil {
		t.Fatalf("connect observer GoVPP: %v", err)
	}
	t.Cleanup(func() { obsConn.Close() })

	obsCh, err := obsConn.NewChannel()
	if err != nil {
		t.Fatalf("observer NewChannel: %v", err)
	}
	t.Cleanup(func() { obsCh.Close() })

	obsNotif := make(chan api.Message, 64)
	obsSub, err := obsCh.SubscribeNotification(obsNotif, &interfaces.SwInterfaceEvent{})
	if err != nil {
		t.Fatalf("observer SubscribeNotification: %v", err)
	}
	t.Cleanup(func() { _ = obsSub.Unsubscribe() })

	wantReply := &interfaces.WantInterfaceEventsReply{}
	if err := obsCh.SendRequest(&interfaces.WantInterfaceEvents{EnableDisable: 1}).ReceiveReply(wantReply); err != nil {
		t.Fatalf("observer WantInterfaceEvents: %v", err)
	}

	origLCP := getActiveLCPSettings
	origMethod := getActiveVPPStartMethod
	origStream := newLCPQueryStream
	t.Cleanup(func() {
		newLCPQueryStream = origStream
		getActiveLCPSettings = origLCP
		getActiveVPPStartMethod = origMethod
	})
	getActiveLCPSettings = func() (vppcomp.LCPSettings, bool) { return vppcomp.LCPSettings{}, true }
	getActiveVPPStartMethod = func() (vppcomp.StartMethod, bool) { return vppcomp.StartMethodExec, true }
	newLCPQueryStream = func(ctx context.Context) (api.Stream, error) { return conn.NewStream(ctx) }

	hold := vppcomp.NewLinkHold()
	owner, err := hold.RegisterLinkRaiser(ifaceLinkOwnerName, raiseInterfaceLink)
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}
	t.Cleanup(func() { _ = hold.Close() })

	b := &vppBackendImpl{
		ch: ch,
		backendState: &backendState{
			chReady:   true,
			names:     newNameMap(),
			hold:      hold,
			linkOwner: owner,
		},
	}
	if err := b.populateNameMap(); err != nil {
		t.Fatalf("populateNameMap: %v", err)
	}

	// Row 819 observation 1: first admin-up of an AF_PACKET port.
	veth0Idx, ok := b.names.lookupIndex("host-veth0")
	if !ok {
		t.Fatalf("host-veth0 missing from populateNameMap")
	}
	drainRawInterfaceEvents(obsNotif)
	if err := b.SetAdminUp("host-veth0"); err != nil {
		t.Fatalf("SetAdminUp host-veth0: %v", err)
	}
	evAF := awaitRawInterfaceEvent(t, obsNotif, veth0Idx, true, "host-veth0 first admin-up")
	t.Logf("FACT row 819 (AF_PACKET first admin-up): sw_if_index=%d flags=%v (%#x) admin_up=%t link_up=%t",
		evAF.SwIfIndex, evAF.Flags, uint32(evAF.Flags),
		evAF.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0,
		evAF.Flags&interface_types.IF_STATUS_API_FLAG_LINK_UP != 0)
	if err := b.SetAdminUp("host-veth1"); err != nil {
		t.Fatalf("SetAdminUp host-veth1: %v", err)
	}

	spec := iface.BondSpec{
		Name: "bond0",
		Mode: iface.BondModeActiveBackup,
	}
	if err := b.CreateBond(spec); err != nil {
		t.Fatalf("CreateBond: %v", err)
	}
	if err := b.BondAddMember("bond0", "host-veth0", spec); err != nil {
		t.Fatalf("BondAddMember host-veth0: %v", err)
	}
	if err := b.BondAddMember("bond0", "host-veth1", spec); err != nil {
		t.Fatalf("BondAddMember host-veth1: %v", err)
	}
	if err := b.SetAdminUp("bond0"); err != nil {
		t.Fatalf("SetAdminUp bond0: %v", err)
	}
	// Row 819 observation 2: admin-up of a sub-interface while parent bond is up
	// (CreateVLAN itself calls setAdminUpLocked on the new sub-interface).
	drainRawInterfaceEvents(obsNotif)
	if err := b.CreateVLAN(iface.VLANSpec{Parent: "bond0", VLANID: 100}); err != nil {
		t.Fatalf("CreateVLAN bond0.100: %v", err)
	}
	vlanIdx, ok := b.names.lookupIndex("bond0.100")
	if !ok {
		t.Fatalf("bond0.100 missing from name map")
	}
	evSub := awaitRawInterfaceEvent(t, obsNotif, vlanIdx, true, "bond0.100 first admin-up")
	t.Logf("FACT row 819 (sub-interface admin-up): sw_if_index=%d flags=%v (%#x) admin_up=%t link_up=%t",
		evSub.SwIfIndex, evSub.Flags, uint32(evSub.Flags),
		evSub.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0,
		evSub.Flags&interface_types.IF_STATUS_API_FLAG_LINK_UP != 0)

	rec := newCarrierEventRecorder(t)
	if err := b.StartMonitor(rec.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	requireCarrierState(t, b, "bond0", iface.LinkStateUp, iface.AdminStateUp)
	requireCarrierState(t, b, "bond0.100", iface.LinkStateUp, iface.AdminStateUp)

	// A-5 probe: turning an already-up interface admin up again.
	bondIdx, ok := b.names.lookupIndex("bond0")
	if !ok {
		t.Fatalf("bond0 missing from name map")
	}
	drainRawInterfaceEvents(obsNotif)
	a5Mark := rec.mark()
	if err := b.SetAdminUp("bond0"); err != nil {
		t.Fatalf("second SetAdminUp bond0: %v", err)
	}
	select {
	case msg := <-obsNotif:
		t.Logf("A-5 probe: second SetAdminUp bond0 produced event: %T %+v", msg, msg)
	case <-time.After(300 * time.Millisecond):
		t.Logf("A-5 probe: second SetAdminUp bond0 (idx %d) produced no SwInterfaceEvent within 300ms", bondIdx)
	}
	if rec.countFrom(a5Mark, ifaceevents.EventUp, "bond0") != 0 || rec.countFrom(a5Mark, ifaceevents.EventDown, "bond0") != 0 {
		t.Fatalf("second SetAdminUp bond0 emitted unexpected Ze events")
	}

	// Cable loss: set both members admin down in VPP -> bond0 and bond0.100 keep AdminStateUp, lose carrier -> down + interface/down.
	drainRawInterfaceEvents(obsNotif)
	downMark := rec.mark()
	vppctl("set", "interface", "state", "host-veth0", "down")
	vppctl("set", "interface", "state", "host-veth1", "down")
	t.Logf("show interface after members down:\n%s", vppctl("show", "interface"))

	rec.waitForNames(t, downMark, ifaceevents.EventDown, "bond0", "bond0.100")
	for _, ev := range drainRawInterfaceEvents(obsNotif) {
		t.Logf("FACT row 820 / A-2 raw event during member loss: sw_if_index=%d flags=%v (%#x) deleted=%t",
			ev.SwIfIndex, ev.Flags, uint32(ev.Flags), ev.Deleted)
	}
	requireCarrierState(t, b, "bond0", iface.LinkStateDown, iface.AdminStateUp)
	requireCarrierState(t, b, "bond0.100", iface.LinkStateDown, iface.AdminStateUp)

	// Cable returns: bring host-veth0 back up -> bond0 and bond0.100 regain carrier -> up + interface/up.
	drainRawInterfaceEvents(obsNotif)
	upMark := rec.mark()
	vppctl("set", "interface", "state", "host-veth0", "up")
	rec.waitForNames(t, upMark, ifaceevents.EventUp, "bond0", "bond0.100")
	for _, ev := range drainRawInterfaceEvents(obsNotif) {
		t.Logf("raw event during member return: sw_if_index=%d flags=%v (%#x) deleted=%t",
			ev.SwIfIndex, ev.Flags, uint32(ev.Flags), ev.Deleted)
	}
	requireCarrierState(t, b, "bond0", iface.LinkStateUp, iface.AdminStateUp)
	requireCarrierState(t, b, "bond0.100", iface.LinkStateUp, iface.AdminStateUp)
}
