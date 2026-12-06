// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader
// Overview: loader.go -- Load and LoadForStart entry points
// Related: ../vendor.go -- VendorFamily type, DetectVendor, and static package-manager fix commands
//
// Re-exports kernelcap's os-release reader and VendorFamily classification so
// both loader and ze doctor share one parser and one static command table.

package loader

import "github.com/ze-software/ze/internal/component/kernelcap"

// VendorFamily identifies the host Linux distribution family for fix-command
// selection. It aliases kernelcap.VendorFamily so both packages share one type
// and one static command table.
type VendorFamily = kernelcap.VendorFamily

const (
	// FamilyDebian covers Debian and Debian derivatives such as Ubuntu.
	FamilyDebian = kernelcap.FamilyDebian
	// FamilyRHEL covers RHEL, Fedora, Rocky, AlmaLinux, CentOS Stream, and Oracle Linux.
	FamilyRHEL = kernelcap.FamilyRHEL
	// FamilyArch covers Arch Linux and derivatives.
	FamilyArch = kernelcap.FamilyArch
	// FamilyAlpine covers Alpine Linux.
	FamilyAlpine = kernelcap.FamilyAlpine
	// FamilyUnrecognised covers any distribution not matching the families above.
	FamilyUnrecognised = kernelcap.FamilyUnrecognised //nolint:misspell // spec contract spelling
)

// DetectVendor reads os-release and classifies the host distribution family,
// returning both the family and the raw ID value for logging and diagnostics.
// It delegates to kernelcap.DetectVendor so loader and ze doctor share one
// parser.
func DetectVendor(paths ...string) (family VendorFamily, id string) {
	return kernelcap.DetectVendor(paths...)
}
