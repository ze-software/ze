//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: probe_module_linux.go -- ProbeModules

package kernelcap

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

const (
	testZeReleaseLine     = "7.3-ze\n"
	testProcOSReleasePath = "/proc/sys/kernel/osrelease"
)

func writeGzipFile(t *testing.T, path, content string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write([]byte(content)); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func withProcRoot(t *testing.T, procRoot string) {
	t.Helper()
	require.NoError(t, env.Set(procRootEnv, procRoot))
	t.Cleanup(func() { _ = env.Set(procRootEnv, "") })
}

// VALIDATES: the running Ze kernel decides built-in support even if another
// build with the same release installed its modules.builtin on disk.
// PREVENTS: accepting an unsupported feature or refusing one already built in.
func TestRunningZeConfigOverridesInstalledIndex(t *testing.T) {
	origRead, origProbe, origStat, origOpen := readFile, moduleProbeReadFile, moduleProbeStat, moduleProbeOpenFile
	t.Cleanup(func() {
		readFile, moduleProbeReadFile, moduleProbeStat, moduleProbeOpenFile = origRead, origProbe, origStat, origOpen
	})
	dir := t.TempDir()
	index := filepath.Join(dir, modulesBuiltinFile)
	configPath := filepath.Join(dir, "config.gz")
	require.NoError(t, os.WriteFile(index, []byte("kernel/net/netfilter/nft_socket.ko\n"), 0o600))
	writeGzipFile(t, configPath, "# CONFIG_NFT_SOCKET is not set\nCONFIG_NFT_TPROXY=y\n")
	readFile = func(string) ([]byte, error) { return []byte{}, nil }
	moduleProbeReadFile = func(path string) ([]byte, error) {
		if path == testProcOSReleasePath {
			return []byte(testZeReleaseLine), nil
		}
		return os.ReadFile(index)
	}
	moduleProbeStat = func(string) (os.FileInfo, error) { return os.Stat(index) }
	moduleProbeOpenFile = func(string) (*os.File, error) { return os.Open(configPath) }
	require.Equal(t, StateAbsent, ProbeModules(ModuleProbeSpec{Module: "nft_socket", Config: "CONFIG_NFT_SOCKET"}).State)
	require.Equal(t, StatePresent, ProbeModules(ModuleProbeSpec{Module: "nft_tproxy", Config: "CONFIG_NFT_TPROXY"}).State)
}

// VALIDATES: ProbeModules reports StatePresent when every module is loaded in
// /proc/modules (comparing '-' and '_' as equal), when built in via
// modules.builtin or /proc/config.gz (Ze's kernel in containers/appliances
// without /lib/modules), StateAbsent on vendor kernels when a module is neither
// loaded nor built in, and StateUnknown when procfs is unreadable.
// PREVENTS: built-in features on Ze's kernel reading as absent, or absent
// vendor modules reading as present or unknown.
func TestProbeModules(t *testing.T) {
	specs := []ModuleProbeSpec{
		{Module: "act_police", Config: "CONFIG_NET_ACT_POLICE"},
		{Module: "sch_ingress", Config: "CONFIG_NET_SCH_INGRESS"},
		{Module: "cls_matchall", Config: "CONFIG_NET_CLS_MATCHALL"},
	}

	t.Run("loaded in proc modules with dash normalization", func(t *testing.T) {
		procRoot := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(procRoot, "modules"), []byte(
			"act-police 16384 0 - Live 0x0\n"+
				"sch_ingress 16384 0 - Live 0x0\n"+
				"cls_matchall 16384 0 - Live 0x0\n",
		), 0o600))
		withProcRoot(t, procRoot)

		got := ProbeModules(specs...)
		if got.State != StatePresent {
			t.Fatalf("ProbeModules = %s (%v), want present", got.State, got.Reason)
		}
	})

	t.Run("built in via config.gz on Ze kernel without modules.builtin", func(t *testing.T) {
		procRoot := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(procRoot, "sys", "kernel"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(procRoot, "sys", "kernel", "osrelease"), []byte(testZeReleaseLine), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(procRoot, "modules"), []byte(""), 0o600))
		writeGzipFile(t, filepath.Join(procRoot, "config.gz"),
			"CONFIG_NET_ACT_POLICE=y\nCONFIG_NET_SCH_INGRESS=y\nCONFIG_NET_CLS_MATCHALL=y\n")
		withProcRoot(t, procRoot)

		got := ProbeModules(specs...)
		if got.State != StatePresent {
			t.Fatalf("ProbeModules = %s (%v), want present", got.State, got.Reason)
		}
	})

	t.Run("modular in config.gz and not loaded reads absent", func(t *testing.T) {
		procRoot := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(procRoot, "sys", "kernel"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(procRoot, "sys", "kernel", "osrelease"), []byte("6.12.48+deb13-amd64\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(procRoot, "modules"), []byte("sch_ingress 16384 0 - Live 0x0\n"), 0o600))
		writeGzipFile(t, filepath.Join(procRoot, "config.gz"),
			"CONFIG_NET_ACT_POLICE=m\nCONFIG_NET_SCH_INGRESS=m\nCONFIG_NET_CLS_MATCHALL=y\n")
		withProcRoot(t, procRoot)

		got := ProbeModules(specs...)
		if got.State != StateAbsent {
			t.Fatalf("ProbeModules = %s (%v), want absent", got.State, got.Reason)
		}
	})

	t.Run("vendor fixture without config.gz and empty proc modules reads absent", func(t *testing.T) {
		procRoot := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(procRoot, "sys", "kernel"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(procRoot, "sys", "kernel", "osrelease"), []byte("6.12.48+deb13-amd64\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(procRoot, "modules"), []byte(""), 0o600))
		withProcRoot(t, procRoot)

		got := ProbeModules(specs...)
		if got.State != StateAbsent {
			t.Fatalf("ProbeModules = %s (%v), want absent", got.State, got.Reason)
		}
	})

	t.Run("unreadable procfs reads unknown", func(t *testing.T) {
		procRoot := filepath.Join(t.TempDir(), "missing-proc")
		withProcRoot(t, procRoot)

		got := ProbeModules(specs...)
		if got.State != StateUnknown {
			t.Fatalf("ProbeModules = %s (%v), want unknown", got.State, got.Reason)
		}
	})
}

// VALIDATES: moduleProbeReadBuiltin parses kernel/net/.../*.ko lines and
// normalizes hyphens to underscores.
// PREVENTS: built-in modules whose names carry hyphens failing to match.
func TestModuleProbeReadBuiltin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "modules.builtin")
	require.NoError(t, os.WriteFile(path, []byte(
		"# comment\n\nkernel/net/sched/act_police.ko\nkernel/net/netfilter/nf-conntrack-netbios-ns.ko\n",
	), 0o600))

	got, err := moduleProbeReadBuiltin(path)
	require.NoError(t, err)
	require.True(t, got["act_police"])
	require.True(t, got["nf_conntrack_netbios_ns"])
	require.False(t, got["sch_htb"])
}

// VALIDATES: setting ze.test.doctor.modules-file alone isolates ProbeModules
// from host /lib/modules/<release>/modules.builtin and host /proc/config.gz so
// a built-in host kernel (CONFIG_NF_TABLES=y) cannot mask StateAbsent, while on
// a real host with no override /proc/config.gz still proves StatePresent.
// PREVENTS: doctor and unit tests using modules.empty leaking the host -ze
// kernel's /proc/config.gz and falsely reporting StatePresent.
func TestProbeModulesFixtureIsolation(t *testing.T) {
	spec := ModuleProbeSpec{Module: "nf_tables", Config: "CONFIG_NF_TABLES"}

	hostDir := t.TempDir()
	fakeConfigGz := filepath.Join(hostDir, "config.gz")
	writeGzipFile(t, fakeConfigGz, "CONFIG_NF_TABLES=y\n")
	fakeBuiltin := filepath.Join(hostDir, "modules.builtin")
	require.NoError(t, os.WriteFile(fakeBuiltin, []byte("kernel/net/netfilter/nf_tables.ko\n"), 0o600))

	t.Run("modules-file override alone skips host modules.builtin and config.gz", func(t *testing.T) {
		emptyModules := filepath.Join(t.TempDir(), "modules.empty")
		require.NoError(t, os.WriteFile(emptyModules, []byte(""), 0o600))

		require.NoError(t, env.Set(procRootEnv, ""))
		require.NoError(t, env.Set(modulesFileEnv, emptyModules))
		t.Cleanup(func() {
			_ = env.Set(modulesFileEnv, "")
			_ = env.Set(procRootEnv, "")
		})

		origOpen := moduleProbeOpenFile
		origRead := moduleProbeReadFile
		origStat := moduleProbeStat
		t.Cleanup(func() {
			moduleProbeOpenFile = origOpen
			moduleProbeReadFile = origRead
			moduleProbeStat = origStat
		})

		openedConfigGz := false
		readHostBuiltin := false
		moduleProbeOpenFile = func(name string) (*os.File, error) {
			if name == procConfigGzPath {
				openedConfigGz = true
				return os.Open(fakeConfigGz)
			}
			return origOpen(name)
		}
		moduleProbeReadFile = func(name string) ([]byte, error) {
			if name == testProcOSReleasePath {
				return []byte(testZeReleaseLine), nil
			}
			if filepath.Base(name) == modulesBuiltinFile {
				readHostBuiltin = true
				return os.ReadFile(fakeBuiltin)
			}
			return origRead(name)
		}
		moduleProbeStat = func(name string) (os.FileInfo, error) {
			if filepath.Base(name) == modulesBuiltinFile {
				return os.Stat(fakeBuiltin)
			}
			return origStat(name)
		}

		got := ProbeModules(spec)
		require.Equal(t, StateAbsent, got.State, "expected StateAbsent with empty modules-file override, got %s (%v)", got.State, got.Reason)
		require.False(t, openedConfigGz, "ProbeModules must not read host /proc/config.gz when modules-file is overridden alone")
		require.False(t, readHostBuiltin, "ProbeModules must not read host modules.builtin when modules-file is overridden alone")
	})

	t.Run("real host without overrides reads proc config.gz and reports present", func(t *testing.T) {
		require.NoError(t, env.Set(procRootEnv, ""))
		require.NoError(t, env.Set(modulesFileEnv, ""))
		t.Cleanup(func() {
			_ = env.Set(modulesFileEnv, "")
			_ = env.Set(procRootEnv, "")
		})

		origReadFile := readFile
		origOpen := moduleProbeOpenFile
		origRead := moduleProbeReadFile
		origStat := moduleProbeStat
		t.Cleanup(func() {
			readFile = origReadFile
			moduleProbeOpenFile = origOpen
			moduleProbeReadFile = origRead
			moduleProbeStat = origStat
		})

		readFile = func(name string) ([]byte, error) {
			if name == procModulesPath {
				return []byte(""), nil
			}
			return origReadFile(name)
		}
		moduleProbeReadFile = func(name string) ([]byte, error) {
			if name == testProcOSReleasePath {
				return []byte(testZeReleaseLine), nil
			}
			return nil, os.ErrNotExist
		}
		moduleProbeStat = func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		}
		openedConfigGz := false
		moduleProbeOpenFile = func(name string) (*os.File, error) {
			if name == procConfigGzPath {
				openedConfigGz = true
				return os.Open(fakeConfigGz)
			}
			return nil, os.ErrNotExist
		}

		got := ProbeModules(spec)
		require.Equal(t, StatePresent, got.State, "expected StatePresent from host /proc/config.gz, got %s (%v)", got.State, got.Reason)
		require.True(t, openedConfigGz, "ProbeModules must consult /proc/config.gz on a real host without overrides")
	})
}
