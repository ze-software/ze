// Design: docs/architecture/system-architecture.md -- daemon privilege dropping and capabilities without root
// Detail: drop_linux.go -- Linux capability-retaining privilege drop across all OS threads
// Detail: drop_caps.go -- capability mask, /proc/self/status parsing, securebits pre-check, and verification
// Detail: drop_unix.go -- non-Linux Unix setgroups/setgid/setuid implementation
// Detail: drop_other.go -- no-op for non-Unix platforms
//
// Package privilege provides daemon privilege dropping and Linux capability
// inventory and remediation. When ze starts as root with ze.user set, ze start
// calls Drop early, before crashlog initialization, store open or creation,
// plugin forks, engine start, and PID file creation. On Linux, Drop switches
// supplementary groups, gid, and uid while retaining the held subset of
// DaemonCapabilities across all OS threads (and in CapAmb for forked plugins)
// and shedding all other root capabilities.
package privilege

import (
	"errors"
	"fmt"
	"os/user"
	"strconv"

	"github.com/ze-software/ze/internal/core/env"
)

var errEmptyUser = errors.New("empty user")

// Env var registrations for privilege dropping.
var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.user", Type: "string", Description: "User to drop root privileges to early in ze start, before crashlog initialization, store open or create, plugin forks, engine start, and PID file creation (retains DaemonCapabilities on Linux)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.group", Type: "string", Description: "Group to drop root privileges to early in ze start with ze.user (default: primary group of ze.user, retaining DaemonCapabilities on Linux)"})
)

// DropConfig holds the user/group to drop privileges to.
type DropConfig struct {
	User  string // Username to switch to (e.g., "zeuser")
	Group string // Group name to switch to (empty = primary group of User)
}

// DropConfigFromEnv reads ze.user and ze.group from environment variables
// (dot or underscore notation).
// Returns empty User if not set (caller should skip drop).
func DropConfigFromEnv() DropConfig {
	return DropConfig{
		User:  env.Get("ze.user"),
		Group: env.Get("ze.group"),
	}
}

// resolveIDs resolves username and group name to numeric uid/gid and
// the target user's supplementary group list for setgroups.
// Accepts both names ("zeuser") and numeric IDs ("1000").
// If group is empty, uses the primary group of the user.
func resolveIDs(cfg DropConfig) (uid, gid int, suppGroups []int, err error) {
	if cfg.User == "" {
		return 0, 0, nil, errEmptyUser
	}

	u, err := lookupUser(cfg.User)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("lookup user %q: %w", cfg.User, err)
	}

	uid, err = strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("parse uid %q: %w", u.Uid, err)
	}

	if cfg.Group == "" {
		gid, err = strconv.Atoi(u.Gid)
		if err != nil {
			return 0, 0, nil, fmt.Errorf("parse gid %q: %w", u.Gid, err)
		}
	} else {
		g, err := lookupGroup(cfg.Group)
		if err != nil {
			return 0, 0, nil, fmt.Errorf("lookup group %q: %w", cfg.Group, err)
		}
		gid, err = strconv.Atoi(g.Gid)
		if err != nil {
			return 0, 0, nil, fmt.Errorf("parse gid %q: %w", g.Gid, err)
		}
	}

	// Resolve supplementary groups for setgroups.
	// Always include the primary gid.
	suppGroups = []int{gid}
	if groupIDs, err := u.GroupIds(); err == nil {
		for _, id := range groupIDs {
			if g, err := strconv.Atoi(id); err == nil && g != gid {
				suppGroups = append(suppGroups, g)
			}
		}
	}

	return uid, gid, suppGroups, nil
}

// lookupUser looks up a user by name, falling back to numeric UID.
func lookupUser(name string) (*user.User, error) {
	u, err := user.Lookup(name)
	if err == nil {
		return u, nil
	}
	// Fall back to numeric UID lookup (non-negative only)
	if n, numErr := strconv.Atoi(name); numErr == nil && n >= 0 {
		return user.LookupId(name)
	}
	return nil, err
}

// lookupGroup looks up a group by name, falling back to numeric GID.
func lookupGroup(name string) (*user.Group, error) {
	g, err := user.LookupGroup(name)
	if err == nil {
		return g, nil
	}
	// Fall back to numeric GID lookup (non-negative only)
	if n, numErr := strconv.Atoi(name); numErr == nil && n >= 0 {
		return user.LookupGroupId(name)
	}
	return nil, err
}
