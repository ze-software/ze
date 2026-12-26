// Design: docs/architecture/container/network.md -- per-instance resolver files and precedence
// Related: attach.go -- Contribute writes the file and Ended removes it
// Related: verify.go -- parses instance name-server and system name-server

package network

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/container"
)

const (
	containerResolvPath   = "/etc/resolv.conf"
	resolvConfSuffix      = ".conf"
	resolvTempSuffix      = ".tmp"
	resolvDirMode         = 0o750
	resolvFileMode        = 0o644
	instanceNameLenMax    = 63
	emptyResolversHeader  = "# no resolvers configured\n"
	codeCleanupIncomplete = "doctor-container-cleanup-incomplete"
)

// Package-level seam variable overridden in unit tests.
var resolvBaseDir = "/run/ze-container/resolv"

func (m *manager) eventListener() container.SiblingEventListener {
	return container.SiblingEventListener{
		Name:      participantName,
		BeforeRun: m.resetFollowerForRun,
		OnEvent:   m.acceptDNSSnapshot,
		OnStarted: m.requestDNSSnapshot,
	}
}

func (m *manager) resetFollowerForRun() {
	f := &dnssource.Follower{}
	f.ExpectReplay()
	m.mu.Lock()
	m.follower = f
	m.mu.Unlock()
}

func (m *manager) currentFollower() *dnssource.Follower {
	m.mu.Lock()
	f := m.follower
	if f == nil {
		f = &dnssource.Follower{}
		m.follower = f
	}
	m.mu.Unlock()
	return f
}

// acceptDNSSnapshot keeps the manager's dnssource.Follower updated with the
// router's latest DNS server selection (configured or learned). It returns nil
// on malformed JSON so the SDK event batch loop continues to any newer event.
func (m *manager) acceptDNSSnapshot(event string) error {
	follower := m.currentFollower()
	_, err := follower.Accept(event)
	// refuse-by-default: guards sdk.Plugin.OnEvent -- the SDK's batch loop continues to newer snapshots only on nil; invalid payloads are logged at WARN.
	if err != nil {
		slogutil.Logger("container.network").Warn("container network: system-dns snapshot was not applied; keeping previous router resolvers",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err)
		return nil
	}
	follower.Replayed()
	return nil
}

func (m *manager) requestDNSSnapshot(ctx context.Context, client container.EngineClient) {
	follower := m.currentFollower()
	if client == nil {
		follower.Replayed()
		return
	}
	if _, err := client.EmitEvent(ctx, dnssource.Namespace, dnssource.SnapshotRequestEventType, "", "", ""); err != nil {
		slogutil.Logger("container.network").Warn("container network: router resolvers not requested at startup; they apply on the next snapshot",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err)
		follower.Replayed()
	}
}

// contribute resolves the container's nameservers, writes its resolver file
// atomically under resolvBaseDir, and returns the read-only /etc/resolv.conf
// mount contribution.
func (m *manager) contribute(instance string) ([]container.FileMount, error) {
	if err := checkInstanceName(instance); err != nil {
		return nil, err
	}
	follower := m.currentFollower()
	follower.AwaitReplay()

	m.mu.Lock()
	instanceServers := slices.Clone(m.cfg.Resolvers[instance])
	systemServers := slices.Clone(m.cfg.SystemNameServers)
	m.mu.Unlock()

	routerServers := systemServers
	if follower.Held() {
		routerServers = follower.RouterServers()
	}

	servers := resolveNameservers(instanceServers, routerServers)
	path, err := writeResolverFile(instance, servers)
	if err != nil {
		return nil, opererr.Wrap(err,
			"container "+instance+": the resolver file could not be written",
			"ze mounts a per-instance resolv.conf into each container before it starts",
			"ze show doctor",
		)
	}
	m.mu.Lock()
	if len(servers) == 0 {
		m.emptyResolvers[instance] = true
	} else {
		delete(m.emptyResolvers, instance)
	}
	m.mu.Unlock()
	return []container.FileMount{{HostPath: path, ContainerPath: containerResolvPath}}, nil
}

// resolveNameservers selects the resolver addresses for one container start:
// (1) the instance's own name-server values as configured, or
// (2) the router's selected DNS servers (configured or learned via
// dnssource.Follower), deduplicated with loopback addresses stripped.
// Ze never reads the host's /etc/resolv.conf.
func resolveNameservers(instanceServers, routerServers []netip.Addr) []netip.Addr {
	if len(instanceServers) > 0 {
		return slices.Clone(instanceServers)
	}
	seen := make(map[netip.Addr]bool, len(routerServers))
	out := make([]netip.Addr, 0, len(routerServers))
	for _, raw := range routerServers {
		addr := raw.Unmap()
		if !addr.IsValid() {
			continue
		}
		if addr.IsLoopback() {
			continue
		}
		if seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
	}
	return out
}

// formatResolvConf renders resolver addresses as resolv.conf content.
func formatResolvConf(servers []netip.Addr) []byte {
	if len(servers) == 0 {
		return []byte(emptyResolversHeader)
	}
	var tb textbuf.Buffer
	for _, addr := range servers {
		tb.Str("nameserver ").Str(addr.String()).Byte('\n')
	}
	return []byte(tb.String())
}

// writeResolverFile writes <resolvBaseDir>/<instance>.conf atomically using a
// temp file in the same directory, sync, chmod 0644, and rename.
func writeResolverFile(instance string, servers []netip.Addr) (string, error) {
	// Only root walks this directory: the runtime binds each file into its
	// container before the entrypoint runs, and the container reads the bind.
	if err := os.MkdirAll(resolvBaseDir, resolvDirMode); err != nil {
		return "", err
	}
	target := filepath.Join(resolvBaseDir, instance+resolvConfSuffix)
	tmp, err := os.CreateTemp(resolvBaseDir, ".resolv-*"+resolvTempSuffix)
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				slogutil.Logger("container.network").Warn("failed to remove temporary resolver file",
					"code", codeCleanupIncomplete, "path", tmpPath, "error", rmErr)
			}
		}
	}()
	if _, err := tmp.Write(formatResolvConf(servers)); err != nil {
		if closeErr := tmp.Close(); closeErr != nil {
			return "", errors.Join(err, closeErr)
		}
		return "", err
	}
	if err := tmp.Chmod(resolvFileMode); err != nil {
		if closeErr := tmp.Close(); closeErr != nil {
			return "", errors.Join(err, closeErr)
		}
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		if closeErr := tmp.Close(); closeErr != nil {
			return "", errors.Join(err, closeErr)
		}
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return "", err
	}
	cleanup = false
	return target, nil
}

// removeResolverFile removes <resolvBaseDir>/<instance>.conf, ignoring ENOENT.
func removeResolverFile(instance string) {
	if err := checkInstanceName(instance); err != nil {
		slogutil.Logger("container.network").Warn("refusing to remove resolver file for invalid instance name",
			"code", codeCleanupIncomplete, "instance", instance, "error", err)
		return
	}
	target := filepath.Join(resolvBaseDir, instance+resolvConfSuffix)
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		slogutil.Logger("container.network").Warn("failed to remove container resolver file",
			"code", codeCleanupIncomplete, "instance", instance, "path", target, "error", err)
	}
}

// sweepResolversOnce removes stale resolver files left by a previous run once
// per manager lifecycle.
func (m *manager) sweepResolversOnce() {
	m.mu.Lock()
	if !m.sweepPending {
		m.mu.Unlock()
		return
	}
	if m.resolversSwept {
		m.mu.Unlock()
		return
	}
	m.resolversSwept = true
	dir := resolvBaseDir
	m.mu.Unlock()

	sweepResolverDir(dir)
}

func sweepResolverDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slogutil.Logger("container.network").Warn("failed to read container resolver directory for sweep",
				"code", codeCleanupIncomplete, "dir", dir, "error", err)
		}
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, resolvConfSuffix) && !strings.HasSuffix(name, resolvTempSuffix) {
			continue
		}
		path := filepath.Join(dir, name)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			slogutil.Logger("container.network").Warn("failed to remove stale container resolver file",
				"code", codeCleanupIncomplete, "path", path, "error", err)
		}
	}
}

// checkInstanceName validates that name matches the container instance schema
// ([a-z0-9]([a-z0-9-]*[a-z0-9])?, length 1..63), preventing path traversal or
// directory separators in resolver file paths.
func checkInstanceName(name string) error {
	if name == "" {
		return refuseInstanceName(name, "it is empty")
	}
	if len(name) > instanceNameLenMax {
		return refuseInstanceName(name, "it is longer than 63 characters")
	}
	if name[0] == '-' {
		return refuseInstanceName(name, "it starts with a hyphen")
	}
	if name[len(name)-1] == '-' {
		return refuseInstanceName(name, "it ends with a hyphen")
	}
	// Bounded by instanceNameLenMax, checked above.
	for i := range len(name) {
		if !isNetworkNameByte(name[i]) {
			return refuseInstanceName(name, "it holds a character other than a lowercase letter, a digit or a hyphen")
		}
	}
	return nil
}

func refuseInstanceName(name, defect string) error {
	var problem textbuf.Buffer
	problem.Str("container instance name ").Quoted(name).Str(" is not a name ze accepts: ").Str(defect)
	return opererr.New(
		problem.String(),
		"the instance name selects the container's resolver file under the runtime directory",
		"set container instance NAME with 1 to 63 lowercase letters, digits and interior hyphens",
	)
}
