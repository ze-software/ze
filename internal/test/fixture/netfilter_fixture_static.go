// Design: docs/architecture/static-routes.md -- static route functional fixture helpers

package fixture

import (
	"context"
	"fmt"
	"maps"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func staticSetup(iface string, addresses ...string) Driver {
	return func(ctx context.Context, _ []string) error {
		commandIgnore(ctx, "ip", "link", "add", iface, "type", "dummy")
		for _, address := range addresses {
			commandIgnore(ctx, "ip", "addr", "add", address, "dev", iface)
		}
		commandIgnore(ctx, "ip", "link", "set", iface, "up")
		return nil
	}
}

// staticBFDSharedSetup gives two dummy links one subnet, 198.18.91.0/24, so
// the static next-hop 198.18.91.9 sits on two connected links. api.SessionRequest.Canonical then derives neither a
// link nor a local address for the next-hop's single-hop BFD request, and the
// static route is the unpinned client test/reload/static-bfd-shared-session-widens.ci
// needs. On a single link the request would take that link's address and be
// pinned from the start. Each pinned client names one link's address.
func staticBFDSharedSetup(ctx context.Context, args []string) error {
	if err := staticSetup("zebfa", "198.18.91.1/24")(ctx, args); err != nil {
		return err
	}
	return staticSetup("zebfb", "198.18.91.2/24")(ctx, args)
}

func routesOutput(ctx context.Context) string {
	out, _ := netfilterCommandOutput(ctx, "ip", "route", "show", "table", "all")
	return out
}

func staticFinish(ctx context.Context, pid int) error {
	if err := signalProcess(pid, syscall.SIGTERM); err != nil {
		return err
	}
	waitDead(ctx, pid)
	return nil
}

func staticBootApply(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var routes string
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		routes = routesOutput(ctx)
		return strings.Contains(routes, "10.0.0.0/8") && strings.Contains(routes, "default")
	}) {
		return fmt.Errorf("static routes not programmed into kernel:\n%s", routes)
	}
	fmt.Print("10.0.0.0/8\n0.0.0.0/0\n")
	return staticFinish(ctx, pid)
}

func staticInterfaceNoBackend(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	routes := routesOutput(ctx)
	if strings.Contains(routes, "tun404") {
		return fmt.Errorf("route via unresolvable tun404 was programmed, expected skipped:\n%s", routes)
	}
	fmt.Println("DAEMON-UP-WITH-ROUTE-SKIPPED")
	return staticFinish(ctx, pid)
}

func staticPerRouteIsolation(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	var routes string
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		routes = routesOutput(ctx)
		return strings.Contains(routes, "10.0.0.0/8")
	}) {
		return fmt.Errorf("good static route not programmed into kernel (per-route isolation broken?):\n%s", routes)
	}
	if strings.Contains(routes, "172.16.0.0/12") {
		return fmt.Errorf("unresolvable route 172.16.0.0/12 was programmed, expected skipped:\n%s", routes)
	}
	fmt.Print("GOOD-ROUTE-PROGRAMMED 10.0.0.0/8\nBAD-ROUTE-SKIPPED 172.16.0.0/12\n")
	return staticFinish(ctx, pid)
}

const staticAddConfig = `static {
    table default {
        route 10.0.0.0/8 {
            next {
                hop 192.168.1.1 { }
            }
        }
        route 172.16.0.0/12 {
            next {
                hop 10.0.0.1 { }
            }
        }
    }
}
`

const staticRemoveConfig = `static {
    table default {
        route 10.0.0.0/8 {
            next {
                hop 192.168.1.1 { }
            }
        }
    }
}
`

func staticReloadAdd(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool { return strings.Contains(routesOutput(ctx), "10.0.0.0/8") }) {
		return fmt.Errorf("initial static route not programmed before reload")
	}
	if err := os.WriteFile("ze-bgp.conf", []byte(staticAddConfig), 0o600); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	var routes string
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		routes = routesOutput(ctx)
		return strings.Contains(routes, "172.16.0.0/12")
	}) {
		return fmt.Errorf("reload did not add 172.16.0.0/12 to kernel:\n%s", routes)
	}
	fmt.Println("172.16.0.0/12")
	return staticFinish(ctx, pid)
}

func staticReloadEmpty(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		routes := routesOutput(ctx)
		return strings.Contains(routes, "10.10.0.0/16") && strings.Contains(routes, "172.20.0.0/14")
	}) {
		return fmt.Errorf("initial static routes not programmed before reload")
	}
	if err := os.WriteFile("ze-bgp.conf", []byte("static {\n}\n"), 0o600); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	var routes string
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		routes = routesOutput(ctx)
		return !strings.Contains(routes, "10.10.0.0/16") && !strings.Contains(routes, "172.20.0.0/14")
	}) {
		return fmt.Errorf("emptying the static section left routes in the kernel:\n%s", routes)
	}
	fmt.Println("withdrawn")
	return staticFinish(ctx, pid)
}

func staticReloadRemove(ctx context.Context, _ []string) error {
	pid, err := waitDaemon(ctx, 200)
	if err != nil {
		return err
	}
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		routes := routesOutput(ctx)
		return strings.Contains(routes, "10.0.0.0/8") && strings.Contains(routes, "172.16.0.0/12")
	}) {
		return fmt.Errorf("initial static routes not programmed before reload")
	}
	if err := os.WriteFile("ze-bgp.conf", []byte(staticRemoveConfig), 0o600); err != nil {
		return err
	}
	if err := signalProcess(pid, syscall.SIGHUP); err != nil {
		return err
	}
	var routes string
	if !Poll(ctx, 100, 100*time.Millisecond, func() bool {
		routes = routesOutput(ctx)
		return strings.Contains(routes, "10.0.0.0/8") && !strings.Contains(routes, "172.16.0.0/12")
	}) {
		return fmt.Errorf("reload did not remove 172.16.0.0/12 from kernel:\n%s", routes)
	}
	fmt.Println("10.0.0.0/8")
	return staticFinish(ctx, pid)
}

// staticShowCommand lists every static route, one row per next hop.
const staticShowCommand = "show rib static"

// staticAnswer is the `show rib static` routes envelope.
type staticAnswer struct {
	Routes []staticRow `json:"routes"`
}

// staticRow is one next hop of one route of `show rib static` (or the one row
// of a route that names none), the static fields under attributes.
type staticRow struct {
	Prefix     string           `json:"prefix"`
	Table      string           `json:"table"`
	Metric     uint32           `json:"metric"`
	NextHop    string           `json:"next-hop"`
	Interface  string           `json:"interface"`
	Attributes staticAttributes `json:"attributes"`
}

type staticAttributes struct {
	ForwardingAction string  `json:"forwarding-action"`
	Weight           uint32  `json:"weight"`
	Tag              *uint32 `json:"tag"`
	TableID          *uint32 `json:"table-id"`
}

// staticShowRows dispatches `show rib static` and answers its rows.
func staticShowRows(ctx context.Context, p *sdk.Plugin) ([]staticRow, error) {
	var answer staticAnswer
	status, err := Dispatch(ctx, p, staticShowCommand, &answer)
	if err != nil {
		return nil, fmt.Errorf("%s: status=%s: %w", staticShowCommand, status, err)
	}
	if status != statusDone {
		return nil, fmt.Errorf("%s: status=%s", staticShowCommand, status)
	}
	return answer.Routes, nil
}

func staticShow(ctx context.Context, _ []string) error {
	return Observe(ctx, "static-show", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		rows, err := staticShowRows(ctx, p)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return fmt.Errorf("%s: expected a non-empty list", staticShowCommand)
		}
		byPrefix := make(map[string][]staticRow, len(rows))
		for _, row := range rows {
			byPrefix[row.Prefix] = append(byPrefix[row.Prefix], row)
		}
		def, ok := byPrefix["0.0.0.0/0"]
		if !ok {
			return fmt.Errorf("%s: 0.0.0.0/0 missing", staticShowCommand)
		}
		weights := make(map[string]uint32, len(def))
		for _, hop := range def {
			if hop.Metric != 100 {
				return fmt.Errorf("0.0.0.0/0 via %s metric = %d, want 100", hop.NextHop, hop.Metric)
			}
			if hop.Attributes.Tag == nil {
				return fmt.Errorf("0.0.0.0/0 via %s carries no tag, want 42", hop.NextHop)
			}
			if *hop.Attributes.Tag != 42 {
				return fmt.Errorf("0.0.0.0/0 via %s tag = %d, want 42", hop.NextHop, *hop.Attributes.Tag)
			}
			weights[hop.NextHop] = hop.Attributes.Weight
		}
		if len(def) != 2 {
			return fmt.Errorf("0.0.0.0/0 answers %d rows, want one per next hop (2): %+v", len(def), def)
		}
		want := map[string]uint32{"10.0.0.1": 3, "10.0.0.2": 1}
		if !maps.Equal(weights, want) {
			return fmt.Errorf("0.0.0.0/0 next-hop weights = %v, want %v", weights, want)
		}
		blackhole, ok := byPrefix["192.0.2.0/24"]
		if !ok {
			return fmt.Errorf("%s: 192.0.2.0/24 missing", staticShowCommand)
		}
		if len(blackhole) != 1 {
			return fmt.Errorf("192.0.2.0/24 answers %d rows, want the one row of a route with no next hop: %+v", len(blackhole), blackhole)
		}
		if blackhole[0].Attributes.ForwardingAction != "blackhole" {
			return fmt.Errorf("192.0.2.0/24 forwarding-action = %q, want blackhole", blackhole[0].Attributes.ForwardingAction)
		}
		fmt.Fprintln(os.Stderr, "OK: show rib static reports both routes with weights, metric and tag")
		return nil
	})
}

func staticTableInterfaceSetup(ctx context.Context, _ []string) error {
	if err := staticSetup("zens0", "192.168.1.2/24", "10.0.0.100/8")(ctx, nil); err != nil {
		return err
	}
	return staticSetup("tun100")(ctx, nil)
}

func staticTableInterface(ctx context.Context, _ []string) error {
	return Observe(ctx, "static-show", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		rows, err := staticShowRows(ctx, p)
		if err != nil {
			return err
		}
		if len(rows) < 3 {
			return fmt.Errorf("expected at least 3 rows, got %d", len(rows))
		}
		prefixes := make(map[string]bool)
		defaultTables := make(map[string]bool)
		var lns []staticRow
		for i := range rows {
			row := &rows[i]
			prefixes[row.Prefix] = true
			if row.Prefix != "0.0.0.0/0" {
				continue
			}
			defaultTables[row.Table] = true
			if row.Table != "lns" {
				continue
			}
			if row.Attributes.TableID == nil {
				return fmt.Errorf("lns 0.0.0.0/0 carries no table-id, want 100: %+v", row)
			}
			if *row.Attributes.TableID != 100 {
				return fmt.Errorf("lns 0.0.0.0/0 table-id = %d, want 100", *row.Attributes.TableID)
			}
			lns = append(lns, *row)
		}
		for _, prefix := range []string{"0.0.0.0/0", "10.0.0.0/8"} {
			if !prefixes[prefix] {
				return fmt.Errorf("%s: required prefix %s missing", staticShowCommand, prefix)
			}
		}
		if !defaultTables["default"] {
			return fmt.Errorf("0.0.0.0/0 should appear in the default table, got tables %v", defaultTables)
		}
		if len(lns) == 0 {
			return fmt.Errorf("0.0.0.0/0 should appear in lns (table 100), got tables %v", defaultTables)
		}
		for _, hop := range lns {
			if hop.Interface == "tun100" && hop.NextHop == "" {
				fmt.Fprintln(os.Stderr, "OK: show rib static reports 3 routes across default and lns, interface-only next-hop resolved")
				return nil
			}
		}
		return fmt.Errorf("lns 0.0.0.0/0 should have an interface-only next-hop on tun100, got %+v", lns)
	})
}
