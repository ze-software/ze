//go:build !unix

// Design: docs/architecture/doctor-and-health-checks.md -- Ze home writability probe on non-Unix hosts
// Related: doctor.go -- checkZeHomeWritable

package system

import (
	"os"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

func defaultProbeZeHomeWritable(zeHome string) (writable bool, owner string, zeUserExists bool, err error) {
	if _, err := os.Stat(zeHome); err != nil {
		return false, unknownLabel, false, err
	}
	if writeErr := diagnostic.DoctorProbeWritableDir(zeHome); writeErr != nil {
		return false, unknownLabel, false, writeErr
	}
	return true, unknownLabel, false, nil
}
