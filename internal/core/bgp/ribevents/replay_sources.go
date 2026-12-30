// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: replay.go -- paginated reads after the store covers the captured sources.
// Related: replay_wait.go -- repeats the question until the store covers them.
package ribevents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// ReplaySource identifies a physical ingress and its last required UPDATE.
// An ingress's serial read loop makes this a causal position for that ingress.
type ReplaySource struct {
	NetworkInstance string     `json:"network-instance,omitempty"`
	Address         netip.Addr `json:"address"`
	PeerOwner       uint64     `json:"peer-owner,string"`
	ConnectionID    uint64     `json:"connection-id,string"`
	MessageID       uint64     `json:"msg-id,string"`
}

// ReplaySourceProgressArgument selects the projection-only replay command.
const ReplaySourceProgressArgument = "source-progress"

// ReplaySourceProgress answers whether every requested ingress is covered.
// Covered is always present in the producer's response. When it is false, Behind
// holds the position in the request of each source that is not covered.
type ReplaySourceProgress struct {
	Covered *bool `json:"covered"`
	Behind  []int `json:"behind,omitempty"`
}

// ReplaySourceBatchMax bounds one source-progress projection near 120 KiB.
const ReplaySourceBatchMax = 1024

// ErrReplayStoreAbsent distinguishes an unregistered command from a configured
// store's refused or incompatible answer.
var ErrReplayStoreAbsent = errors.New("receive-store replay command is not registered")

// replayStoreUnserved reports whether err is the dispatcher's refusal of
// ReplayRoutesCommand because no running plugin serves it (forwardRefusal in
// plugin/dispatch writes it): no store is configured, or the configured one is
// stopped and its commands were released. Both dispatch transports carry the
// refusal as text, so the text is read. A registered store that refuses its
// arguments says something else, and so does the refusal of a store whose
// process stopped while its commands are still registered (stoppedPluginRefusal).
func replayStoreUnserved(err error) bool {
	return strings.Contains(err.Error(), `the command "`+ReplayRoutesCommand+`" is not available: `)
}

// ReadReplaySourceProgress asks the actual receive store before any relay is
// admitted. Only a positive reply to every finite batch covers these sources.
func ReadReplaySourceProgress(ctx context.Context, dispatch ReplayDispatch, destination string, sources []ReplaySource) (bool, error) {
	for batch := range slices.Chunk(sources, ReplaySourceBatchMax) {
		behind, err := askReplaySourceBatch(ctx, dispatch, destination, batch)
		if err != nil {
			return false, err
		}
		if len(behind) > 0 {
			return false, nil
		}
	}
	return true, nil
}

// behindReplaySources asks the same question for every batch and returns the
// sources the receive store does not cover yet.
func behindReplaySources(ctx context.Context, dispatch ReplayDispatch, destination string, sources []ReplaySource) ([]ReplaySource, error) {
	var behind []ReplaySource
	for batch := range slices.Chunk(sources, ReplaySourceBatchMax) {
		late, err := askReplaySourceBatch(ctx, dispatch, destination, batch)
		if err != nil {
			return nil, err
		}
		behind = append(behind, late...)
	}
	return behind, nil
}

// askReplaySourceBatch asks about one batch of at most ReplaySourceBatchMax
// sources and returns the ones that are not covered.
func askReplaySourceBatch(ctx context.Context, dispatch ReplayDispatch, destination string, batch []ReplaySource) ([]ReplaySource, error) {
	payload, err := json.Marshal(batch)
	if err != nil {
		return nil, fmt.Errorf("encode replay source progress: %w", err)
	}
	status, data, err := dispatch(ctx, ReplayRoutesCommand, destination, "0", ReplaySourceProgressArgument, string(payload))
	if err != nil {
		if replayStoreUnserved(err) {
			return nil, ErrReplayStoreAbsent
		}
		return nil, err
	}
	if status != "done" {
		return nil, fmt.Errorf("replay source progress answered status %q, want done", status)
	}
	var progress ReplaySourceProgress
	if err := json.Unmarshal(data, &progress); err != nil {
		return nil, fmt.Errorf("decode replay source progress: %w", err)
	}
	if progress.Covered == nil {
		return nil, errors.New("receive store omitted replay source progress")
	}
	if *progress.Covered {
		return nil, nil
	}
	if len(progress.Behind) == 0 {
		return batch, nil // The store names none of them, so none is confirmed.
	}
	behind := make([]ReplaySource, 0, len(progress.Behind))
	for _, position := range progress.Behind {
		if position < 0 {
			return nil, fmt.Errorf("receive store named replay source %d of %d", position, len(batch))
		}
		if position >= len(batch) {
			return nil, fmt.Errorf("receive store named replay source %d of %d", position, len(batch))
		}
		behind = append(behind, batch[position])
	}
	return behind, nil
}
