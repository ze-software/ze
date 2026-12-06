//go:build !linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: modules.go -- module list readers and normalization
// Related: modules_linux.go -- Linux /proc/modules reader

package kernelcap

func loadedModulesForRender() map[string]bool {
	return nil
}
