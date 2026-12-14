// Design: docs/architecture/cli/output-and-pipes.md
// Related: ospf_stage4_test.go -- command registration and engine fixtures.

package ospf

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/plugins/ospf/iface"
	"github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: a single v2 selector expands to its typed limit, and a word is
// judged only by the default key's type: `detail` is an interface name like
// any other (no former spelling is recognized), while the router-id key
// refuses it, as it refuses any word that is no router ID.
// PREVENTS: a word the default key's type refuses passing, or a former
// spelling recognized beside the key's type.
func TestOSPFRowLimitGrammar(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	for line, want := range map[string]string{
		"show ospf neighbor 192.0.2.1": "show ospf neighbor | limit router-id 192.0.2.1",
		"show ospf interface Eth0":     "show ospf interface | limit name Eth0",
		"show ospf interface detail":   "show ospf interface | limit name detail",
	} {
		if got, err := command.CanonicalLine(line); got != want || err != nil {
			t.Errorf("%s = %q, %v, want %q", line, got, err, want)
		}
	}
	for _, line := range []string{
		"show ospf neighbor detail",
		"show ospf neighbor bad", "show ospf neighbor | limit router-id 192.0.2.300",
		"show ospf ipv6 neighbor | limit router-id 2001:db8::1",
	} {
		if got, err := command.CanonicalLine(line); err == nil {
			t.Errorf("%s accepted as %q", line, got)
		}
	}
}

// VALIDATES: both versions narrow snapshots before rendering every level of detail.
// PREVENTS: discarding a selector when another key follows, or losing the AF tag.
func TestOSPFRowLimits(t *testing.T) {
	v4, inst, set := newStage4TestEngines(t)
	for _, e := range []*engine{v4, set.engines[afIPv4Unicast], set.engines[afIPv6Unicast]} {
		e.cfg.Interfaces = append(e.cfg.Interfaces, interfaceConfig{Name: "Eth9"})
		rt := iface.New(iface.Config{Name: "Eth9"}, nil, iface.NopMetrics())
		t.Cleanup(rt.Stop)
		e.interfaces["Eth9"] = rt
		for i, name := range []string{"Eth9", "eth0"} {
			id := types.RouterID{192, 0, 2, byte(i + 1)}
			e.neighbors.ConfigureInterface(neighbor.InterfaceConfig{
				Name: name, RouterID: e.cfg.RouterID, NetworkType: "broadcast", DeadInterval: 40,
			})
			e.neighbors.Hello(neighbor.HelloInput{
				InterfaceName: name, LocalRouterID: e.cfg.RouterID, NeighborID: id,
				Address: netip.AddrFrom4([4]byte(id)), Priority: 1, TwoWay: true,
				NetworkType: "broadcast", DeadInterval: 40, Now: time.Now(),
			})
		}
	}
	limit := func(key, value string) sdk.PipeOperation {
		return sdk.PipeOperation{Name: "limit", Args: []string{key, value}}
	}
	rid := limit("router-id", "192.0.2.1")
	link := limit("interface", "Eth9")
	name := limit("name", "Eth9")
	af := limit("address-family", "ipv4-unicast")
	for _, tc := range []struct {
		cmd, field, family string
		pipes              []sdk.PipeOperation
		count              int
	}{
		{cmdShowNeighbor, "neighbors", "", []sdk.PipeOperation{rid}, 1},
		{cmdShowNeighbor, "neighbors", "", []sdk.PipeOperation{link}, 1},
		{cmdShowNeighbor, "neighbors", "", []sdk.PipeOperation{rid, limit("interface", "eth0")}, 0},
		{cmdShowInterface, "interfaces", "", []sdk.PipeOperation{name}, 1},
		{cmdShowNeighbor, "neighbors", "", []sdk.PipeOperation{limit("router-id", "192.0.2.99")}, 0},
		{cmdShowIPv6Neighbor, "neighbors", "ipv4-unicast", []sdk.PipeOperation{af, rid}, 1},
		{cmdShowIPv6Neighbor, "neighbors", "ipv4-unicast", []sdk.PipeOperation{link, af}, 1},
		{cmdShowIPv6Interface, "interfaces", "ipv4-unicast", []sdk.PipeOperation{name, af}, 1},
		{cmdShowIPv6Interface, "interfaces", "ipv4-unicast", []sdk.PipeOperation{af, name}, 1},
		{cmdShowIPv6Neighbor, "neighbors", "", []sdk.PipeOperation{limit("router-id", "192.0.2.99")}, 0},
	} {
		for _, view := range []sdk.PipeOperation{{}, {Name: "depth", Args: []string{"2"}}, {Name: "recursive"}} {
			pipes := tc.pipes
			if view.Name != "" {
				pipes = append(pipes, view)
			}
			raw := execOSPFStage4JSON(t, v4, inst, set, tc.cmd, pipes)
			var answer map[string][]map[string]any
			if err := json.Unmarshal(raw, &answer); err != nil {
				t.Fatal(err)
			}
			rows := answer[tc.field]
			if rows == nil {
				t.Errorf("%s %v missing %s array in %s", tc.cmd, pipes, tc.field, raw)
				continue
			}
			if len(rows) != tc.count {
				t.Errorf("%s %v want %d rows, got %s", tc.cmd, pipes, tc.count, raw)
				continue
			}
			for _, row := range rows {
				key := "interface"
				if tc.field == "interfaces" && (tc.family == "" || view.Name != "") {
					key = "name"
				}
				if row[key] != "Eth9" || (tc.family != "" && row["address-family"] != tc.family) {
					t.Errorf("%s %v wrong interface or family in %s", tc.cmd, pipes, raw)
				}
				if tc.field == "neighbors" && row["router-id"] != "192.0.2.1" {
					t.Errorf("%s %v wrong router ID in %s", tc.cmd, pipes, raw)
				}
			}
		}
	}
}

// VALIDATES: the owner lists the interfaces held by the selected engines.
// PREVENTS: an unknown name looking like an interface with no neighbors.
func TestOSPFRowLimitNames(t *testing.T) {
	v4, inst, set := newStage4TestEngines(t)
	for _, tc := range []struct{ cmd, key string }{
		{cmdShowNeighbor, "interface"}, {cmdShowInterface, "name"},
		{cmdShowIPv6Neighbor, "interface"}, {cmdShowIPv6Interface, "name"},
	} {
		ops := []sdk.PipeOperation{{Name: "limit", Args: []string{tc.key, "Eth0"}}}
		if strings.Contains(tc.cmd, "ipv6") {
			ops = append(ops, sdk.PipeOperation{Name: "limit", Args: []string{"address-family", "ipv6-unicast"}})
		}
		status, _, err := executeOSPFCommand(v4, inst, set, tc.cmd, nil, ops)
		if status != ospfStatusError || err == nil || !strings.Contains(err.Error(), "eth0") || strings.Contains(err.Error(), "eth1") {
			t.Errorf("%s unknown interface should list only eth0, got %s %v", tc.cmd, status, err)
		}
		ops[0].Args[1] = "eth0"
		execOSPFStage4JSON(t, v4, inst, set, tc.cmd, ops)
	}
}

// VALIDATES: each row selector takes one value per command.
// PREVENTS: a second limit silently replacing the first.
func TestOSPFRowLimitDuplicate(t *testing.T) {
	v4, inst, set := newStage4TestEngines(t)
	for _, tc := range []struct{ cmd, key, first, second string }{
		{cmdShowNeighbor, "router-id", "192.0.2.1", "192.0.2.2"},
		{cmdShowNeighbor, "interface", "eth1", "eth0"},
		{cmdShowIPv6Interface, "name", "eth0", "eth1"},
		{cmdShowIPv6Neighbor, "address-family", "ipv6-unicast", "ipv4-unicast"},
	} {
		ops := []sdk.PipeOperation{
			{Name: "limit", Args: []string{tc.key, tc.first}},
			{Name: "limit", Args: []string{strings.ToUpper(tc.key), tc.second}},
		}
		status, _, err := executeOSPFCommand(v4, inst, set, tc.cmd, nil, ops)
		if status != ospfStatusError || err == nil || !strings.Contains(err.Error(), tc.key+" more than once") {
			t.Errorf("%s accepted duplicate %s or gave the wrong refusal, got %s %v", tc.cmd, tc.key, status, err)
		}
	}
}
