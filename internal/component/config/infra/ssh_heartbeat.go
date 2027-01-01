// Design: docs/architecture/ssh/README.md -- the router's own heartbeat settings of commit monitored
// Related: ssh.go -- the SSH settings that the server reads once, when it starts

package infra

import (
	"fmt"
	"strconv"
)

// SSHHeartbeatConfig is `system ssh heartbeat` of a running configuration. 0 is
// no value of either leaf, whose range starts at 1: it means that the
// configuration does not set the leaf, and the caller MUST apply its default.
type SSHHeartbeatConfig struct {
	IntervalSeconds uint8
	LossLimit       uint8
}

// ExtractSSHHeartbeat reads `system ssh heartbeat` from the configuration that
// the daemon runs, overrides included. A caller that asks for each use follows a
// reload with no restart. The load has judged every value, so an error is a Ze
// defect.
func ExtractSSHHeartbeat(running map[string]any) (SSHHeartbeatConfig, error) {
	block := running
	for _, name := range []string{"system", "ssh", "heartbeat"} {
		value, present := block[name]
		// refuse-by-default: guards SSHHeartbeatConfig -- an unset block answers 0 for both leaves, and the caller applies each default
		if !present {
			return SSHHeartbeatConfig{}, nil
		}
		inner, ok := value.(map[string]any)
		if !ok {
			return SSHHeartbeatConfig{}, fmt.Errorf("the running configuration holds no block under %q", name)
		}
		block = inner
	}
	interval, err := heartbeatValue(block, "interval")
	if err != nil {
		return SSHHeartbeatConfig{}, err
	}
	lossLimit, err := heartbeatValue(block, "loss-limit")
	if err != nil {
		return SSHHeartbeatConfig{}, err
	}
	return SSHHeartbeatConfig{IntervalSeconds: interval, LossLimit: lossLimit}, nil
}

// heartbeatValue reads one leaf, and answers 0 when block does not set it.
func heartbeatValue(block map[string]any, name string) (uint8, error) {
	value, present := block[name]
	// refuse-by-default: guards ExtractSSHHeartbeat -- an unset leaf answers 0, which is outside its range, and the caller applies the default
	if !present {
		return 0, nil
	}
	text, ok := value.(string)
	if !ok {
		return 0, fmt.Errorf("system ssh heartbeat %s is not a text value: %v", name, value)
	}
	number, err := strconv.ParseUint(text, 10, 8)
	if err != nil {
		return 0, fmt.Errorf("system ssh heartbeat %s: %w", name, err)
	}
	if number == 0 {
		return 0, fmt.Errorf("system ssh heartbeat %s is 0, and the lowest value is 1", name)
	}
	return uint8(number), nil
}
