// VALIDATES: spec-release-build AC-15, AC-16, A-8 — embedded Debian/RPM
// maintainer scripts create the locked ze system user/group and /etc/ze (0700),
// reload systemd, restart only on upgrade if active, never start/enable on
// fresh install, stop/disable on removal only, and preserve /etc/ze and ze on
// removal.
// PREVENTS: starting an uninitialized daemon on package install, deleting
// operator configuration on removal, or breaking upgrades by stopping the
// service in preremove during an RPM/DEB upgrade.
package buildrelease

import (
	"strings"
	"testing"
)

func TestPackageMaintainerScriptsInvariants(t *testing.T) {
	scripts := PackageMaintainerScripts()

	for name, body := range map[string]string{
		"postinstall.sh": scripts.PostInstall,
		"preremove.sh":   scripts.PreRemove,
		"postremove.sh":  scripts.PostRemove,
	} {
		if !strings.HasPrefix(body, "#!/bin/sh\n") {
			t.Errorf("%s must start with #!/bin/sh", name)
		}
		if !strings.Contains(body, "set -eu") {
			t.Errorf("%s must enable set -eu", name)
		}
	}

	// AC-15 / A-8 postinstall requirements.
	for _, want := range []string{
		"getent group ze",
		"groupadd --system ze",
		"getent passwd ze",
		"useradd --system --gid ze --home-dir /etc/ze --no-create-home --shell /usr/sbin/nologin ze",
		"chown ze:ze /etc/ze",
		"chmod 0700 /etc/ze",
		"systemctl daemon-reload",
		"systemctl is-active --quiet ze.service",
		"systemctl restart ze.service",
		"ze init",
		"sudo systemctl enable --now ze.service",
	} {
		if !strings.Contains(scripts.PostInstall, want) {
			t.Errorf("postinstall.sh missing %q", want)
		}
	}

	// Security / AC-15: postinstall must NEVER execute systemctl start or enable.
	for line := range strings.SplitSeq(scripts.PostInstall, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, `"`) {
			continue
		}
		if strings.Contains(trimmed, "systemctl start") || strings.Contains(trimmed, "systemctl enable") {
			t.Errorf("postinstall.sh must not execute systemctl start/enable on install: %q", trimmed)
		}
	}

	// AC-16 preremove handles both Debian ("remove") and RPM ("0") removal args.
	for _, want := range []string{
		"remove|0",
		"systemctl stop ze.service",
		"systemctl disable ze.service",
	} {
		if !strings.Contains(scripts.PreRemove, want) {
			t.Errorf("preremove.sh missing %q", want)
		}
	}

	// AC-16 postremove reloads systemd and never deletes /etc/ze or ze user/group.
	if !strings.Contains(scripts.PostRemove, "systemctl daemon-reload") {
		t.Errorf("postremove.sh missing systemctl daemon-reload")
	}
	for _, forbidden := range []string{"rm ", "userdel", "groupdel", "deluser", "delgroup"} {
		if strings.Contains(scripts.PostRemove, forbidden) {
			t.Errorf("postremove.sh must not contain %q", forbidden)
		}
	}
}
