// Design: docs/architecture/config/syntax.md -- loaded conntrack module inspection (Linux)

//go:build linux

package system

import (
	"os"
	"strings"
)

// toConfigModName converts a kernel module suffix back to config-style
// (underscores to hyphens).
func toConfigModName(kernelSuffix string) string {
	return strings.ReplaceAll(kernelSuffix, "_", "-")
}

func splitLines(data []byte) []string {
	var lines []string
	start := 0
	for i, b := range data {
		if b == '\n' {
			lines = append(lines, string(data[start:i]))
			start = i + 1
		}
	}
	if start < len(data) {
		lines = append(lines, string(data[start:]))
	}
	return lines
}

// LoadedConntrackModules returns the list of currently loaded nf_conntrack_*
// modules by reading /proc/modules. Names are returned in config-style
// (hyphens, not underscores).
func LoadedConntrackModules() []string {
	data, err := os.ReadFile("/proc/modules")
	if err != nil {
		return nil
	}
	const prefix = "nf_conntrack_"
	var modules []string
	for _, line := range splitLines(data) {
		sp := strings.IndexByte(line, ' ')
		if sp <= 0 {
			continue
		}
		name := line[:sp]
		if len(name) > len(prefix) && name[:len(prefix)] == prefix {
			modules = append(modules, toConfigModName(name[len(prefix):]))
		}
	}
	return modules
}
