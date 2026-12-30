// Design: docs/architecture/api/ipc_protocol.md -- ze-cli config tree and dashboard delta engines.
// Related: messages.go -- TreeDelta, TreePatchOp, and config message schemas.
// Related: server.go -- emits computed config and dashboard deltas.
// Related: client.go -- applies received deltas to reconstruct authoritative state.

package protocol

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/asn"
)

// TreePatchOp operation kinds.
const (
	TreePatchInsert  = "insert"
	TreePatchDelete  = "delete"
	TreePatchReplace = "replace"
)

const (
	treeDiffMaxCellCount   = 65536
	treeMaxPatchCount      = 128
	treeResyncBytesMin     = 64
	treeResyncThresholdNum = 3
	treeResyncThresholdDen = 4
	treePatchOverheadBytes = 32
)

var (
	// ErrFullResyncRequired indicates the client must request config.tree for a fresh snapshot.
	ErrFullResyncRequired = errors.New("ze-cli full candidate tree resync required")
	// ErrGenerationMismatch indicates a tree-delta's from-generation does not match local state.
	ErrGenerationMismatch = errors.New("ze-cli candidate generation mismatch")
	// ErrInvalidTreeDelta indicates a malformed or out-of-bounds TreePatchOp.
	ErrInvalidTreeDelta = errors.New("invalid ze-cli tree-delta patch")
)

// HashLines computes a canonical SHA-256 hex digest over an ordered slice of
// candidate configuration lines using length-prefixed framing so line boundaries
// cannot collide.
func HashLines(lines []string) string {
	h := sha256.New()
	var lenBuf [8]byte
	for _, line := range lines {
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(line)))
		h.Write(lenBuf[:])
		h.Write([]byte(line))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ComputeTreeDelta computes incremental patches transforming oldLines (at
// fromGen) into newLines (at toGen), falling back to FullResync when
// generations are non-consecutive or patch size exceeds the resync threshold.
func ComputeTreeDelta(fromGen, toGen uint64, oldLines, newLines []string) TreeDelta {
	if fromGen+1 != toGen {
		return TreeDelta{
			FromGeneration: fromGen,
			ToGeneration:   toGen,
			FullResync:     true,
		}
	}

	prefix := commonPrefixLen(oldLines, newLines)
	suffix := commonSuffixLen(oldLines[prefix:], newLines[prefix:])
	oldMid := oldLines[prefix : len(oldLines)-suffix]
	newMid := newLines[prefix : len(newLines)-suffix]

	if len(oldMid) == 0 && len(newMid) == 0 {
		return TreeDelta{
			FromGeneration: fromGen,
			ToGeneration:   toGen,
		}
	}

	var patches []TreePatchOp
	switch {
	case len(oldMid) == 0:
		patches = []TreePatchOp{{
			Op:    TreePatchInsert,
			Start: prefix,
			Lines: slices.Clone(newMid),
		}}
	case len(newMid) == 0:
		patches = []TreePatchOp{{
			Op:          TreePatchDelete,
			Start:       prefix,
			DeleteCount: len(oldMid),
		}}
	case len(oldMid)*len(newMid) <= treeDiffMaxCellCount:
		patches = diffMiddleHunks(prefix, oldMid, newMid)
	default:
		patches = []TreePatchOp{{
			Op:          TreePatchReplace,
			Start:       prefix,
			DeleteCount: len(oldMid),
			Lines:       slices.Clone(newMid),
		}}
	}

	if shouldFullResync(oldLines, newLines, patches) {
		return TreeDelta{
			FromGeneration: fromGen,
			ToGeneration:   toGen,
			FullResync:     true,
		}
	}

	return TreeDelta{
		FromGeneration: fromGen,
		ToGeneration:   toGen,
		Patches:        patches,
	}
}

func commonPrefixLen(a, b []string) int {
	limit := min(len(a), len(b))
	for i := range limit {
		if a[i] != b[i] {
			return i
		}
	}
	return limit
}

func commonSuffixLen(a, b []string) int {
	limit := min(len(a), len(b))
	for i := range limit {
		if a[len(a)-1-i] != b[len(b)-1-i] {
			return i
		}
	}
	return limit
}

func diffMiddleHunks(baseOffset int, oldMid, newMid []string) []TreePatchOp {
	m := len(oldMid)
	n := len(newMid)
	cols := n + 1
	dp := make([]int, (m+1)*cols)
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if oldMid[i] == newMid[j] {
				dp[i*cols+j] = dp[(i+1)*cols+j+1] + 1
				continue
			}
			down := dp[(i+1)*cols+j]
			right := dp[i*cols+j+1]
			dp[i*cols+j] = max(down, right)
		}
	}

	type anchor struct {
		oldIdx int
		newIdx int
	}
	var anchors []anchor
	i, j := 0, 0
	for i < m && j < n {
		if oldMid[i] == newMid[j] {
			anchors = append(anchors, anchor{oldIdx: i, newIdx: j})
			i++
			j++
			continue
		}
		if dp[(i+1)*cols+j] >= dp[i*cols+j+1] {
			i++
			continue
		}
		j++
	}
	anchors = append(anchors, anchor{oldIdx: m, newIdx: n})

	var patches []TreePatchOp
	prevOld, prevNew := 0, 0
	for _, a := range anchors {
		delCount := a.oldIdx - prevOld
		insLines := newMid[prevNew:a.newIdx]
		if delCount > 0 || len(insLines) > 0 {
			op := TreePatchReplace
			if delCount == 0 {
				op = TreePatchInsert
			} else if len(insLines) == 0 {
				op = TreePatchDelete
			}
			patches = append(patches, TreePatchOp{
				Op:          op,
				Start:       baseOffset + prevOld,
				DeleteCount: delCount,
				Lines:       slices.Clone(insLines),
			})
		}
		prevOld = a.oldIdx + 1
		prevNew = a.newIdx + 1
	}
	return patches
}

func shouldFullResync(oldLines, newLines []string, patches []TreePatchOp) bool {
	if len(oldLines) == 0 {
		return false
	}
	if len(patches) > treeMaxPatchCount {
		return true
	}
	if len(newLines) < 4 {
		return false
	}
	newBytes := 0
	for _, line := range newLines {
		newBytes += len(line) + 1
	}
	if newBytes < treeResyncBytesMin {
		return false
	}
	patchBytes := 0
	for _, p := range patches {
		patchBytes += treePatchOverheadBytes
		for _, line := range p.Lines {
			patchBytes += len(line) + 1
		}
	}
	return patchBytes*treeResyncThresholdDen >= newBytes*treeResyncThresholdNum
}

// ApplyTreeDelta applies delta onto lines at currentGen, returning the
// reconstructed candidate lines and updated generation.
func ApplyTreeDelta(lines []string, currentGen uint64, delta TreeDelta) ([]string, uint64, error) {
	if delta.FullResync {
		return nil, 0, ErrFullResyncRequired
	}
	if delta.FromGeneration != currentGen {
		return nil, 0, fmt.Errorf("%w: delta expects %d, local is %d", ErrGenerationMismatch, delta.FromGeneration, currentGen)
	}
	if delta.ToGeneration < delta.FromGeneration {
		return nil, 0, fmt.Errorf("%w: target generation %d precedes %d", ErrInvalidTreeDelta, delta.ToGeneration, delta.FromGeneration)
	}

	out := make([]string, 0, len(lines))
	cursor := 0
	for _, p := range delta.Patches {
		if err := validateTreePatch(p, cursor, len(lines)); err != nil {
			return nil, 0, err
		}
		out = append(out, lines[cursor:p.Start]...)
		out = append(out, p.Lines...)
		cursor = p.Start + p.DeleteCount
	}
	out = append(out, lines[cursor:]...)
	return out, delta.ToGeneration, nil
}

func validateTreePatch(p TreePatchOp, cursor, lineCount int) error {
	if p.Start < cursor {
		return fmt.Errorf("%w: overlapping patch start %d before cursor %d", ErrInvalidTreeDelta, p.Start, cursor)
	}
	if p.DeleteCount < 0 {
		return fmt.Errorf("%w: negative delete-count %d", ErrInvalidTreeDelta, p.DeleteCount)
	}
	if p.Start+p.DeleteCount > lineCount {
		return fmt.Errorf("%w: patch range [%d,%d) exceeds %d lines", ErrInvalidTreeDelta, p.Start, p.Start+p.DeleteCount, lineCount)
	}
	switch p.Op {
	case TreePatchInsert:
		if p.DeleteCount != 0 {
			return fmt.Errorf("%w: insert patch cannot delete %d lines", ErrInvalidTreeDelta, p.DeleteCount)
		}
		if len(p.Lines) == 0 {
			return fmt.Errorf("%w: insert patch has no lines", ErrInvalidTreeDelta)
		}
	case TreePatchDelete:
		if p.DeleteCount == 0 {
			return fmt.Errorf("%w: delete patch must delete at least one line", ErrInvalidTreeDelta)
		}
		if len(p.Lines) != 0 {
			return fmt.Errorf("%w: delete patch cannot carry replacement lines", ErrInvalidTreeDelta)
		}
	case TreePatchReplace:
		if p.DeleteCount == 0 {
			return fmt.Errorf("%w: replace patch must delete at least one line", ErrInvalidTreeDelta)
		}
		if len(p.Lines) == 0 {
			return fmt.Errorf("%w: replace patch must provide replacement lines", ErrInvalidTreeDelta)
		}
	default:
		return fmt.Errorf("%w: unknown patch op %q", ErrInvalidTreeDelta, p.Op)
	}
	return nil
}

// DashboardPeer holds one BGP peer row in dashboard snapshots and deltas.
type DashboardPeer struct {
	Name               string     `json:"name,omitempty"`
	Address            string     `json:"address"`
	RemoteAS           asn.Number `json:"remote-as"`
	State              string     `json:"state"`
	StateReason        string     `json:"state-reason,omitempty"`
	NextRetry          time.Time  `json:"next-retry,omitzero"`
	Uptime             string     `json:"uptime,omitempty"`
	UpdatesReceived    uint32     `json:"updates-received"`
	UpdatesSent        uint32     `json:"updates-sent"`
	KeepalivesReceived uint32     `json:"keepalives-received"`
	KeepalivesSent     uint32     `json:"keepalives-sent"`
	EORReceived        uint32     `json:"eor-received"`
	EORSent            uint32     `json:"eor-sent"`
	RoutesReceived     uint64     `json:"routes-received,omitempty"`
	RoutesAccepted     uint64     `json:"routes-accepted,omitempty"`
}

// DashboardSnapshot represents the complete BGP speaker and peer table state.
type DashboardSnapshot struct {
	RouterID         string          `json:"router-id,omitempty"`
	LocalAS          asn.Number      `json:"local-as,omitzero"`
	Uptime           string          `json:"uptime,omitempty"`
	PeersConfigured  int             `json:"peers-configured"`
	PeersEstablished int             `json:"peers-established"`
	Peers            []DashboardPeer `json:"peers,omitempty"`
}

// DashboardDelta carries only speaker header updates and changed/removed peers.
type DashboardDelta struct {
	FullResync       bool            `json:"full-resync,omitempty"`
	RouterID         string          `json:"router-id,omitempty"`
	LocalAS          asn.Number      `json:"local-as,omitzero"`
	Uptime           string          `json:"uptime,omitempty"`
	PeersConfigured  int             `json:"peers-configured"`
	PeersEstablished int             `json:"peers-established"`
	ChangedPeers     []DashboardPeer `json:"changed-peers,omitempty"`
	RemovedPeers     []string        `json:"removed-peers,omitempty"`
}

func dashboardPeerKey(p *DashboardPeer) string {
	if p.Name == "" {
		return p.Address
	}
	if p.Address == "" {
		return p.Name
	}
	return p.Name + "@" + p.Address
}

func dashboardPeersEqual(a, b *DashboardPeer) bool {
	if a.Name != b.Name {
		return false
	}
	if a.Address != b.Address {
		return false
	}
	if a.RemoteAS != b.RemoteAS {
		return false
	}
	if a.State != b.State {
		return false
	}
	if a.StateReason != b.StateReason {
		return false
	}
	if a.Uptime != b.Uptime {
		return false
	}
	if !a.NextRetry.Equal(b.NextRetry) {
		return false
	}
	if a.UpdatesReceived != b.UpdatesReceived {
		return false
	}
	if a.UpdatesSent != b.UpdatesSent {
		return false
	}
	if a.KeepalivesReceived != b.KeepalivesReceived {
		return false
	}
	if a.KeepalivesSent != b.KeepalivesSent {
		return false
	}
	if a.EORReceived != b.EORReceived {
		return false
	}
	if a.EORSent != b.EORSent {
		return false
	}
	if a.RoutesReceived != b.RoutesReceived {
		return false
	}
	if a.RoutesAccepted != b.RoutesAccepted {
		return false
	}
	return true
}

func dashboardHeadersEqual(a, b DashboardSnapshot) bool {
	if a.RouterID != b.RouterID {
		return false
	}
	if a.LocalAS != b.LocalAS {
		return false
	}
	if a.Uptime != b.Uptime {
		return false
	}
	if a.PeersConfigured != b.PeersConfigured {
		return false
	}
	if a.PeersEstablished != b.PeersEstablished {
		return false
	}
	return true
}

// ComputeDashboardDelta diffs next against prev and emits only changed or added
// peers plus removed peer keys. Returns (delta, false) when nothing changed.
func ComputeDashboardDelta(prev, next DashboardSnapshot) (DashboardDelta, bool) {
	prevByKey := make(map[string]*DashboardPeer, len(prev.Peers))
	for i := range prev.Peers {
		p := &prev.Peers[i]
		prevByKey[dashboardPeerKey(p)] = p
	}

	nextKeys := make(map[string]bool, len(next.Peers))
	var changedPeers []DashboardPeer
	for i := range next.Peers {
		p := &next.Peers[i]
		k := dashboardPeerKey(p)
		nextKeys[k] = true
		oldPeer, existed := prevByKey[k]
		if !existed || !dashboardPeersEqual(oldPeer, p) {
			changedPeers = append(changedPeers, *p)
		}
	}

	var removedPeers []string
	for i := range prev.Peers {
		k := dashboardPeerKey(&prev.Peers[i])
		if !nextKeys[k] {
			removedPeers = append(removedPeers, k)
		}
	}

	headerChanged := !dashboardHeadersEqual(prev, next)
	if !headerChanged && len(changedPeers) == 0 && len(removedPeers) == 0 {
		return DashboardDelta{}, false
	}

	return DashboardDelta{
		RouterID:         next.RouterID,
		LocalAS:          next.LocalAS,
		Uptime:           next.Uptime,
		PeersConfigured:  next.PeersConfigured,
		PeersEstablished: next.PeersEstablished,
		ChangedPeers:     changedPeers,
		RemovedPeers:     removedPeers,
	}, true
}

// ApplyDashboardDelta applies delta onto prev and returns the updated snapshot.
func ApplyDashboardDelta(prev DashboardSnapshot, delta DashboardDelta) DashboardSnapshot {
	out := DashboardSnapshot{
		RouterID:         delta.RouterID,
		LocalAS:          delta.LocalAS,
		Uptime:           delta.Uptime,
		PeersConfigured:  delta.PeersConfigured,
		PeersEstablished: delta.PeersEstablished,
	}
	if delta.FullResync {
		out.Peers = slices.Clone(delta.ChangedPeers)
		return out
	}

	removed := make(map[string]bool, len(delta.RemovedPeers))
	for _, k := range delta.RemovedPeers {
		removed[k] = true
	}
	changed := make(map[string]*DashboardPeer, len(delta.ChangedPeers))
	for i := range delta.ChangedPeers {
		p := &delta.ChangedPeers[i]
		changed[dashboardPeerKey(p)] = p
	}

	seen := make(map[string]bool, len(prev.Peers)+len(delta.ChangedPeers))
	out.Peers = make([]DashboardPeer, 0, len(prev.Peers)+len(delta.ChangedPeers))
	for i := range prev.Peers {
		p := &prev.Peers[i]
		k := dashboardPeerKey(p)
		if removed[k] {
			continue
		}
		if updated, ok := changed[k]; ok {
			out.Peers = append(out.Peers, *updated)
			seen[k] = true
			continue
		}
		out.Peers = append(out.Peers, *p)
		seen[k] = true
	}
	for i := range delta.ChangedPeers {
		p := &delta.ChangedPeers[i]
		k := dashboardPeerKey(p)
		if seen[k] {
			continue
		}
		out.Peers = append(out.Peers, *p)
		seen[k] = true
	}
	return out
}
