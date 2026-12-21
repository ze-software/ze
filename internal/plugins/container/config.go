// Design: docs/architecture/container/runtime.md -- the container config and its one rule set
// Related: container.go -- the engine entry, which hands this parser to the config transaction
// Related: register.go -- the registration, whose static verifier is this parser

package container

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/container/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The words of the container config root, as the plugin's YANG module spells
// them (yang/ze-container-conf.yang).
const (
	configRoot          = "container"
	listInstance        = "instance"
	containerShell      = "shell"
	leafEnabled         = "enabled"
	leafImage           = "image"
	leafMemory          = "memory"
	leafSharedMemory    = "shared-memory"
	leafCPU             = "cpu"
	leafProcessLimit    = "process-limit"
	leafStorage         = "storage"
	leafRestart         = "restart"
	leafLog             = "log"
	leafDescription     = "description"
	leafIdleTimeout     = "idle-timeout"
	leafAbsoluteTimeout = "absolute-timeout"
	leafSessionLimit    = "session-limit"
)

// The ranges and defaults of the shell limit leaves (yang/ze-container-conf.yang
// and spec-container-5-shell.md O-8).
const (
	shellIdleTimeoutSecondsMin     uint32 = 30
	shellIdleTimeoutSecondsMax     uint32 = 86400
	shellIdleTimeoutSecondsDefault uint32 = 900

	shellAbsoluteTimeoutSecondsMin     uint32 = 60
	shellAbsoluteTimeoutSecondsMax     uint32 = 86400
	shellAbsoluteTimeoutSecondsDefault uint32 = 28800

	shellSessionLimitMin     uint8 = 1
	shellSessionLimitMax     uint8 = 16
	shellSessionLimitDefault uint8 = 4

	shellDaemonSessionCap = 16
)

// shellConfig holds the parsed container shell limits.
type shellConfig struct {
	idleTimeout     time.Duration
	absoluteTimeout time.Duration
	sessionLimit    int
}

// defaultShellConfig returns the schema defaults for container shell limits.
func defaultShellConfig() shellConfig {
	return shellConfig{
		idleTimeout:     time.Duration(shellIdleTimeoutSecondsDefault) * time.Second,
		absoluteTimeout: time.Duration(shellAbsoluteTimeoutSecondsDefault) * time.Second,
		sessionLimit:    int(shellSessionLimitDefault),
	}
}

// effectiveShellConfig returns cfg when initialized, else defaultShellConfig.
// Tests constructing containerConfig literals without shell inherit defaults.
func effectiveShellConfig(cfg shellConfig) shellConfig {
	if cfg.idleTimeout <= 0 {
		return defaultShellConfig()
	}
	if cfg.absoluteTimeout <= 0 {
		return defaultShellConfig()
	}
	if cfg.sessionLimit <= 0 {
		return defaultShellConfig()
	}
	return cfg
}

// restartPolicy is the typed restart leaf value (yang/ze-container-conf.yang
// and spec-container-4-operator-surface.md table S-1). Zero is reserved so an
// uninitialized instanceConfig never silently chooses a policy.
type restartPolicy uint8

const (
	restartPolicyUnspecified restartPolicy = iota
	restartPolicyNever
	restartPolicyOnFailure
	restartPolicyAlways
)

// restartPolicyNames holds the YANG word of each named policy. The model
// decides which words an operator can type and this table decides which
// supervisor behavior each one selects, so the two are compared both ways.
// enumeration: gated by TestRestartPolicyWordsMatchTheModel
var restartPolicyNames = [...]string{
	restartPolicyUnspecified: textUnspecified,
	restartPolicyNever:       "never",
	restartPolicyOnFailure:   "on-failure",
	restartPolicyAlways:      "always",
}

func (p restartPolicy) String() string {
	if int(p) < len(restartPolicyNames) {
		return restartPolicyNames[p]
	}
	return restartPolicyNames[restartPolicyUnspecified]
}

// parseRestartPolicy answers the policy the YANG word names, and false for a
// word restartPolicyNames does not hold.
func parseRestartPolicy(word string) (restartPolicy, bool) {
	for policy := restartPolicyNever; policy <= restartPolicyAlways; policy++ {
		if restartPolicyNames[policy] == word {
			return policy, true
		}
	}
	return restartPolicyUnspecified, false
}

// logMode is the typed log leaf value (yang/ze-container-conf.yang and
// spec-container-4-operator-surface.md table S-1). Zero is reserved so an
// uninitialized instanceConfig never silently chooses a mode.
type logMode uint8

const (
	logModeUnspecified logMode = iota
	logModeBuffer
	logModeSystem
	logModeNone
)

// logModeNames holds the YANG word of each named mode. The model decides which
// words an operator can type and this table decides what the output readers do
// with each line, so the two are compared both ways.
// enumeration: gated by TestLogModeWordsMatchTheModel
var logModeNames = [...]string{
	logModeUnspecified: textUnspecified,
	logModeBuffer:      "buffer",
	logModeSystem:      "system",
	logModeNone:        "none",
}

func (m logMode) String() string {
	if int(m) < len(logModeNames) {
		return logModeNames[m]
	}
	return logModeNames[logModeUnspecified]
}

// parseLogMode answers the mode the YANG word names, and false for a word
// logModeNames does not hold.
func parseLogMode(word string) (logMode, bool) {
	for mode := logModeBuffer; mode <= logModeNone; mode++ {
		if logModeNames[mode] == word {
			return mode, true
		}
	}
	return logModeUnspecified, false
}

// Placeholder words used in config fix messages.
const (
	restartDefaultWord = "on-failure"
	logDefaultWord     = "buffer"
)

// The ranges and defaults of the resource limit leaves (yang/ze-container-conf.yang
// and spec-container-4-operator-surface.md table S-1). Zero is rejected for
// every limit because every container carries a mandatory bound.
const (
	memoryMiBMin           uint32 = 64
	memoryMiBMax           uint32 = 1048576
	memoryMiBDefault       uint32 = 512
	sharedMemoryMiBMin     uint32 = 1
	sharedMemoryMiBMax     uint32 = 1048576
	sharedMemoryMiBDefault uint32 = 64
	cpuPercentMin          uint32 = 1
	cpuPercentMax          uint32 = 102400
	cpuPercentDefault      uint32 = 100
	processLimitMin        uint32 = 1
	processLimitMax        uint32 = 32768
	processLimitDefault    uint32 = 256
	storageSizeMiBMin      uint32 = 1
	storageSizeMiBMax      uint32 = 1048576
	storageSizeMiBDefault  uint32 = 256
)

// hostCPUCount answers the number of processors on this host for rule V-8.
// Tests replace it to exercise the host-capacity boundary deterministically.
var hostCPUCount = runtime.NumCPU

// enabledDefault is the YANG default of the enabled leaf, and boolFalse is the
// string spelling of boolean false in parsed config trees.
const (
	enabledDefault = true
	boolFalse      = "false"
)

// instanceNameLengthMax is the longest container name the schema accepts.
const instanceNameLengthMax = 63

// imageLengthMax is the longest image reference the schema accepts.
const imageLengthMax = 255

// descriptionLengthMax is the longest free-text description the schema accepts.
const descriptionLengthMax = 255

// instanceConfig is one container as the configuration states it. Only
// parseContainerSections builds one, so a value of this type holds a name the
// name rule accepted and an image reference the reference grammar completes.
// The zero value is not a valid container.
type instanceConfig struct {
	name    string
	enabled bool
	// description is optional free-text operator metadata (description leaf,
	// 1 to 255 characters). It is excluded from instanceConfigEqual so editing
	// a description does not restart a running container.
	description string
	// image is the image leaf as the operator wrote it: a short name, a whole
	// reference or a reference by digest. The store completes it again at
	// each resolve, so the binding a fetch wrote decides which image runs.
	image string
	// stopTimeout is the time a stop waits, after the stop signal, before the
	// kill: the stop-timeout leaf, or its default.
	stopTimeout time.Duration
	// stopSignal is the stop-signal leaf, or stopSignalFromImage when the
	// config names none.
	stopSignal stopSignal
	// memoryMiB is the memory limit in mebibytes (memory leaf, default 512).
	memoryMiB uint32
	// sharedMemoryMiB is the /dev/shm tmpfs size in mebibytes (shared-memory leaf, default 64).
	sharedMemoryMiB uint32
	// cpuPercent is the hard CPU limit in percent of one core (cpu leaf, default 100).
	cpuPercent uint32
	// processLimit is the maximum number of processes and threads (process-limit leaf, default 256).
	processLimit uint32
	// storageMiB is the writable layer cap in mebibytes (storage leaf, default 256).
	storageMiB uint32
	// restart is the restart policy leaf (default on-failure).
	restart restartPolicy
	// log is the output log mode leaf (default buffer).
	log logMode
	// healthCheck is the optional periodic probe configuration (health-check
	// presence container). It is excluded from instanceConfigEqual so editing
	// or removing it live-reconfigures the probe loop without restarting a
	// running container.
	healthCheck *healthConfig
	// Phase 6 execution, grant, sysctl, device, tmpfs and volume settings.
	instanceGrants
}

// equalUint32Ptr compares two optional uint32 pointers by value.
func equalUint32Ptr(a, b *uint32) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil {
		return false
	}
	if b == nil {
		return false
	}
	return *a == *b
}

// instanceConfigEqual reports whether two normalized instanceConfig values are
// identical across all runtime fields and grants. Used on config reload to
// leave unchanged running containers undisturbed (AC-18).
func instanceConfigEqual(a, b *instanceConfig) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil {
		return false
	}
	if b == nil {
		return false
	}
	if a.name != b.name {
		return false
	}
	if a.enabled != b.enabled {
		return false
	}
	if a.image != b.image {
		return false
	}
	if a.stopTimeout != b.stopTimeout {
		return false
	}
	if a.stopSignal != b.stopSignal {
		return false
	}
	if a.memoryMiB != b.memoryMiB {
		return false
	}
	if a.sharedMemoryMiB != b.sharedMemoryMiB {
		return false
	}
	if a.cpuPercent != b.cpuPercent {
		return false
	}
	if a.processLimit != b.processLimit {
		return false
	}
	if a.storageMiB != b.storageMiB {
		return false
	}
	if a.restart != b.restart {
		return false
	}
	if a.log != b.log {
		return false
	}
	// description and healthCheck are excluded so editing them never restarts a
	// running container.
	return instanceGrantsEqual(&a.instanceGrants, &b.instanceGrants)
}

func instanceGrantsEqual(a, b *instanceGrants) bool {
	if !slices.Equal(a.entrypoint, b.entrypoint) {
		return false
	}
	if !slices.Equal(a.arguments, b.arguments) {
		return false
	}
	if !slices.Equal(a.environment, b.environment) {
		return false
	}
	if a.hostname != b.hostname {
		return false
	}
	if !slices.Equal(a.capabilities, b.capabilities) {
		return false
	}
	if !slices.Equal(a.capabilityDrops, b.capabilityDrops) {
		return false
	}
	if a.capabilityDropAll != b.capabilityDropAll {
		return false
	}
	if a.hostNamespaces != b.hostNamespaces {
		return false
	}
	if !equalUint32Ptr(a.user, b.user) {
		return false
	}
	if !equalUint32Ptr(a.group, b.group) {
		return false
	}
	if !slices.Equal(a.sysctls, b.sysctls) {
		return false
	}
	if !slices.Equal(a.devices, b.devices) {
		return false
	}
	if !slices.Equal(a.tmpfs, b.tmpfs) {
		return false
	}
	return slices.Equal(a.volumes, b.volumes)
}

// containerConfig is the whole container root: its instances, sorted by name,
// and each config sibling's parsed part, in registration order
// (sibling.go). The zero value is the config with no container and every
// sibling unconfigured; a removed root parses to no container and each
// sibling's parse of the empty root.
type containerConfig struct {
	instances []instanceConfig
	shell     shellConfig
	siblings  []siblingValue
}

// parseContainerSections reads and judges the container root of one delivery.
// It is the one rule set of the plugin: the static verifier that `ze config
// validate` runs, the reload's verify and the boot configure all call it, so
// what validate accepts is what starts. After the runtime's own nodes it runs
// the parse of each registered config sibling, which judges the sibling's
// nodes: the runtime never reads them.
//
// The second result, present, is false only when the delivery carries no
// container section. A section with an empty body is a removed root: it is
// present, with no instance, and installing it stops every container. Reading
// it as "nothing changed" would leave the containers of a deleted config
// running.
//
// It changes no state.
func parseContainerSections(sections []sdk.ConfigSection) (containerConfig, bool, error) {
	return parseSectionsWith(sections, registeredSiblings.configs)
}

// parseSectionsWith is parseContainerSections over the config siblings
// siblings. A sibling's refusal is answered as it is: it is the sibling's
// operator error.
func parseSectionsWith(sections []sdk.ConfigSection, siblings []configSibling) (containerConfig, bool, error) {
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		parsed, err := parseContainerConfig(section.Data)
		if err != nil {
			return containerConfig{}, true, err
		}
		for index := range siblings {
			value, refusal := siblings[index].parse(sections)
			if refusal != nil {
				return containerConfig{}, true, refusal
			}
			parsed.siblings = append(parsed.siblings, siblingValue{name: siblings[index].name, value: value})
		}
		return parsed, true, nil
	}
	return containerConfig{}, false, nil
}

// parseContainerConfig reads the instances of one delivered container
// section. A section arrives wrapped in its root, and a removed root arrives
// as an empty object, which holds no instance.
func parseContainerConfig(data string) (containerConfig, error) {
	var delivered map[string]any
	if err := json.Unmarshal([]byte(data), &delivered); err != nil {
		return containerConfig{}, fmt.Errorf("container config: the delivered section is not a JSON object: %w", err)
	}
	// A nil body (a removed root) indexes to nil, and no entry is read.
	body := configvalue.Section(configRoot, delivered)
	shell, err := parseShellConfig(body[containerShell])
	if err != nil {
		return containerConfig{}, err
	}
	entries := configvalue.ListEntries(body[listInstance])

	cfg := containerConfig{
		instances: make([]instanceConfig, 0, len(entries)),
		shell:     shell,
	}
	for _, entry := range entries {
		instance, err := parseInstance(entry)
		if err != nil {
			return containerConfig{}, err
		}
		cfg.instances = append(cfg.instances, instance)
	}
	return cfg, nil
}

// parseShellConfig reads and validates the optional container shell block.
// Changing these limits never restarts running containers or ends existing
// sessions.
func parseShellConfig(raw any) (shellConfig, error) {
	cfg := defaultShellConfig()
	// refuse-by-default: guards parseContainerConfig -- absent optional container shell block takes schema defaults
	if raw == nil {
		return cfg, nil
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return shellConfig{}, opererr.New(
			"container shell configuration is not an object",
			"shell limits are configured under container shell as idle-timeout, absolute-timeout, and session-limit",
			"set container shell idle-timeout 900",
		)
	}
	if value, present := obj[leafIdleTimeout]; present {
		sec, err := parseShellUint32Leaf(leafIdleTimeout, value, shellIdleTimeoutSecondsMin, shellIdleTimeoutSecondsMax, "seconds", "900")
		if err != nil {
			return shellConfig{}, err
		}
		cfg.idleTimeout = time.Duration(sec) * time.Second
	}
	if value, present := obj[leafAbsoluteTimeout]; present {
		sec, err := parseShellUint32Leaf(leafAbsoluteTimeout, value, shellAbsoluteTimeoutSecondsMin, shellAbsoluteTimeoutSecondsMax, "seconds", "28800")
		if err != nil {
			return shellConfig{}, err
		}
		cfg.absoluteTimeout = time.Duration(sec) * time.Second
	}
	if value, present := obj[leafSessionLimit]; present {
		limit, err := parseShellUint32Leaf(leafSessionLimit, value, uint32(shellSessionLimitMin), uint32(shellSessionLimitMax), "sessions", "4")
		if err != nil {
			return shellConfig{}, err
		}
		cfg.sessionLimit = int(limit)
	}
	if cfg.idleTimeout > cfg.absoluteTimeout {
		var problem textbuf.Buffer
		problem.Str("container shell idle-timeout ").Uint(uint64(cfg.idleTimeout / time.Second)).
			Str(" exceeds absolute-timeout ").Uint(uint64(cfg.absoluteTimeout / time.Second))
		var fix textbuf.Buffer
		fix.Str("set container shell idle-timeout ").Uint(uint64(cfg.absoluteTimeout / time.Second))
		return shellConfig{}, opererr.New(
			problem.String(),
			"a session cannot stay idle longer than its maximum lifetime",
			fix.String(),
		)
	}
	return cfg, nil
}

func parseShellUint32Leaf(leaf string, raw any, minVal, maxVal uint32, unit, example string) (uint32, error) {
	value, ok := configvalue.Int(raw)
	if !ok {
		return 0, refuseShellLimit(leaf, minVal, maxVal, unit, example, "it is not a whole number")
	}
	if value < int64(minVal) {
		var defect textbuf.Buffer
		defect.Int(value).Str(" is below ").Uint32(minVal)
		return 0, refuseShellLimit(leaf, minVal, maxVal, unit, example, defect.String())
	}
	if value > int64(maxVal) {
		var defect textbuf.Buffer
		defect.Int(value).Str(" is above ").Uint32(maxVal)
		return 0, refuseShellLimit(leaf, minVal, maxVal, unit, example, defect.String())
	}
	return uint32(value), nil
}

func refuseShellLimit(leaf string, minVal, maxVal uint32, unit, example, defect string) error {
	var problem textbuf.Buffer
	problem.Str("container shell ").Str(leaf).Str(" must be between ").
		Uint32(minVal).Str(" and ").Uint32(maxVal).Byte(' ').Str(unit).Str(": ").Str(defect)
	return opererr.New(
		problem.String(),
		"every container shell limit carries an explicit inclusive bound",
		"set container shell "+leaf+" "+example,
	)
}

// parseInstance reads one entry of the instance list. The schema refuses the
// same values when the config is parsed; this is the second check of the
// pair, for a delivery that did not pass that parser.
func parseInstance(entry configvalue.ListEntry) (instanceConfig, error) {
	if err := checkInstanceName(entry.Key); err != nil {
		return instanceConfig{}, err
	}
	enabled := enabledDefault
	if raw, present := entry.Fields[leafEnabled]; present {
		value, ok := configvalue.Bool(raw)
		if !ok {
			return instanceConfig{}, opererr.New(
				"container "+entry.Key+": enabled is neither true nor false",
				"the leaf states whether the container runs, so ze refuses a value it cannot read rather than pick one",
				"set container instance "+entry.Key+" enabled true",
			)
		}
		enabled = value
	}
	image, err := parseImage(entry)
	if err != nil {
		return instanceConfig{}, err
	}
	stopTimeout, err := parseStopTimeout(entry)
	if err != nil {
		return instanceConfig{}, err
	}
	signal := stopSignalFromImage
	if raw, present := entry.Fields[leafStopSignal]; present {
		word, isWord := raw.(string)
		if !isWord {
			return instanceConfig{}, refuseStopSignal(entry.Key)
		}
		value, known := parseStopSignal(word)
		if !known {
			return instanceConfig{}, refuseStopSignal(entry.Key)
		}
		signal = value
	}
	memoryMiB, err := parseUint32Limit(entry, leafMemory, memoryMiBMin, memoryMiBMax, memoryMiBDefault, "mebibytes", "MEBIBYTES")
	if err != nil {
		return instanceConfig{}, err
	}
	sharedMemoryMiB, err := parseUint32Limit(entry, leafSharedMemory, sharedMemoryMiBMin, sharedMemoryMiBMax, sharedMemoryMiBDefault, "mebibytes", "MEBIBYTES")
	if err != nil {
		return instanceConfig{}, err
	}
	cpuPercent, err := parseUint32Limit(entry, leafCPU, cpuPercentMin, cpuPercentMax, cpuPercentDefault, "percent", "PERCENT")
	if err != nil {
		return instanceConfig{}, err
	}
	processLimit, err := parseUint32Limit(entry, leafProcessLimit, processLimitMin, processLimitMax, processLimitDefault, "", "COUNT")
	if err != nil {
		return instanceConfig{}, err
	}
	storageMiB, err := parseUint32Limit(entry, leafStorage, storageSizeMiBMin, storageSizeMiBMax, storageSizeMiBDefault, "mebibytes", "MEBIBYTES")
	if err != nil {
		return instanceConfig{}, err
	}
	policy, err := parseRestartLeaf(&entry)
	if err != nil {
		return instanceConfig{}, err
	}
	mode, err := parseLogLeaf(&entry)
	if err != nil {
		return instanceConfig{}, err
	}
	description, err := parseDescription(&entry)
	if err != nil {
		return instanceConfig{}, err
	}
	grants, err := parseInstanceGrants(entry)
	if err != nil {
		return instanceConfig{}, err
	}
	var healthCheck *healthConfig
	if _, present := entry.Fields[containerHealthCheck]; present {
		healthCheck, err = parseHealthCheckField(&entry, &grants)
		if err != nil {
			return instanceConfig{}, err
		}
	}
	if err := checkInstanceLimits(entry.Key, memoryMiB, sharedMemoryMiB, grants.tmpfs, cpuPercent); err != nil {
		return instanceConfig{}, err
	}
	return instanceConfig{
		name:            entry.Key,
		enabled:         enabled,
		description:     description,
		image:           image,
		stopTimeout:     stopTimeout,
		stopSignal:      signal,
		memoryMiB:       memoryMiB,
		sharedMemoryMiB: sharedMemoryMiB,
		cpuPercent:      cpuPercent,
		processLimit:    processLimit,
		storageMiB:      storageMiB,
		restart:         policy,
		log:             mode,
		healthCheck:     healthCheck,
		instanceGrants:  grants,
	}, nil
}

func parseRestartLeaf(entry *configvalue.ListEntry) (restartPolicy, error) {
	raw, present := entry.Fields[leafRestart]
	// refuse-by-default: guards parseInstance -- an absent optional YANG restart leaf takes its declared schema default
	if !present {
		return restartPolicyOnFailure, nil
	}
	word, isWord := raw.(string)
	if !isWord {
		return restartPolicyUnspecified, refuseRestartPolicy(entry.Key)
	}
	value, known := parseRestartPolicy(word)
	if !known {
		return restartPolicyUnspecified, refuseRestartPolicy(entry.Key)
	}
	return value, nil
}

func parseLogLeaf(entry *configvalue.ListEntry) (logMode, error) {
	raw, present := entry.Fields[leafLog]
	// refuse-by-default: guards parseInstance -- an absent optional YANG log leaf takes its declared schema default
	if !present {
		return logModeBuffer, nil
	}
	word, isWord := raw.(string)
	if !isWord {
		return logModeUnspecified, refuseLogMode(entry.Key)
	}
	value, known := parseLogMode(word)
	if !known {
		return logModeUnspecified, refuseLogMode(entry.Key)
	}
	return value, nil
}

func parseDescription(entry *configvalue.ListEntry) (string, error) {
	raw, present := entry.Fields[leafDescription]
	// refuse-by-default: guards parseInstance -- an absent optional YANG description leaf means no description is set
	if !present {
		return "", nil
	}
	text, isText := raw.(string)
	if !isText {
		return "", refuseDescription(entry.Key, "it is not a string")
	}
	if text == "" {
		return "", refuseDescription(entry.Key, "it is empty")
	}
	if len(text) > descriptionLengthMax {
		return "", refuseDescription(entry.Key, "it is longer than 255 characters")
	}
	return text, nil
}

func refuseDescription(name, defect string) error {
	return opererr.New(
		"container "+name+": description is not 1 to 255 characters of text: "+defect,
		"the description is free text for the operator shown with the container",
		setInstanceStatement(name, leafDescription, "TEXT"),
	)
}

func refuseRestartPolicy(name string) error {
	return opererr.New(
		"container "+name+": restart is not one of never, on-failure and always",
		"the leaf states whether Ze restarts the container after it exits, so ze refuses a value it cannot read rather than pick one",
		setInstanceStatement(name, leafRestart, restartDefaultWord),
	)
}

func refuseLogMode(name string) error {
	return opererr.New(
		"container "+name+": log is not one of buffer, system and none",
		"the leaf states where container output goes, so ze refuses a value it cannot read rather than pick one",
		setInstanceStatement(name, leafLog, logDefaultWord),
	)
}

// memoryBackedMiB answers the total size in mebibytes of an instance's
// memory-backed mounts: /dev/shm plus every configured tmpfs mount.
func memoryBackedMiB(sharedMemoryMiB uint32, tmpfs []tmpfsConfig) uint64 {
	total := uint64(sharedMemoryMiB)
	for _, mount := range tmpfs {
		total += uint64(mount.sizeMiB)
	}
	return total
}

// checkInstanceLimits enforces the cross-leaf and host-capacity limit rules:
// V-3 (memory-backed mounts must fit inside memory) and V-8 (cpu must not
// exceed 100 times the host's processors).
func checkInstanceLimits(name string, memoryMiB, sharedMemoryMiB uint32, tmpfs []tmpfsConfig, cpuPercent uint32) error {
	backed := memoryBackedMiB(sharedMemoryMiB, tmpfs)
	if backed > uint64(memoryMiB) {
		var problem textbuf.Buffer
		problem.Str("container ").Str(name).Str(": its memory-backed mounts need ").
			Uint(backed).Str(" mebibytes and its memory limit is ").Uint32(memoryMiB)
		var fix textbuf.Buffer
		fix.Str(setInstanceStatement(name, leafMemory, "")).Uint(backed)
		return opererr.New(
			problem.String(),
			"those mounts are counted in the memory limit, so the container would be killed when they fill",
			fix.String(),
		)
	}
	cpus := hostCPUCount()
	if cpus < 1 {
		return opererr.New(
			"container "+name+": cannot determine the number of processors on this host",
			"the cpu limit is checked against the host's capacity, so ze refuses a limit it cannot compare",
			setInstanceStatement(name, leafCPU, "100"),
		)
	}
	maxCPU := uint64(cpus) * 100
	if uint64(cpuPercent) > maxCPU {
		var problem textbuf.Buffer
		problem.Str("container ").Str(name).Str(": cpu ").Uint32(cpuPercent).
			Str(" is more than the ").Int(int64(cpus)).Str(" processors of this host give")
		var fix textbuf.Buffer
		fix.Str(setInstanceStatement(name, leafCPU, "")).Uint(maxCPU)
		return opererr.New(
			problem.String(),
			"a limit above the host's capacity limits nothing",
			fix.String(),
		)
	}
	return nil
}

// parseUint32Limit reads one mandatory-with-default uint32 resource limit leaf
// from entry. The schema refuses values outside minVal..maxVal; this is the
// second check of the pair.
func parseUint32Limit(entry configvalue.ListEntry, leaf string, minVal, maxVal, defaultVal uint32, unit, placeholder string) (uint32, error) {
	raw, present := entry.Fields[leaf]
	// refuse-by-default: guards parseInstance -- an absent optional YANG leaf takes its declared schema default
	if !present {
		return defaultVal, nil
	}
	value, read := configvalue.Int(raw)
	if !read {
		return 0, refuseLimit(entry.Key, leaf, minVal, maxVal, unit, placeholder, "it is not a whole number")
	}
	if value < int64(minVal) {
		var defect textbuf.Buffer
		defect.Int(value).Str(" is below ").Uint32(minVal)
		return 0, refuseLimit(entry.Key, leaf, minVal, maxVal, unit, placeholder, defect.String())
	}
	if value > int64(maxVal) {
		var defect textbuf.Buffer
		defect.Int(value).Str(" is above ").Uint32(maxVal)
		return 0, refuseLimit(entry.Key, leaf, minVal, maxVal, unit, placeholder, defect.String())
	}
	return uint32(value), nil
}

func refuseLimit(name, leaf string, minVal, maxVal uint32, unit, placeholder, defect string) error {
	var problem textbuf.Buffer
	problem.Str("container ").Str(name).Str(": ").Str(leaf).Str(" must be between ").
		Uint32(minVal).Str(" and ").Uint32(maxVal)
	if unit != "" {
		problem.Byte(' ').Str(unit)
	}
	problem.Str(": ").Str(defect)
	return opererr.New(
		problem.String(),
		"every container carries a mandatory resource bound within the supported range, and zero is not accepted",
		setInstanceStatement(name, leaf, placeholder),
	)
}

// parseImage reads the mandatory image leaf of one entry. The schema refuses
// an entry without it and a value outside 1 to 255 characters; this is the
// second check of the pair. The reference grammar is the store's own
// (registry.ParseReference), so a reference the store could not complete is
// refused at the commit rather than at the container's start.
func parseImage(entry configvalue.ListEntry) (string, error) {
	raw, present := entry.Fields[leafImage]
	if !present {
		return "", refuseImage(entry.Key, "the configuration names no image")
	}
	reference, isText := raw.(string)
	if !isText {
		return "", refuseImage(entry.Key, "the image is not a string")
	}
	if reference == "" {
		return "", refuseImage(entry.Key, "the image is empty")
	}
	if len(reference) > imageLengthMax {
		return "", refuseImage(entry.Key, "the image is longer than 255 characters")
	}
	if _, err := registry.ParseReference(reference); err != nil {
		return "", opererr.Wrap(err,
			"container "+entry.Key+": the image is not a reference the store can complete",
			"a reference is an optional registry host, a repository in lower case, and a tag or a digest",
			setInstanceStatement(entry.Key, leafImage, "REFERENCE"),
		)
	}
	return reference, nil
}

func refuseImage(name, defect string) error {
	return opererr.New(
		"container "+name+": "+defect,
		"the container's root is the image the image leaf names, so a container without one cannot start",
		setInstanceStatement(name, leafImage, "REFERENCE"),
	)
}

// parseStopTimeout reads the stop-timeout leaf of one entry, or its default
// when the leaf is absent. The schema refuses a value outside 1 to 30; this is
// the second check of the pair.
func parseStopTimeout(entry configvalue.ListEntry) (time.Duration, error) {
	raw, present := entry.Fields[leafStopTimeout]
	// refuse-by-default: guards parseInstance -- an absent optional YANG stop-timeout leaf takes its declared schema default
	if !present {
		return stopTimeoutSecondsDefault * time.Second, nil
	}
	seconds, read := configvalue.Int(raw)
	if !read {
		return 0, refuseStopTimeout(entry.Key, "it is not a whole number")
	}
	if seconds < stopTimeoutSecondsMin {
		return 0, refuseStopTimeout(entry.Key, "it is below 1")
	}
	if seconds > stopTimeoutSecondsMax {
		return 0, refuseStopTimeout(entry.Key, "it is above 30")
	}
	return time.Duration(seconds) * time.Second, nil
}

func refuseStopSignal(name string) error {
	return opererr.New(
		"container "+name+": stop-signal is not one of term, int, quit, hup, usr1 and usr2",
		"the leaf names the signal a stop sends, so ze refuses a value it cannot read rather than send another",
		setInstanceStatement(name, leafStopSignal, "term"),
	)
}

func refuseStopTimeout(name, defect string) error {
	return opererr.New(
		"container "+name+": stop-timeout is not a number of seconds from 1 to 30: "+defect,
		"a daemon stop gives the containers 30 seconds to obey their stop signals, and a stop needs at least one",
		setInstanceStatement(name, leafStopTimeout, "SECONDS"),
	)
}

// checkInstanceName refuses a name outside the form the schema states:
// 1 to 63 characters, lowercase letters, digits and interior hyphens. The
// name becomes a control group, a mount point and a state key, so a name
// with a separator or a dot never reaches those.
func checkInstanceName(name string) error {
	if name == "" {
		return refuseInstanceName(name, "it is empty")
	}
	if len(name) > instanceNameLengthMax {
		return refuseInstanceName(name, "it is longer than 63 characters")
	}
	if name[0] == '-' {
		return refuseInstanceName(name, "it starts with a hyphen")
	}
	if name[len(name)-1] == '-' {
		return refuseInstanceName(name, "it ends with a hyphen")
	}
	// Bounded by instanceNameLengthMax, checked above.
	for i := range len(name) {
		if !isInstanceNameByte(name[i]) {
			return refuseInstanceName(name, "it holds a character other than a lowercase letter, a digit or a hyphen")
		}
	}
	return nil
}

func isInstanceNameByte(c byte) bool {
	if c >= 'a' && c <= 'z' {
		return true
	}
	if c >= '0' && c <= '9' {
		return true
	}
	return c == '-'
}

func refuseInstanceName(name, defect string) error {
	var problem textbuf.Buffer
	problem.Str("container name ").Quoted(name).Str(" is not a name ze accepts: ").Str(defect)
	return opererr.New(
		problem.String(),
		"the name becomes the container's control group, its mount point and its host name, which hold lowercase letters, digits and hyphens only",
		"set container instance NAME with a name of 1 to 63 lowercase letters, digits and interior hyphens",
	)
}
