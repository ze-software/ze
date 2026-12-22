package appliance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEnforceRequire(t *testing.T) {
	// VALIDATES: AC-5 expects manifest symbols missing from build/config to FATAL with the symbol name.
	// PREVENTS: a kernel build that silently downgrades required drivers to modules or disables them.
	dir := t.TempDir()
	manifest := filepath.Join(dir, "qemu.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VIRTIO_NET\nCONFIG_VIRTIO_BLK\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	if err := os.WriteFile(config, []byte(strings.Join([]string{
		"CONFIG_IP_PNP_DHCP=y",
		"CONFIG_EXT4_FS=y",
		"CONFIG_BLK_DEV_INITRD=y",
		"CONFIG_DEVTMPFS_MOUNT=y",
		"CONFIG_QUOTA=y",
		"CONFIG_QFMT_V2=y",
		"CONFIG_VIRTIO_NET=y",
		"CONFIG_VIRTIO_BLK=y",
		"CONFIG_NOT_REQUIRED=m",
	}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	profile := kernelProfileResolution{Name: "qemu", Manifests: []string{manifest}}
	if err := enforceKernelRequirements(profile, config, universalKernelRequirements); err != nil {
		t.Fatalf("enforceKernelRequirements valid config: %v", err)
	}

	if err := os.WriteFile(config, []byte(strings.Join([]string{
		"CONFIG_IP_PNP_DHCP=y",
		"CONFIG_EXT4_FS=y",
		"CONFIG_BLK_DEV_INITRD=y",
		"CONFIG_DEVTMPFS_MOUNT=y",
		"CONFIG_QUOTA=y",
		"CONFIG_QFMT_V2=y",
		"CONFIG_VIRTIO_NET=m",
		"# CONFIG_VIRTIO_BLK is not set",
	}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := enforceKernelRequirements(profile, config, universalKernelRequirements)
	if err == nil || !strings.Contains(err.Error(), "CONFIG_VIRTIO_NET") {
		t.Fatalf("missing symbol error = %v, want CONFIG_VIRTIO_NET", err)
	}
}

func TestEnforceUniversalFloor(t *testing.T) {
	// VALIDATES: AC-6 expects the hardcoded universal floor to catch stripped floor symbols even when manifests omit them.
	// PREVENTS: manifest typos removing IP DHCP, ext4, initrd, or devtmpfs boot requirements.
	dir := t.TempDir()
	manifest := filepath.Join(dir, "qemu.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VIRTIO_NET\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	if err := os.WriteFile(config, []byte(strings.Join([]string{
		"CONFIG_EXT4_FS=y",
		"CONFIG_BLK_DEV_INITRD=y",
		"CONFIG_DEVTMPFS_MOUNT=y",
		"CONFIG_QUOTA=y",
		"CONFIG_QFMT_V2=y",
		"CONFIG_VIRTIO_NET=y",
	}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := enforceKernelRequirements(kernelProfileResolution{Name: "qemu", Manifests: []string{manifest}}, config, universalKernelRequirements)
	if err == nil || !strings.Contains(err.Error(), "CONFIG_IP_PNP_DHCP") {
		t.Fatalf("floor error = %v, want CONFIG_IP_PNP_DHCP", err)
	}
}

// completeRuntimeConfig renders a kernel config that satisfies the whole runtime
// floor, plus the extra symbols a test's manifest asks for.
//
// It is DERIVED from runtimeKernelRequirements rather than typed out beside it.
// A hand-written copy is a second declaration of the floor: it went stale the
// first time a symbol was added, and the failure read as the new symbol being
// wrong rather than as the fixture being incomplete.
func completeRuntimeConfig(extra ...string) string {
	symbols := append(append([]string(nil), extra...), runtimeKernelRequirements...)
	var b strings.Builder
	for _, symbol := range symbols {
		b.WriteString(symbol)
		b.WriteString("=y\n")
	}
	return b.String()
}

func TestRuntimeFloorEnforced(t *testing.T) {
	// VALIDATES: AC-8 expects the runtime floor (CONFIG_MODULES + L2TP/PPP set) to be
	// enforced for the runtime target, giving it the same verified guarantee as the installer.
	// PREVENTS: a runtime kernel shipping without modules or the L2TP/PPP/PPPoE drivers the
	// ze-qemu evidence tests boot on.
	dir := t.TempDir()
	manifest := filepath.Join(dir, "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	full := completeRuntimeConfig("CONFIG_VETH")
	if err := os.WriteFile(config, []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := kernelProfileResolution{Name: "runtime", Manifests: []string{manifest}}
	if err := enforceKernelRequirements(profile, config, runtimeKernelRequirements); err != nil {
		t.Fatalf("runtime floor on complete config: %v", err)
	}

	// Drop CONFIG_PPPOE: the runtime floor must reject it even though the manifest omits it.
	missing := strings.ReplaceAll(full, "CONFIG_PPPOE=y\n", "# CONFIG_PPPOE is not set\n")
	if err := os.WriteFile(config, []byte(missing), 0o644); err != nil {
		t.Fatal(err)
	}
	err := enforceKernelRequirements(profile, config, runtimeKernelRequirements)
	if err == nil || !strings.Contains(err.Error(), "CONFIG_PPPOE") {
		t.Fatalf("runtime floor error = %v, want CONFIG_PPPOE", err)
	}
}

// TestRuntimeFloorRequiresESP covers the IPsec half of the runtime floor.
//
// VALIDATES: AC-11. A runtime kernel config that omits CONFIG_INET_ESP fails
// enforcement, and the error names the missing symbol.
// PREVENTS: an appliance image whose IKE negotiates a Child SA the kernel then
// cannot carry. The image ships no iproute2 and no busybox, so an operator has no
// second tool to find that out with: the build is the only place to catch it.
func TestRuntimeFloorRequiresESP(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	full := completeRuntimeConfig("CONFIG_VETH")
	if err := os.WriteFile(config, []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := kernelProfileResolution{Name: "runtime", Manifests: []string{manifest}}
	if err := enforceKernelRequirements(profile, config, runtimeKernelRequirements); err != nil {
		t.Fatalf("runtime floor on a complete IPsec config: %v", err)
	}

	// Each symbol is dropped on its own, so a floor that carries only one of them
	// cannot pass by accident.
	for _, symbol := range []string{"CONFIG_INET_ESP", "CONFIG_INET6_ESP", "CONFIG_XFRM_STATISTICS"} {
		missing := strings.ReplaceAll(full, symbol+"=y\n", "# "+symbol+" is not set\n")
		if err := os.WriteFile(config, []byte(missing), 0o644); err != nil {
			t.Fatal(err)
		}
		err := enforceKernelRequirements(profile, config, runtimeKernelRequirements)
		if err == nil || !strings.Contains(err.Error(), symbol) {
			t.Errorf("runtime floor error = %v, want %s", err, symbol)
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-9 -- the compiled floor refuses a runtime
// kernel that lacks one of the three options of a named network instance, and names
// the option.
// Method: a manifest that asks for none of them, and a complete config with one
// option off or modular at a time, so a floor that holds only one of them cannot pass.
// PREVENTS: an appliance image whose kernel cannot make a VRF device, cannot send its
// packets to its table, or tracks the connections of two instances as one.
func TestRuntimeFloorRequiresVRF(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	full := completeRuntimeConfig("CONFIG_VETH")
	if err := os.WriteFile(config, []byte(full), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := kernelProfileResolution{Name: "runtime", Manifests: []string{manifest}}
	if err := enforceKernelRequirements(profile, config, runtimeKernelRequirements); err != nil {
		t.Fatalf("runtime floor on a complete config: %v", err)
	}
	for _, symbol := range []string{"CONFIG_NET_L3_MASTER_DEV", "CONFIG_NET_VRF", "CONFIG_NF_CONNTRACK_ZONES"} {
		for _, answer := range []string{"# " + symbol + " is not set\n", symbol + "=m\n"} {
			missing := strings.ReplaceAll(full, symbol+"=y\n", answer)
			if err := os.WriteFile(config, []byte(missing), 0o644); err != nil {
				t.Fatal(err)
			}
			err := enforceKernelRequirements(profile, config, runtimeKernelRequirements)
			if err == nil || !strings.Contains(err.Error(), symbol) {
				t.Errorf("runtime floor error with %q = %v, want one that names %s", answer, err, symbol)
			}
		}
	}
}

// runtimeVPNSymbols are the kernel symbols Ze's IPsec and WireGuard code needs
// built in (spec-appliance-kernel-vpn-modules AC-2). The CRYPTO entries are the
// symbols xfrmTransformKernel (internal/component/ike/dataplane) maps the XFRM
// tables' transforms to; TestXfrmTransformsHaveRequiredKernelSymbol compares
// that map with runtime.require, and the test below compares this list with the
// floor and runtime.require, so the copy here cannot drift unseen.
var runtimeVPNSymbols = []string{
	"CONFIG_XFRM_USER",
	"CONFIG_XFRM_INTERFACE",
	"CONFIG_INET_ESP",
	"CONFIG_INET6_ESP",
	"CONFIG_INET_AH",
	"CONFIG_INET6_AH",
	"CONFIG_WIREGUARD",
	"CONFIG_CRYPTO_CBC",
	"CONFIG_CRYPTO_DES",
	"CONFIG_CRYPTO_NULL",
	"CONFIG_CRYPTO_GCM",
	"CONFIG_CRYPTO_CHACHA20POLY1305",
	"CONFIG_CRYPTO_SHA1",
	"CONFIG_CRYPTO_SHA256",
	"CONFIG_CRYPTO_SHA512",
}

// VALIDATES: AC-2 of spec-appliance-kernel-vpn-modules. Every VPN symbol is in
// the compiled runtime floor and in deploy/kernel/runtime/runtime.require, so neither
// an edited manifest nor an edited floor can drop one alone.
// PREVENTS: an appliance whose IKE negotiates a Child SA, or whose config makes
// a WireGuard link, that the kernel cannot carry.
func TestRuntimeFloorCarriesVPNSymbols(t *testing.T) {
	required, err := readKernelRequireManifest(filepath.Join("..", "..", "deploy", "kernel", "runtime", "runtime.require"))
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range runtimeVPNSymbols {
		if !slices.Contains(runtimeKernelRequirements, symbol) {
			t.Errorf("%s is not in runtimeKernelRequirements", symbol)
		}
		if !slices.Contains(required, symbol) {
			t.Errorf("%s is not in deploy/kernel/runtime/runtime.require", symbol)
		}
	}
}

// VALIDATES: AC-4 of spec-appliance-kernel-vpn-modules. An emitted config with
// one VPN symbol modular, or unset, is refused, and the error names it.
// PREVENTS: a kernel shipping a transform as =m on an appliance with no
// modprobe, where the module is never loaded and the SA never installs.
func TestEnforceRefusesModularVPNSymbol(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	full := completeRuntimeConfig("CONFIG_VETH")
	profile := kernelProfileResolution{Name: "runtime", Manifests: []string{manifest}}
	for _, symbol := range runtimeVPNSymbols {
		for _, answer := range []string{symbol + "=m\n", "# " + symbol + " is not set\n"} {
			emitted := strings.ReplaceAll(full, symbol+"=y\n", answer)
			if emitted == full {
				t.Fatalf("%s=y is not in the complete config, so dropping it tests nothing", symbol)
			}
			if err := os.WriteFile(config, []byte(emitted), 0o644); err != nil {
				t.Fatal(err)
			}
			err := enforceKernelRequirements(profile, config, runtimeKernelRequirements)
			if err == nil || !strings.Contains(err.Error(), symbol) {
				t.Errorf("config with %q: error = %v, want one naming %s", strings.TrimSpace(answer), err, symbol)
			}
		}
	}
}

// VALIDATES: subscriber upload policing is built in even when the editable
// manifest omits its action. Modular, disabled and absent emitted values fail.
// PREVENTS: a kernel that accepts the subscriber configuration but cannot
// install the police action shaper.applyTC asks the traffic backend to apply.
func TestRuntimeFloorRequiresBuiltInPolicer(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := kernelProfileResolution{Name: "runtime", Manifests: []string{manifest}}
	// Supply the test's emitted value independently of whether the floor
	// contains it, so removing the floor entry makes the refusal cases fail.
	base := strings.ReplaceAll(completeRuntimeConfig("CONFIG_VETH"), "CONFIG_NET_ACT_POLICE=y\n", "")
	for _, test := range []struct {
		name    string
		emitted string
		pass    bool
	}{
		{name: "built-in", emitted: "CONFIG_NET_ACT_POLICE=y\n", pass: true},
		{name: "modular", emitted: "CONFIG_NET_ACT_POLICE=m\n"},
		{name: "disabled", emitted: "# CONFIG_NET_ACT_POLICE is not set\n"},
		{name: "absent"},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := filepath.Join(t.TempDir(), "config")
			if err := os.WriteFile(config, []byte(base+test.emitted), 0o644); err != nil {
				t.Fatal(err)
			}
			err := enforceKernelRequirements(profile, config, runtimeKernelRequirements)
			if test.pass {
				if err != nil {
					t.Fatalf("built-in police action refused: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "CONFIG_NET_ACT_POLICE") {
				t.Fatalf("emitted %q: error = %v, want CONFIG_NET_ACT_POLICE refusal", test.emitted, err)
			}
		})
	}
}

// TestRuntimeFloorRequiresBuiltInGenericAction checks the foreign-filter fixture
// prerequisite by enforcing each emitted state with a manifest that omits it.
// Only built-in gact is accepted, so no module loader or skip hides the proof.
func TestRuntimeFloorRequiresBuiltInGenericAction(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := kernelProfileResolution{Name: "runtime", Manifests: []string{manifest}}
	// Supply the test's emitted value independently of whether the floor
	// contains it, so removing the floor entry makes the refusal cases fail.
	base := strings.ReplaceAll(completeRuntimeConfig("CONFIG_VETH"), "CONFIG_NET_ACT_GACT=y\n", "")
	for _, test := range []struct {
		name    string
		emitted string
		pass    bool
	}{
		{name: "built-in", emitted: "CONFIG_NET_ACT_GACT=y\n", pass: true},
		{name: "modular", emitted: "CONFIG_NET_ACT_GACT=m\n"},
		{name: "disabled", emitted: "# CONFIG_NET_ACT_GACT is not set\n"},
		{name: "absent"},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := filepath.Join(t.TempDir(), "config")
			if err := os.WriteFile(config, []byte(base+test.emitted), 0o644); err != nil {
				t.Fatal(err)
			}
			err := enforceKernelRequirements(profile, config, runtimeKernelRequirements)
			if test.pass {
				if err != nil {
					t.Fatalf("built-in generic action refused: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "CONFIG_NET_ACT_GACT") {
				t.Fatalf("emitted %q: error = %v, want CONFIG_NET_ACT_GACT refusal", test.emitted, err)
			}
		})
	}
}

// VALIDATES: PWM fan support is built in even when the editable manifest omits
// it. Modular, disabled and absent emitted values fail.
// PREVENTS: gokrazy loading pwm-fan before services can disable module loading.
func TestRuntimeFloorRequiresBuiltInPWMFan(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := kernelProfileResolution{Name: "runtime", Manifests: []string{manifest}}
	// Supply the test's emitted value independently of whether the floor
	// contains it, so removing the floor entry makes the refusal cases fail.
	base := strings.ReplaceAll(completeRuntimeConfig("CONFIG_VETH"), "CONFIG_SENSORS_PWM_FAN=y\n", "")
	for _, test := range []struct {
		name    string
		emitted string
		pass    bool
	}{
		{name: "built-in", emitted: "CONFIG_SENSORS_PWM_FAN=y\n", pass: true},
		{name: "modular", emitted: "CONFIG_SENSORS_PWM_FAN=m\n"},
		{name: "disabled", emitted: "# CONFIG_SENSORS_PWM_FAN is not set\n"},
		{name: "absent"},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := filepath.Join(t.TempDir(), "config")
			if err := os.WriteFile(config, []byte(base+test.emitted), 0o644); err != nil {
				t.Fatal(err)
			}
			err := enforceKernelRequirements(profile, config, runtimeKernelRequirements)
			if test.pass {
				if err != nil {
					t.Fatalf("built-in PWM fan refused: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "CONFIG_SENSORS_PWM_FAN") {
				t.Fatalf("emitted %q: error = %v, want CONFIG_SENSORS_PWM_FAN refusal", test.emitted, err)
			}
		})
	}
}

// VALIDATES: R-6. The registered runtime profile requests each compiled floor
// symbol as built in. The emitted kernel config is checked after Kconfig resolves it.
// PREVENTS: A new floor requirement without a matching request in any fragment.
func TestRuntimeProfileRequestsFloorSymbols(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	profile, err := resolveKernelProfile(".", filepath.Join("deploy", "kernel", "runtime"), "runtime")
	if err != nil {
		t.Fatal(err)
	}
	requested := make(map[string]bool)
	for _, fragment := range profile.Fragments {
		enabled, _, err := readKernelConfig(fragment)
		if err != nil {
			t.Fatal(err)
		}
		for symbol := range enabled {
			requested[symbol] = true
		}
	}
	for _, symbol := range runtimeKernelRequirements {
		if !requested[symbol] {
			t.Errorf("runtime profile does not request %s=y", symbol)
		}
	}
}

func TestEnforceHardwareKMSFirmware(t *testing.T) {
	// VALIDATES: A-3 expects hardware-kms to preserve the CONFIG_EXTRA_FIRMWARE check alongside manifests.
	// PREVENTS: building an i915 KMS installer kernel without embedded display firmware.
	dir := t.TempDir()
	manifest := filepath.Join(dir, "hardware-kms.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_DRM_I915\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	base := strings.Join([]string{
		"CONFIG_IP_PNP_DHCP=y",
		"CONFIG_EXT4_FS=y",
		"CONFIG_BLK_DEV_INITRD=y",
		"CONFIG_DEVTMPFS_MOUNT=y",
		"CONFIG_QUOTA=y",
		"CONFIG_QFMT_V2=y",
		"CONFIG_DRM_I915=y",
	}, "\n") + "\n"
	if err := os.WriteFile(config, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}

	profile := kernelProfileResolution{Name: "hardware-kms", Manifests: []string{manifest}}
	err := enforceKernelRequirements(profile, config, universalKernelRequirements)
	if err == nil || !strings.Contains(err.Error(), "CONFIG_EXTRA_FIRMWARE") {
		t.Fatalf("firmware error = %v, want CONFIG_EXTRA_FIRMWARE", err)
	}
	if err := os.WriteFile(config, []byte(base+"CONFIG_EXTRA_FIRMWARE=\"i915/adlp_dmc.bin\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := enforceKernelRequirements(profile, config, universalKernelRequirements); err != nil {
		t.Fatalf("enforceKernelRequirements with firmware: %v", err)
	}
}

// VALIDATES: AC-3 of spec-appliance-perm-format. Both kernel floors,
// fragments, and require manifests hold CONFIG_QUOTA and CONFIG_QFMT_V2.
// PREVENTS: a runtime or installer kernel dropping quota support and failing
// to mount the persistent partition read-write.
func TestKernelFloorsRequireQuota(t *testing.T) {
	quotaSymbols := []string{"CONFIG_QUOTA", "CONFIG_QFMT_V2"}
	for _, symbol := range quotaSymbols {
		if !slices.Contains(universalKernelRequirements, symbol) {
			t.Errorf("universalKernelRequirements missing %s", symbol)
		}
		if !slices.Contains(runtimeKernelRequirements, symbol) {
			t.Errorf("runtimeKernelRequirements missing %s", symbol)
		}
	}
	for _, fragment := range []string{
		filepath.Join("..", "..", "deploy", "kernel", "installer", "kernel.config"),
		filepath.Join("..", "..", "deploy", "kernel", "runtime", "kernel.config"),
	} {
		enabled, _, err := readKernelConfig(fragment)
		if err != nil {
			t.Fatalf("readKernelConfig(%s): %v", fragment, err)
		}
		for _, symbol := range quotaSymbols {
			if !enabled[symbol] {
				t.Errorf("%s does not enable %s=y", fragment, symbol)
			}
		}
	}
	for _, manifest := range []string{
		filepath.Join("..", "..", "deploy", "kernel", "installer", "kernel.require"),
		filepath.Join("..", "..", "deploy", "kernel", "runtime", "kernel.require"),
	} {
		required, err := readKernelRequireManifest(manifest)
		if err != nil {
			t.Fatalf("readKernelRequireManifest(%s): %v", manifest, err)
		}
		for _, symbol := range quotaSymbols {
			if !slices.Contains(required, symbol) {
				t.Errorf("%s missing %s", manifest, symbol)
			}
		}
	}
}
