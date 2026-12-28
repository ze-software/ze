package testdeployment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
)

func TestVPPBundleColdCacheRefusesWithBuildCommand(t *testing.T) {
	r := &vppBundleRunner{
		Tree:     t.TempDir(),
		hostArch: func() string { return "amd64" },
		cachedFn: func(string, string, string) (appliance.VPPBundleEntry, error) {
			return appliance.VPPBundleEntry{}, errors.New("cold cache")
		},
	}
	orig := leactionReport
	var reported error
	leactionReport = func(err error) { reported = err }
	t.Cleanup(func() { leactionReport = orig })

	_, code := runVPPBundle(context.Background(), r)
	if code == 0 {
		t.Fatal("expected non-zero exit when bundle cache is cold")
	}
	if reported == nil {
		t.Fatal("expected reported cold-cache error")
	}
	oe, ok := errors.AsType[*opererr.Error](reported)
	if !ok {
		t.Fatalf("expected *opererr.Error, got %T: %v", reported, reported)
	}
	if !strings.Contains(oe.Fix(), "./le build vpp bundle") {
		t.Fatalf("expected fix command ./le build vpp bundle, got %q", oe.Fix())
	}
}

func TestVPPBundleStartupConfAndCommand(t *testing.T) {
	manifest := &programbundle.Manifest{
		Entry:       "bin/vpp",
		Loader:      "lib/ld-linux-x86-64.so.2",
		LoaderArgv0: "--argv0",
		LibDir:      "lib",
		PluginDir:   "lib/vpp_plugins",
		Files: []programbundle.ManifestFile{
			{Path: "lib/vpp_plugins/dpdk_plugin.so", Type: programbundle.EntryTypeFile, Mode: 0o644, Size: 10},
			{Path: "lib/vpp_plugins/acl_plugin.so", Type: programbundle.EntryTypeFile, Mode: 0o644, Size: 10},
			{Path: "lib/vpp_plugins/linux_cp_plugin.so", Type: programbundle.EntryTypeFile, Mode: 0o644, Size: 10},
			{Path: "lib/vpp_plugins/pppoe_plugin.so", Type: programbundle.EntryTypeFile, Mode: 0o644, Size: 10},
		},
	}

	plugins, err := vppBundleNonDPDKPlugins(manifest)
	if err != nil {
		t.Fatalf("vppBundleNonDPDKPlugins: %v", err)
	}
	if len(plugins) != 3 {
		t.Fatalf("expected 3 non-DPDK plugins, got %v", plugins)
	}
	for _, p := range plugins {
		if p == vppBundleDPDKPlugin {
			t.Fatalf("dpdk_plugin.so should be excluded from non-DPDK startup.conf, got %v", plugins)
		}
	}

	conf := vppBundleStartupConf(manifest.PluginDir, plugins)
	for _, want := range []string{
		"cli-listen /run/ze-vpp/cli.sock",
		"log /var/log/ze-vpp/vpp.log",
		"prefix ze-vpp",
		"page-size 4K",
		"path " + vppBundleMount + "/lib/vpp_plugins",
		"plugin acl_plugin.so { enable }",
		"plugin pppoe_plugin.so { enable }",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("startup.conf missing %q:\n%s", want, conf)
		}
	}
	if strings.Contains(conf, vppBundleDPDKPlugin) {
		t.Fatalf("startup.conf unexpectedly enables dpdk_plugin.so:\n%s", conf)
	}

	argv := vppBundleCommand(manifest)
	wantArgv := []string{
		vppBundleMount + "/lib/ld-linux-x86-64.so.2",
		"--library-path", vppBundleMount + "/lib",
		"--argv0", "vpp",
		vppBundleMount + "/bin/vpp",
		"-c", vppBundleConfPath,
	}
	if strings.Join(argv, " ") != strings.Join(wantArgv, " ") {
		t.Fatalf("got argv %v, want %v", argv, wantArgv)
	}
}

func TestVPPBundleActionRegistered(t *testing.T) {
	for _, action := range Actions().Actions {
		if action.Verb == vppBundleVerb {
			return
		}
	}
	t.Fatalf("action %q not registered in test deployment Actions()", vppBundleVerb)
}

func TestVPPBundleShortUnixSocketDialOverLongPath(t *testing.T) {
	shortIn := "/run/ze-vpp/cli.sock"
	gotShort, cleanupShort, err := prepareUnixDialPath(shortIn)
	if err != nil {
		t.Fatalf("prepareUnixDialPath(short): %v", err)
	}
	defer cleanupShort()
	if gotShort != shortIn {
		t.Fatalf("short path modified: got %q, want %q", gotShort, shortIn)
	}

	shortDir := t.TempDir()
	longSock := filepath.Join(shortDir, strings.Repeat("nested-segment/", 8), "r.sock")
	if len(longSock) <= unixSocketMaxLen {
		t.Fatalf("expected socket path > %d bytes, got %d: %s", unixSocketMaxLen, len(longSock), longSock)
	}

	dialPath, cleanupLong, err := prepareUnixDialPath(longSock)
	if err != nil {
		t.Fatalf("prepareUnixDialPath(long): %v", err)
	}
	if len(dialPath) > unixSocketMaxLen {
		cleanupLong()
		t.Fatalf("short dial path %q still exceeds %d bytes", dialPath, unixSocketMaxLen)
	}
	target, err := os.Readlink(dialPath)
	if err != nil {
		cleanupLong()
		t.Fatalf("Readlink %s: %v", dialPath, err)
	}
	if target != longSock {
		cleanupLong()
		t.Fatalf("symlink target %q, want %q", target, longSock)
	}
	cleanupLong()
	if _, err := os.Lstat(dialPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected cleanup to remove %s, got err=%v", dialPath, err)
	}
}
