// Design: docs/architecture/container/runtime.md -- enriched container detail view for show container list | extensive
// Related: list_cmd.go -- dispatches | extensive here
// Related: sibling.go -- DetailContributor seam for sibling-owned fields
// Related: storeseam_operations.go -- StoreDetail seam for store-owned fields

package container

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// JSON keys added by `show container list | extensive`.
const (
	keyPreviousDigest = "previous-digest"
	keyDescription    = "description"
	keyLimits         = "limits"
	keyStorageUsed    = "storage-used"
	keyCapabilities   = "capabilities"
	keyEnvironment    = "environment"
	keyAttachments    = "attachments"
	keyPorts          = "ports"
	keyHealthCheck    = "health-check"
)

// healthCheckDetail exposes health-check configuration and live probe state on
// `show container list | extensive`.
type healthCheckDetail struct {
	Command             string    `json:"command"`
	Interval            uint16    `json:"interval"`
	Timeout             uint16    `json:"timeout"`
	Retries             uint8     `json:"retries"`
	StartPeriod         uint16    `json:"start-period,omitempty"`
	Status              string    `json:"status,omitempty"`
	ConsecutiveFailures int       `json:"consecutive-failures"`
	LastCheck           time.Time `json:"last-check,omitzero"`
	LastExitStatus      *int      `json:"last-exit-status,omitempty"`
	LastOutput          string    `json:"last-output,omitempty"`
	LastError           string    `json:"last-error,omitempty"`
}

// ContainerLimits holds the effective resource limits and stop settings of one
// configured container for `show container list | extensive`.
type ContainerLimits struct {
	Memory       uint32 `json:"memory"`
	SharedMemory uint32 `json:"shared-memory"`
	CPU          uint32 `json:"cpu"`
	ProcessLimit uint32 `json:"process-limit"`
	StopTimeout  uint16 `json:"stop-timeout"`
	StopSignal   string `json:"stop-signal,omitempty"`
}

// buildDetailRows enriches each ContainerRow with runtime, config, store, and
// sibling-contributed detail fields. Environment variables are exposed by
// sorted name only (never value or secret).
func buildDetailRows(ctx context.Context, sup *supervisor, rows []ContainerRow) ([]map[string]any, error) {
	detailStore, hasStoreDetail := sup.store.(StoreDetail)
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		row := rows[i]
		m, err := buildDetailRow(ctx, sup, detailStore, hasStoreDetail, &row)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func buildDetailRow(
	ctx context.Context,
	sup *supervisor,
	detailStore StoreDetail,
	hasStoreDetail bool,
	row *ContainerRow,
) (map[string]any, error) {
	encoded, err := json.Marshal(row)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(encoded, &m); err != nil {
		return nil, err
	}

	if pid, running := sup.processID(row.Name); running && pid > 0 {
		m[keyProcessID] = pid
	}

	var storeDetail StoreInstanceDetail
	if hasStoreDetail {
		storeDetail, err = detailStore.InstanceStoreDetail(ctx, row.Name)
		if err != nil {
			return nil, err
		}
	}
	if storeDetail.PreviousDigest != "" {
		m[keyPreviousDigest] = storeDetail.PreviousDigest
	}
	m[keyStorageUsed] = storeDetail.StorageUsed
	if storeDetail.Volumes == nil {
		m[keyVolumes] = []VolumeRow{}
	} else {
		m[keyVolumes] = storeDetail.Volumes
	}

	if cfg, configured := sup.instance(row.Name); configured {
		if cfg.description != "" {
			m[keyDescription] = cfg.description
		}
		m[keyLimits] = ContainerLimits{
			Memory:       cfg.memoryMiB,
			SharedMemory: cfg.sharedMemoryMiB,
			CPU:          cfg.cpuPercent,
			ProcessLimit: cfg.processLimit,
			StopTimeout:  stopTimeoutSeconds(cfg.stopTimeout),
			StopSignal:   stopSignalWord(cfg.stopSignal),
		}
		m[keyCapabilities] = effectiveCapabilities(&cfg)
		m[keyEnvironment] = environmentNamesOnly(cfg.environment)
	}
	if detail := sup.healthDetailSnapshot(row.Name); detail != nil {
		m[keyHealthCheck] = detail
	}

	// Default empty arrays so structured answers always expose the keys even
	// when no sibling registered a detail contributor (e.g. unit tests).
	m[keyAttachments] = []any{}
	m[keyPorts] = []any{}
	maps.Copy(m, sup.siblings.collectDetails(ctx, row.Name))
	return m, nil
}

// environmentNamesOnly returns the sorted variable names from vars, discarding
// every value and secret so neither can ever reach a detail response (R-3).
func environmentNamesOnly(vars []envVar) []string {
	names := make([]string, 0, len(vars))
	for _, v := range vars {
		names = append(names, v.name)
	}
	slices.Sort(names)
	return names
}

func stopTimeoutSeconds(d time.Duration) uint16 {
	secs := int64(d / time.Second)
	if secs <= 0 {
		return 0
	}
	if secs > stopTimeoutSecondsMax {
		return stopTimeoutSecondsMax
	}
	return uint16(secs) //nolint:gosec // G115: clamped to stopTimeoutSecondsMax (30)
}

func stopSignalWord(sig stopSignal) string {
	if sig == stopSignalFromImage {
		// refuse-by-default: guards buildDetailRow -- stopSignalFromImage names no configured signal and is omitted from limits
		return ""
	}
	if int(sig) < len(stopSignalWords) {
		return stopSignalWords[sig]
	}
	return ""
}
