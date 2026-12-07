//go:build !linux

// Design: docs/architecture/doctor-and-health-checks.md -- stored config read for ze kernel module load
package loader

func readStoredActiveConfig(storeDir string) ([]byte, string, error) {
	return readStoredActiveConfigDirect(storeDir)
}
