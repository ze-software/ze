// Design: docs/architecture/fleet-config.md — managed client RPC handlers
// Related: client.go — connection lifecycle uses Handler for config processing

package managed

import (
	"encoding/base64"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/fleet"
)

const (
	// configRefusedSubject is the report-bus subject of the one warning this
	// device holds while its hub's configuration fails validation.
	configRefusedSubject = "hub configuration"
	// configRefusedFix shows the log line that carries the validation error.
	configRefusedFix = "ze show log recent | limit level warn | limit component daemon.managed"
)

// Handler processes managed config RPCs on the client side.
// Callbacks are injected by the client component that owns the blob store
// and config reload logic.
type Handler struct {
	// OnFetch is called when a config-changed notification arrives.
	// The version parameter is the new config's version hash.
	// If nil, notifications are ignored.
	OnFetch func(version string)

	// Validate checks whether raw config bytes are valid.
	// Returns nil if the config is acceptable.
	Validate func(data []byte) error

	// Cache is deprecated. Fetched config is now committed through ClientConfig.CommitOver.
	Cache func(data []byte) error
}

// handleConfigChanged processes a config-changed notification from the hub.
// Triggers OnFetch if set.
func (h *Handler) handleConfigChanged(n fleet.ConfigChanged) {
	if h.OnFetch != nil {
		h.OnFetch(n.Version)
	}
}

// ProcessConfig validates a config received from the hub.
// Returns a ConfigAck indicating success or failure.
func (h *Handler) ProcessConfig(resp fleet.ConfigFetchResponse) fleet.ConfigAck {
	_, ack := h.ValidateConfig(resp)
	return ack
}

// ValidateRawConfig runs the configured full YANG validation callback against
// raw configuration bytes (used for both full configs and diff-reconstructed
// configs before staging).
//
// A refusal is logged here with its cause, because every caller answers the hub
// with a fixed text: the cause can quote the configuration and its secrets, so
// it stays on this device, and this line is where its operator reads it. The
// refusal is also raised on the report bus, without the cause. That warning
// clears when a configuration passes here, when the hub answers that this
// device runs the configuration it holds (handleCurrentFetchResponse), and when
// the hub answers that it has none for this device (answeredNoConfig).
func (h *Handler) ValidateRawConfig(data []byte) error {
	if h == nil {
		return nil
	}
	if h.Validate == nil {
		return nil
	}
	err := h.Validate(data)
	if err != nil {
		version := fleet.VersionHash(data)
		logger().Warn("configuration from the hub failed validation; this device keeps its active configuration",
			"code", codeDoctorManagedConfigRefused,
			"version", version,
			"fix", "correct this device's configuration on the hub as the error says, then commit it there",
			"error", err)
		report.RaiseWarningFix(doctorComponent, codeDoctorManagedConfigRefused, configRefusedSubject,
			"configuration version "+version+" from the hub failed validation; this device keeps its active configuration. "+
				"This device's log names the cause: correct this device's configuration on the hub, then commit it there",
			configRefusedFix)
		return err
	}
	clearConfigRefused()
	return nil
}

// clearConfigRefused drops the warning ValidateRawConfig raised: the hub holds
// no configuration this device refuses.
func clearConfigRefused() {
	report.ClearWarning(doctorComponent, codeDoctorManagedConfigRefused, configRefusedSubject)
}

// ValidateConfig decodes and validates a config received from the hub.
func (h *Handler) ValidateConfig(resp fleet.ConfigFetchResponse) ([]byte, fleet.ConfigAck) {
	data, err := base64.StdEncoding.DecodeString(resp.Config)
	if err != nil {
		return nil, fleet.ConfigAck{
			Version:    resp.Version,
			OK:         false,
			Error:      "decode config: " + err.Error(),
			RejectKind: fleet.RejectKindResync,
		}
	}

	if err := h.ValidateRawConfig(data); err != nil {
		return nil, fleet.ConfigAck{
			Version:    resp.Version,
			OK:         false,
			Error:      "config failed validation",
			RejectKind: fleet.RejectKindVerify,
		}
	}

	return data, fleet.ConfigAck{
		Version: resp.Version,
		OK:      true,
	}
}
