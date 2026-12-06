// Design: docs/architecture/appliance/release-build.md -- embedded .deb and .rpm package maintainer scripts.
// Related: scripts/preinstall.sh, scripts/postinstall.sh, scripts/preremove.sh, scripts/postremove.sh -- package lifecycle hooks (AC-6, AC-7).
package buildrelease

import "embed"

//go:embed scripts/*.sh
var embeddedPackageScripts embed.FS

// MaintainerScripts holds the embedded POSIX shell lifecycle scripts installed
// into every Ze .deb and .rpm package.
type MaintainerScripts struct {
	PreInstall  string
	PostInstall string
	PreRemove   string
	PostRemove  string
}

// PackageMaintainerScripts returns the embedded pre-install, post-install,
// pre-remove, and post-remove scripts for Ze Linux packages.
func PackageMaintainerScripts() MaintainerScripts {
	return MaintainerScripts{
		PreInstall:  mustReadEmbeddedScript("scripts/preinstall.sh"),
		PostInstall: mustReadEmbeddedScript("scripts/postinstall.sh"),
		PreRemove:   mustReadEmbeddedScript("scripts/preremove.sh"),
		PostRemove:  mustReadEmbeddedScript("scripts/postremove.sh"),
	}
}

func mustReadEmbeddedScript(path string) string {
	data, err := embeddedPackageScripts.ReadFile(path)
	if err != nil {
		panic("BUG: buildrelease: missing embedded script " + path + ": " + err.Error())
	}
	return string(data)
}
