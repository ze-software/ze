//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- managed VPP and tenant-table evidence.
// Related: internal/component/plugin/server/dispatch.go -- existing EmitEvent ingress.
// Related: internal/component/vpp/vpp.go -- the real managed process/reconnect owner.
// RFC: standards/rfc/full/rfc9252.txt -- service SID remains the segment, not a BSID.
package testdeployment

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/adapter/socketclient"
	"go.fd.io/govpp/binapi/sr"
	"go.fd.io/govpp/core"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var vppSRv6Plugin = flag.Bool("vpp-srv6-plugin", false, "run the managed VPP proof as an external Ze plugin")

// TestVPPSRv6ManagedProbe exercises the existing external EmitEvent contract,
// not a production test hook. The separate BGP probe covers the main-table
// producer; this probe covers tenant identity and production reconnect replay.
//
// VALIDATES: spec-vrf-2-route-tables AC-22 and spec-vpp-srv6-service-policy
// AC-6 on a real VPP. With `fib vpp table-id 7` and configured locator
// vppSRv6LocatorNet, one prefix of the main table and of tables 1001 and 1002
// is steered in VPP tables 7, 1001 and 1002, every policy and steering BSID
// lies inside the configured locator prefix (excluding host offset 0 and the
// remote SID), and each policy looks its outer packet up in VPP table 7. Only
// that table has a route to the SIDs, so a packet that leaves proves the lookup.
// PREVENTS: an outer lookup in VPP's default table 0, or in the table of the
// steered prefix, a BSID outside the configured locator or at host offset 0,
// and a withdrawal that takes the steering of another table.
func TestVPPSRv6ManagedProbe(t *testing.T) {
	if !*vppSRv6Plugin {
		t.Skip("managed VPP plugin personality is started by the native harness")
	}
	p, err := sdk.NewFromTLSEnv("srv6-evidence")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	ready := make(chan struct{})
	requests := make(chan struct{}, 16)
	p.SetEventFormat("json")
	p.OnAllPluginsReady(func() error { close(ready); return nil })
	p.OnEvent(func(_ string) error {
		select {
		case requests <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		default:
			return errors.New("SRv6 evidence replay request queue overflow")
		}
	})
	// This goroutine has one owner: cancellation plus the joined Run result.
	done := make(chan error, 1)
	go func() {
		done <- p.Run(ctx, &sdk.Registration{
			Receives: []sdk.MessageReceiveDecl{{Message: sysribevents.Namespace + ":" + sysribevents.EventReplayRequest}},
			Sends:    []sdk.MessageSendDecl{{Message: sysribevents.Namespace + ":" + sysribevents.EventBestChange}},
		})
	}()
	joined := false
	defer func() {
		cancel()
		if !joined {
			if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("external plugin cleanup: %v", err)
			}
		}
	}()
	select {
	case <-ready:
	case err := <-done:
		joined = true
		t.Fatalf("external plugin exited before readiness: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// AllPluginsReady releases plugin startup, not the managed VPP API.
	// Use the production connector's bounded handshake and Connected event;
	// a stale Unix socket path is not evidence that VPP accepts clients.
	conn := vppSRv6ManagedConnect(t, ctx)
	defer func() { conn.Disconnect() }()
	api := sr.NewServiceClient(conn)
	vppSRv6AwaitState(t, api, nil)
	vppSRv6PGUnderlay(t)

	prefix := netip.MustParsePrefix("10.94.3.0/24")
	a := vppSRv6RouteKey{prefix: prefix, table: 1001}
	b := vppSRv6RouteKey{prefix: prefix, table: 1002}
	sidOne, sidTwo := netip.MustParseAddr(vppSRv6SIDOne), netip.MustParseAddr(vppSRv6SIDTwo)
	// The keys name route tables. main is the route of the main table, in VPP
	// table 7. Its packets and those of a share one policy.
	main := vppSRv6RouteKey{prefix: prefix, table: networkinstance.DefaultTableID}
	want := map[vppSRv6RouteKey]netip.Addr{main: sidOne, a: sidOne, b: sidTwo}
	vppSRv6Publish(t, ctx, p, want, routeaction.Update, 0)
	vppSRv6AwaitManaged(t, api, want)
	vppSRv6PGPacket(t, 0, prefix.Addr().Next(), sidOne, 21)
	vppSRv6PGPacket(t, 1, prefix.Addr().Next(), sidTwo, 22)
	vppSRv6PGPacket(t, 3, prefix.Addr().Next(), sidOne, 30)
	before := vppSRv6PolicyIDs(t, api)
	vppSRv6Publish(t, ctx, p, want, routeaction.Update, replay.Broadcast)
	vppSRv6AwaitManaged(t, api, want)
	vppSRv6SamePolicyIDs(t, before, vppSRv6PolicyIDs(t, api))

	// Empty startup notifications before killing the actual managed child.
	// No connected/reconnected notification is manufactured by the fixture.
	for len(requests) != 0 {
		<-requests
	}
	pid := vppSRv6ManagedPID(t)
	if output, err := exec.CommandContext(ctx, "kill", "-KILL", strconv.Itoa(pid)).CombinedOutput(); err != nil {
		t.Fatalf("kill managed VPP pid=%d: %v: %s", pid, err, output)
	}
	conn.Disconnect()
	select {
	case <-requests:
		t.Log("received production system-rib replay-request after killing managed VPP")
	case err := <-done:
		joined = true
		t.Fatalf("plugin exited during VPP reconnect: %v", err)
	case <-ctx.Done():
		t.Fatal("no production replay request after managed VPP exit: ", ctx.Err())
	}
	newPID := vppSRv6ManagedPID(t)
	if newPID == pid {
		t.Fatal("managed VPP PID did not change")
	}
	newConn := vppSRv6ManagedConnect(t, ctx)
	conn = newConn
	api = sr.NewServiceClient(conn)
	vppSRv6AwaitState(t, api, nil)
	// Interface/table/underlay fixtures are process-local prerequisites. Restore
	// them before answering the real replay request, never install SR state.
	vppSRv6PGUnderlay(t)
	vppSRv6Publish(t, ctx, p, want, routeaction.Update, replay.Broadcast)
	vppSRv6AwaitManaged(t, api, want)
	vppSRv6PGPacket(t, 0, prefix.Addr().Next(), sidOne, 23)
	vppSRv6PGPacket(t, 1, prefix.Addr().Next(), sidTwo, 24)
	vppSRv6PGPacket(t, 3, prefix.Addr().Next(), sidOne, 31)
	t.Logf("managed VPP restarted pid=%d -> %d; production replay restored the main and both tenant tables", pid, newPID)

	// Replacement in one table MUST NOT overwrite the identical prefix in the
	// other tables. Sharing a segment afterward still requires each reference.
	want[a] = sidTwo
	vppSRv6Publish(t, ctx, p, map[vppSRv6RouteKey]netip.Addr{a: sidTwo}, routeaction.Update, 0)
	vppSRv6AwaitManaged(t, api, want)
	vppSRv6PGPacket(t, 0, prefix.Addr().Next(), sidTwo, 25)
	vppSRv6PGPacket(t, 1, prefix.Addr().Next(), sidTwo, 26)
	vppSRv6PGPacket(t, 3, prefix.Addr().Next(), sidOne, 32)

	// VPP holds no table 1003, so Ze MUST refuse this route. The next change comes
	// after it on the same path, and VPP then steers want and nothing else. The
	// harness requires Ze's refusal in the daemon's log.
	missing := vppSRv6RouteKey{prefix: prefix, table: vppSRv6MissingTable}
	vppSRv6Publish(t, ctx, p, map[vppSRv6RouteKey]netip.Addr{missing: sidTwo}, routeaction.Update, 0)

	// All three routes now have one SID, and one policy serves the three tables.
	want[main] = sidTwo
	vppSRv6Publish(t, ctx, p, map[vppSRv6RouteKey]netip.Addr{main: sidTwo}, routeaction.Update, 0)
	vppSRv6AwaitManaged(t, api, want)
	vppSRv6PGPacket(t, 3, prefix.Addr().Next(), sidTwo, 33)
	vppSRv6Publish(t, ctx, p, map[vppSRv6RouteKey]netip.Addr{a: sidTwo}, routeaction.Withdraw, 0)
	delete(want, a)
	vppSRv6AwaitManaged(t, api, want)
	vppSRv6PGPacket(t, 0, prefix.Addr().Next(), netip.Addr{}, 27)
	vppSRv6PGPacket(t, 1, prefix.Addr().Next(), sidTwo, 28)
	vppSRv6PGPacket(t, 3, prefix.Addr().Next(), sidTwo, 34)
	vppSRv6Publish(t, ctx, p, want, routeaction.Withdraw, 0)
	vppSRv6AwaitState(t, api, nil)
	vppSRv6PGPacket(t, 1, prefix.Addr().Next(), netip.Addr{}, 29)
	vppSRv6PGPacket(t, 3, prefix.Addr().Next(), netip.Addr{}, 35)
	cancel()
	err = <-done
	joined = true
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal("external plugin shutdown: ", err)
	}
	t.Log("srv6 managed lifecycle passed")
}

// vppSRv6ManagedConnect follows Connector.Connect's API readiness contract.
// The caller MUST disconnect the returned connection before replacing it.
func vppSRv6ManagedConnect(t *testing.T, ctx context.Context) *core.Connection {
	t.Helper()
	conn, events, err := core.AsyncConnect(socketclient.NewVppClient("/run/vpp/api.sock"), 10, time.Second)
	if err != nil {
		t.Fatal("start managed VPP API handshake: ", err)
	}
	select {
	case event := <-events:
		if event.State == core.Connected {
			t.Log("managed VPP binary API handshake completed")
			return conn
		}
		conn.Disconnect()
		t.Fatalf("managed VPP API readiness failed: state=%v error=%v", event.State, event.Error)
	case <-ctx.Done():
		conn.Disconnect()
		t.Fatal("managed VPP API readiness deadline: ", ctx.Err())
	}
	return nil
}

func vppSRv6ManagedPID(t *testing.T) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "pgrep", "-f", "^/usr/bin/vpp -c /etc/vpp/startup.conf$").CombinedOutput()
	if err != nil {
		t.Fatalf("find managed VPP child: %v: %s", err, output)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil || pid <= 1 {
		t.Fatalf("expected exactly one managed VPP child, got %q: %v", output, err)
	}
	return pid
}

// vppSRv6AwaitManaged waits until VPP steers exactly routes, whose keys name route
// tables, through policies whose outer lookup is in the main table's VPP table.
// With `fib vpp table-id 7` VPP table 7 holds the main route table (254), and the
// VPP table of an instance has the instance's own number.
func vppSRv6AwaitManaged(t *testing.T, api sr.RPCService, routes map[vppSRv6RouteKey]netip.Addr) {
	t.Helper()
	inVPP := make(map[vppSRv6RouteKey]netip.Addr, len(routes))
	for key, sid := range routes {
		if key.table == networkinstance.DefaultTableID {
			key.table = VPPTablesMain
		}
		inVPP[key] = sid
	}
	vppSRv6AwaitRoutes(t, api, VPPTablesMain, inVPP)
}

func vppSRv6Publish(t *testing.T, ctx context.Context, p *sdk.Plugin, want map[vppSRv6RouteKey]netip.Addr, action routeaction.Action, replayID uint64) {
	t.Helper()
	batch := sysribevents.BestChangeBatch{Family: family.IPv4Unicast, ReplayID: replayID}
	for key, sid := range want {
		batch.Changes = append(batch.Changes, sysribevents.BestChangeEntry{
			Action: action, Prefix: key.prefix, TableID: key.table, SRv6SID: sid,
			NextHop: netip.MustParseAddr(vppSRv6NextHop), Protocol: "bgp",
		})
	}
	payload, err := json.Marshal(&batch)
	if err != nil {
		t.Fatal(err)
	}
	// Assert the very bytes sent through the runtime ingress, not a separate
	// wiring fixture. A value marshal would bypass BestChangeBatch.MarshalJSON.
	var published struct {
		Replay bool `json:"replay"`
	}
	if err := json.Unmarshal(payload, &published); err != nil {
		t.Fatal(err)
	}
	if published.Replay != replay.IsReplay(replayID) {
		t.Fatalf("published replay marker lost: replay-id=%d payload=%s", replayID, payload)
	}
	// The returned count measures external recipients, NOT in-process FIB
	// subscribers. Actual API dumps and packets establish eventual delivery.
	if _, err := p.EmitEvent(ctx, sysribevents.Namespace, sysribevents.EventBestChange, "", "", string(payload)); err != nil {
		t.Fatal(fmt.Errorf("publish tenant best-change: %w", err))
	}
	t.Logf("existing plugin ingress: %s", payload)
}
