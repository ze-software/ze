// Design: docs/architecture/host/inventory.md -- hardware inventory detection
// Detail: cached.go — CachedDetector with TTL wrapping Detector
// Detail: metrics.go — Prometheus export of inventory gauges

package host

import (
	"errors"

	"github.com/ze-software/ze/internal/core/projquota"
	"github.com/ze-software/ze/internal/core/smart"
)

// ErrUnsupported is returned by detectors on platforms that cannot
// provide the information (e.g. darwin for all Linux-specific sections).
var ErrUnsupported = errors.New("host inventory: unsupported on this platform")

// strUnknown is the canonical JSON string for any value that cannot be
// determined or mapped. Shared by the enum String() fallbacks and by the
// name-based classifiers.
const strUnknown = "unknown"

// cpuNamePrefix is the prefix the kernel gives every logical CPU. It opens the
// sysfs directory name `cpuN`, and the diff event subject built from it.
const cpuNamePrefix = "cpu"

// The inventory section names. A DetectError names the section that failed,
// and the `show host` tree (show_tree.go) names its branches with them, and
// answers the singular `nic` typed as a `| get` branch with the plural `nics`.
const (
	sectionCPU      = "cpu"
	sectionDMI      = "dmi"
	sectionKernel   = "kernel"
	sectionMemory   = "memory"
	sectionNIC      = "nic"
	sectionPlatform = "platform"
	sectionStorage  = "storage"
	sectionThermal  = "thermal"
)

// Inventory is the full hardware inventory for the host. Every section is
// a pointer so "unknown" or "unsupported on this platform" is expressible
// as nil rather than a zero value that could be confused with real data.
//
// Every field carries explicit units in its name (*-bytes, *-mhz, *-mc for
// millicelsius, *-mbps, *-seconds). Enum-valued fields are typed identities
// internally; the String forms appear only in JSON output.
type Inventory struct {
	CPU      *CPUInfo      `json:"cpu,omitempty"`
	NICs     []NICInfo     `json:"nics,omitempty"`
	DMI      *DMIInfo      `json:"dmi,omitempty"`
	Memory   *MemoryInfo   `json:"memory,omitempty"`
	Thermal  *ThermalInfo  `json:"thermal,omitempty"`
	Storage  *StorageInfo  `json:"storage,omitempty"`
	Kernel   *KernelInfo   `json:"kernel,omitempty"`
	Host     *HostInfo     `json:"host,omitempty"`
	Platform *PlatformInfo `json:"platform,omitempty"`

	// Errors collects non-fatal read/parse errors encountered during
	// detection. A populated Errors slice with a non-nil section means
	// "section is partial"; callers should surface the errors.
	Errors []DetectError `json:"errors,omitempty"`
}

// DetectError records a single non-fatal failure during detection.
// Path identifies the sysfs/procfs node; Err is the wrapped OS error.
type DetectError struct {
	Path string `json:"path"`
	Err  string `json:"error"`
}

// CPUVendor is a typed enum for the CPU vendor string. Zero value is
// CPUVendorUnknown so uninitialised values surface immediately.
type CPUVendor uint8

const (
	CPUVendorUnknown CPUVendor = 0
	CPUVendorIntel   CPUVendor = 1
	CPUVendorAMD     CPUVendor = 2
	CPUVendorOther   CPUVendor = 255
)

var cpuVendorNames = map[CPUVendor]string{
	CPUVendorUnknown: strUnknown,
	CPUVendorIntel:   "intel",
	CPUVendorAMD:     "amd",
	CPUVendorOther:   "other",
}

// String returns the canonical lowercase string form of the vendor.
// Used only for JSON output; comparisons use the typed constants.
func (v CPUVendor) String() string {
	if s, ok := cpuVendorNames[v]; ok {
		return s
	}
	return strUnknown
}

// MarshalJSON emits the string form so JSON consumers see "intel" not 1.
func (v CPUVendor) MarshalJSON() ([]byte, error) {
	return []byte(`"` + v.String() + `"`), nil
}

// CoreRole classifies a core in a hybrid topology. CoreRoleUniform means
// the CPU is not hybrid (all cores equivalent).
type CoreRole uint8

const (
	CoreRoleUnknown     CoreRole = 0
	CoreRoleUniform     CoreRole = 1
	CoreRolePerformance CoreRole = 2
	CoreRoleEfficient   CoreRole = 3
)

var coreRoleNames = map[CoreRole]string{
	CoreRoleUnknown:     strUnknown,
	CoreRoleUniform:     "uniform",
	CoreRolePerformance: "performance",
	CoreRoleEfficient:   "efficient",
}

// String returns the lowercase name of the role.
func (r CoreRole) String() string {
	if s, ok := coreRoleNames[r]; ok {
		return s
	}
	return strUnknown
}

// MarshalJSON emits the string form.
func (r CoreRole) MarshalJSON() ([]byte, error) {
	return []byte(`"` + r.String() + `"`), nil
}

// ScalingDriver identifies the cpufreq scaling driver in use.
type ScalingDriver uint8

const (
	ScalingDriverUnknown     ScalingDriver = 0
	ScalingDriverIntelPState ScalingDriver = 1
	ScalingDriverAMDPState   ScalingDriver = 2
	ScalingDriverACPICpufreq ScalingDriver = 3
	ScalingDriverOther       ScalingDriver = 255
)

var scalingDriverNames = map[ScalingDriver]string{
	ScalingDriverUnknown:     strUnknown,
	ScalingDriverIntelPState: "intel_pstate",
	ScalingDriverAMDPState:   "amd_pstate",
	ScalingDriverACPICpufreq: "acpi_cpufreq",
	ScalingDriverOther:       "other",
}

// String returns the kernel name of the driver.
func (d ScalingDriver) String() string {
	if s, ok := scalingDriverNames[d]; ok {
		return s
	}
	return strUnknown
}

// MarshalJSON emits the string form.
func (d ScalingDriver) MarshalJSON() ([]byte, error) {
	return []byte(`"` + d.String() + `"`), nil
}

// NICTransport names the PCI/USB/other bus the NIC sits on.
type NICTransport uint8

const (
	NICTransportUnknown  NICTransport = 0
	NICTransportPCI      NICTransport = 1
	NICTransportUSB      NICTransport = 2
	NICTransportPlatform NICTransport = 3
)

var nicTransportNames = map[NICTransport]string{
	NICTransportUnknown:  strUnknown,
	NICTransportPCI:      "pci",
	NICTransportUSB:      "usb",
	NICTransportPlatform: "platform",
}

// String returns the lowercase name of the transport.
func (t NICTransport) String() string {
	if s, ok := nicTransportNames[t]; ok {
		return s
	}
	return strUnknown
}

// MarshalJSON emits the string form.
func (t NICTransport) MarshalJSON() ([]byte, error) {
	return []byte(`"` + t.String() + `"`), nil
}

// NUMANodeInfo describes one NUMA node and the logical CPU IDs it owns.
type NUMANodeInfo struct {
	ID   int   `json:"id"`
	CPUs []int `json:"cpus,omitempty"`
}

// CPUInfo describes the CPU package(s) and individual cores.
type CPUInfo struct {
	Vendor            CPUVendor      `json:"vendor"`
	ModelName         string         `json:"model-name,omitempty"`
	Family            int            `json:"family,omitempty"`
	Model             int            `json:"model,omitempty"`
	Stepping          int            `json:"stepping,omitempty"`
	Microcode         string         `json:"microcode,omitempty"`
	LogicalCPUs       int            `json:"logical-cpus"`
	PhysicalCores     int            `json:"physical-cores,omitempty"`
	ThreadsPerCore    int            `json:"threads-per-core,omitempty"`
	Hybrid            bool           `json:"hybrid"`
	ScalingDriver     ScalingDriver  `json:"scaling-driver"`
	HWPAvailable      bool           `json:"hwp-available"`
	BaseFreqMHz       int            `json:"base-freq-mhz,omitempty"`
	MaxFreqMHz        int            `json:"max-freq-mhz,omitempty"`
	CurrentFreqAvgMHz int            `json:"current-freq-mhz-avg,omitempty"`
	NUMANodes         []NUMANodeInfo `json:"numa-nodes,omitempty"`
	Cores             []CoreInfo     `json:"cores,omitempty"`
	Flags             []string       `json:"flags,omitempty"`
}

// CoreInfo describes one logical CPU (one entry per `processor` in
// /proc/cpuinfo).
type CoreInfo struct {
	CPU                  int      `json:"cpu"`
	CoreID               int      `json:"core-id"`
	PhysicalPackage      int      `json:"physical-package-id"`
	NUMANode             *int     `json:"numa-node,omitempty"`
	SMTSiblings          []int    `json:"smt-siblings,omitempty"`
	Role                 CoreRole `json:"role"`
	Capacity             int      `json:"capacity,omitempty"`
	CurrentFreqMHz       int      `json:"current-freq-mhz,omitempty"`
	CoreThrottleCount    uint64   `json:"core-throttle-count"`
	PackageThrottleCount uint64   `json:"package-throttle-count"`
}

// NICChannelBounds describes the maximum receive and transmit queue counts
// reported by ETHTOOL_GCHANNELS for a network interface.
type NICChannelBounds struct {
	MaxRx int `json:"max-rx,omitempty"`
	MaxTx int `json:"max-tx,omitempty"`
}

// NICInfo describes one physical network interface.
type NICInfo struct {
	Name            string       `json:"name"`
	Driver          string       `json:"driver,omitempty"`
	FirmwareVersion string       `json:"firmware-version,omitempty"`
	Transport       NICTransport `json:"transport"`
	PCIVendor       string       `json:"pci-vendor,omitempty"`
	PCIDevice       string       `json:"pci-device,omitempty"`
	NUMANode        *int         `json:"numa-node,omitempty"`
	MAC             string       `json:"mac,omitempty"`
	LinkSpeedMbps   int          `json:"link-speed-mbps"`
	Duplex          string       `json:"duplex,omitempty"`
	Carrier         bool         `json:"carrier"`
	RxQueues        int          `json:"rx-queues,omitempty"`
	TxQueues        int          `json:"tx-queues,omitempty"`
	RingRx          int          `json:"ring-rx,omitempty"`
	RingTx          int          `json:"ring-tx,omitempty"`
}

// DMIInfo mirrors the fields exposed under /sys/class/dmi/id/. Unreadable
// fields (file genuinely absent) are left empty (JSON omitempty).
// Permission-denied and other non-absence errors surface in Errors.
type DMIInfo struct {
	SystemVendor  string        `json:"system-vendor,omitempty"`
	SystemProduct string        `json:"system-product,omitempty"`
	SystemVersion string        `json:"system-version,omitempty"`
	SystemSerial  string        `json:"system-serial,omitempty"`
	BoardVendor   string        `json:"board-vendor,omitempty"`
	BoardProduct  string        `json:"board-product,omitempty"`
	BoardVersion  string        `json:"board-version,omitempty"`
	BoardSerial   string        `json:"board-serial,omitempty"`
	BIOSVendor    string        `json:"bios-vendor,omitempty"`
	BIOSVersion   string        `json:"bios-version,omitempty"`
	BIOSDate      string        `json:"bios-date,omitempty"`
	BIOSRevision  string        `json:"bios-revision,omitempty"`
	ChassisVendor string        `json:"chassis-vendor,omitempty"`
	ChassisType   string        `json:"chassis-type,omitempty"`
	ChassisSerial string        `json:"chassis-serial,omitempty"`
	Errors        []DetectError `json:"errors,omitempty"`
}

// MemoryInfo mirrors /proc/meminfo plus edac counters when present.
//
// The hugepage fields report what the kernel actually reserved, which is not
// the same as what was asked for: an operator reserves hugepages through the
// appliance kernel cmdline (image.hugepages), and the kernel may honor less
// than the request. HugepagesTotal is the only place that difference is
// visible, so it is what a hugepage reservation must be verified against.
type MemoryInfo struct {
	TotalBytes             uint64 `json:"total-bytes"`
	FreeBytes              uint64 `json:"free-bytes"`
	AvailableBytes         uint64 `json:"available-bytes"`
	BuffersBytes           uint64 `json:"buffers-bytes"`
	CachedBytes            uint64 `json:"cached-bytes"`
	SwapTotalBytes         uint64 `json:"swap-total-bytes"`
	SwapFreeBytes          uint64 `json:"swap-free-bytes"`
	HugepagesTotal         uint64 `json:"hugepages-total"`
	HugepagesFree          uint64 `json:"hugepages-free"`
	HugepageSizeBytes      uint64 `json:"hugepage-size-bytes"`
	ECCCorrectableErrors   uint64 `json:"ecc-correctable-errors"`
	ECCUncorrectableErrors uint64 `json:"ecc-uncorrectable-errors"`
	ECCPresent             bool   `json:"ecc-present"`
}

// KernelMemory is what the kernel-memory trend rule reads from /proc/meminfo
// (DetectKernelMemory): the memory the box has, what is still available, and the
// kernel memory that cannot be reclaimed (SUnreclaim), all in bytes. It is not
// part of any command answer, so it carries no JSON shape.
type KernelMemory struct {
	TotalBytes         uint64
	AvailableBytes     uint64
	UnreclaimableBytes uint64
}

// ThermalInfo aggregates hwmon sensor readings and per-core throttle
// counters.
type ThermalInfo struct {
	Sensors  []SensorReading `json:"sensors,omitempty"`
	Throttle []ThrottleEntry `json:"throttle,omitempty"`
	// Errors names each hwmon channel whose value could not be read or
	// parsed. Such a channel is absent from Sensors: it has no reading, and
	// a guessed 0 would read as a real 0 degC.
	Errors []DetectError `json:"errors,omitempty"`
}

// SensorReading is one hwmon temperature reading in millicelsius.
type SensorReading struct {
	Name   string `json:"name"`
	Device string `json:"device,omitempty"`
	TempMC int64  `json:"temp-mc"`
	Alarm  bool   `json:"alarm"`
}

// ThrottleEntry collapses per-CPU thermal_throttle counters.
type ThrottleEntry struct {
	CPU                  int    `json:"cpu"`
	CoreThrottleCount    uint64 `json:"core-throttle-count"`
	PackageThrottleCount uint64 `json:"package-throttle-count"`
}

// StorageInfo lists block devices and, on an appliance, the persistent
// partition mounted on /perm.
type StorageInfo struct {
	Devices    []StorageDevice    `json:"devices,omitempty"`
	Persistent *PersistentStorage `json:"persistent,omitempty"`
}

// StorageDevice describes one block device.
type StorageDevice struct {
	Name         string      `json:"name"`
	SizeBytes    uint64      `json:"size-bytes"`
	Model        string      `json:"model,omitempty"`
	Serial       string      `json:"serial,omitempty"`
	Transport    string      `json:"transport,omitempty"`
	Rotational   bool        `json:"rotational"`
	NVMeFirmware string      `json:"nvme-firmware-version,omitempty"`
	Smart        *smart.Info `json:"smart,omitempty"`
}

// PersistentGrowth classifies whether the persistent partition and its
// filesystem fill the disk. Zero value is PersistentGrowthUnknown so an
// uninitialized or unreadable state never reads as grown.
type PersistentGrowth uint8

const (
	PersistentGrowthUnknown  PersistentGrowth = 0
	PersistentGrowthGrown    PersistentGrowth = 1
	PersistentGrowthNotGrown PersistentGrowth = 2
)

var persistentGrowthNames = map[PersistentGrowth]string{
	PersistentGrowthUnknown:  strUnknown,
	PersistentGrowthGrown:    "grown",
	PersistentGrowthNotGrown: "not-grown",
}

// String returns the canonical lowercase string form of the growth state.
func (g PersistentGrowth) String() string {
	if s, ok := persistentGrowthNames[g]; ok {
		return s
	}
	return strUnknown
}

// MarshalJSON emits the string form so JSON consumers see "grown" not 1.
func (g PersistentGrowth) MarshalJSON() ([]byte, error) {
	return []byte(`"` + g.String() + `"`), nil
}

// PersistentStorage is the persistent storage of an appliance: the partition
// mounted on the persistent mount point, which holds the configuration and
// the state across an update.
//
// DetectPersistentStorage returns one only with a nil error, and every size
// field is then read from the system. On a failed read, DetectStorage reports
// Growth as PersistentGrowthUnknown with GrowthError set and no size fields.
// The zero value has Growth equal to PersistentGrowthUnknown.
type PersistentStorage struct {
	// Device is the partition node mounted on the persistent mount point.
	Device string `json:"device,omitempty"`
	// DiskBytes is the size of the disk that holds the partition.
	DiskBytes uint64 `json:"disk-bytes,omitempty"`
	// PartitionBytes is the size of the partition.
	PartitionBytes uint64 `json:"partition-bytes,omitempty"`
	// FilesystemBytes is the size of the filesystem in the partition.
	FilesystemBytes uint64 `json:"filesystem-bytes,omitempty"`
	// Growth says whether the partition reaches the last usable sector of the
	// disk and the filesystem fills the partition.
	Growth PersistentGrowth `json:"growth"`
	// GrowthError describes why the persistent storage state could not be read
	// when Growth is PersistentGrowthUnknown.
	GrowthError string `json:"growth-error,omitempty"`
	// ProjectQuota is the project-quota enforcement state reported by the
	// kernel for the persistent mount point.
	ProjectQuota string `json:"project-quota,omitempty"`
}

// PersistentMount identifies the mounted persistent partition, its canonical
// device nodes, its parent whole disk, and the sizes sysfs reports for both.
type PersistentMount struct {
	// Device is the mount source from /proc/self/mountinfo.
	Device string
	// MountPoint is always /perm.
	MountPoint string
	// FSType is the filesystem type reported by /proc/self/mountinfo.
	FSType string
	// PartDevice is the canonical resolved partition device node (e.g. /dev/sda4).
	PartDevice string
	// DiskDevice is the canonical parent whole-disk device node (e.g. /dev/sda).
	DiskDevice string
	// PartNumber is the 1-based partition number from sysfs.
	PartNumber int
	// DiskBytes is the whole-disk size in bytes.
	DiskBytes uint64
	// PartBytes is the partition size in bytes.
	PartBytes uint64
	// SectorBytes is the logical block size of the whole disk in bytes.
	SectorBytes uint32
}

// persistentDeviceError attaches the mount source device name to an error
// returned after /proc/self/mountinfo identifies the /perm mount so callers
// such as DetectStorage can preserve Device on PersistentGrowthUnknown.
type persistentDeviceError struct {
	device string
	err    error
}

func (e *persistentDeviceError) Error() string {
	return "persistent storage " + e.device + ": " + e.err.Error()
}

func (e *persistentDeviceError) Unwrap() error {
	return e.err
}

func persistentDeviceFromError(err error) string {
	if devErr, ok := errors.AsType[*persistentDeviceError](err); ok {
		return devErr.device
	}
	return ""
}

// ErrNoPersistentStorage is what DetectPersistentStorage answers on a system
// that mounts no persistent partition: a system that is not an appliance. It
// is an answer about the system, never a failure to read it.
var ErrNoPersistentStorage = errors.New("host: this system mounts no persistent storage")

// ResolvePersistentMount resolves the mounted persistent partition and its
// parent whole disk using the default Detector.
func ResolvePersistentMount() (PersistentMount, error) {
	return defaultDetector.ResolvePersistentMount()
}

// DetectPersistentStorage reads the persistent storage using the default
// Detector.
func DetectPersistentStorage() (PersistentStorage, error) {
	return defaultDetector.DetectPersistentStorage()
}

// KernelInfo reports /proc/version, /proc/cmdline, and selected CPU
// security flags.
type KernelInfo struct {
	Release           string   `json:"release"`
	Version           string   `json:"version,omitempty"`
	Architecture      string   `json:"architecture,omitempty"`
	Cmdline           string   `json:"cmdline,omitempty"`
	BootTime          string   `json:"boot-time,omitempty"`
	BootTimeUnix      int64    `json:"boot-time-unix,omitempty"`
	MicrocodeRevision string   `json:"microcode-revision,omitempty"`
	ArchFlags         []string `json:"arch-flags,omitempty"`
}

// HostInfo is metadata about the host process's environment.
type HostInfo struct {
	Hostname      string `json:"hostname,omitempty"`
	UptimeSeconds uint64 `json:"uptime-seconds"`
	Timezone      string `json:"timezone,omitempty"`
}

// PlatformType identifies the runtime platform Ze is running on.
type PlatformType uint8

const (
	PlatformUnknown    PlatformType = 0
	PlatformGokrazy    PlatformType = 1
	PlatformSystemd    PlatformType = 2
	PlatformContainer  PlatformType = 3
	PlatformPlainLinux PlatformType = 4
	PlatformDarwin     PlatformType = 5
)

var platformTypeNames = map[PlatformType]string{
	PlatformUnknown:    strUnknown,
	PlatformGokrazy:    "gokrazy",
	PlatformSystemd:    "systemd",
	PlatformContainer:  "container",
	PlatformPlainLinux: "plain-linux",
	PlatformDarwin:     "darwin",
}

func (p PlatformType) String() string {
	if s, ok := platformTypeNames[p]; ok {
		return s
	}
	return strUnknown
}

// ValidPlatformName reports whether name is a registered PlatformType name
// (as produced by PlatformType.String()). It is the membership inverse of the
// platformTypeNames table, so callers (e.g. the doctor and diagnostic
// DoctorCheck platform validators) check platform names without re-enumerating
// the platform set and drifting from it when a PlatformType is added.
func ValidPlatformName(name string) bool {
	for _, n := range platformTypeNames {
		if n == name {
			return true
		}
	}
	return false
}

func (p PlatformType) MarshalJSON() ([]byte, error) {
	return []byte(`"` + p.String() + `"`), nil
}

// PlatformInfo describes the runtime platform and its capabilities.
type PlatformInfo struct {
	Type                      PlatformType `json:"type"`
	ReadOnlyRoot              bool         `json:"read-only-root"`
	PermAvailable             bool         `json:"perm-available"`
	SystemdAvailable          bool         `json:"systemd-available"`
	GokrazyUpdateSocket       bool         `json:"gokrazy-update-socket"`
	GokrazyUIAvailable        bool         `json:"gokrazy-ui-available"`
	RebootAllowed             bool         `json:"reboot-allowed"`
	PersistentStorageWritable bool         `json:"persistent-storage-writable"`
	FDLimitSoftCurrent        uint64       `json:"fd-limit-soft-current"`
	FDLimitHardMax            uint64       `json:"fd-limit-hard-max"`
	FDLimitRaisable           bool         `json:"fd-limit-raisable"`
}

// Detector runs inventory detection with configurable filesystem root.
// The default Detector (zero value) reads from "/" and is safe for
// production use. Tests construct their own Detector with Root pointed
// at a testdata tree.
//
// Detector is safe for concurrent use; methods are stateless.
type Detector struct {
	// Root is the filesystem root used when joining sysfs/procfs paths.
	// Empty means "/" (production).
	Root string
	// probeQuota overrides projquota.Probe in tests when non-nil.
	probeQuota func(string) projquota.Status
}

// defaultDetector reads from the real root.
var defaultDetector = &Detector{}

// globalCached is set by SetGlobalCachedDetector at daemon startup.
// When set, Detect() returns the cached inventory instead of running
// a fresh detection. This ensures show-host RPCs, metrics scrapes,
// and any other caller share one cache with a single TTL.
var globalCached *CachedDetector

// SetGlobalCachedDetector installs a process-wide CachedDetector.
// After this call, Detect() uses the cache. Called once at daemon
// startup from the metrics init path.
func SetGlobalCachedDetector(cd *CachedDetector) {
	globalCached = cd
}

// Path helpers (sysfsPath, procPath, root) live in fsroot_linux.go
// because they are only used by Linux-specific detectors. Non-Linux
// platforms return ErrUnsupported before reaching sysfs/procfs.

// Detect returns the full Inventory. Uses the global CachedDetector
// when set (daemon mode), otherwise runs a fresh detection (CLI mode).
func Detect() (*Inventory, error) {
	if globalCached != nil {
		return globalCached.Detect()
	}
	return defaultDetector.Detect()
}

// DetectCPU returns the CPU section using the default Detector.
func DetectCPU() (*CPUInfo, error) { return defaultDetector.DetectCPU() }

// DetectMemory returns the memory section using the default Detector.
func DetectMemory() (*MemoryInfo, error) { return defaultDetector.DetectMemory() }

// DetectHost returns the host section using the default Detector.
func DetectHost() (*HostInfo, error) { return defaultDetector.DetectHost() }

// DetectPlatform returns the platform section using the default Detector.
func DetectPlatform() (*PlatformInfo, error) { return defaultDetector.DetectPlatform() }

// DefaultSectionDetector returns the default filesystem-backed SectionDetector.
func DefaultSectionDetector() SectionDetector { return defaultDetector }

// Detect assembles the full Inventory.
func (d *Detector) Detect() (*Inventory, error) {
	inv := &Inventory{}

	if cpu, err := d.DetectCPU(); err == nil {
		inv.CPU = cpu
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: sectionCPU, Err: err.Error()})
	}

	if nics, err := d.DetectNICs(); err == nil {
		inv.NICs = nics
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: "nics", Err: err.Error()})
	}

	if dmi, err := d.DetectDMI(); err == nil {
		inv.DMI = dmi
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: sectionDMI, Err: err.Error()})
	}

	if mem, err := d.DetectMemory(); err == nil {
		inv.Memory = mem
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: sectionMemory, Err: err.Error()})
	}

	if t, err := d.DetectThermal(); err == nil {
		inv.Thermal = t
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: sectionThermal, Err: err.Error()})
	}

	if s, err := d.DetectStorage(); err == nil {
		inv.Storage = s
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: sectionStorage, Err: err.Error()})
	}

	if k, err := d.DetectKernel(); err == nil {
		inv.Kernel = k
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: sectionKernel, Err: err.Error()})
	}

	if h, err := d.DetectHost(); err == nil {
		inv.Host = h
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: "host", Err: err.Error()})
	}

	if p, err := d.DetectPlatform(); err == nil {
		inv.Platform = p
	} else if !errors.Is(err, ErrUnsupported) {
		inv.Errors = append(inv.Errors, DetectError{Path: sectionPlatform, Err: err.Error()})
	}

	return inv, nil
}
