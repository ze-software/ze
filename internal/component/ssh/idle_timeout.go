// Design: docs/guide/cli.md -- SSH connection idle timeout and its environment override
// Overview: ssh.go -- SSH server lifecycle
//
// An SSH connection's idle timeout comes from environment/ssh/idle-timeout
// (default 600 seconds), which the ze.ssh.idle-timeout environment variable
// overrides. Setting ze.ssh.idle-timeout to 0 disables the idle timeout.

package ssh

import (
	"log/slog"
	"math"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// IdleTimeoutEnvKey overrides environment/ssh/idle-timeout. Its final segment
// is the leaf name.
const IdleTimeoutEnvKey = "ze.ssh.idle-timeout"

const idleTimeoutFix = "export ZE_SSH_IDLE_TIMEOUT=600"

var _ = env.MustRegister(env.EnvEntry{
	Key:         IdleTimeoutEnvKey,
	Type:        env.TypeInt64,
	Default:     "600",
	Description: "SSH connection idle timeout in seconds; 0 disables it (overrides environment/ssh/idle-timeout)",
})

// resolveIdleTimeout answers the effective SSH connection idle timeout in
// seconds. Precedence is ze.ssh.idle-timeout > configured > defaultIdleTimeout.
// An explicit 0 in ze.ssh.idle-timeout disables the idle timeout. A negative,
// overflowing, or unparsable env value is recorded for doctor-env-invalid-value
// and falls back to configured (or defaultIdleTimeout when configured is 0).
func resolveIdleTimeout(configured uint32, logger *slog.Logger) uint32 {
	fallback := configured
	if fallback == 0 {
		fallback = defaultIdleTimeout
	}
	if env.Get(IdleTimeoutEnvKey) == "" {
		return fallback
	}
	requested := env.GetInt64(IdleTimeoutEnvKey, int64(fallback))
	if requested < 0 {
		logIdleTimeoutOutOfRange(logger, requested, fallback)
		env.RecordOutOfRange(IdleTimeoutEnvKey, 0, math.MaxUint32, int64(fallback))
		return fallback
	}
	if requested > math.MaxUint32 {
		logIdleTimeoutOutOfRange(logger, requested, fallback)
		env.RecordOutOfRange(IdleTimeoutEnvKey, 0, math.MaxUint32, int64(fallback))
		return fallback
	}
	return uint32(requested)
}

// idleTimeoutFromEnvironment reports whether ze.ssh.idle-timeout set the idle
// timeout in force. A value that resolveIdleTimeout ignored did not.
func idleTimeoutFromEnvironment() bool {
	requested := env.GetInt64(IdleTimeoutEnvKey, -1)
	return requested >= 0 && requested <= math.MaxUint32
}

func logIdleTimeoutOutOfRange(logger *slog.Logger, requested int64, used uint32) {
	if logger == nil {
		return
	}
	logger.Warn("ssh: idle timeout outside accepted range, using fallback",
		"code", diagnostic.CodeDoctorEnvInvalidValue,
		"key", IdleTimeoutEnvKey,
		"requested", requested,
		"minimum", 0,
		"maximum", uint64(math.MaxUint32),
		"used", used,
		"fix", idleTimeoutFix)
}
