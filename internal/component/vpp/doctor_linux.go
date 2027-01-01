//go:build linux

// Design: docs/architecture/vpp-host-tuning.md -- ze doctor check for the boot-time
// hugepage reservation VPP depends on. Reads sysfs/procfs behind overridable
// roots so it is unit-testable against fixtures. Registered from the vpp
// component (owning package) via register_linux.go.

package vpp

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// doctorHugepagesRootEnv, when set, prefixes every procfs/sysfs path the
// check reads so functional tests can run it hermetically against fixtures.
const doctorHugepagesRootEnv = "ze.test.doctor.hugepages-root"

// hugepageDoctorRoots are the procfs/sysfs paths the hugepage doctor check reads.
// Held in a struct so tests can point them at fixture directories.
type hugepageDoctorRoots struct {
	sysfs     string // /sys/kernel/mm/hugepages
	nodeSysfs string // /sys/devices/system/node
	cmdline   string // /proc/cmdline
	meminfo   string // /proc/meminfo
	cpuinfo   string // /proc/cpuinfo
}

var defaultHugepageDoctorRoots = hugepageDoctorRoots{
	sysfs:     "/sys/kernel/mm/hugepages",
	nodeSysfs: "/sys/devices/system/node",
	cmdline:   "/proc/cmdline",
	meminfo:   "/proc/meminfo",
	cpuinfo:   "/proc/cpuinfo",
}

var _ = env.MustRegister(env.EnvEntry{
	Key:         doctorHugepagesRootEnv,
	Type:        envTypeString,
	Description: "Override procfs/sysfs root prefix for the VPP hugepage doctor check (functional tests)",
	Private:     true,
})

// vppHugepagesDoctorCheck is the doctor check registered from register_linux.go.
func vppHugepagesDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-hugepages",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        820,
		Component:    componentVPP,
		Dependencies: []string{dependencyKernel},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPHugepagesCode},
		Check:        checkVPPHugepages,
	}
}

// hugepageParams are the VPP config values evaluated against the host, plus the
// roots to read and the target arch.
type hugepageParams struct {
	pageSize string // "2M", "1G", or explicit base-page "default"
	mainHeap string // e.g. "1G"
	buffers  int64
	statseg  string // e.g. "512M"
	goarch   string
	roots    hugepageDoctorRoots
}

// checkVPPHugepages is the registered doctor check. It fires only when VPP is
// enabled and reports the host's boot-time hugepage reservation against what the
// VPP config needs.
func checkVPPHugepages(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	params, ok := hugepageParamsFromTree(tree)
	if !ok {
		return nil
	}
	params.goarch = runtime.GOARCH
	params.roots = hugepageRootsFromEnv()
	return evaluateVPPHugepages(params)
}

// hugepageRootsFromEnv returns the default host roots, or fixture roots under a
// prefix when doctorHugepagesRootEnv or hostRootEnv is set (functional-test
// hermeticity).
func hugepageRootsFromEnv() hugepageDoctorRoots {
	prefix := strings.TrimSpace(env.Get(doctorHugepagesRootEnv))
	if prefix == "" {
		prefix = strings.TrimSpace(env.Get(hostRootEnv))
	}
	if prefix == "" {
		return defaultHugepageDoctorRoots
	}
	return hugepageDoctorRoots{
		sysfs:     filepath.Join(prefix, "sys", "kernel", "mm", "hugepages"),
		nodeSysfs: filepath.Join(prefix, "sys", "devices", "system", "node"),
		cmdline:   filepath.Join(prefix, "proc", "cmdline"),
		meminfo:   filepath.Join(prefix, "proc", "meminfo"),
		cpuinfo:   filepath.Join(prefix, "proc", "cpuinfo"),
	}
}

// hugepageParamsFromTree extracts the hugepage-relevant VPP settings from the
// config tree. ok is false when VPP is absent or disabled (the check is silent).
func hugepageParamsFromTree(tree *config.Tree) (hugepageParams, bool) {
	vpp := tree.GetContainer(componentVPP)
	if vpp == nil {
		return hugepageParams{}, false
	}
	if enabled, _ := vpp.Get("enabled"); enabled != yangTrue {
		return hugepageParams{}, false
	}
	p := hugepageParams{pageSize: "2M", mainHeap: "1G", buffers: 128000, statseg: "512M"}
	if mem := vpp.GetContainer("memory"); mem != nil {
		if v, ok := mem.Get("hugepage-size"); ok && v != "" {
			p.pageSize = v
		}
		if v, ok := mem.Get("main-heap"); ok && v != "" {
			p.mainHeap = v
		}
		if v, ok := mem.Get("buffers"); ok && v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				p.buffers = n
			}
		}
	}
	if stats := vpp.GetContainer("stats"); stats != nil {
		if v, ok := stats.Get("segment-size"); ok && v != "" {
			p.statseg = v
		}
	}
	return p, true
}

const hugepageSize2MFix = "set vpp memory hugepage-size 2M"

// evaluateVPPHugepages performs the host reads and returns diagnostics for
// AC-9..AC-12 and multi-node per-NUMA hugepage reservations. It short-circuits
// to a single error when no pages are reserved.
func evaluateVPPHugepages(p hugepageParams) []diagnostic.Diagnostic {
	if p.pageSize == memoryPageModeBase {
		return nil
	} // explicit base pages request no hugepage reservation
	sizeKB, sizeBytes, ok := hugepageSizeKB(p.pageSize)
	if !ok {
		return []diagnostic.Diagnostic{{Code: doctorVPPHugepagesCode, Severity: diagnostic.SeverityError, Message: "VPP memory page mode " + strconv.Quote(p.pageSize) + " is unsupported", Fix: hugepageSize2MFix}}
	}

	if nodes, multiNode := readPerNodeHugepages(p.roots.nodeSysfs, sizeKB); multiNode {
		return evaluateMultiNodeHugepages(p, nodes, sizeBytes)
	}

	var diags []diagnostic.Diagnostic
	var tb textbuf.Buffer

	const singleNodeHugepagesFix = "image.hugepages or hugepages=<count> on boot cmdline"

	nr, present := readNrHugepages(p.roots.sysfs, sizeKB)
	if !present || nr == 0 {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPHugepagesCode,
			Severity: diagnostic.SeverityError,
			Message: tb.Reset().Str("VPP hugepages: no ").Str(p.pageSize).
				Str(" hugepages reserved on this host").String(),
			Fix: singleNodeHugepagesFix,
		}}
	}
	reservedBytes := nr * sizeBytes

	// AC-11: the boot cmdline requested more pages than the kernel reserved.
	if requested := parseCmdlineHugepages(p.roots.cmdline); requested > 0 {
		if total, okTotal := parseMeminfoHugePagesTotal(p.roots.meminfo); okTotal && total < requested {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPHugepagesCode,
				Severity: diagnostic.SeverityWarning,
				Message: tb.Reset().Str("VPP hugepages: boot cmdline requested ").Int(requested).
					Str(" pages but only ").Int(total).Str(" are reserved (kernel clamped)").String(),
				Fix: singleNodeHugepagesFix,
			})
		}
	}

	// AC-10: the reservation is smaller than VPP's estimated need.
	need := parseSizeBytes(p.mainHeap) + p.buffers*2048 + parseSizeBytes(p.statseg)
	if need > 0 && reservedBytes < need {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorVPPHugepagesCode,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Reset().Str("VPP hugepages: reserved ").Int(reservedBytes).
				Str(" bytes is below the estimated VPP need of ").Int(need).
				Str(" bytes (main-heap + buffers*2048 + statseg)").String(),
			Fix: singleNodeHugepagesFix,
		})
	}

	// AC-12: 1G pages configured on an amd64 CPU without pdpe1gb.
	if p.pageSize == "1G" && p.goarch == archAMD64 {
		if hasFlag, err := cpuinfoHasFlag(p.roots.cpuinfo, "pdpe1gb"); err != nil || !hasFlag {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPHugepagesCode,
				Severity: diagnostic.SeverityWarning,
				Message:  "VPP hugepages: 1G pages configured but this CPU lacks the pdpe1gb flag; 1G pages will not be reserved",
				Fix:      hugepageSize2MFix,
			})
		}
	}

	return diags
}

type nodeHugepages struct {
	id int
	nr int64
}

func readPerNodeHugepages(nodeSysfs string, sizeKB int) ([]nodeHugepages, bool) {
	if nodeSysfs == "" {
		return nil, false
	}
	entries, err := os.ReadDir(nodeSysfs)
	if err != nil {
		return nil, false
	}
	var nodeIDs []int
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), "node")
		if !ok {
			continue
		}
		id, perr := strconv.Atoi(suffix)
		if perr != nil {
			continue
		}
		if id < 0 {
			continue
		}
		info, serr := os.Stat(filepath.Join(nodeSysfs, entry.Name()))
		if serr != nil {
			continue
		}
		if !info.IsDir() {
			continue
		}
		nodeIDs = append(nodeIDs, id)
	}
	if len(nodeIDs) <= 1 {
		return nil, false
	}
	slices.Sort(nodeIDs)

	nodes := make([]nodeHugepages, 0, len(nodeIDs))
	anyPresent := false
	for _, id := range nodeIDs {
		nodeHugeDir := filepath.Join(nodeSysfs, "node"+strconv.Itoa(id), "hugepages")
		nr, present := readNrHugepages(nodeHugeDir, sizeKB)
		if present {
			anyPresent = true
		}
		nodes = append(nodes, nodeHugepages{id: id, nr: nr})
	}
	if !anyPresent {
		return nil, false
	}
	return nodes, true
}

func evaluateMultiNodeHugepages(p hugepageParams, nodes []nodeHugepages, sizeBytes int64) []diagnostic.Diagnostic {
	const multiNodeHugepagesFix = "image.hugepages.nodes or hugepages=<node>:<count> on boot cmdline"
	var totalPages int64
	for _, n := range nodes {
		totalPages += n.nr
	}
	var tb textbuf.Buffer
	if totalPages == 0 {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPHugepagesCode,
			Severity: diagnostic.SeverityError,
			Message: tb.Reset().Str("VPP hugepages: no ").Str(p.pageSize).
				Str(" hugepages reserved on this host").String(),
			Fix: multiNodeHugepagesFix,
		}}
	}

	var diags []diagnostic.Diagnostic
	scalarReq, perNodeReq := parseCmdlineHugepagesSpec(p.roots.cmdline)
	if len(perNodeReq) > 0 {
		for _, n := range nodes {
			req, ok := perNodeReq[n.id]
			if !ok {
				continue
			}
			if req > 0 && n.nr < req {
				diags = append(diags, diagnostic.Diagnostic{
					Code:     doctorVPPHugepagesCode,
					Severity: diagnostic.SeverityWarning,
					Message: tb.Reset().Str("VPP hugepages: node ").Int(int64(n.id)).
						Str(" boot cmdline requested ").Int(req).
						Str(" pages but only ").Int(n.nr).Str(" are reserved (kernel clamped)").String(),
					Fix: "image.hugepages.nodes or hugepages=" + strconv.Itoa(n.id) + ":<count> on boot cmdline",
				})
			}
		}
	} else if scalarReq > 0 {
		total, okTotal := parseMeminfoHugePagesTotal(p.roots.meminfo)
		if !okTotal {
			total = totalPages
		}
		if total < scalarReq {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPHugepagesCode,
				Severity: diagnostic.SeverityWarning,
				Message: tb.Reset().Str("VPP hugepages: boot cmdline requested ").Int(scalarReq).
					Str(" pages but only ").Int(total).Str(" are reserved (kernel clamped)").String(),
				Fix: multiNodeHugepagesFix,
			})
		}
	}

	perNodeBufferNeed := p.buffers * 2048
	for _, n := range nodes {
		nodeBytes := n.nr * sizeBytes
		if perNodeBufferNeed > 0 && nodeBytes < perNodeBufferNeed {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPHugepagesCode,
				Severity: diagnostic.SeverityWarning,
				Message: tb.Reset().Str("VPP hugepages: node ").Int(int64(n.id)).
					Str(" reserved ").Int(nodeBytes).Str(" bytes (").Int(n.nr).
					Str(" pages), below per-NUMA buffers-per-numa demand of ").
					Int(perNodeBufferNeed).Str(" bytes").String(),
				Fix: "Reserve more hugepages on node " + strconv.Itoa(n.id) + " via image.hugepages.nodes or hugepages=" + strconv.Itoa(n.id) + ":<count>",
			})
		}
	}

	reservedBytes := totalPages * sizeBytes
	totalNeed := parseSizeBytes(p.mainHeap) + int64(len(nodes))*perNodeBufferNeed + parseSizeBytes(p.statseg)
	if totalNeed > 0 && reservedBytes < totalNeed {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorVPPHugepagesCode,
			Severity: diagnostic.SeverityWarning,
			Message: tb.Reset().Str("VPP hugepages: total reserved ").Int(reservedBytes).
				Str(" bytes across ").Int(int64(len(nodes))).
				Str(" NUMA nodes is below the estimated VPP need of ").Int(totalNeed).
				Str(" bytes (main-heap + nodes*buffers-per-numa*2048 + statseg)").String(),
			Fix: multiNodeHugepagesFix,
		})
	}

	if p.pageSize == "1G" && p.goarch == archAMD64 {
		if hasFlag, err := cpuinfoHasFlag(p.roots.cpuinfo, "pdpe1gb"); err != nil || !hasFlag {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPHugepagesCode,
				Severity: diagnostic.SeverityWarning,
				Message:  "VPP hugepages: 1G pages configured but this CPU lacks the pdpe1gb flag; 1G pages will not be reserved",
				Fix:      hugepageSize2MFix,
			})
		}
	}

	return diags
}

func hugepageSizeKB(pageSize string) (sizeKB int, sizeBytes int64, ok bool) {
	switch pageSize {
	case "2M":
		return 2048, 2 * 1024 * 1024, true
	case "1G":
		return 1048576, 1024 * 1024 * 1024, true
	default:
		return 0, 0, false
	}
}

func readNrHugepages(sysfsRoot string, sizeKB int) (int64, bool) {
	var tb textbuf.Buffer
	dir := tb.Reset().Str("hugepages-").Int(int64(sizeKB)).Str("kB").String()
	data, err := os.ReadFile(filepath.Join(sysfsRoot, dir, "nr_hugepages")) //nolint:gosec // sysfs/fixture root
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseCmdlineHugepages returns the last scalar hugepages=N value on the
// kernel cmdline (last wins, matching kernel semantics), or 0 when absent.
func parseCmdlineHugepages(path string) int64 {
	scalar, _ := parseCmdlineHugepagesSpec(path)
	return scalar
}

// parseCmdlineHugepagesSpec parses both scalar hugepages=<N> and per-node
// hugepages=<node>:<count>[,<node>:<count>...] tokens from a kernel cmdline.
func parseCmdlineHugepagesSpec(path string) (scalar int64, perNode map[int]int64) {
	data, err := os.ReadFile(path) //nolint:gosec // procfs/fixture root
	if err != nil {
		return 0, nil
	}
	for tok := range strings.FieldsSeq(string(data)) {
		v, ok := strings.CutPrefix(tok, "hugepages=")
		if !ok {
			continue
		}
		if !strings.Contains(v, ":") {
			if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
				scalar = n
			}
			continue
		}
		if perNode == nil {
			perNode = make(map[int]int64)
		}
		for item := range strings.SplitSeq(v, ",") {
			nodeStr, countStr, hasColon := strings.Cut(item, ":")
			if !hasColon {
				continue
			}
			nodeID, nerr := strconv.Atoi(nodeStr)
			if nerr != nil {
				continue
			}
			if nodeID < 0 {
				continue
			}
			count, cerr := strconv.ParseInt(countStr, 10, 64)
			if cerr != nil {
				continue
			}
			if count < 0 {
				continue
			}
			perNode[nodeID] = count
		}
	}
	return scalar, perNode
}

func parseMeminfoHugePagesTotal(path string) (int64, bool) {
	data, err := os.ReadFile(path) //nolint:gosec // procfs/fixture root
	if err != nil {
		return 0, false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if rest, ok := strings.CutPrefix(line, "HugePages_Total:"); ok {
			n, perr := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
			if perr != nil {
				return 0, false
			}
			return n, true
		}
	}
	return 0, false
}

// parseSizeBytes parses a VPP size string ("1G", "512M", "128K", or a bare byte
// count) into bytes, returning 0 when unparseable.
func parseSizeBytes(s string) int64 {
	if s == "" {
		return 0
	}
	mult := int64(1)
	numStr := s
	switch s[len(s)-1] {
	case 'G', 'g':
		mult = 1 << 30
		numStr = s[:len(s)-1]
	case 'M', 'm':
		mult = 1 << 20
		numStr = s[:len(s)-1]
	case 'K', 'k':
		mult = 1 << 10
		numStr = s[:len(s)-1]
	}
	n, err := strconv.ParseInt(numStr, 10, 64)
	if err != nil {
		return 0
	}
	return n * mult
}

func cpuinfoHasFlag(path, flag string) (bool, error) {
	data, err := os.ReadFile(path) //nolint:gosec // procfs/fixture root
	if err != nil {
		return false, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, "flags") {
			continue
		}
		for f := range strings.FieldsSeq(line) {
			if f == flag {
				return true, nil
			}
		}
	}
	return false, nil
}
