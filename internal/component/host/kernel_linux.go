// Design: docs/architecture/host/inventory.md -- hardware inventory detection
// Related: kernel_audit.go -- shared CPU microcode and security-flag readers

//go:build linux

package host

import (
	"bufio"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/redact"
)

// DetectKernel aggregates /proc/version, redacted /proc/cmdline, boot time
// (via /proc/stat btime), microcode revision (via cpuinfo), and a
// filtered list of security-relevant CPU flags.
func (d *Detector) DetectKernel() (*KernelInfo, error) {
	info := &KernelInfo{
		Architecture: runtime.GOARCH,
	}
	info.Release = readFileString(d.procPath("sys/kernel/osrelease"))
	info.Version = readFileString(d.procPath("version"))
	info.Cmdline, _ = redact.KernelCmdline(readFileString(d.procPath("cmdline")))
	if rev, err := readMicrocodeRevision(d.procPath("cpuinfo")); err == nil {
		info.MicrocodeRevision = rev
	}

	if btime, ok := readBootTime(d.procPath("stat")); ok {
		info.BootTimeUnix = btime
		info.BootTime = time.Unix(btime, 0).UTC().Format(time.RFC3339)
	}

	if rawFlags, err := readCPUFlags(d.procPath("cpuinfo")); err == nil {
		info.ArchFlags = filterSecurityFlags(rawFlags)
	}
	return info, nil
}

// DetectHost reports hostname, uptime, and timezone of the running
// process. Uptime comes from /proc/uptime (first field).
func (d *Detector) DetectHost() (*HostInfo, error) {
	info := &HostInfo{}
	if host, err := os.Hostname(); err == nil {
		info.Hostname = host
	}
	info.UptimeSeconds = readUptimeSeconds(d.procPath("uptime"))
	if zone, _ := time.Now().Zone(); zone != "" {
		info.Timezone = zone
	}
	return info, nil
}

// readBootTime extracts `btime <unix>` from /proc/stat. Returns ok=false
// when absent.
func readBootTime(path string) (int64, bool) {
	f, err := os.Open(path) //nolint:gosec // caller-scoped /proc/stat path
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()
	// A /proc read that stops early leaves the key unseen, and this function
	// already answers "absent" for a key that is not there. The caller renders
	// absent rather than a number, so no wrong value reaches it. The same holds
	// for readMicrocodeRevision and readCPUFlags below.
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "btime ") {
			continue
		}
		v, perr := parseInt64(strings.TrimPrefix(line, "btime "))
		if perr {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

// parseInt64 returns (value, err-true-on-failure). Small local helper
// so we don't drag strconv into callers that only want "is the first
// token a number".
func parseInt64(s string) (int64, bool) {
	var v int64
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			return 0, true
		}
		v = v*10 + int64(c-'0')
	}
	return v, false
}

// readUptimeSeconds reads /proc/uptime's first field (fractional
// seconds) and truncates to integer. Returns 0 on error.
func readUptimeSeconds(path string) uint64 {
	b, err := os.ReadFile(path) //nolint:gosec // caller-scoped /proc/uptime path
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	sec, _, _ := strings.Cut(f[0], ".")
	v, perr := parseInt64(sec)
	if perr || v < 0 {
		return 0
	}
	return uint64(v) //nolint:gosec // parseInt64 rejects negative values on the previous line
}
