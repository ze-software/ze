// Design: docs/architecture/config/yang-config-design.md -- Stored address-group pointer and state keys
// Related: dataset.go -- binary dataset value referenced by a Pointer
// Related: notice.go -- event emitted after a Pointer changes
// Related: consumer.go -- consumer reads over Pointer and generation keys

package policygroup

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/pkg/zefs"
)

// Listing prefixes for sourced address-group keys in the daemon state store.
const (
	PointerPrefix   = "meta/address-group/set/"
	DNSAnswerPrefix = "meta/address-group/dns/"
	HistoryPrefix   = "meta/address-group/history/"
)

// ErrPointerMalformed is returned when a stored address-group pointer cannot
// be decoded or violates its structural invariants.
var ErrPointerMalformed = errors.New("policygroup: stored address-group pointer is malformed")

// Pointer is the JSON value stored at meta/address-group/set/{group}. It names
// the currently enforced dataset digest, the source identity that produced it,
// the monotonic generation raised for the write, and HTTP/DNS operational
// metadata. When Removed is true, Pointer is a durable clear tombstone with an
// empty Digest.
type Pointer struct {
	Group            string            `json:"group"`
	Source           SourceIdentity    `json:"source"`
	SubSourceDigests map[string]string `json:"sub-source-digests,omitempty"`
	Digest           string            `json:"digest,omitempty"`
	Generation       uint32            `json:"generation"`
	Removed          bool              `json:"removed,omitempty"`
	ETag             string            `json:"etag,omitempty"`
	LastModified     string            `json:"last-modified,omitempty"`
	FetchedAt        time.Time         `json:"fetched-at,omitzero"`
	ValidatedAt      time.Time         `json:"validated-at,omitzero"`
	StaleSince       time.Time         `json:"stale-since,omitzero"`
	UnparsedLines    int               `json:"unparsed-lines,omitempty"`
	FirstBadLine     string            `json:"first-bad-line,omitempty"`
	LastOutcome      string            `json:"last-outcome,omitempty"`
	LastError        string            `json:"last-error,omitempty"`
}

// DatasetKey returns the state key of the dataset p names, or "" when p is a
// removal tombstone without a dataset digest.
func (p *Pointer) DatasetKey() string {
	if p == nil {
		return ""
	}
	if p.Removed {
		return ""
	}
	if p.Digest == "" {
		return ""
	}
	return zefs.KeyAddressGroupDataset.Key(p.Group, p.Digest)
}

// PointerKey returns the state key of group's pointer. group MUST pass ValidName.
func PointerKey(group string) string {
	return zefs.KeyAddressGroupSet.Key(group)
}

// GenerationKey returns the state key of the address-group generation counter.
func GenerationKey() string {
	return zefs.KeyAddressGroupGeneration.Key()
}

// DNSAnswerKey returns the state key for one DNS name and family of group.
func DNSAnswerKey(group, name, family string) string {
	return zefs.KeyAddressGroupDNS.Key(group, name, family)
}

// HistoryKey returns the state key for group's bounded membership change log.
func HistoryKey(group string) string {
	return zefs.KeyAddressGroupHistory.Key(group)
}

// EncodePointer validates p and returns its JSON-encoded stored form.
func EncodePointer(p *Pointer) ([]byte, error) {
	if err := validatePointer(p); err != nil {
		return nil, err
	}
	return json.Marshal(p)
}

// DecodePointer decodes and validates a stored pointer value. It refuses a
// zero generation, an invalid group name, an invalid source identity, a
// non-removed pointer without a 64 lower-case hex digest, or a removed pointer
// carrying a non-empty digest.
func DecodePointer(data []byte) (Pointer, error) {
	var p Pointer
	if err := json.Unmarshal(data, &p); err != nil {
		return Pointer{}, fmt.Errorf("%w: %w", ErrPointerMalformed, err)
	}
	if err := validatePointer(&p); err != nil {
		return Pointer{}, err
	}
	return p, nil
}

func validatePointer(p *Pointer) error {
	if p == nil {
		return fmt.Errorf("%w: nil pointer", ErrPointerMalformed)
	}
	if !ValidName(p.Group) {
		return fmt.Errorf("%w: invalid group name %q", ErrPointerMalformed, p.Group)
	}
	if len(p.Group) > datasetNameMax {
		return fmt.Errorf("%w: group name is %d bytes", ErrPointerMalformed, len(p.Group))
	}
	if p.Source.IsPartial() {
		return fmt.Errorf("%w: stored pointer for %s cannot carry a partial source identity", ErrPointerMalformed, p.Group)
	}
	if !p.Source.Valid() {
		return fmt.Errorf("%w: invalid source identity for %s", ErrPointerMalformed, p.Group)
	}
	for k, v := range p.SubSourceDigests {
		if k == "" {
			return fmt.Errorf("%w: empty sub-source digest key for %s", ErrPointerMalformed, p.Group)
		}
		if v == "" {
			return fmt.Errorf("%w: empty sub-source digest value for %s/%s", ErrPointerMalformed, p.Group, k)
		}
	}
	if p.Generation == 0 {
		return fmt.Errorf("%w: generation 0 for %s", ErrPointerMalformed, p.Group)
	}
	if p.Removed {
		if p.Digest != "" {
			return fmt.Errorf("%w: removed pointer for %s carries digest %q", ErrPointerMalformed, p.Group, p.Digest)
		}
		return nil
	}
	if !isHexDigest(p.Digest) {
		return fmt.Errorf("%w: invalid digest %q for %s", ErrPointerMalformed, p.Digest, p.Group)
	}
	return nil
}

// isHexDigest reports whether digest is a 64-character lower-case hex SHA-256.
func isHexDigest(digest string) bool {
	if len(digest) != 2*datasetDigestLen {
		return false
	}
	for i := range len(digest) {
		c := digest[i]
		if c >= '0' && c <= '9' {
			continue
		}
		if c >= 'a' && c <= 'f' {
			continue
		}
		return false
	}
	return true
}
