// Design: docs/architecture/config/yang-config-design.md -- Address-group dataset-stored notice
// Related: pointer.go -- pointer written before emitting a notice
// Related: consumer.go -- consumer reads triggered by DatasetNotice

package policygroup

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/events"
)

// OwnerPlugin is the registered name of the sourced address-group owner plugin.
const OwnerPlugin = "address-group"

// NoticeNamespace and EventDatasetStored name the event the address-group owner
// emits after each pointer write or removal. Consumers subscribe at startup
// stage 5 and read the store on OnStarted so notices emitted in between are
// not lost.
const (
	NoticeNamespace    = "address-group"
	EventDatasetStored = "dataset-stored"
)

// DatasetNotice is the JSON payload of address-group/dataset-stored.
type DatasetNotice struct {
	Group      string `json:"group"`
	Generation uint32 `json:"generation"`
	Digest     string `json:"digest,omitempty"`
	Removed    bool   `json:"removed,omitempty"`
}

// DatasetStored is the registered event handle for address-group/dataset-stored.
var DatasetStored = events.Register[*DatasetNotice](NoticeNamespace, EventDatasetStored)

// EncodeDatasetNotice validates n and returns its JSON string payload for
// EmitEvent. It refuses an invalid group name or generation 0.
func EncodeDatasetNotice(n DatasetNotice) (string, error) {
	if err := validateDatasetNotice(n); err != nil {
		return "", err
	}
	data, err := json.Marshal(n)
	if err != nil {
		return "", fmt.Errorf("policygroup: encode dataset notice: %w", err)
	}
	return string(data), nil
}

// DecodeDatasetNotice decodes a JSON dataset-stored event payload. It refuses
// malformed JSON, an invalid group name, or generation 0.
func DecodeDatasetNotice(event string) (DatasetNotice, error) {
	var notice DatasetNotice
	if err := json.Unmarshal([]byte(event), &notice); err != nil {
		return DatasetNotice{}, fmt.Errorf("policygroup: dataset notice: %w", err)
	}
	if err := validateDatasetNotice(notice); err != nil {
		return DatasetNotice{}, err
	}
	return notice, nil
}

func validateDatasetNotice(n DatasetNotice) error {
	if !ValidName(n.Group) {
		return fmt.Errorf("policygroup: dataset notice: invalid group name %q", n.Group)
	}
	if n.Generation == 0 {
		return errors.New("policygroup: dataset notice: generation 0")
	}
	return nil
}
