// Design: docs/architecture/appliance/builder.md -- appliance config structs and validation

package appliance

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/cpulist"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errIdentityNameIsRequired = errors.New("identity.name is required")

type IdentityConfig struct {
	Name     string `json:"name"`
	Hostname string `json:"hostname"`
}

type CredentialsConfig struct {
	Username          string   `json:"username"`
	AdminEnabled      bool     `json:"admin-enabled"`
	SSHAuthorizedKeys []string `json:"ssh-authorized-keys,omitempty"`
}

type SSHConfig struct {
	Host string `json:"host"`
	Port string `json:"port"`
}

type WebConfig struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"`
	Port    string `json:"port"`
}

type TLSConfig struct {
	CertName      string `json:"cert-name"`
	CertFile      string `json:"cert-file,omitempty"`
	KeyFile       string `json:"key-file,omitempty"`
	ValidityYears int    `json:"validity-years"`
}

type DeviceConfig struct {
	Address    string `json:"address,omitempty"`
	UpdatePort int    `json:"update-port"`
}

type ImageConfig struct {
	// Model names the hardware model of the box. Empty reads as generic: no
	// model, and no model directory is read. The architecture is copied from
	// the model into Arch, because commands that load no model read it. Nothing
	// else of the model is copied.
	Model         string `json:"model,omitempty"`
	Arch          string `json:"arch"`
	SizeBytes     int64  `json:"size-bytes"`
	KernelProfile string `json:"kernel-profile"`
	// Hugepages, when set, reserves hugepages on the target at boot via the
	// kernel cmdline (default_hugepagesz/hugepagesz/hugepages). nil = no
	// reservation, and the built image's /cmdline.txt is unchanged.
	Hugepages *Hugepages `json:"hugepages,omitempty"`
	// IsolatedCPUs, when set, keeps the Linux scheduler off the named CPUs on
	// the target via the isolcpus kernel cmdline argument. It is a CPU list in
	// the kernel's own syntax ("2-4", "2,4,6"), and VPP draws its worker cores
	// from the set it produces. Empty = no isolation, and the built image's
	// /cmdline.txt is unchanged.
	IsolatedCPUs string `json:"isolated-cpus,omitempty"`
	// CrashDump, when set, reserves a memory region on the target at boot so
	// the kernel can write its own panic record into it (reserve_mem plus
	// ramoops.mem_name on the kernel cmdline). nil = no reservation, and the
	// built image's /cmdline.txt is unchanged.
	CrashDump *CrashDump `json:"crash-dump,omitempty"`
	// Memory is the target's total RAM as a byte-size string (e.g. "8gb").
	// Optional; when set it bounds the hugepage reservation (which may not
	// exceed 50% of it) and drives the QEMU `-m` size for `ze appliance run`.
	// Empty = unset (run defaults to 512 MiB and only the static 512 GiB
	// reservation ceiling applies).
	Memory string `json:"memory,omitempty"`
	// VPP says whether the image carries Ze's VPP. nil = yes, the default.
	// false leaves it out: the build needs neither the VPP bundle nor Docker
	// for it, and the device forwards with the Linux kernel only.
	VPP *bool `json:"vpp,omitempty"`
}

// carriesVPP reports whether the image is built with Ze's VPP: always, unless
// the build file says "vpp": false.
func (i ImageConfig) carriesVPP() bool {
	if i.VPP == nil {
		return true
	}
	return *i.VPP
}

// Hugepages describes a boot-time hugepage reservation as a total size reserved
// in pages of a given size, or per-NUMA-node sizes in Nodes. Sizes are
// byte-size strings (e.g. Size "1gb", PageSize "2mb"); the reserved page count
// is Size / PageSize.
type Hugepages struct {
	Size     string            `json:"size,omitempty"`  // total reservation, e.g. "1gb"
	PageSize string            `json:"page-size"`       // "2mb" or "1gb"
	Nodes    map[string]string `json:"nodes,omitempty"` // per-NUMA-node reservation, e.g. {"0":"1gb","1":"1gb"}
}

// CrashDump describes a boot-time kernel crash reservation as a total size.
// Reserve is a byte-size string ("16mb"), rendered onto the kernel command line
// as a named region that ramoops is bound to. The region name is
// crashlog.ReserveRegionName, which the daemon reads back to answer whether the
// running kernel is armed.
type CrashDump struct {
	Reserve string `json:"reserve"` // reserved region, e.g. "16mb"
}

// reserveMegabytes parses Reserve and bounds it to the range every crash-capture
// surface enforces. The kernel takes the region from RAM on every boot, so a
// value outside the range is refused at the build rather than paid for at run
// time.
func (c CrashDump) reserveMegabytes() (uint16, error) {
	b, err := parseByteSize(c.Reserve)
	if err != nil {
		return 0, fmt.Errorf("image.crash-dump.reserve %w", err)
	}
	const bytesPerMegabyte = 1 << 20
	if b%bytesPerMegabyte != 0 {
		return 0, fmt.Errorf("image.crash-dump.reserve %q: must be a whole number of megabytes", c.Reserve)
	}
	megabytes := b / bytesPerMegabyte
	if megabytes < int64(crashlog.ReserveMegabytesMin) || megabytes > int64(crashlog.ReserveMegabytesMax) {
		return 0, fmt.Errorf("image.crash-dump.reserve %q: must be %dmb to %dmb",
			c.Reserve, crashlog.ReserveMegabytesMin, crashlog.ReserveMegabytesMax)
	}
	return uint16(megabytes), nil //nolint:gosec // bounded by the range check above
}

type QEMUConfig struct {
	SSHPort     int `json:"ssh-port"`
	WebPort     int `json:"web-port"`
	GokrazyPort int `json:"gokrazy-port"`
}

type applianceConfig struct {
	Identity         IdentityConfig    `json:"identity"`
	Credentials      CredentialsConfig `json:"credentials"`
	SSH              SSHConfig         `json:"ssh"`
	Web              WebConfig         `json:"web"`
	TLS              TLSConfig         `json:"tls"`
	Managed          bool              `json:"managed"`
	ManagedHub       string            `json:"managed-hub,omitempty"`
	SystemNameServer string            `json:"system-name-server,omitempty"`
	Device           DeviceConfig      `json:"device"`
	ConfigBase       string            `json:"config-base,omitempty"`
	Image            ImageConfig       `json:"image"`
	QEMU             QEMUConfig        `json:"qemu"`

	// model is the hardware model resolveModel found, nil for generic and
	// before it ran. otherModels are the refusals of the malformed files of
	// other models, which stop nothing.
	model       *hardwareModel
	otherModels []malformedModel
}

const (
	maxNameLen      = 64
	archAMD64       = "amd64"
	archARM64       = "arm64"
	defaultUsername = "admin"
)

var validNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func DefaultConfig(name string) applianceConfig {
	return applianceConfig{
		Identity: IdentityConfig{
			Name:     name,
			Hostname: name,
		},
		Credentials: CredentialsConfig{
			Username:     defaultUsername,
			AdminEnabled: true,
		},
		SSH: SSHConfig{
			Host: "0.0.0.0",
			Port: "22",
		},
		Web: WebConfig{
			Enabled: true,
			Host:    "0.0.0.0",
			Port:    "8080",
		},
		TLS: TLSConfig{
			ValidityYears: 10,
		},
		Device: DeviceConfig{
			UpdatePort: 443,
		},
		Image: ImageConfig{
			Arch:          archAMD64,
			SizeBytes:     2 * 1024 * 1024 * 1024, // 2 GiB
			KernelProfile: defaultKernelProfile,
		},
		QEMU: QEMUConfig{
			SSHPort:     2222,
			WebPort:     28080,
			GokrazyPort: 18080,
		},
	}
}

const (
	minImageSize int64 = 512 * 1024 * 1024
	maxImageSize int64 = 64 * 1024 * 1024 * 1024
	// maxHugepageTotalBytes is the static ceiling on a boot-time hugepage
	// reservation when image.memory-bytes is not declared (512 GiB).
	maxHugepageTotalBytes int64 = 512 * 1024 * 1024 * 1024
	minMemoryBytes        int64 = 256 * 1024 * 1024         // 256 MiB
	maxMemoryBytes        int64 = 1024 * 1024 * 1024 * 1024 // 1 TiB
)

// parseByteSize parses a byte-size string ("10b", "512mb", "8gb", "1tb";
// case-insensitive, 1024-based) into a byte count. A unit suffix is required.
func parseByteSize(s string) (int64, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	var mult int64
	var num string
	switch {
	case strings.HasSuffix(t, "tb"):
		mult, num = 1<<40, strings.TrimSuffix(t, "tb")
	case strings.HasSuffix(t, "gb"):
		mult, num = 1<<30, strings.TrimSuffix(t, "gb")
	case strings.HasSuffix(t, "mb"):
		mult, num = 1<<20, strings.TrimSuffix(t, "mb")
	case strings.HasSuffix(t, "kb"):
		mult, num = 1<<10, strings.TrimSuffix(t, "kb")
	case strings.HasSuffix(t, "b"):
		mult, num = 1, strings.TrimSuffix(t, "b")
	default:
		return 0, fmt.Errorf("size %q: must end in b, kb, mb, gb, or tb", s)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(num), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("size %q: not a number", s)
	}
	if n < 0 {
		return 0, fmt.Errorf("size %q: must not be negative", s)
	}
	if n != 0 && n > (int64(1)<<62)/mult {
		return 0, fmt.Errorf("size %q: too large", s)
	}
	return n * mult, nil
}

// hugepageToken maps a supported hugepage byte size to the kernel cmdline token
// (2M or 1G) and whether it is a supported size.
func hugepageToken(pageSizeBytes int64) (string, bool) {
	switch pageSizeBytes {
	case 2 * 1024 * 1024:
		return "2M", true
	case 1024 * 1024 * 1024:
		return "1G", true
	default:
		return "", false
	}
}

// pageSizeBytes parses PageSize and requires a kernel-supported hugepage size.
func (h Hugepages) pageSizeBytes() (int64, error) {
	b, err := parseByteSize(h.PageSize)
	if err != nil {
		return 0, fmt.Errorf("image.hugepages.page-size %w", err)
	}
	if _, ok := hugepageToken(b); !ok {
		return 0, fmt.Errorf("image.hugepages.page-size %q: must be 2mb or 1gb", h.PageSize)
	}
	return b, nil
}

// pageCount returns the number of pages to reserve (Size / PageSize); Size must
// be a positive whole multiple of PageSize.
func (h Hugepages) pageCount() (int64, error) {
	ps, err := h.pageSizeBytes()
	if err != nil {
		return 0, err
	}
	total, err := parseByteSize(h.Size)
	if err != nil {
		return 0, fmt.Errorf("image.hugepages.size %w", err)
	}
	if total < ps {
		return 0, fmt.Errorf("image.hugepages.size %q: must be at least one %q page", h.Size, h.PageSize)
	}
	if total%ps != 0 {
		return 0, fmt.Errorf("image.hugepages.size %q: must be a whole multiple of page-size %q", h.Size, h.PageSize)
	}
	return total / ps, nil
}

type nodeHugepageCount struct {
	node  int
	count int64
}

func parseHugepageNodeID(key string) (int, error) {
	if key == "" {
		return 0, errors.New("image.hugepages.nodes: node id must not be empty")
	}
	for _, r := range key {
		if r < '0' {
			return 0, fmt.Errorf("image.hugepages.nodes %q: node id must be a non-negative base-10 integer", key)
		}
		if r > '9' {
			return 0, fmt.Errorf("image.hugepages.nodes %q: node id must be a non-negative base-10 integer", key)
		}
	}
	if len(key) > 1 && key[0] == '0' {
		return 0, fmt.Errorf("image.hugepages.nodes %q: node id must not have leading zeros", key)
	}
	n, err := strconv.Atoi(key)
	if err != nil {
		return 0, fmt.Errorf("image.hugepages.nodes %q: node id %w", key, err)
	}
	return n, nil
}

// nodePageCounts validates per-NUMA-node hugepage settings and returns
// numerically sorted (node, pageCount) pairs alongside the total page count.
func (h Hugepages) nodePageCounts() ([]nodeHugepageCount, int64, error) {
	if strings.TrimSpace(h.Size) != "" {
		return nil, 0, errors.New("image.hugepages: cannot set both size and nodes")
	}
	ps, err := h.pageSizeBytes()
	if err != nil {
		return nil, 0, err
	}
	maxPages := maxHugepageTotalBytes / ps
	var totalPages int64
	out := make([]nodeHugepageCount, 0, len(h.Nodes))
	for key, val := range h.Nodes {
		nodeID, err := parseHugepageNodeID(key)
		if err != nil {
			return nil, 0, err
		}
		nodeBytes, err := parseByteSize(val)
		if err != nil {
			return nil, 0, fmt.Errorf("image.hugepages.nodes[%s] %w", key, err)
		}
		if nodeBytes < ps {
			return nil, 0, fmt.Errorf("image.hugepages.nodes[%s] %q: must be at least one %q page", key, val, h.PageSize)
		}
		if nodeBytes%ps != 0 {
			return nil, 0, fmt.Errorf("image.hugepages.nodes[%s] %q: must be a whole multiple of page-size %q", key, val, h.PageSize)
		}
		pages := nodeBytes / ps
		if pages > maxPages-totalPages {
			return nil, 0, errors.New("image.hugepages.nodes: total exceeds the 512 GiB reservation ceiling")
		}
		totalPages += pages
		out = append(out, nodeHugepageCount{node: nodeID, count: pages})
	}
	slices.SortFunc(out, func(a, b nodeHugepageCount) int {
		return cmp.Compare(a.node, b.node)
	})
	return out, totalPages, nil
}

// memoryBytes parses Memory; ok is false when Memory is unset.
func (i ImageConfig) memoryBytes() (memBytes int64, ok bool, err error) {
	if strings.TrimSpace(i.Memory) == "" {
		return 0, false, nil
	}
	b, perr := parseByteSize(i.Memory)
	if perr != nil {
		return 0, false, fmt.Errorf("image.memory %w", perr)
	}
	return b, true, nil
}

func (c *applianceConfig) Validate() error {
	if c.Identity.Name == "" {
		return errIdentityNameIsRequired
	}
	if len(c.Identity.Name) > maxNameLen {
		return fmt.Errorf("identity.name: maximum length is %d characters", maxNameLen)
	}
	if !validNameRe.MatchString(c.Identity.Name) {
		return fmt.Errorf("identity.name %q: must match [a-zA-Z0-9][a-zA-Z0-9._-]*", c.Identity.Name)
	}
	if err := validatePort("ssh.port", c.SSH.Port); err != nil {
		return err
	}
	if err := validatePort("web.port", c.Web.Port); err != nil {
		return err
	}
	if c.Image.SizeBytes < minImageSize {
		return fmt.Errorf("image.size-bytes %d: minimum is %d (512 MiB)", c.Image.SizeBytes, minImageSize)
	}
	if c.Image.SizeBytes > maxImageSize {
		return fmt.Errorf("image.size-bytes %d: maximum is %d (64 GiB)", c.Image.SizeBytes, maxImageSize)
	}
	if c.TLS.ValidityYears < 1 {
		return fmt.Errorf("tls.validity-years %d: minimum is 1", c.TLS.ValidityYears)
	}
	if c.TLS.ValidityYears > 25 {
		return fmt.Errorf("tls.validity-years %d: maximum is 25", c.TLS.ValidityYears)
	}
	// The model knows the right architecture, so it answers before the check
	// below, whose text advises this host's.
	if err := c.checkArchAgainstModel(); err != nil {
		return err
	}
	if !slices.Contains(kernelbuilder.SupportedArches(), c.Image.Arch) {
		return errors.New(unsupportedArch(fieldImageArch, c.Image.Arch, "set this host's arch in the appliance's config file:\n\"image\": {\"arch\": \""+kernelbuilder.HostArch()+"\"}"))
	}
	if c.Image.KernelProfile != "" {
		if err := validateKernelProfileName(c.Image.KernelProfile); err != nil {
			return fmt.Errorf("image.kernel-profile %q: must match %s", c.Image.KernelProfile, validKernelProfileRe.String())
		}
	}
	if c.QEMU.SSHPort != 0 {
		if c.QEMU.SSHPort < 1024 || c.QEMU.SSHPort > 65535 {
			return fmt.Errorf("qemu.ssh-port %d: must be 1024-65535", c.QEMU.SSHPort)
		}
	}
	if err := c.validateImageMemory(); err != nil {
		return err
	}
	if err := c.validateIsolatedCPUs(); err != nil {
		return err
	}
	if err := c.validateCrashDump(); err != nil {
		return err
	}
	if err := c.validateManagedBootstrap(); err != nil {
		return err
	}
	return nil
}

// validateManagedBootstrap enforces managed-mode hub and first-start DNS
// constraints so a hostname hub without a DNS server is refused before any
// appliance directory or seed database is written.
func (c *applianceConfig) validateManagedBootstrap() error {
	hub := strings.TrimSpace(c.ManagedHub)
	dnsSpec := strings.TrimSpace(c.SystemNameServer)
	if !c.Managed {
		if hub != "" {
			return opererr.New(
				"managed-hub requires managed mode",
				"a managed hub address applies only when managed is true",
				kernelbuilder.HostDriver+" appliance init --managed --hub "+hub+" <name>",
			)
		}
		if dnsSpec != "" {
			return opererr.New(
				"system-name-server requires managed mode",
				"a first-start DNS server applies only when managed is true",
				kernelbuilder.HostDriver+" appliance init --managed --hub <host:port> --system-name-server \"192.0.2.53 source-address auto\" <name>",
			)
		}
		return nil
	}
	if dnsSpec != "" {
		if _, err := network.ParseNameServerSpecs(dnsSpec); err != nil {
			return opererr.Wrap(
				err,
				"invalid system-name-server",
				"a first-start DNS server must be an IP address, not a hostname",
				kernelbuilder.HostDriver+" appliance init --managed --hub <host:port> --system-name-server \"192.0.2.53 source-address auto\" <name>",
			)
		}
	}
	if hub == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(hub)
	if err != nil {
		return opererr.New(
			"managed-hub must be host:port",
			"got "+strconv.Quote(hub),
			kernelbuilder.HostDriver+" appliance init --managed --hub 192.0.2.1:1791 <name>",
		)
	}
	if host == "" {
		return opererr.New(
			"managed-hub host is empty",
			"got "+strconv.Quote(hub),
			kernelbuilder.HostDriver+" appliance init --managed --hub 192.0.2.1:1791 <name>",
		)
	}
	if network.HostRequiresDNS(host) && dnsSpec == "" {
		return managedHubDNSRefusal(host, hub, c.Identity.Name)
	}
	return nil
}

// managedHubDNSRefusal returns the operator refusal when a managed appliance
// specifies its hub by hostname without a first-start DNS server, showing both
// ways out: writing the hub's IP address or supplying --system-name-server.
func managedHubDNSRefusal(host, hub, name string) *opererr.Error {
	if name == "" {
		name = "<name>"
	}
	return opererr.New(
		"hub address "+host+" is a hostname, and no first-start DNS server was given",
		"a newly provisioned managed device has no configuration yet, so it cannot resolve "+host+
			" on first start; either write the hub's IP address or supply a first-start DNS server",
		kernelbuilder.HostDriver+" appliance init --managed --hub "+hub+" --system-name-server \"192.0.2.53 source-address auto\" "+name,
	)
}

const (
	fieldImageModel = "image.model"
	fieldImageArch  = "image.arch"
)

// modelFailureKind is what is wrong with the hardware model a config names.
type modelFailureKind uint8

const (
	modelFailureUnspecified modelFailureKind = iota
	// modelUnknown is a name the model directory holds no file for, or one that
	// breaks the model name rule.
	modelUnknown
	// modelDirAbsent is a model directory that does not exist.
	modelDirAbsent
	// modelDirUnreadable is a model directory that exists and cannot be read.
	modelDirUnreadable
	// modelFileMalformed is a named model whose own file the registry refused.
	modelFileMalformed
	// modelArchDiffers is an image.arch that is not the model's.
	modelArchDiffers
)

// modelFailure is a config that its hardware model refuses. It holds no config
// path and no command, which Validate does not know: modelRefusal adds both.
type modelFailure struct {
	kind modelFailureKind
	// model is the name the config states.
	model string
	// known are the names a config can state, set for modelUnknown.
	known []string
	// registry is the registry's own refusal, set for modelDirUnreadable and
	// modelFileMalformed.
	registry *opererr.Error
	// arch and modelArch are the two values of modelArchDiffers.
	arch      string
	modelArch string
}

// Error names the failure for a caller that does not turn it into the
// operator's refusal (modelRefusal).
func (f *modelFailure) Error() string {
	var text textbuf.Buffer
	text.Str(fieldImageModel).Byte(' ').Str(quoteStated(f.model)).Str(": ")
	switch f.kind {
	case modelUnknown:
		text.Str("no such hardware model")
	case modelDirAbsent:
		text.Str("the model directory ").Str(modelDir).Str(" was not found")
	case modelDirUnreadable, modelFileMalformed:
		text.Str(f.registry.Problem())
	case modelArchDiffers:
		text.Str("its architecture ").Str(f.modelArch).Str(" is not ").Str(fieldImageArch).Byte(' ').Str(quoteStated(f.arch))
	case modelFailureUnspecified:
		panic("BUG: a hardware model failure has no kind")
	default:
		panic("BUG: unknown hardware model failure kind")
	}
	return text.String()
}

// namesNoModel says that the config is generic: it states no fact of a box,
// and reading it needs no model directory.
func (c *applianceConfig) namesNoModel() bool {
	return c.Image.Model == "" || c.Image.Model == genericModelName
}

// resolveModel looks the config's hardware model up in the registry, once: a
// model already resolved for the same name is kept, so one command scans the
// directory one time. A generic config reads no directory.
func (c *applianceConfig) resolveModel() error {
	if c.namesNoModel() {
		c.model, c.otherModels = nil, nil
		return nil
	}
	name := c.Image.Model
	if c.model != nil && c.model.name == name {
		return nil
	}

	scan := scanModels()
	if scan.absent {
		return &modelFailure{kind: modelDirAbsent, model: name}
	}
	if scan.unreadable != nil {
		return &modelFailure{kind: modelDirUnreadable, model: name, registry: scan.unreadable}
	}
	unknown := &modelFailure{kind: modelUnknown, model: name, known: scan.names()}
	if !validKernelProfileRe.MatchString(name) {
		return unknown
	}
	if model, found := scan.find(name); found {
		// Every malformed file is another model's: this one is well-formed.
		c.model, c.otherModels = model, scan.malformed
		return nil
	}
	for i := range scan.malformed {
		if scan.malformed[i].name == name {
			return &modelFailure{kind: modelFileMalformed, model: name, registry: scan.malformed[i].refusal}
		}
	}
	return unknown
}

// checkArchAgainstModel refuses an image.arch that is not the architecture of
// the config's hardware model. A missing or unsupported value differs too.
func (c *applianceConfig) checkArchAgainstModel() error {
	if err := c.resolveModel(); err != nil {
		return err
	}
	if c.model == nil {
		return nil
	}
	if c.Image.Arch == c.model.arch {
		return nil
	}
	return &modelFailure{kind: modelArchDiffers, model: c.model.name, arch: c.Image.Arch, modelArch: c.model.arch}
}

// reportOtherModels warns with the refusal of each malformed file that belongs to a
// model this config does not name. The command goes on.
func (c *applianceConfig) reportOtherModels() {
	for i := range c.otherModels {
		warnModel(c.otherModels[i].refusal)
	}
}

// installerKernelProfile answers the installer kernel profile of the appliance:
// the one the config states, else its hardware model's, else the default. It
// never answers the default for a model it cannot load.
func (c *applianceConfig) installerKernelProfile() (string, error) {
	if c.Image.KernelProfile != "" {
		return c.Image.KernelProfile, nil
	}
	if err := c.resolveModel(); err != nil {
		return "", err
	}
	if c.model == nil {
		return defaultKernelProfile, nil
	}
	if c.model.kernelProfile == "" {
		return defaultKernelProfile, nil
	}
	return c.model.kernelProfile, nil
}

const (
	// initYieldsNothing and buildYieldsNothing are what a refused model costs
	// the operator, for modelUse.outcome.
	initYieldsNothing  = "no appliance is created"
	buildYieldsNothing = "nothing is built for this appliance"
)

// modelUse is a command that needs a hardware model.
type modelUse struct {
	// configPath is the config file that names the model, empty when the
	// operator typed the name.
	configPath string
	// command is the operator's own command, as operatorCommand writes it.
	command string
	// outcome is what the refusal costs, a clause such as initYieldsNothing.
	outcome string
}

// where opens the problem line with the config file and its field, or answers
// nothing when the operator typed the name.
func (u modelUse) where(field string) string {
	if u.configPath == "" {
		return ""
	}
	return u.configName() + ": " + field + ": "
}

// configName names the config file to the operator.
func (u modelUse) configName() string {
	if cliio.IsStdin(u.configPath) {
		return "the config given on standard input"
	}
	return u.configPath
}

// modelRefusal words a hardware model failure as the operator error of the
// command that met it. isModel is false for any other error, which the caller
// reports as it did.
func modelRefusal(err error, use modelUse) (refusal *opererr.Error, isModel bool) {
	failure, isModel := errors.AsType[*modelFailure](err)
	if !isModel {
		return nil, false
	}
	// A name that breaks the name rule can hold any character.
	name := failure.model
	if !validKernelProfileRe.MatchString(name) {
		name = quoteStated(name)
	}

	switch failure.kind {
	case modelUnknown:
		return unknownModelRefusal(failure, name, use), true
	case modelDirAbsent:
		return opererr.New(
			use.where(fieldImageModel)+"Cannot look up hardware model "+name+": the model directory "+modelDir+" was not found",
			"The command needs it for the facts of "+name+". The models are files of the Ze source tree, read relative to the working directory: "+
				"run the command from the top of that tree",
			use.command,
		), true
	case modelDirUnreadable, modelFileMalformed:
		registry := failure.registry
		return opererr.Wrap(registry.Unwrap(), use.where(fieldImageModel)+registry.Problem(), registry.Why(), registry.Fix()), true
	case modelArchDiffers:
		stated := "The architecture is not set"
		if failure.arch != "" {
			stated = "The architecture is " + quoteStated(failure.arch)
		}
		return opererr.New(
			use.where(fieldImageArch)+stated+", and hardware model "+name+" has "+strconv.Quote(failure.modelArch),
			"An image of the wrong architecture would not start on the box, so "+use.outcome+
				". Set the model's architecture, or name another model",
			"set "+fieldImageArch+" to "+strconv.Quote(failure.modelArch)+" in "+use.configName(),
		), true
	case modelFailureUnspecified:
		panic("BUG: a hardware model failure has no kind")
	default:
		panic("BUG: unknown hardware model failure kind")
	}
}

// unknownModelRefusal is modelRefusal for a name no model file has.
func unknownModelRefusal(failure *modelFailure, name string, use modelUse) *opererr.Error {
	why := textbuf.New().Str("The directory ").Str(modelDir).Str(" holds no model of that name. ").
		Str("The builder takes the box's architecture, installer kernel profile, console and drivers from the model, so ").
		Str(use.outcome).
		Str(". The known models are ").Str(strings.Join(failure.known, ", "))
	if use.configPath == "" {
		why.Str(". Give one of the names the next command prints")
	} else {
		why.Str(". Set ").Str(fieldImageModel).
			Str(" in that file to one of the names the next command prints, or remove the field for ").Str(genericModelName)
	}
	return opererr.New(use.where(fieldImageModel)+"Unknown hardware model "+name, why.String(), modelListCommand)
}

// operatorCommand writes an appliance command the operator can run from any
// directory and reach the same files: the base directory is the absolute one of
// this run. The words are the options and names after the subcommand, a file
// path among them already absolute (givenOptions). Each is quoted for a shell.
func operatorCommand(subcommand string, words ...string) string {
	command := textbuf.New().Str(kernelbuilder.HostDriver).Str(" appliance --dir ").
		Str(shellArg(getBaseDir())).Byte(' ').Str(subcommand)
	for _, word := range words {
		command.Byte(' ').Str(shellArg(word))
	}
	return command.String()
}

// givenOptions answers the options the operator gave to flags, as the words of
// a command line. The value of each option files names is a file path, and is
// made absolute.
func givenOptions(flags *flag.FlagSet, files ...string) []string {
	var words []string
	flags.Visit(func(given *flag.Flag) {
		option, value := "--"+given.Name, given.Value.String()
		if toggle, ok := given.Value.(interface{ IsBoolFlag() bool }); ok && toggle.IsBoolFlag() {
			if value != strconv.FormatBool(true) {
				option += "=" + value
			}
			words = append(words, option)
			return
		}
		if slices.Contains(files, given.Name) {
			value = absoluteFile(value)
		}
		words = append(words, option, value)
	})
	return words
}

// absoluteFile makes the path of a file operand absolute. Standard input stays
// as given, and so does a path no working directory can be found for. An empty
// value names no file, and filepath.Abs would answer the working directory.
func absoluteFile(path string) string {
	if path == "" {
		return path
	}
	if cliio.IsStdin(path) {
		return path
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absolute
}

// validateCrashDump bounds image.crash-dump. The reservation is taken from RAM
// on every boot of the built image, so a value the kernel would refuse, or one
// large enough to matter to a small target, is caught at the build rather than
// on the appliance that has no shell to diagnose it with.
func (c *applianceConfig) validateCrashDump() error {
	if c.Image.CrashDump == nil {
		return nil
	}
	_, err := c.Image.CrashDump.reserveMegabytes()
	return err
}

// validateIsolatedCPUs bounds image.isolated-cpus. The list is parsed with the
// grammar the kernel and VPP both use, so a value this accepts is a value
// isolcpus accepts and VPP can draw worker cores from.
//
// CPU 0 MUST NOT be isolated. Linux places the boot CPU, most of its timer work
// and the default IRQ affinity there, and a target that isolates it has no CPU
// left to run its own control plane on.
func (c *applianceConfig) validateIsolatedCPUs() error {
	if c.Image.IsolatedCPUs == "" {
		return nil
	}
	ids, err := cpulist.Parse(c.Image.IsolatedCPUs)
	if err != nil {
		return fmt.Errorf("image.isolated-cpus %q: %w", c.Image.IsolatedCPUs, err)
	}
	if len(ids) == 0 {
		return fmt.Errorf("image.isolated-cpus %q: %w", c.Image.IsolatedCPUs, cpulist.ErrEmpty)
	}
	if ids[0] == 0 {
		return fmt.Errorf("image.isolated-cpus %q: CPU 0 runs the Linux control plane and must not be isolated", c.Image.IsolatedCPUs)
	}
	return nil
}

// validateImageMemory bounds image.memory and image.hugepages. Both are
// optional; when present they gate the boot-time hugepage reservation so it
// cannot starve the target into OOM (R-2).
func (c *applianceConfig) validateImageMemory() error {
	memBytes, memSet, err := c.Image.memoryBytes()
	if err != nil {
		return err
	}
	if memSet {
		if memBytes < minMemoryBytes {
			return fmt.Errorf("image.memory %q: minimum is 256mb", c.Image.Memory)
		}
		if memBytes > maxMemoryBytes {
			return fmt.Errorf("image.memory %q: maximum is 1tb", c.Image.Memory)
		}
	}
	if c.Image.Hugepages == nil {
		return nil
	}
	pageBytes, err := c.Image.Hugepages.pageSizeBytes()
	if err != nil {
		return err
	}
	if len(c.Image.Hugepages.Nodes) > 0 {
		_, totalCount, err := c.Image.Hugepages.nodePageCounts()
		if err != nil {
			return err
		}
		total := totalCount * pageBytes
		if memSet && total > memBytes/2 {
			return fmt.Errorf("image.hugepages.nodes: total exceeds 50%% of image.memory %q", c.Image.Memory)
		}
		return nil
	}
	count, err := c.Image.Hugepages.pageCount()
	if err != nil {
		return err
	}
	// Check the page count against the static ceiling before multiplying, so a
	// huge count cannot overflow int64 in the total computation.
	if count > maxHugepageTotalBytes/pageBytes {
		return fmt.Errorf("image.hugepages.size %q: exceeds the 512 GiB reservation ceiling", c.Image.Hugepages.Size)
	}
	total := count * pageBytes
	if memSet && total > memBytes/2 {
		return fmt.Errorf("image.hugepages.size %q: exceeds 50%% of image.memory %q", c.Image.Hugepages.Size, c.Image.Memory)
	}
	return nil
}

func validatePort(field, value string) error {
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}
	port, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("%s %q: not a valid port number", field, value)
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("%s %d: must be 1-65535", field, port)
	}
	return nil
}

func LoadConfig(path string) (*applianceConfig, error) {
	data, err := cliio.ReadFile(path) // "-" reads stdin
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg applianceConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &cfg, nil
}

func saveConfig(path string, cfg *applianceConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')
	var tb textbuf.Buffer
	tmpPath := tb.Str(path).Str(".tmp").String()
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil { //nolint:gosec // config file, not secrets
		return fmt.Errorf("write %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup
		return fmt.Errorf("rename %s: %w", path, err)
	}
	return nil
}
