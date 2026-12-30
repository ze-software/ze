//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- the routes that a service route resolves through.
// Related: internal/plugins/connected/locrib.go -- connected addresses enter Loc-RIB.
// Related: internal/plugins/static/locrib.go -- static routes enter Loc-RIB.
// Related: internal/plugins/iface/vpp/monitor.go -- the addresses that VPP's interfaces hold.
package testdeployment

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var vppSRv6Connected = flag.Bool("vpp-srv6-connected", false, "wait for the covering routes before the SRv6 BGP probe")

const vppSRv6ConnectedReady = "/run/vpp/srv6-connected.ready"

// TestVPPSRv6ConnectedProbe runs as a real external SDK plugin in each Ze
// generation. BGP uses a service route only when its next hop and its SID both
// resolve, so the BGP probe waits for the two routes that cover them. This probe
// adds neither: Ze reads the address of VPP's interface from VPP at each start,
// and the static route is in vppSRv6Config.
//
// MUTATION: remove the static block of vppSRv6Config; no route covers the SIDs,
// and this probe fails at its deadline.
func TestVPPSRv6ConnectedProbe(t *testing.T) {
	if !*vppSRv6Connected {
		t.Skip("covering-route readiness personality is started by the native harness")
	}
	p, err := sdk.NewFromTLSEnv("srv6-connected")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	ready := make(chan struct{})
	p.OnAllPluginsReady(func() error { close(ready); return nil })
	done := make(chan error, 1)
	go func() {
		done <- p.Run(ctx, &sdk.Registration{
			Sends: []sdk.MessageSendDecl{{Message: "cli:show rib | best"}},
		})
	}()
	joined := false
	defer func() {
		cancel()
		if !joined {
			if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("covering-route readiness plugin cleanup: %v", err)
			}
		}
	}()
	select {
	case <-ready:
	case err := <-done:
		joined = true
		t.Fatalf("covering-route readiness plugin exited before startup completed: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	deadline, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	for {
		// The selected rows of the system RIB: bare show rib lists every
		// Loc-RIB candidate, and these covers must be the selected routes the
		// system RIB holds, the rows joined with its selected state, which carry
		// the installed priority (show_rib.go winnerRowOf).
		status, payload, err := p.DispatchCommand(deadline, "show rib | best")
		if err != nil || status != "done" {
			t.Fatalf("query the system RIB: status=%s error=%v payload=%s", status, err, payload)
		}
		var answer struct {
			Routes []struct {
				Prefix     netip.Prefix `json:"prefix"`
				Protocol   string       `json:"protocol"`
				Selected   bool         `json:"selected"`
				Attributes struct {
					Priority *int `json:"priority"`
				} `json:"attributes"`
			} `json:"routes"`
		}
		if err := json.Unmarshal(payload, &answer); err != nil {
			t.Fatal(err)
		}
		if answer.Routes == nil {
			t.Fatalf("show rib | best holds no routes list: %s", payload)
		}
		nextHop, sid := false, false
		for _, route := range answer.Routes {
			if !route.Selected {
				continue
			}
			if route.Attributes.Priority == nil {
				continue
			}
			switch route.Protocol {
			case "connected":
				nextHop = nextHop || route.Prefix == netip.MustParsePrefix(vppSRv6LinkNet)
			case "static":
				sid = sid || route.Prefix == netip.MustParsePrefix(vppSRv6SIDNet)
			}
		}
		if nextHop && sid {
			t.Logf("the system RIB covers the next hop and the SIDs before service announcements: %s", payload)
			break
		}
		select {
		case <-deadline.Done():
			t.Fatalf("the system RIB lacks connected %s or static %s: %s", vppSRv6LinkNet, vppSRv6SIDNet, payload)
		case <-time.After(50 * time.Millisecond):
		}
	}
	// Atomic replacement ties the barrier to this real plugin process. The BGP
	// probe MUST reject the prior generation's readiness after restarting Ze.
	generation := []byte(strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(vppSRv6ConnectedReady+".next", generation, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(vppSRv6ConnectedReady+".next", vppSRv6ConnectedReady); err != nil {
		t.Fatal(err)
	}
	// Keep the authenticated plugin alive until its owning Ze exits.
	err = <-done
	joined = true
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func vppSRv6AwaitConnected(t *testing.T, previous string) string {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		data, err := os.ReadFile(vppSRv6ConnectedReady)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		generation := strings.TrimSpace(string(data))
		if generation != "" && generation != previous {
			if pid, err := strconv.Atoi(generation); err != nil || pid <= 1 {
				t.Fatalf("invalid covering-route readiness generation %q", generation)
			}
			t.Log("covering routes ready for plugin generation ", generation)
			return generation
		}
		if !time.Now().Before(deadline) {
			log, _ := os.ReadFile("/run/vpp/srv6-connected.log") //nolint:errcheck // failure diagnostics
			t.Fatalf("no fresh covering-route readiness after generation %q: %s", previous, log)
		}
		// sleep(poll-interval): await the producer's real command result, not a fixed delay.
		time.Sleep(50 * time.Millisecond)
	}
}
