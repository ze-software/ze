// Design: docs/architecture/container/runtime.md -- cgroup v2 eBPF device allowlist and host device resolution
// Related: register_devices_linux.go -- registers setDevicesV2 into cgroups.DevicesSetV2
// Related: describe_linux.go -- populates config.Devices and config.Cgroups.Resources.Devices
// Related: library_linux.go -- closes the attached device filter link when a container is destroyed

package container

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"sync"
	"syscall"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/asm"
	"github.com/cilium/ebpf/link"
	"github.com/opencontainers/cgroups"
	devices "github.com/opencontainers/cgroups/devices/config"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Linux UAPI constants for struct bpf_cgroup_dev_ctx (include/uapi/linux/bpf.h).
const (
	bpfDevcgDevBlock uint32 = 1 << 0
	bpfDevcgDevChar  uint32 = 1 << 1

	bpfDevcgAccMknod uint32 = 1 << 0
	bpfDevcgAccRead  uint32 = 1 << 1
	bpfDevcgAccWrite uint32 = 1 << 2
	bpfDevcgAccAll   uint32 = bpfDevcgAccMknod | bpfDevcgAccRead | bpfDevcgAccWrite
)

// Offsets inside struct bpf_cgroup_dev_ctx.
const (
	devCtxAccessTypeOffset int16 = 0
	devCtxMajorOffset      int16 = 4
	devCtxMinorOffset      int16 = 8
)

// ptmxMajor, ptmxMinor and ptsMajor identify the container PTY devices allowed
// by default alongside the six standard character devices.
const (
	ptmxMajor int64 = 5
	ptmxMinor int64 = 2
	ptsMajor  int64 = 136
)

// deviceLinks retains attached BPF cgroup device links for the lifetime of
// each container so closing a link never detaches the allowlist prematurely.
var (
	deviceLinksMu sync.Mutex
	deviceLinks   = map[string]link.Link{}
)

// defaultDeviceRules answers the baseline cgroup v2 device allowlist enforced
// under default-deny: the six standard char devices, /dev/ptmx (5:2) and
// /dev/pts/* (136:*).
func defaultDeviceRules() []*devices.Rule {
	return []*devices.Rule{
		{Type: devices.CharDevice, Major: 1, Minor: 3, Permissions: devPermsAll, Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 5, Permissions: devPermsAll, Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 7, Permissions: devPermsAll, Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 8, Permissions: devPermsAll, Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 9, Permissions: devPermsAll, Allow: true},
		{Type: devices.CharDevice, Major: 5, Minor: 0, Permissions: devPermsAll, Allow: true},
		{Type: devices.CharDevice, Major: ptmxMajor, Minor: ptmxMinor, Permissions: devPermsAll, Allow: true},
		{Type: devices.CharDevice, Major: ptsMajor, Minor: devices.Wildcard, Permissions: devPermsAll, Allow: true},
	}
}

// resolveHostDevice stats one operator-configured host device path and returns
// its libcontainer Device node and matching cgroup v2 allowlist rule. It
// refuses missing paths and non-device files with an operator error.
func resolveHostDevice(instance string, cfg deviceConfig) (*devices.Device, error) {
	info, err := os.Stat(cfg.hostPath) //nolint:gosec // operator-configured /dev path validated by parseDevices
	if err != nil {
		return nil, opererr.Wrap(err,
			"container "+instance+": device "+cfg.name+" host-path "+cfg.hostPath+" could not be inspected",
			"the device node must exist on the host when the container starts",
			"delete container instance "+instance+" device "+cfg.name,
		)
	}
	mode := info.Mode()
	if mode&os.ModeDevice == 0 {
		return nil, opererr.New(
			"container "+instance+": device "+cfg.name+" host-path "+cfg.hostPath+" is not a device node",
			"only character and block device nodes may be granted to a container",
			"delete container instance "+instance+" device "+cfg.name,
		)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, opererr.New(
			"container "+instance+": device "+cfg.name+" host-path "+cfg.hostPath+" has no device numbers",
			"ze cannot determine the major and minor numbers needed for the device allowlist",
			"delete container instance "+instance+" device "+cfg.name,
		)
	}
	devType := devices.BlockDevice
	if mode&os.ModeCharDevice != 0 {
		devType = devices.CharDevice
	}
	rdev := uint64(stat.Rdev) //nolint:unconvert // Rdev width varies across Linux architectures
	major := int64(unix.Major(rdev))
	minor := int64(unix.Minor(rdev))
	return &devices.Device{
		Rule: devices.Rule{ //nolint:modernize // explicit embedded struct type required for clarity across external devices package
			Type:        devType,
			Major:       major,
			Minor:       minor,
			Permissions: devPermsAll,
			Allow:       true,
		},
		Path:     cfg.containerPath,
		FileMode: mode.Perm(),
	}, nil
}

// setDevicesV2 compiles and attaches the container's default-deny cgroup v2
// device allowlist program. An empty rule slice leaves non-container test
// cgroups untouched; describeContainer always supplies the full baseline set.
func setDevicesV2(dirPath string, r *cgroups.Resources) error {
	if r == nil {
		return nil
	}
	if len(r.Devices) == 0 {
		return nil
	}
	insns, err := buildDeviceFilterInstructions(r.Devices)
	if err != nil {
		return err
	}
	prog, err := ebpf.NewProgram(&ebpf.ProgramSpec{
		Type:         ebpf.CGroupDevice,
		AttachType:   ebpf.AttachCGroupDevice,
		Instructions: insns,
		License:      "MIT",
	})
	if err != nil {
		return opererr.Wrap(err,
			"container cgroup device filter program failed to load",
			"the kernel rejected the cgroup v2 device allowlist eBPF bytecode",
			"ze show doctor",
		)
	}
	defer prog.Close() //nolint:errcheck // kernel retains the program via the attached link

	deviceLinksMu.Lock()
	defer deviceLinksMu.Unlock()
	if existing, found := deviceLinks[dirPath]; found {
		return existing.Update(prog)
	}
	attached, err := link.AttachCgroup(link.CgroupOptions{
		Path:    dirPath,
		Attach:  ebpf.AttachCGroupDevice,
		Program: prog,
	})
	if err != nil {
		return opererr.Wrap(err,
			"container cgroup device filter failed to attach to "+dirPath,
			"without the device allowlist the container must not start",
			"ze show doctor",
		)
	}
	deviceLinks[dirPath] = attached
	return nil
}

// closeDeviceFilter detaches and releases the BPF device allowlist link for
// dirPath after the container's cgroup is destroyed.
func closeDeviceFilter(dirPath string) {
	deviceLinksMu.Lock()
	attached, found := deviceLinks[dirPath]
	if found {
		delete(deviceLinks, dirPath)
	}
	deviceLinksMu.Unlock()
	if !found {
		return
	}
	// refuse-by-default: guards setDevicesV2 -- cgroup is being destroyed; log WARN if link close fails
	if err := attached.Close(); err != nil {
		logger().Warn("container: failed to close device filter link", "cgroup", dirPath, "error", err, "code", codeCleanupIncomplete)
	}
}

// buildDeviceFilterInstructions assembles an eBPF CGroupDevice program that
// enforces default-deny over rules in last-match-wins order (iterating backward
// and returning immediately on the first match).
//
// Register assignment:
//
//	R1 = struct bpf_cgroup_dev_ctx *ctx
//	R2 = major (u32)
//	R3 = type  (access_type & 0xffff)
//	R4 = access (access_type >> 16)
//	R5 = minor (u32)
//	R0 = scratch for access mask check, then verdict (1 allow, 0 deny)
func buildDeviceFilterInstructions(rules []*devices.Rule) (asm.Instructions, error) {
	insns := asm.Instructions{
		asm.LoadMem(asm.R2, asm.R1, devCtxAccessTypeOffset, asm.Word),
		asm.Mov.Reg(asm.R3, asm.R2),
		asm.And.Imm(asm.R3, 0xffff),
		asm.Mov.Reg(asm.R4, asm.R2),
		asm.RSh.Imm(asm.R4, 16),
		asm.LoadMem(asm.R2, asm.R1, devCtxMajorOffset, asm.Word),
		asm.LoadMem(asm.R5, asm.R1, devCtxMinorOffset, asm.Word),
	}

	pendingSymbol := ""
	flush := func(ins asm.Instruction) {
		if pendingSymbol != "" {
			ins = ins.WithSymbol(pendingSymbol)
			pendingSymbol = ""
		}
		insns = append(insns, ins)
	}

	for i, rule := range slices.Backward(rules) {
		if rule == nil {
			continue
		}
		devType, err := bpfDeviceType(rule.Type)
		if err != nil {
			return nil, err
		}
		permMask, err := bpfAccessMask(rule.Permissions)
		if err != nil {
			return nil, err
		}
		var verdict int32
		if rule.Allow {
			verdict = 1
		}
		var labelBuf textbuf.Buffer
		labelBuf.Str("rule_").Int(int64(i))
		nextLabel := labelBuf.String()

		emittedCond := false
		if devType != 0 {
			flush(asm.JNE.Imm(asm.R3, int32(devType), nextLabel))
			emittedCond = true
		}
		if rule.Major != devices.Wildcard {
			flush(asm.JNE.Imm(asm.R2, int32(rule.Major), nextLabel))
			emittedCond = true
		}
		if rule.Minor != devices.Wildcard {
			flush(asm.JNE.Imm(asm.R5, int32(rule.Minor), nextLabel))
			emittedCond = true
		}
		if permMask != bpfDevcgAccAll {
			flush(asm.Mov.Reg(asm.R0, asm.R4))
			flush(asm.And.Imm(asm.R0, ^int32(permMask)))
			flush(asm.JNE.Imm(asm.R0, 0, nextLabel))
			emittedCond = true
		}
		flush(asm.Mov.Imm(asm.R0, verdict))
		flush(asm.Return())
		if !emittedCond {
			return insns, nil
		}
		pendingSymbol = nextLabel
	}

	// Default-deny fallback when no rule matched.
	flush(asm.Mov.Imm(asm.R0, 0))
	flush(asm.Return())
	return insns, nil
}

func bpfDeviceType(kind devices.Type) (uint32, error) {
	switch kind {
	case devices.WildcardDevice:
		return 0, nil
	case devices.BlockDevice:
		return bpfDevcgDevBlock, nil
	case devices.CharDevice:
		return bpfDevcgDevChar, nil
	case devices.FifoDevice:
		return 0, errors.New("cgroup v2 device filter does not support fifo device type")
	default:
		return 0, errors.New("cgroup v2 device filter: unknown device type " + strconv.QuoteRune(rune(kind)))
	}
}

func bpfAccessMask(perms devices.Permissions) (uint32, error) {
	var mask uint32
	for _, ch := range perms {
		switch ch {
		case 'm':
			mask |= bpfDevcgAccMknod
		case 'r':
			mask |= bpfDevcgAccRead
		case 'w':
			mask |= bpfDevcgAccWrite
		default:
			return 0, errors.New("cgroup v2 device filter: unknown permission " + strconv.QuoteRune(ch))
		}
	}
	return mask, nil
}
