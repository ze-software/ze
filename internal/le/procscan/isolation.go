// Design: docs/contributing/running-commands.md -- "When the disk is full", host-vs-guest process scope
// Related: procscan.go -- the process scanner whose table this scope classifies

package procscan

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// ProcessScope describes whether this host's process table sees the processes
// that use a checkout.
type ProcessScope uint8

const (
	// ProcessScopeUnspecified is the zero value and never a valid answer.
	ProcessScopeUnspecified ProcessScope = iota
	// ProcessScopeHost means this process runs on the host whose processes use
	// the checkout, so liveness checks against the local process table apply.
	ProcessScopeHost
	// ProcessScopeIsolated means this process runs inside a QEMU guest or a
	// container that mounts the checkout without seeing host processes.
	ProcessScopeIsolated
	// ProcessScopeUnknown means the scope probe could not read host state;
	// callers MUST fail closed and remove nothing.
	ProcessScopeUnknown
)

// String names the scope for a human. Never compare with it.
func (s ProcessScope) String() string {
	switch s {
	case ProcessScopeUnspecified:
		return "unspecified"
	case ProcessScopeHost:
		return "host"
	case ProcessScopeIsolated:
		return "isolated"
	case ProcessScopeUnknown:
		return "unknown"
	default:
		panic("BUG: procscan: unknown ProcessScope value")
	}
}

// ScopeAnswer is the result of CheckoutProcessScope: the scope and, when not
// ProcessScopeHost, the plain-English reason.
type ScopeAnswer struct {
	Scope  ProcessScope
	Reason string
}

// Well-known container markers, guest environment variables, and shared-mount
// filesystem types that indicate the checkout's host processes are not visible
// in this kernel's process table.
const (
	dockerEnvPath         = "/.dockerenv"
	podmanEnvPath         = "/run/.containerenv"
	procMountInfoPath     = "/proc/self/mountinfo"
	qemuEnvVar            = "ZE_QEMU"
	qemuJobParentEnvVar   = "ZE_RUN_JOB"
	qemuJobParentSentinel = "LABEL=qemu-held-by-host"
	containerEnvVar       = "container"
	fsType9P              = "9p"
	fsTypeVirtioFS        = "virtiofs"
)

type scopeOps struct {
	getenv       func(string) string
	stat         func(string) (fs.FileInfo, error)
	readFile     func(string) ([]byte, error)
	evalSymlinks func(string) (string, error)
	abs          func(string) (string, error)
}

func nativeScopeOps() scopeOps {
	return scopeOps{
		getenv:       os.Getenv,
		stat:         os.Stat,
		readFile:     os.ReadFile,
		evalSymlinks: filepath.EvalSymlinks,
		abs:          filepath.Abs,
	}
}

// CheckoutProcessScope reports whether the local process table sees the
// processes using the checkout at root. Inside a QEMU guest (ZE_QEMU=1, the
// qemu-held-by-host job stand-in, or a checkout mounted over 9p/virtiofs) or a
// container (/.dockerenv, /run/.containerenv, or container env), host
// processes are invisible and it answers ProcessScopeIsolated. When a probe
// cannot read host mount state it fails closed with ProcessScopeUnknown.
func CheckoutProcessScope(root string) ScopeAnswer {
	return checkoutProcessScope(root, nativeScopeOps())
}

func checkoutProcessScope(root string, ops scopeOps) ScopeAnswer {
	if ops.getenv(qemuEnvVar) == "1" {
		return ScopeAnswer{
			Scope:  ProcessScopeIsolated,
			Reason: "running inside a QEMU guest (ZE_QEMU=1), so host processes are not visible",
		}
	}
	if parent := ops.getenv(qemuJobParentEnvVar); parent != "" {
		if data, err := ops.readFile(parent); err == nil {
			if strings.Contains(string(data), qemuJobParentSentinel) {
				return ScopeAnswer{
					Scope:  ProcessScopeIsolated,
					Reason: "running inside a QEMU guest (host job stand-in), so host processes are not visible",
				}
			}
		}
	}
	if answer, decided := checkContainerMarker(ops, dockerEnvPath); decided {
		return answer
	}
	if answer, decided := checkContainerMarker(ops, podmanEnvPath); decided {
		return answer
	}
	if kind := ops.getenv(containerEnvVar); kind != "" {
		return ScopeAnswer{
			Scope:  ProcessScopeIsolated,
			Reason: "running inside a container (container=" + kind + "), so host processes are not visible",
		}
	}
	return checkGuestMount(root, ops)
}

func checkContainerMarker(ops scopeOps, path string) (ScopeAnswer, bool) {
	_, err := ops.stat(path)
	if err == nil {
		return ScopeAnswer{
			Scope:  ProcessScopeIsolated,
			Reason: "running inside a container (" + path + "), so host processes are not visible",
		}, true
	}
	if errors.Is(err, fs.ErrNotExist) {
		return ScopeAnswer{}, false
	}
	// Any error other than ErrNotExist means the probe could not determine
	// whether the marker exists, so fail closed with ProcessScopeUnknown.
	return ScopeAnswer{
		Scope:  ProcessScopeUnknown,
		Reason: "cannot check container marker " + path + ": " + err.Error(),
	}, true
}

func checkGuestMount(root string, ops scopeOps) ScopeAnswer {
	if _, err := ops.stat(procRoot); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ScopeAnswer{Scope: ProcessScopeHost}
		}
		return ScopeAnswer{
			Scope:  ProcessScopeUnknown,
			Reason: "cannot inspect " + procRoot + ": " + err.Error(),
		}
	}
	resolved, err := resolveCheckoutPath(root, ops)
	if err != nil {
		return ScopeAnswer{
			Scope:  ProcessScopeUnknown,
			Reason: "cannot resolve checkout path " + root + ": " + err.Error(),
		}
	}
	mountinfo, err := ops.readFile(procMountInfoPath)
	if err != nil {
		return ScopeAnswer{
			Scope:  ProcessScopeUnknown,
			Reason: "cannot read " + procMountInfoPath + " to check whether the checkout is a guest mount: " + err.Error(),
		}
	}
	fsType, found := parseMountInfoFSType(mountinfo, resolved)
	if !found {
		return ScopeAnswer{
			Scope:  ProcessScopeUnknown,
			Reason: "no mount entry in " + procMountInfoPath + " covers " + resolved,
		}
	}
	if fsType == fsType9P {
		return ScopeAnswer{
			Scope:  ProcessScopeIsolated,
			Reason: "checkout " + root + " is mounted over " + fsType + ", so host processes are not visible",
		}
	}
	if fsType == fsTypeVirtioFS {
		return ScopeAnswer{
			Scope:  ProcessScopeIsolated,
			Reason: "checkout " + root + " is mounted over " + fsType + ", so host processes are not visible",
		}
	}
	return ScopeAnswer{Scope: ProcessScopeHost}
}

func resolveCheckoutPath(root string, ops scopeOps) (string, error) {
	abs, absErr := ops.abs(root)
	if absErr != nil {
		return "", absErr
	}
	resolved, err := ops.evalSymlinks(abs)
	if err == nil {
		return filepath.Clean(resolved), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// parseMountInfoFSType returns the filesystem type of the deepest mount point
// in Linux /proc/self/mountinfo that contains target. When mounts are stacked
// at the same mount point, the later entry in mountinfo is the active one.
func parseMountInfoFSType(mountinfo []byte, target string) (string, bool) {
	target = filepath.Clean(target)
	bestLen := -1
	bestType := ""
	for line := range bytes.SplitSeq(mountinfo, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		left, right, hasSep := bytes.Cut(line, []byte(" - "))
		if !hasSep {
			continue
		}
		leftFields := bytes.Fields(left)
		rightFields := bytes.Fields(right)
		if len(leftFields) < 5 {
			continue
		}
		if len(rightFields) < 1 {
			continue
		}
		mountPoint := filepath.Clean(unescapeMountPath(string(leftFields[4])))
		if !pathUnderMount(target, mountPoint) {
			continue
		}
		if len(mountPoint) >= bestLen {
			bestLen = len(mountPoint)
			bestType = string(rightFields[0])
		}
	}
	if bestLen < 0 {
		return "", false
	}
	return bestType, true
}

func pathUnderMount(target, mountPoint string) bool {
	if mountPoint == "/" {
		return strings.HasPrefix(target, "/")
	}
	if target == mountPoint {
		return true
	}
	return strings.HasPrefix(target, mountPoint+"/")
}

// unescapeMountPath decodes Linux mountinfo octal escapes (\040, \011, \012,
// \134) back to bytes.
func unescapeMountPath(raw string) string {
	if !strings.ContainsRune(raw, '\\') {
		return raw
	}
	var out textbuf.Buffer
	for index := 0; index < len(raw); index++ {
		if raw[index] == '\\' && index+3 < len(raw) {
			octal := raw[index+1 : index+4]
			if value, err := strconv.ParseUint(octal, 8, 8); err == nil {
				out.Byte(byte(value))
				index += 3
				continue
			}
		}
		out.Byte(raw[index])
	}
	return out.String()
}
