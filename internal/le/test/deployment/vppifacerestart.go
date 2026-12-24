// Design: docs/architecture/testing/interop.md -- real VPP kept across a Ze restart
// Related: vppifacedelete.go -- the interface table reader this proof shares
// Related: internal/plugins/iface/vpp/kept.go -- how Ze recognizes what it made

package testdeployment

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// restartGone is what the second Ze deletes: a tunnel of each kind and the
// WireGuard interface. VPP deletes each one only with the message of its kind.
var restartGone = []string{"again-gre", "again-ipip2", "again-vxlan2", "again-wg"}

// restartKept is what the second Ze must leave as it found it.
var restartKept = []string{"again-dum", "again-dum.300", "again-ipip", "again-vxlan"}

// The endpoints differ from those of the gre-tunnel scenario, because VPP holds
// one tunnel for a pair of endpoints and the scenarios share one VPP. The GRE
// tunnel is the second one of that VPP, and the config has two IPIP tunnels, so
// both kinds also prove that Ze can make more than one.
const (
	restartKeptBlock = `    dummy again-dum {
        unit default { ipv4 { address [ 10.96.1.1/24 ]; } }
        unit v300 {
            vlan-id 300;
            ipv4 { address [ 10.96.2.1/24 ]; }
        }
    }
    tunnel again-ipip {
        encapsulation { ipip { local { ip 10.96.1.1; } remote { ip 10.96.1.3; } } }
    }
    tunnel again-vxlan {
        encapsulation { vxlan { vni 300; local { ip 10.96.1.1; } remote { ip 10.96.1.4; } } }
    }
`
	// The private key is the one of the wireguard scenario and protects nothing.
	restartGoneBlock = `    tunnel again-gre {
        encapsulation { gre { local { ip 10.96.1.1; } remote { ip 10.96.1.2; } } }
    }
    tunnel again-ipip2 {
        encapsulation { ipip { local { ip 10.96.1.1; } remote { ip 10.96.1.5; } } }
    }
    tunnel again-vxlan2 {
        encapsulation { vxlan { vni 301; local { ip 10.96.1.1; } remote { ip 10.96.1.4; } } }
    }
    wireguard again-wg {
        listen-port 51830;
        source-address 10.96.1.1;
        private-key "aHZkc2ZqaHZra2hkZnZoamtkc2Zoa2RoaGRma2poZmg=";
    }
`
)

func restartConfig(blocks ...string) string {
	var text textbuf.Buffer
	text.Str(vppBase).Str("interface {\n    backend vpp;\n")
	for _, block := range blocks {
		text.Str(block)
	}
	return text.Str("}\n").String()
}

// proveZeRestart stops Ze while VPP keeps running, starts it again on the same
// configuration, then removes the interfaces of restartGone. The second Ze must
// delete those and leave the others under the VPP index they had.
func (v *vppIface) proveZeRestart(container string, one *vppScenario) (ScenarioResult, error) {
	result := ScenarioResult{Feature: one.feature, Outcome: OutcomeFail, Detail: one.missingDetail}
	if err := v.stageConfig(container, one.file); err != nil {
		return result, err
	}
	all := slices.Concat(restartKept, restartGone)
	first, pending, err := v.runRestartStage(container, one.file, "", all, &result)
	if err != nil {
		return result, err
	}
	if pending != "" {
		return result, nil
	}
	if err := v.checkDaemonsStopped(); err != nil {
		return result, err
	}

	want := maps.Clone(first)
	for _, name := range restartGone {
		delete(want, name)
	}
	second, pending, err := v.runRestartStage(container, one.file, restartConfig(restartKeptBlock), restartKept, &result)
	if err != nil {
		return result, err
	}
	if pending != "" {
		return result, nil
	}
	if !maps.Equal(second, want) {
		result.Evidence = append(result.Evidence, joined("the first Ze left ", indexText(want), ", and the second one holds ", indexText(second)))
		return result, nil
	}
	result.Outcome = OutcomePass
	result.Detail = one.provenDetail
	return result, nil
}

// runRestartStage runs one Ze from its start to its exit. With reload set, it
// reloads that configuration first. It answers the index of each scenario
// interface once VPP holds exactly names, or what was still different.
func (v *vppIface) runRestartStage(container, file, reload string, names []string, result *ScenarioResult) (map[string]uint32, string, error) {
	daemon, seen, err := v.startReloadable(container, file)
	if err != nil {
		return nil, "", err
	}
	defer v.stopVPPProcess(daemon, seen)
	if reload != "" {
		// A Ze that has not read its file yet would start on the new one, and
		// would then have no interface to delete.
		if !await(seen, vppDaemonReadyLine, daemon, v.ScenarioWait) {
			result.LogTail = seen.tailLines()
			return nil, "", errors.New("the second Ze did not start in time for its reload")
		}
		if err := v.reloadConfig(container, file, reload, daemon); err != nil {
			return nil, "", err
		}
	}
	deadline := time.Now().Add(v.ScenarioWait)
	for {
		if daemon.exited() {
			result.LogTail = seen.tailLines()
			return nil, "", errors.New("the daemon exited during its restart proof")
		}
		held, pending, err := v.scenarioInterfaces(container, names)
		if err != nil {
			return nil, "", err
		}
		if pending == "" {
			return held, "", nil
		}
		if !time.Now().Before(deadline) {
			result.Evidence = append(result.Evidence, pending)
			result.LogTail = seen.tailLines()
			return nil, pending, nil
		}
		select {
		case <-v.ctx.Done():
			return nil, "", v.ctx.Err()
		case <-time.After(vppQueryPoll):
		}
	}
}

// scenarioInterfaces reads the interfaces whose tag carries a name of this
// scenario. pending says how they differ from names, a name held twice included.
func (v *vppIface) scenarioInterfaces(container string, names []string) (held map[string]uint32, pending string, err error) {
	table, ok := v.vppctl(container, "show interface")
	if !ok {
		return nil, "", errors.New("VPP interface query failed during the restart proof")
	}
	held = map[string]uint32{}
	for vppName, index := range vppInterfaceIndexes(table) {
		text, ok := v.vppctl(container, joined("show interface tag ", vppName))
		if !ok {
			return nil, "", errors.New("VPP tag query failed for " + vppName)
		}
		name := vppTagName(text)
		if !strings.HasPrefix(name, "again-") {
			continue
		}
		if _, twice := held[name]; twice {
			return nil, joined("VPP holds ", name, " twice"), nil
		}
		held[name] = index
	}
	have := slices.Sorted(maps.Keys(held))
	if want := slices.Sorted(slices.Values(names)); !slices.Equal(have, want) {
		return held, joined("VPP holds ", strings.Join(have, " "), ", want ", strings.Join(want, " ")), nil
	}
	return held, "", nil
}

// indexText writes the VPP index of each interface, in name order.
func indexText(held map[string]uint32) string {
	var text textbuf.Buffer
	for i, name := range slices.Sorted(maps.Keys(held)) {
		if i > 0 {
			text.Str(" ")
		}
		text.Str(name).Str("=").Int(int64(held[name]))
	}
	return text.String()
}

// vppTagName reads `show interface tag <name>` (src/vnet/interface_cli.c), one
// line "<name>: <tag>", and answers the Ze name in the tag, or nothing.
func vppTagName(output string) string {
	_, tag, _ := strings.Cut(strings.TrimSpace(output), ": ")
	name, ours := strings.CutPrefix(tag, "ze:")
	// refuse-by-default: guards scenarioInterfaces -- an interface with no tag of Ze is not one of this scenario
	if !ours {
		return ""
	}
	return name
}
