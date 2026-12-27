// Design: docs/architecture/host/inventory.md -- hardware inventory detection
// Related: tuning_linux.go — writes scaling governor (write-side counterpart)

//go:build linux

package host

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DetectCPU reads /proc/cpuinfo and /sys/devices/system/cpu/cpu*/ under
// the Detector's Root and returns a populated *CPUInfo. Non-fatal errors
// (permission denied, malformed line) are left to the caller's Inventory
// — DetectCPU only returns a top-level error for setup failures
// (unreadable /proc/cpuinfo).
//
// The structure follows /proc/cpuinfo blocks: each `processor : N`
// starts a new logical-CPU block; fields like `vendor_id`, `cpu family`,
// `model name`, `flags` repeat per block but are identical on
// non-hybrid parts. The first non-empty value wins at the package level.
//
// Hybrid detection uses /sys/devices/system/cpu/cpu*/cpu_capacity. When
// all capacities are equal, the CPU is uniform (N100). When they split
// into two clusters, the higher-capacity cluster is "performance" and
// the lower is "efficient" (Alder Lake and later).
func (d *Detector) DetectCPU() (*CPUInfo, error) {
	path := d.procPath("cpuinfo")
	f, err := os.Open(path) //nolint:gosec // path is under /proc root
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	cpu := &CPUInfo{Vendor: CPUVendorUnknown, ScalingDriver: ScalingDriverUnknown}

	// Grow the scanner's buffer to 1 MiB. /proc/cpuinfo's `flags:` line
	// on feature-rich CPUs already exceeds 4 KiB and new kernels keep
	// appending; bufio's default 64 KiB is enough today but the margin
	// is cheap and avoids a future bufio.ErrTooLong abort on detection.
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	cores, flags, pres, err := parseCPUInfo(scanner, cpu)
	if err != nil {
		return nil, err
	}
	cpu.LogicalCPUs = len(cores)
	cpu.Flags = flags
	cpu.HWPAvailable = hasFlag(flags, "hwp")

	// Enrich per-core fields from sysfs.
	hasSysfsTopo := make([]bool, len(cores))
	for i := range cores {
		hasSysfsTopo[i] = d.fillCoreSysfs(&cores[i])
	}
	fillSMTSiblingsFromCPUInfo(cores, pres, hasSysfsTopo)
	d.fillNUMATopology(cpu, cores)

	cpu.Cores = cores
	cpu.PhysicalCores = countPhysicalCores(cores)
	if cpu.PhysicalCores > 0 {
		cpu.ThreadsPerCore = cpu.LogicalCPUs / cpu.PhysicalCores
	}

	classifyHybrid(cpu)

	// Scaling driver from cpu0 (same across cores in practice).
	if len(cores) > 0 {
		cpu.ScalingDriver = d.readScalingDriver(0)
	}

	// Base and max freq from cpu0. Current-freq average across cores.
	cpu.BaseFreqMHz = khzToMHz(d.readCPUFreqInt(0, "base_frequency"))
	cpu.MaxFreqMHz = khzToMHz(d.readCPUFreqInt(0, "cpuinfo_max_freq"))
	cpu.CurrentFreqAvgMHz = averageCurrentFreqMHz(cores)

	return cpu, nil
}

// cpuInfoPresence records whether /proc/cpuinfo explicitly declared
// physical id and core id on each parsed processor block so the SMT
// fallback never treats missing fields (such as on ARM64) as core 0/pkg 0.
type cpuInfoPresence struct {
	hasCoreID     bool
	hasPhysicalID bool
}

// parseCPUInfo walks /proc/cpuinfo blocks. One block per `processor : N`.
// Returns the per-core slice, the (deduplicated) flags list, and per-CPU
// presence of core/physical IDs for the SMT fallback.
func parseCPUInfo(scanner *bufio.Scanner, cpu *CPUInfo) ([]CoreInfo, []string, map[int]cpuInfoPresence, error) {
	var (
		cores   []CoreInfo
		flags   []string
		current *CoreInfo
		curPres cpuInfoPresence
	)
	pres := make(map[int]cpuInfoPresence)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			if current != nil {
				pres[current.CPU] = curPres
				cores = append(cores, *current)
				current = nil
				curPres = cpuInfoPresence{}
			}
			continue
		}
		key, val, ok := splitCPUInfoLine(line)
		if !ok {
			// Malformed line: skip but continue. Callers can enable
			// per-line error reporting via a future audit hook.
			continue
		}
		if err := applyCPUInfoField(cpu, &current, &curPres, &flags, key, val, lineNum); err != nil {
			return nil, nil, nil, err
		}
	}
	if current != nil {
		pres[current.CPU] = curPres
		cores = append(cores, *current)
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("scan cpuinfo: %w", err)
	}
	if len(cores) == 0 {
		return nil, nil, nil, errors.New("cpuinfo: no processor blocks found")
	}
	return cores, flags, pres, nil
}

// applyCPUInfoField dispatches one parsed key/value to the right place
// on the accumulator. Extracted from parseCPUInfo so the inner loop
// doesn't carry a large switch statement.
func applyCPUInfoField(cpu *CPUInfo, current **CoreInfo, pres *cpuInfoPresence, flags *[]string, key, val string, lineNum int) error {
	switch key {
	case "processor":
		if *current != nil {
			// Caller handles the append at block boundaries; finishing
			// the previous block early is only needed when cpuinfo
			// omits the blank line. /proc/cpuinfo always has a blank
			// line between blocks so we don't emit the append here.
			return nil
		}
		n, perr := strconv.Atoi(val)
		if perr != nil {
			return fmt.Errorf("cpuinfo line %d: processor %q: %w", lineNum, val, perr)
		}
		*current = &CoreInfo{CPU: n}
		*pres = cpuInfoPresence{}
	case "vendor_id":
		if cpu.Vendor == CPUVendorUnknown {
			cpu.Vendor = parseCPUVendor(val)
		}
	case "cpu family":
		if cpu.Family == 0 {
			cpu.Family, _ = strconv.Atoi(val)
		}
	case "model":
		if cpu.Model == 0 {
			cpu.Model, _ = strconv.Atoi(val)
		}
	case "stepping":
		if cpu.Stepping == 0 {
			cpu.Stepping, _ = strconv.Atoi(val)
		}
	case "model name":
		if cpu.ModelName == "" {
			cpu.ModelName = val
		}
	case "CPU implementer":
		if cpu.ModelName == "" {
			cpu.ModelName = "ARM"
		}
	case "CPU part":
		if cpu.ModelName == "ARM" {
			var tb textbuf.Buffer
			cpu.ModelName = tb.Str("ARM (part ").Str(val).Byte(')').String()
		}
	case "microcode":
		if cpu.Microcode == "" {
			cpu.Microcode = val
		}
	case "core id":
		if *current != nil {
			if n, err := strconv.Atoi(val); err == nil {
				(*current).CoreID = n
				pres.hasCoreID = true
			}
		}
	case "physical id":
		if *current != nil {
			if n, err := strconv.Atoi(val); err == nil {
				(*current).PhysicalPackage = n
				pres.hasPhysicalID = true
			}
		}
	case "flags":
		if len(*flags) == 0 {
			*flags = strings.Fields(val)
		}
	}
	return nil
}

// splitCPUInfoLine parses one "key : value" line. Returns false for
// malformed lines so the caller can skip them.
func splitCPUInfoLine(line string) (key, val string, ok bool) {
	k, v, found := strings.Cut(line, ":")
	if !found {
		return "", "", false
	}
	key = strings.TrimSpace(k)
	val = strings.TrimSpace(v)
	if key == "" {
		return "", "", false
	}
	return key, val, true
}

// parseCPUVendor maps the /proc/cpuinfo `vendor_id` string to a typed
// CPUVendor. Unknown strings become CPUVendorOther to distinguish
// "detected but unrecognized" from "not detected yet" (Unknown).
func parseCPUVendor(s string) CPUVendor {
	if s == "" {
		return CPUVendorUnknown
	}
	if s == "GenuineIntel" {
		return CPUVendorIntel
	}
	if s == "AuthenticAMD" {
		return CPUVendorAMD
	}
	return CPUVendorOther
}

// hasFlag returns true if the flags list contains name.
func hasFlag(flags []string, name string) bool {
	return slices.Contains(flags, name)
}

// countPhysicalCores counts distinct (PhysicalPackage, CoreID) pairs.
func countPhysicalCores(cores []CoreInfo) int {
	seen := make(map[[2]int]struct{}, len(cores))
	for _, c := range cores {
		seen[[2]int{c.PhysicalPackage, c.CoreID}] = struct{}{}
	}
	return len(seen)
}

// averageCurrentFreqMHz averages the per-core current-freq readings,
// skipping zeros (unavailable).
func averageCurrentFreqMHz(cores []CoreInfo) int {
	var sum, n int
	for _, c := range cores {
		if c.CurrentFreqMHz > 0 {
			sum += c.CurrentFreqMHz
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n
}

// fillCoreSysfs populates the sysfs-sourced fields on one CoreInfo:
// cpu_capacity, cpufreq/scaling_cur_freq, thermal_throttle counters, and SMT siblings.
// Reports whether sysfs topology files were present for this CPU.
// Missing files are skipped silently per AC-21.
func (d *Detector) fillCoreSysfs(c *CoreInfo) bool {
	base := d.sysfsPath("devices/system/cpu", textbuf.StrInt(cpuNamePrefix, int64(c.CPU)))
	c.Capacity = readFileInt(filepath.Join(base, "cpu_capacity"))
	c.CurrentFreqMHz = khzToMHz(readFileInt(filepath.Join(base, "cpufreq", "scaling_cur_freq")))
	//nolint:gosec // throttle counts are small non-negative integers
	c.CoreThrottleCount = uint64(readFileInt(filepath.Join(base, "thermal_throttle", "core_throttle_count")))
	//nolint:gosec // throttle counts are small non-negative integers
	c.PackageThrottleCount = uint64(readFileInt(filepath.Join(base, "thermal_throttle", "package_throttle_count")))
	siblings, hasTopo := d.readSMTSiblingsSysfs(base, c.CPU)
	c.SMTSiblings = siblings
	return hasTopo
}

// readScalingDriver reads /sys/devices/system/cpu/cpu<N>/cpufreq/scaling_driver
// and maps to ScalingDriver.
func (d *Detector) readScalingDriver(cpu int) ScalingDriver {
	path := d.sysfsPath("devices/system/cpu", textbuf.StrInt(cpuNamePrefix, int64(cpu)), "cpufreq/scaling_driver")
	b, err := os.ReadFile(path) //nolint:gosec // path is under /sys root
	if err != nil {
		return ScalingDriverUnknown
	}
	name := strings.TrimSpace(string(b))
	if name == "" {
		return ScalingDriverUnknown
	}
	if name == "intel_pstate" {
		return ScalingDriverIntelPState
	}
	if name == "amd-pstate" || name == "amd_pstate" || name == "amd-pstate-epp" || name == "amd-pstate-guided" {
		return ScalingDriverAMDPState
	}
	if name == "acpi-cpufreq" || name == "acpi_cpufreq" {
		return ScalingDriverACPICpufreq
	}
	return ScalingDriverOther
}

// readCPUFreqInt reads a kHz-valued integer file under
// /sys/devices/system/cpu/cpu<N>/cpufreq/. Returns 0 if unreadable.
func (d *Detector) readCPUFreqInt(cpu int, leaf string) int {
	path := d.sysfsPath("devices/system/cpu", textbuf.StrInt(cpuNamePrefix, int64(cpu)), "cpufreq", leaf)
	return readFileInt(path)
}

// readFileInt reads a newline-terminated integer file and returns its
// value; returns 0 on any error (missing file, bad content).
func readFileInt(path string) int {
	b, err := os.ReadFile(path) //nolint:gosec // caller-scoped sysfs/procfs paths
	if err != nil {
		return 0
	}
	v, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return v
}

// khzToMHz divides by 1000, returning 0 for 0 input.
func khzToMHz(khz int) int {
	if khz <= 0 {
		return 0
	}
	return khz / 1000
}

// classifyHybrid inspects cpu_capacity across cores and fills per-core
// Role plus package-level Hybrid. Cores with unknown capacity stay
// CoreRoleUnknown.
func classifyHybrid(cpu *CPUInfo) {
	capacities := collectCapacities(cpu.Cores)
	if len(capacities) == 0 {
		assignRoles(cpu.Cores, CoreRoleUniform)
		cpu.Hybrid = false
		return
	}
	slices.Sort(capacities)
	minCap := capacities[0]
	maxCap := capacities[len(capacities)-1]
	if minCap == maxCap {
		assignRoles(cpu.Cores, CoreRoleUniform)
		cpu.Hybrid = false
		return
	}
	cpu.Hybrid = true
	// Two-cluster split: anything at maxCap is performance, anything
	// strictly below is efficient. Real hardware has exactly two
	// capacity levels on Alder Lake and Meteor Lake.
	for i := range cpu.Cores {
		cpu.Cores[i].Role = roleForCapacity(cpu.Cores[i].Capacity, maxCap)
	}
}

// collectCapacities returns the non-zero capacity values across cores.
func collectCapacities(cores []CoreInfo) []int {
	out := make([]int, 0, len(cores))
	for _, c := range cores {
		if c.Capacity > 0 {
			out = append(out, c.Capacity)
		}
	}
	return out
}

// assignRoles sets every core to the same role.
func assignRoles(cores []CoreInfo, role CoreRole) {
	for i := range cores {
		cores[i].Role = role
	}
}

// roleForCapacity picks the role for one core given the package-wide
// maxCap. Zero capacity means the cpu_capacity file was missing.
func roleForCapacity(cap, maxCap int) CoreRole {
	if cap == 0 {
		return CoreRoleUnknown
	}
	if cap >= maxCap {
		return CoreRolePerformance
	}
	return CoreRoleEfficient
}

const (
	maxSysfsListIDs = 65536
	maxSysfsIDValue = 1048575
)

// parseSysfsIntList parses a Linux sysfs integer list such as "0-3,7" into
// sorted unique non-negative integers.
func parseSysfsIntList(s string) ([]int, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil, nil
	}
	seen := make(map[int]struct{})
	var out []int
	for field := range strings.SplitSeq(trimmed, ",") {
		part := strings.TrimSpace(field)
		if part == "" {
			return nil, fmt.Errorf("empty entry in list %q", s)
		}
		lo, hi, isRange := strings.Cut(part, "-")
		start, err := parseSysfsID(lo)
		if err != nil {
			return nil, err
		}
		end := start
		if isRange {
			end, err = parseSysfsID(hi)
			if err != nil {
				return nil, err
			}
			if end < start {
				return nil, fmt.Errorf("descending range %q", part)
			}
		}
		if len(out)+(end-start+1) > maxSysfsListIDs {
			return nil, fmt.Errorf("list exceeds %d entries", maxSysfsListIDs)
		}
		for id := start; id <= end; id++ {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

func parseSysfsID(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("invalid sysfs id %q: %w", s, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("invalid negative sysfs id %d", n)
	}
	if n > maxSysfsIDValue {
		return 0, fmt.Errorf("sysfs id %d exceeds maximum %d", n, maxSysfsIDValue)
	}
	return n, nil
}

func readSysfsIntList(path string) ([]int, bool) {
	data, err := os.ReadFile(path) //nolint:gosec // caller-scoped sysfs path
	if err != nil {
		return nil, false
	}
	ids, err := parseSysfsIntList(string(data))
	if err != nil {
		return nil, false
	}
	if len(ids) == 0 {
		return nil, false
	}
	return ids, true
}

func excludeSelfID(ids []int, self int) []int {
	var siblings []int
	for _, id := range ids {
		if id != self {
			siblings = append(siblings, id)
		}
	}
	if len(siblings) == 0 {
		return nil
	}
	return siblings
}

// readSMTSiblingsSysfs reads core_cpus_list (falling back to thread_siblings_list)
// and returns sorted sibling CPU IDs excluding self. The second result is true
// when either sysfs topology file parsed, including 1 thread per core (nil siblings).
func (d *Detector) readSMTSiblingsSysfs(cpuBase string, self int) ([]int, bool) {
	for _, leaf := range []string{"core_cpus_list", "thread_siblings_list"} {
		if ids, ok := readSysfsIntList(filepath.Join(cpuBase, "topology", leaf)); ok {
			return excludeSelfID(ids, self), true
		}
	}
	return nil, false
}

// fillSMTSiblingsFromCPUInfo populates SMTSiblings from /proc/cpuinfo
// (physical id + core id) for cores whose sysfs topology files were absent.
func fillSMTSiblingsFromCPUInfo(cores []CoreInfo, pres map[int]cpuInfoPresence, hasSysfs []bool) {
	type coreKey struct{ pkg, core int }
	groups := make(map[coreKey][]int, len(cores))
	for _, c := range cores {
		p := pres[c.CPU]
		if !p.hasCoreID {
			continue
		}
		if !p.hasPhysicalID {
			continue
		}
		k := coreKey{pkg: c.PhysicalPackage, core: c.CoreID}
		groups[k] = append(groups[k], c.CPU)
	}
	for i := range cores {
		if hasSysfs[i] {
			continue
		}
		p := pres[cores[i].CPU]
		if !p.hasCoreID {
			continue
		}
		if !p.hasPhysicalID {
			continue
		}
		members := groups[coreKey{pkg: cores[i].PhysicalPackage, core: cores[i].CoreID}]
		if len(members) <= 1 {
			continue
		}
		siblings := excludeSelfID(members, cores[i].CPU)
		slices.Sort(siblings)
		cores[i].SMTSiblings = siblings
	}
}

func (d *Detector) onlineNUMANodeIDs() ([]int, bool) {
	return readSysfsIntList(d.sysfsPath("devices/system/node/online"))
}

// fillNUMATopology populates CPUInfo.NUMANodes and CoreInfo.NUMANode only on
// multi-node hosts (len(nodes) > 1), leaving single-node hosts nil per AC-4.
func (d *Detector) fillNUMATopology(cpu *CPUInfo, cores []CoreInfo) {
	nodeIDs, ok := d.onlineNUMANodeIDs()
	if !ok {
		return
	}
	if len(nodeIDs) <= 1 {
		return
	}
	nodes := make([]NUMANodeInfo, 0, len(nodeIDs))
	cpuToNode := make(map[int]int, len(cores))
	for _, nodeID := range nodeIDs {
		cpulistPath := d.sysfsPath("devices/system/node", textbuf.StrInt("node", int64(nodeID)), "cpulist")
		cpus, _ := readSysfsIntList(cpulistPath)
		nodes = append(nodes, NUMANodeInfo{ID: nodeID, CPUs: cpus})
		for _, cpuID := range cpus {
			cpuToNode[cpuID] = nodeID
		}
	}
	if len(nodes) <= 1 {
		return
	}
	cpu.NUMANodes = nodes
	for i := range cores {
		if nodeID, ok := cpuToNode[cores[i].CPU]; ok {
			cores[i].NUMANode = new(nodeID)
		}
	}
}
