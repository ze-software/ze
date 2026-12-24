// Design: docs/research/vpp-deployment-reference.md -- the network namespace of the LCP TAPs
// Related: doctor.go -- checkVPPLCPNetns, which asks about the configured name
// Related: doctor_lcp_netns.go -- checkVPPLCPNetnsObserved, which asks about a name VPP reports

package ifacevpp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// netnsRelation says how a named network namespace relates to the one this
// process runs in. The zero value is "Ze cannot tell".
type netnsRelation uint8

const (
	netnsUnknown netnsRelation = iota
	netnsOwn
	netnsOther
)

var (
	errNetnsNotLinux = errors.New("this system is not Linux, so it has no network namespaces to compare")
	errNetnsUnnamed  = errors.New("the namespace has no name")
)

// ownNetnsPath is the file of the network namespace this process runs in, and
// empty where there is none. It is read through the calling thread: /proc/self is
// the main thread, which a worker that entered another namespace can have been
// given. A var so the unit tests drive every answer on any platform, as
// lcpNetnsDir is.
var ownNetnsPath = defaultOwnNetnsPath()

func defaultOwnNetnsPath() string {
	if runtime.GOOS != goosLinux {
		return ""
	}
	return "/proc/thread-self/ns/net"
}

// compareNetns says whether the network namespace called name is the one this
// process runs in. The kernel gives a namespace one device and inode whatever
// path leads to it, so two files that agree on both are one namespace.
//
// netnsUnknown comes with the reason, and the other answers with a nil error. A
// caller MUST NOT read netnsUnknown as either of them: a file that is absent
// here can exist in the file system of a VPP that has its own. On a system other
// than Linux the answer is always netnsUnknown. A goroutine that entered another
// namespace MUST NOT call it. Safe for concurrent use.
func compareNetns(name string) (netnsRelation, error) {
	if name == "" {
		return netnsUnknown, errNetnsUnnamed
	}
	if err := vppcomp.ValidateLCPNetns(name); err != nil {
		return netnsUnknown, err
	}
	if lcpNetnsDir == "" {
		return netnsUnknown, errNetnsNotLinux
	}
	if ownNetnsPath == "" {
		return netnsUnknown, errNetnsNotLinux
	}
	named, err := os.Stat(filepath.Join(lcpNetnsDir, name))
	if err != nil {
		return netnsUnknown, fmt.Errorf("read the namespace %q: %w", name, err)
	}
	own, err := os.Stat(ownNetnsPath)
	if err != nil {
		return netnsUnknown, fmt.Errorf("read the namespace Ze runs in: %w", err)
	}
	if os.SameFile(named, own) {
		return netnsOwn, nil
	}
	return netnsOther, nil
}
