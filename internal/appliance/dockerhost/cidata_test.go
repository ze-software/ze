package dockerhost

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestCidataParsesLimaFiles verifies the cidata reader takes what the boot
// needs from the files Lima writes: lima.env, meta-data and user-data.
//
// VALIDATES: spec-ze-image-docker-host Phase 1, D-3 (cloud-init's
// part done in Go). Method: parse the fixture copied from a Lima 2.2.1 render.
// PREVENTS: a user, key or mount Lima sends being dropped before the boot
// writes passwd, authorized_keys or mounts.
func TestCidataParsesLimaFiles(t *testing.T) {
	c, err := ParseCidata(filepath.Join("testdata", "cidata"))
	if err != nil {
		t.Fatalf("ParseCidata: %v", err)
	}
	if c.InstanceID != "iid-1761040000" {
		t.Errorf("instance id = %q", c.InstanceID)
	}
	if c.Hostname != "lima-ze-probe" {
		t.Errorf("hostname = %q", c.Hostname)
	}
	if c.User != "thomas" || c.UID != 501 || c.Home != "/home/thomas.linux" || c.Shell != "/bin/bash" {
		t.Errorf("user = %q uid %d home %q shell %q", c.User, c.UID, c.Home, c.Shell)
	}
	if c.VsockPort != 2222 {
		t.Errorf("vsock port = %d", c.VsockPort)
	}
	wantKeys := []string{
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample1 thomas@mac",
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample2 lima",
	}
	if !slices.Equal(c.AuthorizedKeys, wantKeys) {
		t.Errorf("keys = %q", c.AuthorizedKeys)
	}
	wantMounts := []Mount{
		{Tag: "vz-rosetta", Point: "/mnt/lima-rosetta", FSType: "virtiofs", Options: "defaults"},
		{Tag: "mount0", Point: "/Users/thomas", FSType: "virtiofs", Options: "rw"},
	}
	if !slices.Equal(c.Mounts, wantMounts) {
		t.Errorf("mounts = %+v", c.Mounts)
	}
}

// TestCidataRefusesUnsafeValues verifies every value that reaches passwd,
// sudoers or a path is checked before use (spec Security Review: input
// validation), with the boundaries of the spec's numeric table.
//
// VALIDATES: LIMA_CIDATA_UID 1-65534 and not sshd's 22,
// LIMA_CIDATA_VSOCK_PORT 0-4294967295, user, hostname and home patterns, no
// reserved account name, no ':' or line break in comment, home or shell
// (review R1-2, R1-11). Method: one fixture per bad value.
// PREVENTS: a crafted cidata writing a root account or a path outside /home.
func TestCidataRefusesUnsafeValues(t *testing.T) {
	for _, tc := range []struct {
		name, file, from, to string
		ok                   bool
	}{
		{"uid 0 is root", "lima.env", "LIMA_CIDATA_UID=501", "LIMA_CIDATA_UID=0", false},
		{"uid last valid", "lima.env", "LIMA_CIDATA_UID=501", "LIMA_CIDATA_UID=65534", true},
		{"uid above", "lima.env", "LIMA_CIDATA_UID=501", "LIMA_CIDATA_UID=65535", false},
		{"vsock port last valid", "lima.env", "LIMA_CIDATA_VSOCK_PORT=2222", "LIMA_CIDATA_VSOCK_PORT=4294967295", true},
		{"vsock port above", "lima.env", "LIMA_CIDATA_VSOCK_PORT=2222", "LIMA_CIDATA_VSOCK_PORT=4294967296", false},
		{"vsock port none", "lima.env", "LIMA_CIDATA_VSOCK_PORT=2222", "LIMA_CIDATA_VSOCK_PORT=0", true},
		{"user with a colon", "lima.env", "LIMA_CIDATA_USER=thomas", "LIMA_CIDATA_USER=th:omas", false},
		{"user root", "lima.env", "LIMA_CIDATA_USER=thomas", "LIMA_CIDATA_USER=root", false},
		{"user sshd", "lima.env", "LIMA_CIDATA_USER=thomas", "LIMA_CIDATA_USER=sshd", false},
		{"user docker", "lima.env", "LIMA_CIDATA_USER=thomas", "LIMA_CIDATA_USER=docker", false},
		{"uid of sshd", "lima.env", "LIMA_CIDATA_UID=501", "LIMA_CIDATA_UID=22", false},
		{"uid of the docker gid", "lima.env", "LIMA_CIDATA_UID=501", "LIMA_CIDATA_UID=1000", true},
		{"comment with a carriage return", "lima.env", "LIMA_CIDATA_COMMENT=Thomas Mangin", "LIMA_CIDATA_COMMENT=Thomas\rMangin", false},
		{"home with a colon", "lima.env", "LIMA_CIDATA_HOME=/home/thomas.linux", "LIMA_CIDATA_HOME=/home/thomas:0:0", false},
		{"home with a carriage return", "lima.env", "LIMA_CIDATA_HOME=/home/thomas.linux", "LIMA_CIDATA_HOME=/home/thomas\rroot", false},
		{"shell with a colon", "lima.env", "LIMA_CIDATA_SHELL=/bin/bash", "LIMA_CIDATA_SHELL=/bin/ba:sh", false},
		{"shell with a carriage return", "lima.env", "LIMA_CIDATA_SHELL=/bin/bash", "LIMA_CIDATA_SHELL=/bin/bash\rroot::0:0::/:/bin/sh", false},
		{"home escapes", "lima.env", "LIMA_CIDATA_HOME=/home/thomas.linux", "LIMA_CIDATA_HOME=/home/../etc", false},
		{"home outside /home", "lima.env", "LIMA_CIDATA_HOME=/home/thomas.linux", "LIMA_CIDATA_HOME=/etc", false},
		{"hostname with a slash", "meta-data", "local-hostname: lima-ze-probe", "local-hostname: a/b", false},
		{"key with a newline escape", "user-data", `thomas@mac"`, `thomas@mac\nssh-rsa AAAA evil"`, false},
		{"relative mount point", "user-data", "[mount0, /Users/thomas,", "[mount0, Users/thomas,", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyCidata(t)
			path := filepath.Join(dir, tc.file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), tc.from) {
				t.Fatalf("fixture %s has no %q", tc.file, tc.from)
			}
			if err := os.WriteFile(path, []byte(strings.Replace(string(data), tc.from, tc.to, 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = ParseCidata(dir)
			if tc.ok && err != nil {
				t.Errorf("refused a valid value: %v", err)
			}
			if !tc.ok && err == nil {
				t.Errorf("accepted %q", tc.to)
			}
		})
	}
}

// copyCidata copies the cidata fixture into a temp dir the test can edit.
func copyCidata(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"lima.env", "param.env", "meta-data", "user-data"} {
		data, err := os.ReadFile(filepath.Join("testdata", "cidata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// managedResolvConf is the resolv_conf block Lima's user-data template writes
// when the instance names DNS resolvers (`colima start --dns`).
const managedResolvConf = `manage_resolv_conf: true
resolv_conf:
  nameservers:
  - 1.1.1.1
  - 8.8.8.8
`

// TestCidataReadsManagedNameservers verifies the reader takes resolv_conf's
// nameservers when manage_resolv_conf is set, and none when it is not.
//
// VALIDATES: the resolvers `colima start --dns` hands Lima reach the boot as
// addresses, in order; a user-data without manage_resolv_conf yields none.
// Method: the fixture with Lima's resolv_conf block appended, and with the
// same block under manage_resolv_conf: false.
// PREVENTS: the guest staying on Colima's gateway forwarder, which times out
// AAAA queries, while the profile was started with public resolvers.
func TestCidataReadsManagedNameservers(t *testing.T) {
	want := []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}
	c, err := ParseCidata(cidataWithUserData(t, managedResolvConf))
	if err != nil {
		t.Fatalf("ParseCidata: %v", err)
	}
	if !slices.Equal(c.Nameservers, want) {
		t.Errorf("nameservers = %v, want %v", c.Nameservers, want)
	}

	unmanaged := strings.Replace(managedResolvConf, "manage_resolv_conf: true", "manage_resolv_conf: false", 1)
	c, err = ParseCidata(cidataWithUserData(t, unmanaged))
	if err != nil {
		t.Fatalf("ParseCidata unmanaged: %v", err)
	}
	if len(c.Nameservers) != 0 {
		t.Errorf("unmanaged resolv_conf answered nameservers %v, want none", c.Nameservers)
	}
}

// TestCidataRefusesBadNameservers verifies a managed resolv_conf is refused
// when a nameserver is not an IP address or when it names none.
//
// VALIDATES: each nameserver parses as an address (IPv6 included) before it
// becomes a resolv.conf line; manage_resolv_conf with an empty list refuses.
// PREVENTS: a host name or an injected line in /etc/resolv.conf, and a guest
// booted with no resolver at all.
func TestCidataRefusesBadNameservers(t *testing.T) {
	for _, tc := range []struct {
		name, block string
		ok          bool
	}{
		{"ipv6", strings.Replace(managedResolvConf, "8.8.8.8", "2606:4700:4700::1111", 1), true},
		{"host name", strings.Replace(managedResolvConf, "8.8.8.8", "dns.google", 1), false},
		{"two words", strings.Replace(managedResolvConf, "8.8.8.8", `"8.8.8.8 search evil"`, 1), false},
		{"none named", "manage_resolv_conf: true\nresolv_conf:\n  nameservers: []\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCidata(cidataWithUserData(t, tc.block))
			if tc.ok && err != nil {
				t.Errorf("refused a valid resolv_conf: %v", err)
			}
			if !tc.ok && err == nil {
				t.Errorf("accepted resolv_conf %q", tc.block)
			}
		})
	}
}

// cidataWithUserData copies the cidata fixture and appends extra to its
// user-data, answering the copy's directory.
func cidataWithUserData(t *testing.T, extra string) string {
	t.Helper()
	dir := copyCidata(t)
	path := filepath.Join(dir, "user-data")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, extra...), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}
