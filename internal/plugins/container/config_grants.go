// Design: docs/architecture/container/runtime.md -- Phase 6 config leaves, grants, mounts and verify rules
// Related: config.go -- parseInstance, which delegates Phase 6 leaf parsing here
// Related: describe_linux.go -- consumes the parsed fields when building the runtime description

package container

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The words of the Phase 6 config leaves and lists, matching
// yang/ze-container-conf.yang and spec-container-4-operator-surface.md table S-1.
const (
	leafEntrypoint     = "entrypoint"
	leafArgument       = "argument"
	listEnvironment    = "environment"
	leafEnvValue       = "value"
	leafEnvSecret      = "secret"
	leafHostname       = "hostname"
	leafCapability     = "capability"
	leafCapabilityDrop = "capability-drop"
	leafHostNamespace  = "host-namespace"
	leafUser           = "user"
	leafGroup          = "group"
	listSysctl         = "sysctl"
	leafSysctlValue    = "value"
	listDevice         = "device"
	leafHostPath       = "host-path"
	leafContainerPath  = "container-path"
	listTmpfs          = "tmpfs"
	leafDestination    = "destination"
	leafSize           = "size"
	listVolume         = "volume"
	leafReadOnly       = "read-only"
)

// Bounds and defaults of the Phase 6 config leaves.
const (
	userGroupMax         uint32 = 65535
	tmpfsSizeMiBMin      uint32 = 1
	tmpfsSizeMiBMax      uint32 = 1048576
	volumeSizeMiBMin     uint32 = 1
	volumeSizeMiBMax     uint32 = 1048576
	volumeSizeMiBDefault uint32 = 64
	hostnameLengthMax           = 253
	sysctlLengthMax             = 255
	pathLengthMax               = 4096
	envNameLengthMax            = 255
	envValueLengthMax           = 4096
	wordCapAll                  = "all"
	devPathPrefix               = "/dev/"
)

// envVar is one configured environment variable. The secret flag records that
// the value came from the secret leaf; value MUST never be logged or included
// in an operator error message.
type envVar struct {
	name   string
	value  string
	secret bool
}

// sysctlEntry is one per-namespace kernel setting written inside the container.
type sysctlEntry struct {
	name  string
	value string
}

// deviceConfig is one operator-granted host device node.
type deviceConfig struct {
	name          string
	hostPath      string
	containerPath string
}

// tmpfsConfig is one memory-backed mount inside the container.
type tmpfsConfig struct {
	name        string
	destination string
	sizeMiB     uint32
}

// volumeConfig is one store-managed persistent volume requested by the container.
type volumeConfig struct {
	name        string
	destination string
	sizeMiB     uint32
	readOnly    bool
}

// hostNamespaceSet records which host namespaces the container shares instead
// of creating private namespaces.
type hostNamespaceSet struct {
	network bool
	pid     bool
	cgroup  bool
}

// instanceGrants holds the Phase 6 execution, grant, sysctl, device, tmpfs
// and volume fields parsed from one container instance entry.
type instanceGrants struct {
	entrypoint        []string
	arguments         []string
	environment       []envVar
	hostname          string
	capabilities      []string
	capabilityDrops   []string
	capabilityDropAll bool
	hostNamespaces    hostNamespaceSet
	user              *uint32
	group             *uint32
	sysctls           []sysctlEntry
	devices           []deviceConfig
	tmpfs             []tmpfsConfig
	volumes           []volumeConfig
}

const (
	capChown          = "CAP_CHOWN"
	capMknod          = "CAP_MKNOD"
	capNetBindService = "CAP_NET_BIND_SERVICE"
	capNetRaw         = "CAP_NET_RAW"
	capSetpcap        = "CAP_SETPCAP"
	fsCgroup          = "cgroup"
	devPermsAll       = "rwm"
)

// capabilityAddNames maps each YANG capability enum word to its Linux
// capability constant name. The model decides which words an operator can type
// and this table decides which kernel capability each grants, so
// `./le arch enumeration check` compares its keys with the leaf both ways.
// enumeration: yang ze-container-conf/container/instance/capability
var capabilityAddNames = map[string]string{
	"chown":            capChown,
	"mknod":            capMknod,
	"net-admin":        "CAP_NET_ADMIN",
	"net-bind-service": capNetBindService,
	"net-raw":          capNetRaw,
	"setpcap":          capSetpcap,
	"sys-admin":        "CAP_SYS_ADMIN",
	"sys-nice":         "CAP_SYS_NICE",
	"sys-rawio":        "CAP_SYS_RAWIO",
	"sys-time":         "CAP_SYS_TIME",
}

// defaultCapabilities are the fourteen capabilities a container holds by
// default (the owner's ruling), including CAP_MKNOD now that the cgroup v2
// eBPF device allowlist (devices_linux.go) enforces default-deny.
var defaultCapabilities = []string{
	"CAP_AUDIT_WRITE",
	capChown,
	"CAP_DAC_OVERRIDE",
	"CAP_FOWNER",
	"CAP_FSETID",
	"CAP_KILL",
	capMknod,
	capNetBindService,
	capNetRaw,
	"CAP_SETFCAP",
	"CAP_SETGID",
	capSetpcap,
	"CAP_SETUID",
	"CAP_SYS_CHROOT",
}

// effectiveCapabilities computes the sorted capability set for instance:
// start from the fourteen defaults, clear all if capability-drop includes all
// (else remove each dropped capability), then add each configured capability.
func effectiveCapabilities(instance *instanceConfig) []string {
	set := make(map[string]struct{}, len(defaultCapabilities)+len(instance.capabilities))
	if !instance.capabilityDropAll {
		for _, c := range defaultCapabilities {
			set[c] = struct{}{}
		}
		for _, drop := range instance.capabilityDrops {
			delete(set, drop)
		}
	}
	for _, add := range instance.capabilities {
		set[add] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	slices.Sort(out)
	return out
}

// capabilityDropNames maps each YANG capability-drop enum word (excluding
// "all") to its Linux capability constant name.
var capabilityDropNames = map[string]string{
	"audit-write":      "CAP_AUDIT_WRITE",
	"chown":            capChown,
	"dac-override":     "CAP_DAC_OVERRIDE",
	"fowner":           "CAP_FOWNER",
	"fsetid":           "CAP_FSETID",
	"kill":             "CAP_KILL",
	"mknod":            capMknod,
	"net-bind-service": capNetBindService,
	"net-raw":          capNetRaw,
	"setfcap":          "CAP_SETFCAP",
	"setgid":           "CAP_SETGID",
	"setpcap":          capSetpcap,
	"setuid":           "CAP_SETUID",
	"sys-chroot":       "CAP_SYS_CHROOT",
}

// parseInstanceGrants parses and validates all Phase 6 leaves and lists of one
// instance entry, including rules V-2, V-7 and V-10.
func parseInstanceGrants(entry configvalue.ListEntry) (instanceGrants, error) {
	name := entry.Key
	var g instanceGrants
	var err error

	if g.entrypoint, err = parseOrderedStringList(entry, leafEntrypoint, 1); err != nil {
		return instanceGrants{}, err
	}
	if g.arguments, err = parseOrderedStringList(entry, leafArgument, 0); err != nil {
		return instanceGrants{}, err
	}
	if g.environment, err = parseEnvironment(name, entry.Fields[listEnvironment]); err != nil {
		return instanceGrants{}, err
	}
	if g.hostname, err = parseHostname(entry); err != nil {
		return instanceGrants{}, err
	}
	if g.capabilities, g.capabilityDrops, g.capabilityDropAll, err = parseCapabilities(entry); err != nil {
		return instanceGrants{}, err
	}
	if g.hostNamespaces, err = parseHostNamespaces(entry); err != nil {
		return instanceGrants{}, err
	}
	if user, present, parseErr := parseOptionalID(entry, leafUser); parseErr != nil {
		return instanceGrants{}, parseErr
	} else if present {
		g.user = &user
	}
	if group, present, parseErr := parseOptionalID(entry, leafGroup); parseErr != nil {
		return instanceGrants{}, parseErr
	} else if present {
		g.group = &group
	}
	if g.sysctls, err = parseSysctls(name, entry.Fields[listSysctl]); err != nil {
		return instanceGrants{}, err
	}
	if g.devices, err = parseDevices(name, entry.Fields[listDevice]); err != nil {
		return instanceGrants{}, err
	}
	if g.tmpfs, err = parseTmpfs(name, entry.Fields[listTmpfs]); err != nil {
		return instanceGrants{}, err
	}
	if g.volumes, err = parseVolumes(name, entry.Fields[listVolume]); err != nil {
		return instanceGrants{}, err
	}
	if err := checkUniqueContainerPaths(name, g.volumes, g.tmpfs, g.devices); err != nil {
		return instanceGrants{}, err
	}
	return g, nil
}

// parseOrderedStringList reads an ordered leaf-list of strings (entrypoint or
// argument) while keeping order and duplicates.
func parseOrderedStringList(entry configvalue.ListEntry, leaf string, minLen int) ([]string, error) {
	raw, present := entry.Fields[leaf]
	// refuse-by-default: guards parseInstanceGrants -- absent optional ordered leaf-list leaves the image field unchanged
	if !present {
		return nil, nil
	}
	items := configvalue.LeafList(raw)
	if items == nil {
		return nil, opererr.New(
			"container "+entry.Key+": "+leaf+" is not a list of strings",
			"each entry replaces a word of the container command line, so ze refuses a value it cannot read",
			setInstanceStatement(entry.Key, leaf, "WORD"),
		)
	}
	for _, item := range items {
		if len(item) < minLen {
			return nil, opererr.New(
				"container "+entry.Key+": "+leaf+" contains an empty word",
				"an entrypoint executable word must be at least 1 byte long",
				setInstanceStatement(entry.Key, leaf, "WORD"),
			)
		}
		if len(item) > pathLengthMax {
			return nil, opererr.New(
				"container "+entry.Key+": "+leaf+" word exceeds 4096 bytes",
				"each command word is bounded at 4096 bytes",
				setInstanceStatement(entry.Key, leaf, "WORD"),
			)
		}
	}
	return items, nil
}

// parseEnvironment reads the environment list without ever placing a secret or
// value in an error message.
func parseEnvironment(instance string, raw any) ([]envVar, error) {
	entries := configvalue.ListEntries(raw)
	if len(entries) == 0 {
		return nil, nil
	}
	out := make([]envVar, 0, len(entries))
	for _, entry := range entries {
		if err := checkEnvName(instance, entry.Key); err != nil {
			return nil, err
		}
		rawVal, hasVal := entry.Fields[leafEnvValue]
		rawSec, hasSec := entry.Fields[leafEnvSecret]
		if hasVal && hasSec {
			return nil, opererr.New(
				"container "+instance+": environment "+entry.Key+" sets both value and secret",
				"an environment variable takes either a plain value or a masked secret, never both",
				"delete container instance "+instance+" environment "+entry.Key+" value",
			)
		}
		if !hasVal && !hasSec {
			return nil, opererr.New(
				"container "+instance+": environment "+entry.Key+" sets neither value nor secret",
				"every environment entry must declare a value or a secret",
				"set container instance "+instance+" environment "+entry.Key+" value VALUE",
			)
		}
		if hasVal {
			val, ok := rawVal.(string)
			if !ok {
				return nil, refuseEnvField(instance, entry.Key, leafEnvValue, "it is not a string")
			}
			if len(val) > envValueLengthMax {
				return nil, refuseEnvField(instance, entry.Key, leafEnvValue, "it exceeds 4096 bytes")
			}
			out = append(out, envVar{name: entry.Key, value: val})
			continue
		}
		sec, ok := rawSec.(string)
		if !ok {
			return nil, refuseEnvField(instance, entry.Key, leafEnvSecret, "it is not a string")
		}
		if sec == "" {
			return nil, refuseEnvField(instance, entry.Key, leafEnvSecret, "it is empty")
		}
		if len(sec) > envValueLengthMax {
			return nil, refuseEnvField(instance, entry.Key, leafEnvSecret, "it exceeds 4096 bytes")
		}
		out = append(out, envVar{name: entry.Key, value: sec, secret: true})
	}
	return out, nil
}

func checkEnvName(instance, name string) error {
	if name == "" {
		return refuseEnvName(instance, name, "it is empty")
	}
	if len(name) > envNameLengthMax {
		return refuseEnvName(instance, name, "it exceeds 255 characters")
	}
	if !isEnvStartByte(name[0]) {
		return refuseEnvName(instance, name, "it must start with a letter or underscore")
	}
	for i := 1; i < len(name); i++ {
		if !isEnvContByte(name[i]) {
			return refuseEnvName(instance, name, "it holds an invalid character")
		}
	}
	return nil
}

func isEnvStartByte(c byte) bool {
	if c >= 'A' && c <= 'Z' {
		return true
	}
	if c >= 'a' && c <= 'z' {
		return true
	}
	return c == '_'
}

func isEnvContByte(c byte) bool {
	if isEnvStartByte(c) {
		return true
	}
	return c >= '0' && c <= '9'
}

func refuseEnvName(instance, envName, defect string) error {
	return opererr.New(
		"container "+instance+": environment name "+envName+" is invalid: "+defect,
		"an environment variable name starts with a letter or underscore followed by letters, digits or underscores",
		"delete container instance "+instance+" environment "+envName,
	)
}

func refuseEnvField(instance, envName, field, defect string) error {
	return opererr.New(
		"container "+instance+": environment "+envName+" "+field+" is invalid: "+defect,
		"the variable cannot be passed to the container process as written",
		"set container instance "+instance+" environment "+envName+" "+field+" VALUE",
	)
}

func parseHostname(entry configvalue.ListEntry) (string, error) {
	raw, present := entry.Fields[leafHostname]
	// refuse-by-default: guards parseInstanceGrants -- absent optional hostname leaf defaults to instance name
	if !present {
		return "", nil
	}
	host, ok := raw.(string)
	if !ok {
		return "", opererr.New(
			"container "+entry.Key+": hostname is not a string",
			"the hostname leaf sets the container's UTS host name",
			setInstanceStatement(entry.Key, leafHostname, "HOST"),
		)
	}
	if host == "" {
		return "", opererr.New(
			"container "+entry.Key+": hostname is empty",
			"leave hostname unset to use the instance name",
			"delete container instance "+entry.Key+" hostname",
		)
	}
	if len(host) > hostnameLengthMax {
		return "", opererr.New(
			"container "+entry.Key+": hostname exceeds 253 characters",
			"a DNS host name holds at most 253 characters",
			setInstanceStatement(entry.Key, leafHostname, "HOST"),
		)
	}
	return host, nil
}

// parseCapabilities parses capability and capability-drop and enforces V-10:
// no capability word may appear in both lists. "all" in capability-drop clears
// the default set before capability adds back named grants, so it never
// conflicts with capability.
func parseCapabilities(entry configvalue.ListEntry) ([]string, []string, bool, error) {
	name := entry.Key
	addWords := configvalue.LeafList(entry.Fields[leafCapability])
	dropWords := configvalue.LeafList(entry.Fields[leafCapabilityDrop])

	addedSet := make(map[string]struct{}, len(addWords))
	addedCaps := make([]string, 0, len(addWords))
	for _, word := range addWords {
		capName, ok := capabilityAddNames[word]
		if !ok {
			return nil, nil, false, opererr.New(
				"container "+name+": capability "+word+" is not supported",
				"only the documented capability grants may be added to the default set",
				"delete container instance "+name+" capability "+word,
			)
		}
		if _, dup := addedSet[word]; dup {
			continue
		}
		addedSet[word] = struct{}{}
		addedCaps = append(addedCaps, capName)
	}

	dropAll := false
	droppedSet := make(map[string]struct{}, len(dropWords))
	droppedCaps := make([]string, 0, len(dropWords))
	for _, word := range dropWords {
		if word == wordCapAll {
			dropAll = true
			continue
		}
		capName, ok := capabilityDropNames[word]
		if !ok {
			return nil, nil, false, opererr.New(
				"container "+name+": capability-drop "+word+" is not supported",
				"only all or a capability from the default set may be dropped",
				"delete container instance "+name+" capability-drop "+word,
			)
		}
		if _, both := addedSet[word]; both {
			return nil, nil, false, opererr.New(
				"container "+name+": capability "+word+" is both added and dropped",
				"the two statements cannot both hold",
				"delete container instance "+name+" capability "+word,
			)
		}
		if _, dup := droppedSet[word]; dup {
			continue
		}
		droppedSet[word] = struct{}{}
		droppedCaps = append(droppedCaps, capName)
	}
	slices.Sort(addedCaps)
	slices.Sort(droppedCaps)
	return addedCaps, droppedCaps, dropAll, nil
}

func parseHostNamespaces(entry configvalue.ListEntry) (hostNamespaceSet, error) {
	words := configvalue.LeafList(entry.Fields[leafHostNamespace])
	var ns hostNamespaceSet
	for _, word := range words {
		switch word {
		case "network":
			ns.network = true
		case "pid":
			ns.pid = true
		case fsCgroup:
			ns.cgroup = true
		default:
			return hostNamespaceSet{}, opererr.New(
				"container "+entry.Key+": host-namespace "+word+" is not supported",
				"only network, pid and cgroup may be shared with the host",
				"delete container instance "+entry.Key+" host-namespace "+word,
			)
		}
	}
	return ns, nil
}

func parseOptionalID(entry configvalue.ListEntry, leaf string) (uint32, bool, error) {
	raw, present := entry.Fields[leaf]
	// refuse-by-default: guards parseInstanceGrants -- absent optional user/group leaf leaves image user unchanged
	if !present {
		return 0, false, nil
	}
	value, read := configvalue.Int(raw)
	if !read {
		return 0, false, opererr.New(
			"container "+entry.Key+": "+leaf+" is not a whole number",
			"user and group must be numeric identifiers from 0 to 65535",
			setInstanceStatement(entry.Key, leaf, "ID"),
		)
	}
	if value < 0 {
		return 0, false, opererr.New(
			"container "+entry.Key+": "+leaf+" must be between 0 and 65535",
			"negative user or group identifiers are not valid",
			setInstanceStatement(entry.Key, leaf, "0"),
		)
	}
	if value > int64(userGroupMax) {
		return 0, false, opererr.New(
			"container "+entry.Key+": "+leaf+" must be between 0 and 65535",
			"user and group identifiers are capped at 65535",
			setInstanceStatement(entry.Key, leaf, "65535"),
		)
	}
	return uint32(value), true, nil
}

// isNamespacedSysctl enforces rule V-2: only kernel settings scoped to a
// container's own namespaces are permitted.
func isNamespacedSysctl(setting string) bool {
	if strings.HasPrefix(setting, "kernel.shm") {
		return true
	}
	if strings.HasPrefix(setting, "kernel.msg") {
		return true
	}
	if setting == "kernel.sem" {
		return true
	}
	if setting == "kernel.hostname" {
		return true
	}
	if setting == "kernel.domainname" {
		return true
	}
	if strings.HasPrefix(setting, "fs.mqueue.") {
		return true
	}
	if strings.HasPrefix(setting, "net.") {
		return true
	}
	return false
}

func parseSysctls(instance string, raw any) ([]sysctlEntry, error) {
	entries := configvalue.ListEntries(raw)
	if len(entries) == 0 {
		return nil, nil
	}
	out := make([]sysctlEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Key == "" {
			return nil, opererr.New(
				"container "+instance+": sysctl name must be 1 to 255 characters",
				"a kernel setting name must be a non-empty dotted identifier",
				"delete container instance "+instance+" sysctl "+entry.Key,
			)
		}
		if len(entry.Key) > sysctlLengthMax {
			return nil, opererr.New(
				"container "+instance+": sysctl name must be 1 to 255 characters",
				"a kernel setting name must be a non-empty dotted identifier",
				"delete container instance "+instance+" sysctl "+entry.Key,
			)
		}
		if !isNamespacedSysctl(entry.Key) {
			return nil, opererr.New(
				"container "+instance+": kernel setting "+entry.Key+" is not a setting of the container's own namespaces",
				"a setting outside them would change the router itself",
				"delete container instance "+instance+" sysctl "+entry.Key,
			)
		}
		rawVal, present := entry.Fields[leafSysctlValue]
		if !present {
			return nil, opererr.New(
				"container "+instance+": sysctl "+entry.Key+" has no value",
				"every sysctl entry requires a value to write",
				"set container instance "+instance+" sysctl "+entry.Key+" value VALUE",
			)
		}
		val, ok := rawVal.(string)
		if !ok {
			return nil, refuseSysctlValue(instance, entry.Key, "it is not a string")
		}
		if val == "" {
			return nil, refuseSysctlValue(instance, entry.Key, "it is empty")
		}
		if len(val) > sysctlLengthMax {
			return nil, refuseSysctlValue(instance, entry.Key, "it exceeds 255 characters")
		}
		out = append(out, sysctlEntry{name: entry.Key, value: val})
	}
	return out, nil
}

func refuseSysctlValue(instance, setting, defect string) error {
	return opererr.New(
		"container "+instance+": sysctl "+setting+" value is invalid: "+defect,
		"the kernel setting value must be 1 to 255 characters",
		"set container instance "+instance+" sysctl "+setting+" value VALUE",
	)
}

func checkContainerPath(instance, kind, entryName, leaf, path string) error {
	if path == "" {
		return refuseContainerPath(instance, kind, entryName, leaf, path, "it is empty")
	}
	if len(path) > pathLengthMax {
		return refuseContainerPath(instance, kind, entryName, leaf, path, "it exceeds 4096 bytes")
	}
	if path[0] != '/' {
		return refuseContainerPath(instance, kind, entryName, leaf, path, "it must be absolute")
	}
	if hasParentSegment(path) {
		return refuseContainerPath(instance, kind, entryName, leaf, path, "it holds a parent-directory segment")
	}
	return nil
}

func hasParentSegment(path string) bool {
	for segment := range strings.SplitSeq(path, "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

func refuseContainerPath(instance, kind, entryName, leaf, path, defect string) error {
	return opererr.New(
		"container "+instance+": "+kind+" "+entryName+" "+leaf+" "+path+" is invalid: "+defect,
		"a container mount or device path must be absolute and contain no parent-directory segment",
		"delete container instance "+instance+" "+kind+" "+entryName,
	)
}

func parseDevices(instance string, raw any) ([]deviceConfig, error) {
	entries := configvalue.ListEntries(raw)
	if len(entries) == 0 {
		return nil, nil
	}
	out := make([]deviceConfig, 0, len(entries))
	for _, entry := range entries {
		if err := checkInstanceName(entry.Key); err != nil {
			return nil, opererr.New(
				"container "+instance+": device name "+entry.Key+" is invalid",
				"a device grant name holds 1 to 63 lowercase letters, digits and interior hyphens",
				"delete container instance "+instance+" device "+entry.Key,
			)
		}
		rawHost, present := entry.Fields[leafHostPath]
		if !present {
			return nil, opererr.New(
				"container "+instance+": device "+entry.Key+" names no host-path",
				"every device grant must name a host device path under /dev",
				"set container instance "+instance+" device "+entry.Key+" host-path /dev/NAME",
			)
		}
		hostPath, ok := rawHost.(string)
		if !ok {
			return nil, refuseContainerPath(instance, listDevice, entry.Key, leafHostPath, "", "it is not a string")
		}
		if err := checkContainerPath(instance, listDevice, entry.Key, leafHostPath, hostPath); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(hostPath, devPathPrefix) {
			return nil, refuseContainerPath(instance, listDevice, entry.Key, leafHostPath, hostPath, "it must start with /dev/")
		}
		containerPath := hostPath
		if rawDest, hasDest := entry.Fields[leafContainerPath]; hasDest {
			dest, destOK := rawDest.(string)
			if !destOK {
				return nil, refuseContainerPath(instance, listDevice, entry.Key, leafContainerPath, "", "it is not a string")
			}
			if err := checkContainerPath(instance, listDevice, entry.Key, leafContainerPath, dest); err != nil {
				return nil, err
			}
			containerPath = dest
		}
		out = append(out, deviceConfig{
			name:          entry.Key,
			hostPath:      hostPath,
			containerPath: containerPath,
		})
	}
	return out, nil
}

func parseTmpfs(instance string, raw any) ([]tmpfsConfig, error) {
	entries := configvalue.ListEntries(raw)
	if len(entries) == 0 {
		return nil, nil
	}
	out := make([]tmpfsConfig, 0, len(entries))
	for _, entry := range entries {
		if err := checkInstanceName(entry.Key); err != nil {
			return nil, opererr.New(
				"container "+instance+": tmpfs name "+entry.Key+" is invalid",
				"a tmpfs mount name holds 1 to 63 lowercase letters, digits and interior hyphens",
				"delete container instance "+instance+" tmpfs "+entry.Key,
			)
		}
		rawDest, hasDest := entry.Fields[leafDestination]
		if !hasDest {
			return nil, opererr.New(
				"container "+instance+": tmpfs "+entry.Key+" names no destination",
				"every tmpfs mount must declare a destination path inside the container",
				"set container instance "+instance+" tmpfs "+entry.Key+" destination /PATH",
			)
		}
		dest, ok := rawDest.(string)
		if !ok {
			return nil, refuseContainerPath(instance, listTmpfs, entry.Key, leafDestination, "", "it is not a string")
		}
		if err := checkContainerPath(instance, listTmpfs, entry.Key, leafDestination, dest); err != nil {
			return nil, err
		}
		sizeMiB, err := parseChildSizeMiB(instance, listTmpfs, entry, tmpfsSizeMiBMin, tmpfsSizeMiBMax, 0, true)
		if err != nil {
			return nil, err
		}
		out = append(out, tmpfsConfig{name: entry.Key, destination: dest, sizeMiB: sizeMiB})
	}
	return out, nil
}

func parseVolumes(instance string, raw any) ([]volumeConfig, error) {
	entries := configvalue.ListEntries(raw)
	if len(entries) == 0 {
		return nil, nil
	}
	out := make([]volumeConfig, 0, len(entries))
	for _, entry := range entries {
		if err := checkInstanceName(entry.Key); err != nil {
			return nil, opererr.New(
				"container "+instance+": volume name "+entry.Key+" is invalid",
				"a volume name holds 1 to 63 lowercase letters, digits and interior hyphens",
				"delete container instance "+instance+" volume "+entry.Key,
			)
		}
		rawDest, hasDest := entry.Fields[leafDestination]
		if !hasDest {
			return nil, opererr.New(
				"container "+instance+": volume "+entry.Key+" names no destination",
				"every volume must declare a destination path inside the container",
				"set container instance "+instance+" volume "+entry.Key+" destination /PATH",
			)
		}
		dest, ok := rawDest.(string)
		if !ok {
			return nil, refuseContainerPath(instance, listVolume, entry.Key, leafDestination, "", "it is not a string")
		}
		if err := checkContainerPath(instance, listVolume, entry.Key, leafDestination, dest); err != nil {
			return nil, err
		}
		sizeMiB, err := parseChildSizeMiB(instance, listVolume, entry, volumeSizeMiBMin, volumeSizeMiBMax, volumeSizeMiBDefault, false)
		if err != nil {
			return nil, err
		}
		readOnly := false
		if rawRO, hasRO := entry.Fields[leafReadOnly]; hasRO {
			ro, roOK := configvalue.Bool(rawRO)
			if !roOK {
				return nil, opererr.New(
					"container "+instance+": volume "+entry.Key+" read-only is neither true nor false",
					"the read-only leaf takes a boolean value",
					"set container instance "+instance+" volume "+entry.Key+" read-only true",
				)
			}
			readOnly = ro
		}
		out = append(out, volumeConfig{
			name:        entry.Key,
			destination: dest,
			sizeMiB:     sizeMiB,
			readOnly:    readOnly,
		})
	}
	return out, nil
}

func parseChildSizeMiB(instance, kind string, entry configvalue.ListEntry, minVal, maxVal, defaultVal uint32, required bool) (uint32, error) {
	raw, present := entry.Fields[leafSize]
	// refuse-by-default: guards parseVolumes -- absent optional volume size leaf takes its declared schema default (required mounts refuse)
	if !present {
		if required {
			return 0, opererr.New(
				"container "+instance+": "+kind+" "+entry.Key+" sets no size",
				"every "+kind+" mount must declare a bounded size in mebibytes",
				"set container instance "+instance+" "+kind+" "+entry.Key+" size MEBIBYTES",
			)
		}
		return defaultVal, nil
	}
	value, read := configvalue.Int(raw)
	if !read {
		return 0, refuseChildSize(instance, kind, entry.Key, minVal, maxVal, "it is not a whole number")
	}
	if value < int64(minVal) {
		var defect textbuf.Buffer
		defect.Int(value).Str(" is below ").Uint32(minVal)
		return 0, refuseChildSize(instance, kind, entry.Key, minVal, maxVal, defect.String())
	}
	if value > int64(maxVal) {
		var defect textbuf.Buffer
		defect.Int(value).Str(" is above ").Uint32(maxVal)
		return 0, refuseChildSize(instance, kind, entry.Key, minVal, maxVal, defect.String())
	}
	return uint32(value), nil
}

func refuseChildSize(instance, kind, entryName string, minVal, maxVal uint32, defect string) error {
	var problem textbuf.Buffer
	problem.Str("container ").Str(instance).Str(": ").Str(kind).Byte(' ').Str(entryName).
		Str(" size must be between ").Uint32(minVal).Str(" and ").Uint32(maxVal).
		Str(" mebibytes: ").Str(defect)
	return opererr.New(
		problem.String(),
		"every memory-backed mount and volume carries a bounded size in mebibytes",
		"set container instance "+instance+" "+kind+" "+entryName+" size MEBIBYTES",
	)
}

// checkUniqueContainerPaths enforces rule V-7: no two of volume, tmpfs and
// device in one instance may claim the same cleaned path inside the container.
func checkUniqueContainerPaths(instance string, volumes []volumeConfig, tmpfs []tmpfsConfig, devices []deviceConfig) error {
	seen := make(map[string]struct{}, len(volumes)+len(tmpfs)+len(devices))
	claim := func(kind, entryName, path string) error {
		cleaned := filepath.Clean(path)
		if _, dup := seen[cleaned]; dup {
			return opererr.New(
				"container "+instance+": path "+cleaned+" is named by two of its volumes, memory-backed mounts and devices",
				"two mounts on one path hide each other",
				"delete container instance "+instance+" "+kind+" "+entryName,
			)
		}
		seen[cleaned] = struct{}{}
		return nil
	}
	for _, v := range volumes {
		if err := claim(listVolume, v.name, v.destination); err != nil {
			return err
		}
	}
	for _, t := range tmpfs {
		if err := claim(listTmpfs, t.name, t.destination); err != nil {
			return err
		}
	}
	for _, d := range devices {
		if err := claim(listDevice, d.name, d.containerPath); err != nil {
			return err
		}
	}
	return nil
}
