// Design: docs/architecture/container/image-store.md -- the doctor codes the image store owns
// Related: doctor.go -- the runtime's codes and checks, registered beside these
// Related: register.go -- registerContainerDiagnosticCodes, which publishes both tables

package container

import (
	"errors"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The doctor codes of the image store, one per problem class of its doctor
// table (docs/architecture/container/image-store.md, "Doctor
// checks and codes"). The image-absent and store-orphan codes are the
// operator surface package's, so they are not here. The storage-cap codes
// (container-quota kernel capability, container-storage-quota post-config
// check, and container-storage-usage runtime check) are registered here on
// every platform so the code table is identical wherever the plugin is built.
const (
	// The state of the store, reported by the runtime check container-store.
	codeStoreUnwritable = "doctor-container-store-unwritable"
	codeStoreFull       = "doctor-container-store-full"
	// The storage-cap checks and kernel capability enrolment.
	codeKernelQuotaUnavailable  = "doctor-container-kernel-quota-unavailable"
	codeKernelQuotaUnknown      = "doctor-container-kernel-quota-unknown"
	codeStorageQuotaUnavailable = "doctor-container-storage-quota-unavailable"
	codeStorageQuotaUnknown     = "doctor-container-storage-quota-unknown"
	codeStorageFull             = "doctor-container-storage-full"
	// The failures of one fetch, each raised on the report bus.
	codeRegistryUnreachable = "doctor-container-registry-unreachable"
	codeRegistryAuthRefused = "doctor-container-registry-auth-refused"
	codeImageNotFound       = "doctor-container-image-not-found"
	codeImageDigestMismatch = "doctor-container-image-digest-mismatch"
	codeImageRefused        = "doctor-container-image-refused"
	codeFetchNoSpace        = "doctor-container-fetch-no-space"
)

// CodeStoreUnwritable is the code of a store root that cannot be used, for
// the image store package: it names the code in the log line it writes when
// the root could not be prepared at start.
const CodeStoreUnwritable = codeStoreUnwritable

// The codes a failed fetch carries, for the image store package: the row of
// a failed fetch in the image listing names its code, and the fetch's error
// carries the fix the code's explanation describes. The fixes are built here,
// from the command words this package declares, so the store repeats none.
const (
	CodeRegistryUnreachable = codeRegistryUnreachable
	CodeRegistryAuthRefused = codeRegistryAuthRefused
	CodeImageNotFound       = codeImageNotFound
	CodeImageDigestMismatch = codeImageDigestMismatch
	CodeImageRefused        = codeImageRefused
	CodeFetchNoSpace        = codeFetchNoSpace
	// CodeStoreFull is the code of a store whose free space is below its
	// reserve or cannot be read, for the log line that says the latter.
	CodeStoreFull = codeStoreFull
	// FixDeleteAllImages frees the space a fetch refused for lack of it
	// needed.
	FixDeleteAllImages = exampleDeleteAllImages
	// FixLargestImage raises the bound on the expanded bytes of one image.
	FixLargestImage = "set container store largest-image SIZE"
	// FixShowImageList shows the fetches in flight and the ones that failed.
	FixShowImageList = fixShowImageList
	// FixShowDoctor reports what keeps the store from working.
	FixShowDoctor = exampleShowDoctor
	// FixShowKernelLog shows why the store's filesystem did not answer.
	FixShowKernelLog = exampleShowKernelLog
)

// FixFetch answers the command that fetches reference.
func FixFetch(reference string) string {
	return "ze " + cmdCreateImage + " " + reference
}

// FixRegistryCredentials answers the config statements that set the
// credentials the registry host is asked with.
func FixRegistryCredentials(host string) string {
	return "set container registry " + host + " authentication username NAME\nset container registry " + host + " authentication password PASSWORD"
}

// storeDoctorCheck is a runtime doctor check over the image store's own
// state. The store answers it, not the supervisor's records: the store root
// is the store's, and the plugin reaches it only through the seam.
type storeDoctorCheck struct {
	// decl is what the Stage 1 registration declares.
	decl rpc.DoctorCheckDecl
	// answer answers the check for the store of this run.
	answer func(store Store) ([]rpc.DoctorCheckDiagnostic, error)
}

// storeDoctorChecks holds every runtime check over the image store. The
// registration's DoctorChecks and the doctor callback both read it, beside
// runtimeDoctorChecks, so a declared check is an answered check.
//
// container-store answers whether the store root can be used
// (codeStoreUnwritable) and, for a root that can, whether its filesystem
// holds the free-space reserve a fetch leaves (codeStoreFull).
// container-storage-usage runs at order 812 (after orderUnhealthy = 811;
// container-stopped owns 797 in DoctorPhaseRuntime) and reports capped
// writable layers and volumes at or above 90% of their limit (codeStorageFull).
var storeDoctorChecks = []storeDoctorCheck{
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-store", Phase: rpc.DoctorPhaseRuntime, Order: 796, Codes: []string{codeStoreUnwritable, codeStoreFull}},
		answer: answerStoreUsable,
	},
	{
		decl:   rpc.DoctorCheckDecl{Name: "container-storage-usage", Phase: rpc.DoctorPhaseRuntime, Order: 812, Codes: []string{codeStorageFull}},
		answer: answerStorageUsage,
	},
}

// storeDoctorCheckNamed answers the store check named name, or nil when no
// store check has that name.
func storeDoctorCheckNamed(name string) *storeDoctorCheck {
	for i := range storeDoctorChecks {
		if storeDoctorChecks[i].decl.Name == name {
			return &storeDoctorChecks[i]
		}
	}
	return nil
}

// answerStoreUsable answers container-store: no finding when the store root
// can be used and its filesystem holds the reserve; one error finding under
// codeStoreUnwritable when the root cannot be used; and, for a root that
// can, one warning finding under codeStoreFull when its filesystem holds
// less than the reserve or its space cannot be read. Each finding carries
// the store's own problem, cause and fix.
//
// The reserve is a warning: the store still serves every image it holds and
// every container still starts, and only a fetch of a new image is refused.
// A space that cannot be read is reported under the same code, at the same
// severity, because a fetch refuses on it as it refuses on a full one: no
// finding would say the space was read and is enough. The space is read only
// for a usable root: an unusable one is already the error finding, and its
// filesystem is not the store's.
//
// A store that is no StoreChecker answers no finding. That is a guard, not a
// default: such a store keeps no folder of its own (the runtime's fixture
// store of a functional-test build), so there is no store root to be
// unusable or to fill, and with no store at all the supervisor refuses every
// start with its own reason.
func answerStoreUsable(store Store) ([]rpc.DoctorCheckDiagnostic, error) {
	checker, ok := store.(StoreChecker)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{}, nil
	}
	if refused := checker.CheckStore(); refused != nil {
		return storeFindings(refused, codeStoreUnwritable, severityError)
	}
	if refused := checker.CheckStoreSpace(); refused != nil {
		return storeFindings(refused, codeStoreFull, severityWarning)
	}
	return []rpc.DoctorCheckDiagnostic{}, nil
}

// answerStorageUsage answers container-storage-usage by reporting every
// capped writable layer and persistent volume whose kernel quota usage is at
// or above 90% of its hard limit under codeStorageFull. The message says
// "nearly full" below the limit and "reached its storage cap" from the limit
// up: a folder whose writes are refused can be in either state.
//
// The fix of a writable layer is the larger cap the store proposes, or the
// restart that applies one the configuration already holds. When the store
// says no larger cap helps, the fix is the command that clears the layer, and
// the message gives the reason and says that clearing deletes data.
//
// A store that does not implement StoreUsageChecker answers no finding (the
// same guard as answerStoreUsable for fixture stores with no folder or quota
// tracking).
func answerStorageUsage(store Store) ([]rpc.DoctorCheckDiagnostic, error) {
	checker, ok := store.(StoreUsageChecker)
	// refuse-by-default: guards StoreUsageChecker -- fixture stores without folder quota tracking do not implement StoreUsageChecker and answer no storage-usage findings.
	if !ok {
		return []rpc.DoctorCheckDiagnostic{}, nil
	}
	findings, err := checker.CheckStorageUsage()
	if err != nil {
		return nil, err
	}
	if len(findings) == 0 {
		return []rpc.DoctorCheckDiagnostic{}, nil
	}
	diagnostics := make([]rpc.DoctorCheckDiagnostic, 0, len(findings))
	for _, f := range findings {
		var msg textbuf.Buffer
		var fix textbuf.Buffer
		msg.Str("container ").Str(f.Instance)
		if f.Volume == "" {
			msg.Str(" writable layer")
		} else {
			msg.Str(" volume ").Str(f.Volume)
			fix.Str("set container instance ").Str(f.Instance).Str(" volume ").Str(f.Volume).Str(" size <SIZE>")
		}
		if f.UsedBytes < f.LimitBytes {
			msg.Str(" is nearly full (")
		} else {
			msg.Str(" reached its storage cap (")
		}
		writeFlooredMiB(&msg, f.UsedBytes)
		msg.Str(" of ")
		writeFlooredMiB(&msg, f.LimitBytes)
		msg.Str(" MiB)")
		if f.Volume == "" {
			if err := writeLayerRemedy(&msg, &fix, f); err != nil {
				return nil, err
			}
		}
		diagnostics = append(diagnostics, rpc.DoctorCheckDiagnostic{
			Code:     codeStorageFull,
			Severity: severityWarning,
			Message:  msg.String(),
			Fix:      fix.String(),
		})
	}
	return diagnostics, nil
}

// writeLayerRemedy writes the fix of a writable layer's finding. Two fixes keep
// the container's data: the restart that applies a larger cap the
// configuration already holds, and the larger cap the store proposes. With
// neither, the fix clears the layer, and the message says why and what that
// deletes. A finding with no remedy is a Ze defect, answered as an error so
// that the command that deletes data is never proposed without its reason.
func writeLayerRemedy(msg, fix *textbuf.Buffer, finding StorageUsageFinding) error {
	if finding.PendingCapMiB > 0 {
		msg.Str(": a cap of ").Uint32(finding.PendingCapMiB).Str(" MiB is configured and applies when the container restarts")
		fix.Str(restartCommand(finding.Instance))
		return nil
	}
	if finding.LargerCapMiB > 0 {
		fix.Str("set container instance ").Str(finding.Instance).Str(" storage ").Uint32(finding.LargerCapMiB)
		return nil
	}
	switch finding.NoLargerCap {
	case NoLargerCapMaximum:
		msg.Str(": its cap cannot go high enough, because the largest storage value is ").Uint32(StorageSizeMiBMax).Str(" MiB")
	case NoLargerCapNoSpace:
		msg.Str(": its cap cannot go high enough, because the data filesystem has too little free space")
	case NoLargerCapNotConfigured:
		msg.Str(": its cap cannot be raised, because the configuration has no container ").Str(finding.Instance)
	case NoLargerCapUnspecified:
		return errors.New("container: the image store reported the writable layer of " + finding.Instance +
			" with neither a larger cap nor the reason there is none, which is a Ze defect")
	}
	msg.Str(". Clearing the layer deletes everything the container has written there")
	fix.Str("ze clear container layer name ").Str(finding.Instance)
	return nil
}

// writeFlooredMiB writes size in MiB, with one decimal when it is not zero. It
// rounds down, unlike formatBytes, so a usage below a cap of whole MiB never
// reads as the cap.
func writeFlooredMiB(msg *textbuf.Buffer, size uint64) {
	const mib = 1 << 20
	msg.Uint(size / mib)
	if tenths := size % mib * 10 / mib; tenths > 0 {
		msg.Byte('.').Uint(tenths)
	}
}

// storeFindings answers the one finding storeFinding builds for refused, or
// the Ze defect it reports.
func storeFindings(refused error, code, severity string) ([]rpc.DoctorCheckDiagnostic, error) {
	finding, err := storeFinding(refused, code, severity)
	if err != nil {
		return nil, err
	}
	return []rpc.DoctorCheckDiagnostic{finding}, nil
}

// storeFinding answers the finding of one refusal of the store's check under
// code and severity: the store's problem, why and cause as the message, and
// its fix. A refusal that is no operator error carries no fix, which only a
// Ze defect produces, so it is answered as an error, never as a finding.
func storeFinding(refused error, code, severity string) (rpc.DoctorCheckDiagnostic, error) {
	var refusal *opererr.Error
	if !errors.As(refused, &refusal) {
		return rpc.DoctorCheckDiagnostic{}, errors.New("container: the image store answered its check with no fix, which is a Ze defect: " + refused.Error())
	}
	message := refusal.Problem() + ": " + refusal.Why()
	if cause := refusal.Unwrap(); cause != nil {
		message += ": " + cause.Error()
	}
	return rpc.DoctorCheckDiagnostic{
		Code:     code,
		Severity: severity,
		Message:  message,
		Fix:      refusal.Fix(),
	}, nil
}

// The commands the explanations name.
const (
	exampleDeleteAllImages = "ze delete container image all"
	exampleFetchImage      = "ze create container image reference REFERENCE"
	exampleShowKernelLog   = "ze show system kernel-log"
)

// storeDiagnosticCodes is the explanation of each code of the image store.
// It is registered beside containerDiagnosticCodes, from the plugin's own
// package, so a build without the plugin holds none of them.
var storeDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeStoreUnwritable,
		Title:       "The container image store cannot be written",
		Description: "The store folder under the data directory is absent, cannot be written, or is open to group or others. Ze keeps every image, writable layer and volume there, so no image can be fetched and no container can start on a new image. A store open to others would let a local user reach a set-user file of an image. On a distribution, give the folder to root with mode 0700. On the appliance, the persistent partition did not mount read-write: read the kernel log with ze show system kernel-log.",
		Examples:    []string{exampleShowDoctor, exampleShowContainerStore, "ze show diagnostic " + codeStoreUnwritable},
		HostVerdict: true,
	},
	{
		Code:        codeStoreFull,
		Title:       "The container image store is below its free-space reserve",
		Description: "The filesystem of the data directory holds less free space than the store keeps in reserve, the larger of 64 MiB and 5% of the filesystem, so a fetch of a new image is refused rather than fill the filesystem the configuration also lives on. The images the store holds still serve their containers. Delete the images no container holds. When the finding says the free space cannot be read, the fetch is refused for the same reason: read the kernel log for the filesystem's error.",
		Examples:    []string{exampleShowDoctor, exampleDeleteAllImages, exampleShowKernelLog, "ze show diagnostic " + codeStoreFull},
	},
	{
		Code:         codeKernelQuotaUnavailable,
		Title:        "The kernel lacks quota support for container storage caps",
		Description:  "The configuration holds an enabled container instance, and /proc/sys/fs/quota is absent, so the kernel was built without CONFIG_QUOTA. Ze caps every writable layer and persistent volume with ext4 project quotas, which require CONFIG_QUOTA in the kernel. Run on a kernel built with CONFIG_QUOTA, or disable the container.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic " + codeKernelQuotaUnavailable},
		RelatedCodes: []string{codeKernelQuotaUnknown, codeStorageQuotaUnavailable},
		HostVerdict:  true,
	},
	{
		Code:         codeKernelQuotaUnknown,
		Title:        "Cannot determine whether the kernel supports quotas for container storage caps",
		Description:  "The configuration holds an enabled container instance, and Ze could not read /proc/sys/fs to check for the quota directory (CONFIG_QUOTA). This is a warning: the daemon starts, and resolving a container fails if the kernel or data directory filesystem cannot enforce project quotas. Ensure /proc/sys/fs is readable, then check ze show doctor again.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic " + codeKernelQuotaUnknown},
		RelatedCodes: []string{codeKernelQuotaUnavailable, codeStorageQuotaUnknown},
		HostVerdict:  true,
	},
	{
		Code:         codeStorageQuotaUnavailable,
		Title:        "The data directory filesystem cannot enforce container storage caps",
		Description:  "The configuration holds an enabled container instance, and the data directory filesystem does not enforce ext4 project quotas (the quota feature and prjquota enabled). Ze caps every writable layer and persistent volume with project quotas, so resolving a container fails on a filesystem that cannot enforce them. Move the data directory to an ext4 filesystem formatted with project quotas by setting export ZE_DATA_DIR=<ext4-with-prjquota>, or disable the container.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic " + codeStorageQuotaUnavailable},
		RelatedCodes: []string{codeStorageQuotaUnknown, codeKernelQuotaUnavailable},
		HostVerdict:  true,
	},
	{
		Code:         codeStorageQuotaUnknown,
		Title:        "Cannot determine whether the data directory enforces container storage caps",
		Description:  "The configuration holds an enabled container instance, and Ze could not determine whether the data directory filesystem enforces ext4 project quotas. This is a warning: the daemon starts, and resolving a container fails if the filesystem cannot enforce project quotas. Ensure the data directory is set and readable on an ext4 filesystem with project quotas (export ZE_DATA_DIR=<ext4-with-prjquota>), then check ze show doctor again.",
		Examples:     []string{exampleShowDoctor, "ze show diagnostic " + codeStorageQuotaUnknown},
		RelatedCodes: []string{codeStorageQuotaUnavailable, codeKernelQuotaUnknown},
		HostVerdict:  true,
	},
	{
		Code:        codeStorageFull,
		Title:       "A container writable layer or volume is at or near its storage cap",
		Description: "A container's writable layer or persistent volume uses 90% or more of its storage cap. The kernel refuses a write that does not fit under the cap with EDQUOT (disk quota exceeded), and the usage can then stay just below the cap, so Ze warns before the cap is reached. One large write to a very small cap can still be refused below 90%, with no warning. For a writable layer, raise the cap with set container instance <instance> storage <MiB>: a running container restarts and keeps what it has written. When the finding says a larger cap is already configured, apply it with ze request container restart name <instance>, which also keeps what the container has written. When the finding says the cap cannot be raised or cannot go high enough, clear the layer with ze clear container layer name <instance>, which deletes everything the container has written there. For a volume, raise the cap with set container instance <instance> volume <vol> size <SIZE>.",
		Examples:    []string{exampleShowDoctor, exampleShowContainerStore, "set container instance NAME storage MEBIBYTES", "ze request container restart name NAME", "ze clear container layer name NAME", "set container instance NAME volume VOLUME size SIZE", "ze show diagnostic " + codeStorageFull},
	},
	{
		Code:        codeRegistryUnreachable,
		Title:       "A fetch got no usable answer from the image registry",
		Description: "A fetch failed before the registry served the image: the name did not resolve, the connection failed, the server answered without TLS, Ze refused the server's certificate, the registry answered a server error, or no byte arrived for 60 seconds. Checked blobs stay for the next attempt. Run the fetch again. For a registry signed by a private authority, set the registry's trust-anchor to its pki ca entry.",
		Examples:    []string{exampleFetchImage, "ze show diagnostic " + codeRegistryUnreachable},
	},
	{
		Code:        codeRegistryAuthRefused,
		Title:       "The image registry refused the credentials or the access",
		Description: "The registry answered that the credentials are wrong or that they give no access to the repository. Set the registry's credentials in the configuration.",
		Examples:    []string{FixRegistryCredentials("HOST"), "ze show diagnostic " + codeRegistryAuthRefused},
	},
	{
		Code:        codeImageNotFound,
		Title:       "The image registry holds no such image or tag",
		Description: "The registry answered that the repository, the tag or the digest does not exist. Correct the container's image in the configuration, or fetch the right reference.",
		Examples:    []string{exampleFetchImage, "ze show diagnostic " + codeImageNotFound},
	},
	{
		Code:        codeImageDigestMismatch,
		Title:       "A fetched image did not match its digest or its size",
		Description: "A manifest, an image configuration or a layer did not hash to the digest it was asked for, or did not have its declared size, so Ze stored none of it. Run the fetch again. When a mirror served it, remove the mirror from the registry's configuration.",
		Examples:    []string{exampleFetchImage, "delete container registry HOST mirror", "ze show diagnostic " + codeImageDigestMismatch},
	},
	{
		Code:        codeImageRefused,
		Title:       "An image was refused",
		Description: "The image holds an entry Ze does not apply, passes a bound of the store, uses a type Ze does not accept, or offers no entry for this platform. The finding names the entry, the bound or the type. For a bound, raise it in the configuration. Otherwise name another image.",
		Examples:    []string{FixLargestImage, "ze show diagnostic " + codeImageRefused},
	},
	{
		Code:        codeFetchNoSpace,
		Title:       "A fetch was refused for lack of space",
		Description: "The image needs more space than the data directory's filesystem holds above the store's reserve, so the fetch was refused before any blob was downloaded. Delete the images no container holds.",
		Examples:    []string{exampleDeleteAllImages, exampleShowContainerStore, "ze show diagnostic " + codeFetchNoSpace},
	},
}

// registerStoreEventCodes declares the codes a fetch raises on the report
// bus, so the recent-events check declares them. Each is a composite literal
// with a constant code, the form the doctor-coverage gate reads. It runs after
// storeDiagnosticCodes registered: an event code needs its explanation first.
func registerStoreEventCodes() error {
	return errors.Join(
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeRegistryUnreachable}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeRegistryAuthRefused}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeImageNotFound}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeImageDigestMismatch}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeImageRefused}),
		diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeFetchNoSpace}),
	)
}
