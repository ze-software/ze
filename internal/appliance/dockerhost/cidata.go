// Design: docs/architecture/appliance/docker-host.md -- the cidata Lima writes, read in Go
// Related: boot.go -- the boot sequence that consumes the parsed cidata

// Package dockerhost is the guest side of Ze's docker-host image: the program
// gokrazy starts as /user/ze-docker-host does cloud-init's part of the Lima
// guest contract (users, keys, hostname, mounts, resolv.conf), supervises the guest's
// services, answers `systemctl` for Lima's and Colima's scripts, and then runs
// Lima's own boot.sh under busybox (docs/architecture/appliance/docker-host.md).
package dockerhost

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// CidataMount is where the cidata volume is mounted. Lima's own scripts read
// /mnt/lima-cidata by absolute path (the requirement scripts' `sudo cat
// /mnt/lima-cidata/param.env`), so the path is fixed.
const CidataMount = "/mnt/lima-cidata"

// cidataFileMax bounds every cidata file read. Lima's largest, user-data,
// is a few kilobytes; a volume holding more is not a Lima cidata.
const cidataFileMax = 1 << 20

var (
	// userPattern is the user names useradd accepts by default, without a
	// colon, slash or newline that would split a passwd or sudoers line.
	userPattern = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	// hostnamePattern is an RFC 1123 host name, dots allowed.
	hostnamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,62}$`)
)

// Mount is one cloud-init `mounts` entry Lima writes for a virtiofs or 9p
// share: the device tag, the absolute mount point, the type and the options.
type Mount struct {
	Tag     string
	Point   string
	FSType  string
	Options string
}

// Cidata is the part of Lima's cidata the boot acts on, every field
// validated by ParseCidata. A Cidata is only built by ParseCidata.
type Cidata struct {
	InstanceID     string
	Hostname       string
	User           string
	UID            uint32
	Comment        string
	Home           string
	Shell          string
	VsockPort      uint32
	AuthorizedKeys []string
	Mounts         []Mount
	// Nameservers are the resolvers of user-data's resolv_conf, empty when
	// the user-data does not ask for resolv.conf to be managed.
	Nameservers []netip.Addr
}

// ParseCidata reads lima.env, meta-data and user-data from dir and validates
// every value that reaches passwd, sudoers, a path or the host name.
func ParseCidata(dir string) (*Cidata, error) {
	limaEnv, err := readEnvFile(filepath.Join(dir, "lima.env"))
	if err != nil {
		return nil, err
	}
	meta, err := readMetaData(filepath.Join(dir, "meta-data"))
	if err != nil {
		return nil, err
	}
	user, err := readUserData(filepath.Join(dir, "user-data"))
	if err != nil {
		return nil, err
	}

	c := &Cidata{
		InstanceID:     meta["instance-id"],
		Hostname:       meta["local-hostname"],
		User:           limaEnv["LIMA_CIDATA_USER"],
		Comment:        limaEnv["LIMA_CIDATA_COMMENT"],
		Home:           limaEnv["LIMA_CIDATA_HOME"],
		Shell:          limaEnv["LIMA_CIDATA_SHELL"],
		AuthorizedKeys: user.keys,
		Mounts:         user.mounts,
		Nameservers:    user.nameservers,
	}
	if c.UID, err = parseUID(limaEnv["LIMA_CIDATA_UID"]); err != nil {
		return nil, err
	}
	if c.VsockPort, err = parseVsockPort(limaEnv["LIMA_CIDATA_VSOCK_PORT"]); err != nil {
		return nil, err
	}
	if err := c.validate(limaEnv["LIMA_CIDATA_IID"]); err != nil {
		return nil, err
	}
	return c, nil
}

// validate checks the string fields; iid is lima.env's copy of the instance
// id, which boot.sh writes to /run/lima-boot-done and Lima compares with
// meta-data's.
func (c *Cidata) validate(iid string) error {
	if c.InstanceID == "" {
		return errors.New("cidata meta-data has no instance-id: the volume is not a Lima cidata")
	}
	if iid != c.InstanceID {
		return fmt.Errorf("cidata instance id differs: meta-data %q, lima.env %q", c.InstanceID, iid)
	}
	if !hostnamePattern.MatchString(c.Hostname) {
		return fmt.Errorf("cidata local-hostname %q is not a host name", c.Hostname)
	}
	if !userPattern.MatchString(c.User) {
		return fmt.Errorf("cidata user %q is not a user name (lower case, digits, '_' and '-')", c.User)
	}
	if reason, reserved := reservedAccounts[c.User]; reserved {
		return fmt.Errorf("cidata user %q is an account the image writes itself (%s): set a different user name in Lima's config", c.User, reason)
	}
	if c.UID == sshdUID {
		return fmt.Errorf("cidata LIMA_CIDATA_UID %d is sshd's privilege separation uid, which the image writes itself: Lima's user needs its own uid", c.UID)
	}
	for _, field := range []struct{ name, value string }{{"comment", c.Comment}, {"home", c.Home}, {"shell", c.Shell}} {
		if strings.ContainsAny(field.value, passwdBreakers) {
			return fmt.Errorf("cidata %s %q holds a ':' or a line break, which would split the passwd line or add one", field.name, field.value)
		}
	}
	if err := checkHome(c.Home); err != nil {
		return err
	}
	if !path.IsAbs(c.Shell) || path.Clean(c.Shell) != c.Shell {
		return fmt.Errorf("cidata shell %q is not an absolute clean path", c.Shell)
	}
	for _, key := range c.AuthorizedKeys {
		if strings.ContainsAny(key, "\n\r") {
			return errors.New("cidata ssh key holds a line break, which would add a second authorized key")
		}
	}
	for _, m := range c.Mounts {
		if !path.IsAbs(m.Point) || path.Clean(m.Point) != m.Point {
			return fmt.Errorf("cidata mount point %q is not an absolute clean path", m.Point)
		}
	}
	return nil
}

// passwdBreakers are the characters that end a passwd or group field (':')
// or a line ("\n", "\r"); no value written into those files may hold one.
const passwdBreakers = ":\n\r"

// reservedAccounts are the account and group names writeAccounts writes
// itself, with why each is taken. Lima's user carrying one would give it a
// duplicate passwd or group line. The docker gid as a uid is not refused:
// groupLines makes docker that user's primary group, as Colima's own
// guests do for a uid-1000 Linux user.
var reservedAccounts = map[string]string{
	"root":   "the superuser, uid 0",
	"sshd":   "sshd's privilege separation account, uid 22",
	"docker": "the docker group, gid 1000",
}

// checkHome accepts a home directory one level under /home only, the shape
// Lima writes (/home/<user>.linux).
func checkHome(home string) error {
	if path.Clean(home) != home {
		return fmt.Errorf("cidata home %q is not a clean path", home)
	}
	if path.Dir(home) != "/home" {
		return fmt.Errorf("cidata home %q is not a directory directly under /home", home)
	}
	return nil
}

// parseUID accepts 1 to 65534: 0 is root, and 65535 is the reserved
// "no user" value (the spec's boundary table).
func parseUID(text string) (uint32, error) {
	uid, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("cidata LIMA_CIDATA_UID %q is not a number: %w", text, err)
	}
	if uid == 0 {
		return 0, errors.New("cidata LIMA_CIDATA_UID is 0: Lima's user is never root")
	}
	if uid > 65534 {
		return 0, fmt.Errorf("cidata LIMA_CIDATA_UID %d is above 65534", uid)
	}
	return uint32(uid), nil
}

// parseVsockPort accepts any 32-bit port; 0 means Lima uses no vsock.
func parseVsockPort(text string) (uint32, error) {
	port, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("cidata LIMA_CIDATA_VSOCK_PORT %q is not a 32-bit number: %w", text, err)
	}
	return uint32(port), nil
}

// readBounded reads a cidata file, refusing one above cidataFileMax.
func readBounded(name string) ([]byte, error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, fmt.Errorf("read cidata: %w", err)
	}
	if info.Size() > cidataFileMax {
		return nil, fmt.Errorf("cidata %s is %d bytes, above the %d a Lima cidata file holds", name, info.Size(), cidataFileMax)
	}
	data, err := os.ReadFile(name) //nolint:gosec // the path is the cidata mount, fixed by the boot
	if err != nil {
		return nil, fmt.Errorf("read cidata: %w", err)
	}
	return data, nil
}

// readEnvFile parses KEY=VALUE lines the way boot.sh's `export "$line"` does:
// everything after the first '=' is the value, verbatim.
func readEnvFile(name string) (map[string]string, error) {
	data, err := readBounded(name)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), "=")
		if !ok {
			continue
		}
		values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return values, nil
}

// readMetaData parses meta-data's two `key: value` lines.
func readMetaData(name string) (map[string]string, error) {
	data, err := readBounded(name)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if err := yaml.Unmarshal(data, &values); err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	return values, nil
}

// userData is the part of Lima's #cloud-config the boot reads.
type userData struct {
	Mounts [][]string `yaml:"mounts"`
	Users  []struct {
		Name string   `yaml:"name"`
		Keys []string `yaml:"ssh-authorized-keys"`
	} `yaml:"users"`
	// ManageResolvConf and ResolvConf are cloud-init's resolv.conf module.
	// Lima writes both whenever it has DNS addresses for the guest: the
	// resolvers of its `dns` setting (Colima's `--dns`), else the gateway's
	// forwarder (Lima cidata.TEMPLATE.d/user-data).
	ManageResolvConf bool `yaml:"manage_resolv_conf"`
	ResolvConf       struct {
		Nameservers []string `yaml:"nameservers"`
	} `yaml:"resolv_conf"`
}

// userFields is what the boot takes from user-data.
type userFields struct {
	keys        []string
	mounts      []Mount
	nameservers []netip.Addr
}

// readUserData answers the first user's authorized keys, the mounts and the
// nameservers. Lima writes exactly one user, the one lima.env names.
func readUserData(name string) (userFields, error) {
	data, err := readBounded(name)
	if err != nil {
		return userFields{}, err
	}
	var doc userData
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return userFields{}, fmt.Errorf("parse %s: %w", name, err)
	}
	if len(doc.Users) != 1 {
		return userFields{}, fmt.Errorf("cidata user-data names %d users, and Lima writes exactly one", len(doc.Users))
	}
	mounts := make([]Mount, 0, len(doc.Mounts))
	for _, entry := range doc.Mounts {
		if len(entry) < 4 {
			return userFields{}, fmt.Errorf("cidata mount %q has fewer than the 4 fields tag, point, type, options", entry)
		}
		mounts = append(mounts, Mount{Tag: entry[0], Point: entry[1], FSType: entry[2], Options: entry[3]})
	}
	nameservers, err := parseNameservers(doc)
	if err != nil {
		return userFields{}, err
	}
	return userFields{keys: doc.Users[0].Keys, mounts: mounts, nameservers: nameservers}, nil
}

// parseNameservers answers resolv_conf's nameservers when manage_resolv_conf
// is set, and none otherwise: cloud-init applies resolv_conf only then. Each
// must be an IP address, since it becomes a `nameserver` line of
// /etc/resolv.conf, and a managed resolv.conf with none would leave the guest
// with no resolver at all.
func parseNameservers(doc userData) ([]netip.Addr, error) {
	// refuse-by-default: guards writeResolvConf -- no nameservers keeps the
	// lease's resolver, because cloud-init applies resolv_conf only when
	// manage_resolv_conf is set.
	if !doc.ManageResolvConf {
		return nil, nil
	}
	listed := doc.ResolvConf.Nameservers
	if len(listed) == 0 {
		return nil, errors.New("cidata user-data sets manage_resolv_conf but resolv_conf names no nameservers, which would leave the guest without DNS")
	}
	nameservers := make([]netip.Addr, 0, len(listed))
	for _, text := range listed {
		address, err := netip.ParseAddr(text)
		if err != nil {
			return nil, fmt.Errorf("cidata resolv_conf nameserver %q is not an IP address: %w", text, err)
		}
		nameservers = append(nameservers, address)
	}
	return nameservers, nil
}
