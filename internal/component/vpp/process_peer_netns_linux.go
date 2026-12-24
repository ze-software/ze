//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- the network namespace of VPP's process
// Related: process_peer_netns.go -- the comparison
// Related: process_peer_linux.go -- the handle this asks through
package vpp

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// ownNetworkNamespacePath is the namespace of the calling thread. /proc/self is the one of the
// main thread. A goroutine that locks its thread, enters another namespace and returns has its
// thread ended by the Go runtime, except the main thread, which stays there for good. The
// threads that run ordinary goroutines never change, so theirs is the one Ze runs in.
const ownNetworkNamespacePath = "/proc/thread-self/ns/net"

// requestPeerNetworkNamespace asks the kernel for a descriptor of the network namespace of the
// process behind pidfd. A test replaces it, to be a kernel that has no such request or that
// refuses it.
var requestPeerNetworkNamespace = askPeerNetworkNamespace

func askPeerNetworkNamespace(pidfd int) (int, error) {
	return unix.IoctlRetInt(pidfd, unix.PIDFD_GET_NET_NAMESPACE)
}

func (d *linuxProcessDescriptor) networkNamespaces() (peer, own networkNamespaceIdentity, err error) {
	peer, err = d.peerNetworkNamespace()
	if err != nil {
		return networkNamespaceIdentity{}, networkNamespaceIdentity{},
			fmt.Errorf("vpp: cannot read the network namespace of the VPP process: %w", err)
	}
	own, err = networkNamespaceAt(ownNetworkNamespacePath)
	if err != nil {
		return networkNamespaceIdentity{}, networkNamespaceIdentity{},
			fmt.Errorf("vpp: cannot read the network namespace of Ze: %w", err)
	}
	return peer, own, nil
}

// peerNetworkNamespace asks through the handle. A kernel before 6.11 does not know the request
// and answers ENOTTY, as for any unknown ioctl, and then /proc is asked. Every other error is
// about this process, such as a missing permission, and /proc would not know better.
func (d *linuxProcessDescriptor) peerNetworkNamespace() (networkNamespaceIdentity, error) {
	namespace, err := requestPeerNetworkNamespace(d.fd)
	if errors.Is(err, unix.ENOTTY) {
		return d.peerNetworkNamespaceFromProc()
	}
	if err != nil {
		return networkNamespaceIdentity{}, err
	}
	var stat unix.Stat_t
	if err := errors.Join(unix.Fstat(namespace, &stat), unix.Close(namespace)); err != nil {
		return networkNamespaceIdentity{}, err
	}
	return networkNamespaceIdentity{device: stat.Dev, inode: stat.Ino}, nil
}

// peerNetworkNamespaceFromProc finds the process under the PID that the handle itself has in
// /proc, not one that a socket or a file claims. The caller MUST check after it that the process
// still runs, because Linux can give the PID of an ended process to another one.
func (d *linuxProcessDescriptor) peerNetworkNamespaceFromProc() (networkNamespaceIdentity, error) {
	pid, err := d.pid()
	if err != nil {
		return networkNamespaceIdentity{}, err
	}
	return networkNamespaceAt("/proc/" + strconv.Itoa(pid) + "/ns/net")
}

func (d *linuxProcessDescriptor) pid() (int, error) {
	info, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(d.fd))
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(info)) {
		text, found := strings.CutPrefix(line, "Pid:")
		if !found {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return 0, fmt.Errorf("the PID in /proc/self/fdinfo: %w", err)
		}
		// Linux writes 0 for a process this PID namespace does not see, and -1 for one that ended.
		if pid <= 0 {
			return 0, errors.New("the process has no PID that Ze can see, so it ended or runs in another PID namespace")
		}
		return pid, nil
	}
	return 0, errors.New("/proc/self/fdinfo has no PID for the process")
}

func networkNamespaceAt(path string) (networkNamespaceIdentity, error) {
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil {
		return networkNamespaceIdentity{}, fmt.Errorf("%s: %w", path, err)
	}
	return networkNamespaceIdentity{device: stat.Dev, inode: stat.Ino}, nil
}
