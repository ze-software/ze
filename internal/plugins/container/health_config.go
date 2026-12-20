// Design: docs/architecture/container/runtime.md -- container health-check config parsing and validation
// Related: config.go -- parseInstance, which parses health-check and excludes it from instanceConfigEqual
// Related: health_probe.go -- bounded piped probe launcher consuming healthConfig.Argv
// Related: shell.go -- splitShellCommand and traceCapableGrant reused here

package container

import (
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The words of the health-check presence container and its leaves, matching
// yang/ze-container-conf.yang.
const (
	containerHealthCheck = "health-check"
	leafHealthCommand    = "command"
	leafHealthInterval   = "interval"
	leafHealthTimeout    = "timeout"
	leafHealthRetries    = "retries"
	leafStartPeriod      = "start-period"
)

// Inclusive bounds and schema defaults of container instance health-check.
const (
	healthCommandLengthMax          = 4096
	healthIntervalSecondsMin uint16 = 1
	healthIntervalSecondsMax uint16 = 3600
	healthIntervalSecondsDef uint16 = 30
	healthTimeoutSecondsMin  uint16 = 1
	healthTimeoutSecondsMax  uint16 = 300
	healthTimeoutSecondsDef  uint16 = 5
	healthRetriesMin         uint8  = 1
	healthRetriesMax         uint8  = 20
	healthRetriesDef         uint8  = 3
	healthStartPeriodMin     uint16 = 1
	healthStartPeriodMax     uint16 = 3600
)

// healthConfig holds the validated periodic health-check settings for one
// container instance.
type healthConfig struct {
	Command            string
	Argv               []string
	IntervalSeconds    uint16
	TimeoutSeconds     uint16
	Retries            uint8
	StartPeriodSeconds uint16
	HasStartPeriod     bool
}

// interval returns the configured pause between probes.
func (c *healthConfig) interval() time.Duration {
	return time.Duration(c.IntervalSeconds) * time.Second
}

// timeout returns the configured per-probe execution deadline.
func (c *healthConfig) timeout() time.Duration {
	return time.Duration(c.TimeoutSeconds) * time.Second
}

// startPeriod returns the configured startup grace duration and whether one
// was configured.
func (c *healthConfig) startPeriod() (time.Duration, bool) {
	if !c.HasStartPeriod {
		return 0, false
	}
	return time.Duration(c.StartPeriodSeconds) * time.Second, true
}

// parseHealthCheckField parses the health-check presence container on one
// instance entry. Callers check presence before invoking this helper.
func parseHealthCheckField(entry *configvalue.ListEntry, grants *instanceGrants) (*healthConfig, error) {
	raw := entry.Fields[containerHealthCheck]
	if raw == nil {
		return parseHealthCheck(entry.Key, nil, grants)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, opererr.New(
			"container "+entry.Key+": health-check configuration is not an object",
			"health-check holds command, interval, timeout, retries, and optional start-period leaves",
			setHealthCheckStatement(entry.Key, leafHealthCommand, "\"PROGRAM\""),
		)
	}
	return parseHealthCheck(entry.Key, obj, grants)
}

// parseHealthCheck validates the health-check block for instance name against
// schema bounds, timeout <= interval, Ze's quoted-word command grammar, and
// entry design A1 trace-capable grant refusal.
func parseHealthCheck(name string, raw map[string]any, grants *instanceGrants) (*healthConfig, error) {
	if raw == nil {
		return nil, refuseHealthCheckMissingCommand(name)
	}
	cmd, argv, err := parseHealthCommand(name, raw)
	if err != nil {
		return nil, err
	}
	intervalSec, err := parseHealthUint16(name, raw, leafHealthInterval, healthIntervalSecondsMin, healthIntervalSecondsMax, healthIntervalSecondsDef, "30")
	if err != nil {
		return nil, err
	}
	timeoutSec, err := parseHealthUint16(name, raw, leafHealthTimeout, healthTimeoutSecondsMin, healthTimeoutSecondsMax, healthTimeoutSecondsDef, "5")
	if err != nil {
		return nil, err
	}
	if timeoutSec > intervalSec {
		var problem textbuf.Buffer
		problem.Str("container ").Str(name).Str(": health-check timeout ").
			Uint(uint64(timeoutSec)).Str(" exceeds interval ").Uint(uint64(intervalSec))
		var fix textbuf.Buffer
		fix.Str(setHealthCheckStatement(name, leafHealthTimeout, "")).Uint(uint64(intervalSec))
		return nil, opererr.New(
			problem.String(),
			"a probe timeout cannot be longer than the interval between probes",
			fix.String(),
		)
	}
	retries, err := parseHealthUint8(name, raw, leafHealthRetries, healthRetriesMin, healthRetriesMax, healthRetriesDef, "3")
	if err != nil {
		return nil, err
	}
	var startPeriodSec uint16
	hasStartPeriod := false
	if rawStart, present := raw[leafStartPeriod]; present {
		val, parseErr := parseHealthUint16Value(name, leafStartPeriod, rawStart, healthStartPeriodMin, healthStartPeriodMax, "30")
		if parseErr != nil {
			return nil, parseErr
		}
		startPeriodSec = val
		hasStartPeriod = true
	}
	if grants != nil {
		probeInst := instanceConfig{instanceGrants: *grants}
		if capName := traceCapableGrant(&probeInst); capName != "" {
			return nil, refuseHealthCheckTraceCapable(name, capName)
		}
	}
	return &healthConfig{
		Command:            cmd,
		Argv:               argv,
		IntervalSeconds:    intervalSec,
		TimeoutSeconds:     timeoutSec,
		Retries:            retries,
		StartPeriodSeconds: startPeriodSec,
		HasStartPeriod:     hasStartPeriod,
	}, nil
}

// healthCheckEqual reports whether two optional healthConfig values agree on
// presence and every configured leaf.
func healthCheckEqual(a, b *healthConfig) bool {
	if a == nil {
		return b == nil
	}
	if b == nil {
		return false
	}
	if a.Command != b.Command {
		return false
	}
	if a.IntervalSeconds != b.IntervalSeconds {
		return false
	}
	if a.TimeoutSeconds != b.TimeoutSeconds {
		return false
	}
	if a.Retries != b.Retries {
		return false
	}
	if a.HasStartPeriod != b.HasStartPeriod {
		return false
	}
	return a.StartPeriodSeconds == b.StartPeriodSeconds
}

func parseHealthCommand(name string, raw map[string]any) (string, []string, error) {
	rawCmd, present := raw[leafHealthCommand]
	if !present {
		return "", nil, refuseHealthCheckMissingCommand(name)
	}
	cmd, ok := rawCmd.(string)
	if !ok {
		return "", nil, opererr.New(
			"container "+name+": health-check command is not a string",
			"command names the executable and arguments run inside the container",
			setHealthCheckStatement(name, leafHealthCommand, "\"PROGRAM\""),
		)
	}
	if cmd == "" {
		return "", nil, opererr.New(
			"container "+name+": health-check command is empty",
			"command must be 1 to 4096 bytes naming an executable inside the container",
			setHealthCheckStatement(name, leafHealthCommand, "\"PROGRAM\""),
		)
	}
	if len(cmd) > healthCommandLengthMax {
		return "", nil, opererr.New(
			"container "+name+": health-check command exceeds 4096 bytes",
			"command is bounded at 4096 bytes",
			setHealthCheckStatement(name, leafHealthCommand, "\"PROGRAM\""),
		)
	}
	argv, err := splitShellCommand(cmd)
	if err != nil {
		detail := err.Error()
		if oe, isOper := errors.AsType[*opererr.Error](err); isOper {
			if _, after, cut := strings.Cut(oe.Problem(), ": "); cut {
				detail = after
			} else {
				detail = oe.Problem()
			}
		}
		return "", nil, opererr.New(
			"container "+name+": health-check command is invalid: "+detail,
			"command uses Ze's quoted-word grammar and is executed directly without a host shell",
			setHealthCheckStatement(name, leafHealthCommand, "\"PROGRAM\""),
		)
	}
	return cmd, argv, nil
}

func parseHealthUint16(name string, raw map[string]any, leaf string, minVal, maxVal, defaultVal uint16, example string) (uint16, error) {
	val, present := raw[leaf]
	// refuse-by-default: guards parseHealthCheck -- absent optional health-check leaf takes its declared schema default
	if !present {
		return defaultVal, nil
	}
	return parseHealthUint16Value(name, leaf, val, minVal, maxVal, example)
}

func parseHealthUint16Value(name, leaf string, raw any, minVal, maxVal uint16, example string) (uint16, error) {
	parsed, ok := configvalue.Int(raw)
	if !ok {
		return 0, refuseHealthRange(name, leaf, uint32(minVal), uint32(maxVal), "seconds", example, "it is not a whole number")
	}
	if parsed < int64(minVal) {
		var defect textbuf.Buffer
		defect.Int(parsed).Str(" is below ").Uint32(uint32(minVal))
		return 0, refuseHealthRange(name, leaf, uint32(minVal), uint32(maxVal), "seconds", example, defect.String())
	}
	if parsed > int64(maxVal) {
		var defect textbuf.Buffer
		defect.Int(parsed).Str(" is above ").Uint32(uint32(maxVal))
		return 0, refuseHealthRange(name, leaf, uint32(minVal), uint32(maxVal), "seconds", example, defect.String())
	}
	return uint16(parsed), nil
}

func parseHealthUint8(name string, raw map[string]any, leaf string, minVal, maxVal, defaultVal uint8, example string) (uint8, error) {
	val, present := raw[leaf]
	// refuse-by-default: guards parseHealthCheck -- absent optional health-check retries leaf takes its declared schema default
	if !present {
		return defaultVal, nil
	}
	parsed, ok := configvalue.Int(val)
	if !ok {
		return 0, refuseHealthRange(name, leaf, uint32(minVal), uint32(maxVal), "", example, "it is not a whole number")
	}
	if parsed < int64(minVal) {
		var defect textbuf.Buffer
		defect.Int(parsed).Str(" is below ").Uint32(uint32(minVal))
		return 0, refuseHealthRange(name, leaf, uint32(minVal), uint32(maxVal), "", example, defect.String())
	}
	if parsed > int64(maxVal) {
		var defect textbuf.Buffer
		defect.Int(parsed).Str(" is above ").Uint32(uint32(maxVal))
		return 0, refuseHealthRange(name, leaf, uint32(minVal), uint32(maxVal), "", example, defect.String())
	}
	return uint8(parsed), nil
}

func refuseHealthRange(name, leaf string, minVal, maxVal uint32, unit, example, defect string) error {
	var problem textbuf.Buffer
	problem.Str("container ").Str(name).Str(": health-check ").Str(leaf).
		Str(" must be between ").Uint32(minVal).Str(" and ").Uint32(maxVal)
	if unit != "" {
		problem.Byte(' ').Str(unit)
	}
	problem.Str(": ").Str(defect)
	return opererr.New(
		problem.String(),
		"every health-check bound is strictly enforced and zero is not accepted",
		setHealthCheckStatement(name, leaf, example),
	)
}

func refuseHealthCheckMissingCommand(name string) error {
	return opererr.New(
		"container "+name+": health-check requires command",
		"a health-check block must specify the probe command to run inside the container",
		setHealthCheckStatement(name, leafHealthCommand, "\"PROGRAM\""),
	)
}

func refuseHealthCheckTraceCapable(name, capName string) error {
	return opererr.New(
		"container "+name+": health-check is refused because the container grants "+capName,
		"under entry design A1, a trace-capable container could attach to and take over the entering probe process before it drops privileges",
		"delete container instance "+name+" capability "+strings.ToLower(strings.TrimPrefix(capName, "CAP_")),
	)
}

func setHealthCheckStatement(name, leaf, value string) string {
	return "set container instance " + name + " " + containerHealthCheck + " " + leaf + " " + value
}
