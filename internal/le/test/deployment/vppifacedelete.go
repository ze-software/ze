// Design: docs/architecture/testing/interop.md -- real VPP interface deletion proof
// Related: vppifaceqos.go -- the other scenario that reloads one running daemon
// Related: internal/plugins/iface/vpp/delete.go -- DeleteInterface

package testdeployment

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The nodes `show interface features` lists for the two states VPP keeps by
// interface index. VPP puts mpls-not-enabled on every interface that does NOT
// accept labeled frames (mpls_sw_interface_enable_disable), so its absence is
// the enabled state. The enable count `show mpls interface` prints is not used:
// it is the value that survives a deleted interface.
const (
	mplsRefusedNode = "mpls-not-enabled"
	urpfStrictNode  = "ip4-rx-urpf-strict"
)

// deleteVLANID belongs only to this scenario inside its private container.
const deleteVLANID = "200"

// The interface blocks the stages of the scenario are built from. plain0 never
// accepts labeled frames, so it shows that the probe can tell the two states
// apart.
const (
	deleteGoneHead = `    dummy gone0 {
        unit default {
            ipv4 {
                address [ 10.97.1.1/24 ];
                rpf-check strict;
            }
            mpls { enabled true; }
        }
`
	deleteGoneVLAN = `        unit v200 {
            vlan-id 200;
            mpls { enabled true; }
        }
`
	deleteBlockEnd = "    }\n"
	deleteKept     = `    dummy kept0 {
        unit default {
            ipv4 { address [ 10.97.2.1/24 ]; }
            mpls { enabled true; }
        }
    }
    dummy plain0 {
        unit default { ipv4 { address [ 10.97.3.1/24 ]; } }
    }
`
	deleteAdded = `    dummy added0 {
        unit default {
            ipv4 {
                address [ 10.97.4.1/24 ];
                rpf-check strict;
            }
            mpls { enabled true; }
        }
    }
`
)

func deleteConfig(blocks ...string) string {
	var text textbuf.Buffer
	text.Str(vppBaseLCP).Str("interface {\n    backend vpp;\n")
	for _, block := range blocks {
		text.Str(block)
	}
	return text.Str("}\n").String()
}

// lcpPair is one line of VPP's `show lcp`: the VPP names of the interface and
// of the TAP Linux sends through.
type lcpPair struct {
	phy string
	tap string
}

// deleteView is what VPP holds at one moment: its interfaces by VPP name, and
// its LCP pairs by the Linux name, which is the name Ze's configuration gives.
type deleteView struct {
	index map[string]uint32
	pairs map[string]lcpPair
}

// deleteProof carries what one stage learned to the next.
type deleteProof struct {
	v         *vppIface
	container string
	daemon    *running
	first     deleteView
}

// proveInterfaceDelete keeps one daemon alive through three reloads: the VLAN
// goes, then the dummy that carried it, then a new dummy takes the index the
// deleted one released. VPP's own state supplies the verdict.
func (v *vppIface) proveInterfaceDelete(container string, one *vppScenario) (ScenarioResult, error) {
	result := ScenarioResult{Feature: one.feature, Outcome: OutcomeFail, Detail: one.missingDetail}
	if err := v.stageConfig(container, one.file); err != nil {
		return result, err
	}
	daemon, seen, err := v.startReloadable(container, one.file)
	if err != nil {
		return result, err
	}
	defer v.stopVPPProcess(daemon, seen)

	proof := &deleteProof{v: v, container: container, daemon: daemon}
	stages := []struct {
		name   string
		config string
		check  func(deleteView) (string, error)
	}{
		{name: "created", check: proof.created},
		{name: "VLAN deleted", config: deleteConfig(deleteGoneHead, deleteBlockEnd, deleteKept), check: proof.vlanDeleted},
		{name: "dummy deleted", config: deleteConfig(deleteKept), check: proof.dummyDeleted},
		{name: "index reused", config: deleteConfig(deleteKept, deleteAdded), check: proof.indexReused},
	}
	for _, stage := range stages {
		if stage.config != "" {
			if err := v.reloadConfig(container, one.file, stage.config, daemon); err != nil {
				return result, err
			}
		}
		pending, err := proof.await(stage.check)
		if err != nil {
			result.LogTail = seen.tailLines()
			return result, fmt.Errorf("stage %q: %w", stage.name, err)
		}
		if pending != "" {
			result.Evidence = append(result.Evidence, joined(stage.name, ": ", pending))
			result.LogTail = seen.tailLines()
			return result, nil
		}
		result.Evidence = append(result.Evidence, joined(stage.name, ": as expected"))
	}
	result.Outcome = OutcomePass
	result.Detail = one.provenDetail
	return result, nil
}

// await polls VPP until check has nothing left to wait for, and answers what
// was still missing when the bound passed.
func (p *deleteProof) await(check func(deleteView) (string, error)) (string, error) {
	deadline := time.Now().Add(p.v.ScenarioWait)
	for {
		if p.daemon.exited() {
			return "", errors.New("the daemon exited during its deletion proof")
		}
		view, err := p.v.readDeleteView(p.container)
		if err != nil {
			return "", err
		}
		pending, err := check(view)
		if err != nil {
			return "", err
		}
		if pending == "" {
			return "", nil
		}
		if !time.Now().Before(deadline) {
			return pending, nil
		}
		select {
		case <-p.v.ctx.Done():
			return pending, p.v.ctx.Err()
		case <-time.After(vppQueryPoll):
		}
	}
}

func (v *vppIface) readDeleteView(container string) (deleteView, error) {
	interfaces, ok := v.vppctl(container, "show interface")
	if !ok {
		return deleteView{}, errors.New("VPP interface query failed during the deletion proof")
	}
	pairs, ok := v.vppctl(container, "show lcp")
	if !ok {
		return deleteView{}, errors.New("VPP LCP query failed during the deletion proof")
	}
	return deleteView{index: vppInterfaceIndexes(interfaces), pairs: lcpPairs(pairs)}, nil
}

func (p *deleteProof) created(view deleteView) (string, error) {
	for _, name := range []string{"gone0", "kept0", "plain0"} {
		// refuse-by-default: guards await -- the text is the reason to ask again, and the scenario fails when it stays
		if _, ok := view.pairs[name]; !ok {
			return joined("VPP has no LCP pair for ", name), nil
		}
	}
	gone := view.pairs["gone0"]
	vlan := joined(gone.phy, ".", deleteVLANID)
	// refuse-by-default: guards await -- the text is the reason to ask again, and the scenario fails when it stays
	if _, ok := view.index[vlan]; !ok {
		return joined("VPP has no VLAN ", vlan), nil
	}
	if pending, err := p.labels(vlan, gone.phy, gone.tap); err != nil {
		return "", err
	} else if pending != "" {
		return pending, nil
	}
	if pending, err := p.sourceCheck(gone.phy); err != nil {
		return "", err
	} else if pending != "" {
		return pending, nil
	}
	plain, err := p.features(view.pairs["plain0"].phy)
	if err != nil {
		return "", err
	}
	if !slices.Contains(plain, mplsRefusedNode) {
		return "", errors.New("VPP lists no " + mplsRefusedNode + " on an interface without MPLS, so the probe cannot tell the two states apart")
	}
	p.first = view
	return p.keptUnchanged(view)
}

func (p *deleteProof) vlanDeleted(view deleteView) (string, error) {
	gone := p.first.pairs["gone0"]
	vlan := joined(gone.phy, ".", deleteVLANID)
	// Checked first: a missing parent is the defect itself, and no later poll
	// brings it back.
	index, ok := view.index[gone.phy]
	// refuse-by-default: guards await -- the text is the reason to ask again, and the scenario fails when it stays
	if !ok {
		return joined("deleting VLAN ", vlan, " took its parent ", gone.phy, " with it"), nil
	}
	if index != p.first.index[gone.phy] {
		return joined("deleting VLAN ", vlan, " gave its parent ", gone.phy, " another index"), nil
	}
	if _, ok := view.index[vlan]; ok {
		return joined("VPP still has the VLAN ", vlan), nil
	}
	// lcp-auto-subint gives the VLAN a pair of its own.
	for host, pair := range view.pairs {
		if pair.phy == vlan {
			return joined("VPP still has the LCP pair of the VLAN, ", host), nil
		}
	}
	if pending, err := p.labels(gone.phy, gone.tap); err != nil {
		return "", err
	} else if pending != "" {
		return pending, nil
	}
	return p.keptUnchanged(view)
}

func (p *deleteProof) dummyDeleted(view deleteView) (string, error) {
	gone := p.first.pairs["gone0"]
	for _, name := range []string{gone.phy, gone.tap} {
		if _, ok := view.index[name]; ok {
			return joined("VPP still has ", name), nil
		}
	}
	if _, ok := view.pairs["gone0"]; ok {
		return "VPP still has the LCP pair of gone0", nil
	}
	return p.keptUnchanged(view)
}

func (p *deleteProof) indexReused(view deleteView) (string, error) {
	added, ok := view.pairs["added0"]
	// refuse-by-default: guards await -- the text is the reason to ask again, and the scenario fails when it stays
	if !ok {
		return "VPP has no LCP pair for added0", nil
	}
	released := p.first.index[p.first.pairs["gone0"].phy]
	index, ok := view.index[added.phy]
	// refuse-by-default: guards await -- the text is the reason to ask again, and the scenario fails when it stays
	if !ok {
		return joined("VPP lists no index for ", added.phy), nil
	}
	if index != released {
		return "", fmt.Errorf("VPP gave added0 index %d and not the released index %d, so this run proves nothing about a reused index",
			index, released)
	}
	if pending, err := p.labels(added.phy, added.tap); err != nil {
		return "", err
	} else if pending != "" {
		return pending, nil
	}
	if pending, err := p.sourceCheck(added.phy); err != nil {
		return "", err
	} else if pending != "" {
		return pending, nil
	}
	return p.keptUnchanged(view)
}

// keptUnchanged checks the interface no stage touches: a reload that turned
// MPLS off on its TAP would drop the labeled frames Linux sends.
func (p *deleteProof) keptUnchanged(view deleteView) (string, error) {
	kept := p.first.pairs["kept0"]
	if view.pairs["kept0"] != kept {
		return "the LCP pair of kept0 changed", nil
	}
	return p.labels(kept.phy, kept.tap)
}

// labels answers what is missing until every named interface accepts labeled
// frames.
func (p *deleteProof) labels(names ...string) (string, error) {
	for _, name := range names {
		nodes, err := p.features(name)
		if err != nil {
			return "", err
		}
		if slices.Contains(nodes, mplsRefusedNode) {
			return joined(name, " refuses labeled frames"), nil
		}
	}
	return "", nil
}

func (p *deleteProof) sourceCheck(name string) (string, error) {
	nodes, err := p.features(name)
	if err != nil {
		return "", err
	}
	if !slices.Contains(nodes, urpfStrictNode) {
		return joined(name, " does not check source addresses"), nil
	}
	return "", nil
}

func (p *deleteProof) features(name string) ([]string, error) {
	text, ok := p.v.vppctl(p.container, joined("show interface features ", name))
	if !ok {
		return nil, errors.New("VPP feature query failed for " + name)
	}
	nodes := vppFeatureNodes(text)
	if nodes == nil {
		return nil, errors.New("VPP listed no feature path for " + name + ": " + strings.TrimSpace(text))
	}
	return nodes, nil
}

// vppFeatureNodes reads vnet_interface_features_show (src/vnet/feature/feature.c):
// one arc name with a colon per line, then its nodes indented. It answers nil
// for text that lists no arc, which an unknown interface name produces.
func vppFeatureNodes(output string) []string {
	var nodes []string
	for line := range strings.SplitSeq(output, "\n") {
		name := strings.TrimSpace(line)
		if strings.HasSuffix(name, ":") {
			if nodes == nil {
				nodes = []string{}
			}
			continue
		}
		if nodes == nil {
			continue
		}
		if name == "" {
			continue
		}
		nodes = append(nodes, name)
	}
	return nodes
}

// vppInterfaceIndexes reads VPP's Name/Idx table. A line whose second word is
// not an index is the header or a counter.
func vppInterfaceIndexes(output string) map[string]uint32 {
	indexes := map[string]uint32{}
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		index, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil {
			continue
		}
		indexes[fields[0]] = uint32(index)
	}
	return indexes
}

// lcpPairs reads format_lcp_itf_pair (src/plugins/linux-cp/lcp_interface.c):
// itf-pair: [n] <interface> <tap> <linux name> <linux index> type tap.
func lcpPairs(output string) map[string]lcpPair {
	pairs := map[string]lcpPair{}
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		if fields[0] != "itf-pair:" {
			continue
		}
		pairs[fields[4]] = lcpPair{phy: fields[2], tap: fields[3]}
	}
	return pairs
}
