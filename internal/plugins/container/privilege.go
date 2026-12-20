// Design: docs/architecture/container/runtime.md -- V-11 host privilege check for container configurations
// Related: register.go -- verifyContainerSections calls parseContainerSectionsWithPrivilege
// Related: container.go -- runContainerEngine enforces V-11 on boot configure and reload
// Related: doctor_host_linux.go -- post-config check container-privilege reuses checkHostPrivilege

package container

import (
	"os"
	"os/user"
	"strconv"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// privilegeFix is the remediation text reported whenever an unprivileged
// process judges a configuration that enables a container.
const privilegeFix = "run the daemon as root, or remove the container block"

// currentEuid answers the effective user ID of this process. Tests replace it
// to exercise V-11 and the container-privilege doctor check deterministically.
var currentEuid = os.Geteuid

// currentUsername resolves a numeric UID to its account name, falling back to
// the decimal UID when no passwd entry exists. Tests replace it when needed.
var currentUsername = lookupCurrentUsername

func lookupCurrentUsername(uid int) string {
	decimal := strconv.Itoa(uid)
	account, err := user.LookupId(decimal)
	if err != nil {
		return decimal
	}
	if account.Username == "" {
		return decimal
	}
	return account.Username
}

// hasEnabledContainer reports whether cfg holds at least one enabled container.
// A config with no containers or only disabled containers requires no root
// privilege (AC-15).
func hasEnabledContainer(cfg *containerConfig) bool {
	if cfg == nil {
		return false
	}
	for i := range cfg.instances {
		if cfg.instances[i].enabled {
			return true
		}
	}
	return false
}

// checkContainerPrivilege enforces V-11: any configuration holding an enabled
// container is refused unless the judging process runs as root (euid 0).
func checkContainerPrivilege(cfg *containerConfig) error {
	if !hasEnabledContainer(cfg) {
		return nil
	}
	return checkHostPrivilege()
}

// checkHostPrivilege refuses non-root execution with an operator error naming
// the user it judged and the fix. The refusal is marked a host verdict: it
// judges the process running the command, not the configuration, and the same
// file validates when root runs it, so `ze config validate` reports it under
// diagnostic.CodeConfigHostBackend rather than as a config defect.
func checkHostPrivilege() error {
	euid := currentEuid()
	if euid == 0 {
		return nil
	}
	name := currentUsername(euid)
	return diagnostic.HostVerdict(opererr.New(
		"container configuration requires root, but this process runs as user "+name+" (uid "+strconv.Itoa(euid)+")",
		"Ze creates container namespaces, cgroups, and overlay mounts as root, so an unprivileged daemon cannot start containers",
		privilegeFix,
	))
}

// parseContainerSectionsWithPrivilege runs parseContainerSections and enforces
// V-11 when the delivery holds a container section with an enabled container.
// Unit tests that exercise parsing logic directly as non-root continue to call
// parseContainerSections.
func parseContainerSectionsWithPrivilege(sections []sdk.ConfigSection) (containerConfig, bool, error) {
	cfg, present, err := parseContainerSections(sections)
	if err != nil {
		return containerConfig{}, present, err
	}
	if !present {
		return cfg, false, nil
	}
	if err := checkContainerPrivilege(&cfg); err != nil {
		return containerConfig{}, true, err
	}
	return cfg, true, nil
}
