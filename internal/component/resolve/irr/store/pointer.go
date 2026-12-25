// Design: docs/architecture/irr-owner.md -- the pointer, binding, interest and generation values
// Related: dataset.go -- the dataset value a pointer names
// Related: notice.go -- the notices sent after a pointer changes
//
// The irr plugin writes the pointer, the binding and the generation, and each
// consumer writes its own interest key. Both sides read them through these
// types, so the JSON spelling is declared once.

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

// InterestNamesMax bounds the names one interest key holds, AS-SETs and AS
// numbers together. A consumer enforcing more is refused at the owner, which
// reads the key as unreadable rather than fetching an unbounded list.
const InterestNamesMax = 65_536

// Named refusals of a stored pointer, binding or interest value. A caller
// reads each one as "nothing stored", never as an empty value.
var (
	ErrPointerMalformed  = errors.New("irr/store: stored AS-SET pointer is malformed")
	ErrBindingMalformed  = errors.New("irr/store: stored ASN binding is malformed")
	ErrInterestMalformed = errors.New("irr/store: stored interest is malformed")
	ErrInterestTooLarge  = errors.New("irr/store: stored interest names too many sets")
)

// The refusals of ReferenceASSet. Each text states the form wanted, for the
// message the operator reads.
var (
	ErrReferenceForm = errors.New("not an AS-SET name: write parts joined by single colons, each an AS number " +
		"such as AS64500 or a name starting with AS-, and at least one name starting with AS-")
	ErrReferenceTooLong = errors.New("the AS-SET name is too long: at most 255 characters")
)

// ASSetName returns the one spelling of an AS-SET name every key uses: upper
// case, so a consumer that configured "AS-Foo" and an operator who typed
// "AS-FOO" name one dataset and one pointer rather than two copies fetched on
// two schedules. The owner and every consumer pass a configured or typed name
// through this before forming a key. A name the store cannot key is refused.
func ASSetName(name string) (string, error) {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if err := validateName(upper); err != nil {
		return "", err
	}
	return upper, nil
}

// The parts of ReferenceASSetPattern. Case is spelled out rather than folded
// with (?i): folding also admits U+017F, which is an s to RE2 and to
// strings.ToUpper, and is no character of an AS-SET name.
const (
	// asNumberPattern is AS1 to AS4294967295 with no leading zero. The ten-digit
	// alternatives bound the value to 32 bits, which a digit count cannot.
	asNumberPattern = `[Aa][Ss](?:[1-9][0-9]{0,8}` +
		`|[1-3][0-9]{9}` +
		`|4[01][0-9]{8}` +
		`|42[0-8][0-9]{7}` +
		`|429[0-3][0-9]{6}` +
		`|4294[0-8][0-9]{5}` +
		`|42949[0-5][0-9]{4}` +
		`|429496[0-6][0-9]{3}` +
		`|4294967[01][0-9]{2}` +
		`|42949672[0-8][0-9]` +
		`|429496729[0-5])`
	// setNamePattern is a name starting with AS-, in the characters
	// irr.ValidateASSetName takes, with no "..", which no key can hold.
	setNamePattern = `[Aa][Ss]-(?:\.?[0-9A-Za-z_-])+\.?`
	// sourcePattern is one registry source and its double colon (RIPE::). A
	// source never starts with AS, so AS64500::AS-X, a colon typed twice, is
	// not read as one.
	sourcePattern = `(?:[B-Zb-z][0-9A-Za-z_-]*|[Aa](?:[0-9A-RT-Za-rt-z_-][0-9A-Za-z_-]*)?)::`
)

// ReferenceASSetPattern is the form of an AS-SET named in a filter reference,
// as a filter declaration's NamePattern: RE2, anchored by whoever compiles it.
// RFC 2622 Section 5: "A hierarchical set name is a sequence of set names and
// AS numbers separated by colons ":"." and "At least one component of such a
// name must be an actual set name (i.e. start with one of the prefixes above)."
// Ze adds two forms: an AS number alone, the name it stores for an AS with no
// registered set, and one registry source in front.
//
// The pattern does not bound the length. ReferenceASSet does, so a name over
// 255 characters matches here and is refused there.
const ReferenceASSetPattern = asNumberPattern +
	`|(?:` + sourcePattern + `)?(?:` + asNumberPattern + `:)*` + setNamePattern +
	`(?::(?:` + asNumberPattern + `|` + setNamePattern + `))*`

var referenceASSet = regexp.MustCompile(`^(?:` + ReferenceASSetPattern + `)$`)

// referenceASSetMax bounds a referenced name in bytes. The name is one segment
// of the keys the owner writes, and the daemon's store keeps a segment as one
// file or directory name, which holds 255 bytes: a longer one is never stored.
const referenceASSetMax = 255

// ReferenceASSet returns the ASSetName spelling of an AS-SET an operator names
// in a filter reference, or refuses a name without the form
// ReferenceASSetPattern states. It is stricter than ASSetName, which also takes
// a bare number and a name that does not start with AS-.
func ReferenceASSet(name string) (string, error) {
	if len(name) > referenceASSetMax {
		return "", fmt.Errorf("%w, and this one has %d", ErrReferenceTooLong, len(name))
	}
	if !referenceASSet.MatchString(name) {
		return "", fmt.Errorf("%q is %w", name, ErrReferenceForm)
	}
	return ASSetName(name)
}

// Pointer is the value of meta/irr-set/{as-set}: which dataset is enforced for
// the set now. Server is the key form DatasetServer gives, Generation the
// value meta/irr-generation took for this write, Digest the hex SHA-256 the
// dataset ends with. The owner writes it only after the dataset it names.
type Pointer struct {
	Server     string `json:"server"`
	Generation uint32 `json:"generation"`
	Digest     string `json:"digest"`
}

// PointerKey returns the state key of the pointer of asSet, which MUST be an
// ASSetName answer.
func PointerKey(asSet string) string {
	return zefs.KeyIRRSet.Key(asSet)
}

// DatasetKey returns the key of the dataset the pointer names for asSet: its
// server, the set and its digest. The pointer already holds the server in its
// key form, so the key is formed without normalising it again. The digest in
// the key is what makes each stored value's key its own: a write of another
// value never lands on the key a pointer names.
func (p Pointer) DatasetKey(asSet string) string {
	return zefs.KeyIRRDataset.Key(datasetServerKeySegment(p.Server), asSet, p.Digest)
}

// EncodePointer returns the stored form of p.
func EncodePointer(p Pointer) ([]byte, error) {
	return json.Marshal(p)
}

// DecodePointer reads a stored pointer. A value with no server, a server no
// dataset key can carry, a zero generation or a digest that is not 64 hex
// digits is refused.
func DecodePointer(value []byte) (Pointer, error) {
	var p Pointer
	if err := json.Unmarshal(value, &p); err != nil {
		return Pointer{}, fmt.Errorf("%w: %w", ErrPointerMalformed, err)
	}
	if p.Server == "" {
		return Pointer{}, fmt.Errorf("%w: no server", ErrPointerMalformed)
	}
	// The server is a segment of the dataset key the pointer names
	// (DatasetKey), and zefs.KeyEntry.Key panics on a segment holding "..": a
	// stored value never reaches that panic. No server key form holds '/'
	// (DatasetServer), which DatasetKeyASSet relies on to split a key.
	if strings.Contains(p.Server, "..") {
		return Pointer{}, fmt.Errorf("%w: server %q holds \"..\"", ErrPointerMalformed, p.Server)
	}
	if strings.Contains(p.Server, "/") {
		return Pointer{}, fmt.Errorf("%w: server %q holds '/'", ErrPointerMalformed, p.Server)
	}
	if p.Generation == 0 {
		return Pointer{}, fmt.Errorf("%w: generation 0", ErrPointerMalformed)
	}
	if !isHexDigest(p.Digest) {
		return Pointer{}, fmt.Errorf("%w: digest %q", ErrPointerMalformed, p.Digest)
	}
	return p, nil
}

// isHexDigest reports whether digest is a lower-case hex SHA-256.
func isHexDigest(digest string) bool {
	if len(digest) != 2*datasetDigest {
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

// Binding is the value of meta/irr-asn/{asn}: the AS-SET the owner queries for
// a bare AS number. PeeringDB named it, or PeeringDB held none or did not
// answer with nothing bound, and the set is the literal AS<asn>.
// PeeringDBURL is the endpoint that was asked; the owner asks again when it is
// not system peeringdb url.
type Binding struct {
	ASSet        string    `json:"as-set"`
	PeeringDBURL string    `json:"peeringdb-url"`
	DiscoveredAt time.Time `json:"discovered-at"`
	// Unconfirmed is true when PeeringDB did not answer, so nobody knows
	// whether it names a set for the AS number. A stored value omits it when
	// false: a binding without the member was answered.
	Unconfirmed bool `json:"unconfirmed,omitempty"`
}

// BindingKey returns the state key of the binding of asn.
func BindingKey(asn uint32) string {
	return zefs.KeyIRRASN.Key(textbuf.StringUint32(asn))
}

// EncodeBinding returns the stored form of b, its time in UTC.
func EncodeBinding(b Binding) ([]byte, error) {
	b.DiscoveredAt = b.DiscoveredAt.UTC().Truncate(time.Second)
	return json.Marshal(b)
}

// DecodeBinding reads a stored binding. A binding naming a set the store
// cannot key is refused; its AS-SET comes back in ASSetName form.
func DecodeBinding(value []byte) (Binding, error) {
	var b Binding
	if err := json.Unmarshal(value, &b); err != nil {
		return Binding{}, fmt.Errorf("%w: %w", ErrBindingMalformed, err)
	}
	set, err := ASSetName(b.ASSet)
	if err != nil {
		return Binding{}, fmt.Errorf("%w: %w", ErrBindingMalformed, err)
	}
	b.ASSet = set
	return b, nil
}

// Interest is the value of meta/irr-interest/{consumer}: the AS-SETs and bare
// AS numbers one consumer enforces. The owner fetches the union of every
// consumer's interest.
type Interest struct {
	ASSets []string `json:"as-sets"`
	ASNs   []uint32 `json:"asns"`
}

// interestKey returns the state key of consumer's interest.
func interestKey(consumer string) string {
	return zefs.KeyIRRInterest.Key(consumer)
}

// InterestPrefix is the listing prefix of every consumer's interest key.
const InterestPrefix = "meta/irr-interest/"

// PointerPrefix, BindingPrefix and DatasetPrefix are the listing prefixes of
// every pointer, every binding and every dataset.
const (
	PointerPrefix = "meta/irr-set/"
	BindingPrefix = "meta/irr-asn/"
	DatasetPrefix = "meta/irr-data/"
)

// GenerationKey is the state key of the generation counter.
func GenerationKey() string {
	return zefs.KeyIRRGeneration.Key()
}

// EncodeInterest returns the stored form of in, its AS-SETs in ASSetName form.
// More than InterestNamesMax names, or a set the store cannot key, is refused.
func EncodeInterest(in Interest) ([]byte, error) {
	normalised, err := normaliseInterest(in)
	if err != nil {
		return nil, err
	}
	return json.Marshal(normalised)
}

// DecodeInterest reads a stored interest, refusing one over InterestNamesMax
// or naming a set the store cannot key. Its AS-SETs come back in ASSetName
// form.
func DecodeInterest(value []byte) (Interest, error) {
	var in Interest
	if err := json.Unmarshal(value, &in); err != nil {
		return Interest{}, fmt.Errorf("%w: %w", ErrInterestMalformed, err)
	}
	return normaliseInterest(in)
}

// normaliseInterest bounds in and writes its sets in ASSetName form.
func normaliseInterest(in Interest) (Interest, error) {
	if len(in.ASSets)+len(in.ASNs) > InterestNamesMax {
		return Interest{}, fmt.Errorf("%w: %d AS-SETs and %d AS numbers, over %d",
			ErrInterestTooLarge, len(in.ASSets), len(in.ASNs), InterestNamesMax)
	}
	out := Interest{ASSets: make([]string, 0, len(in.ASSets)), ASNs: append([]uint32(nil), in.ASNs...)}
	for _, name := range in.ASSets {
		set, err := ASSetName(name)
		if err != nil {
			return Interest{}, fmt.Errorf("%w: %w", ErrInterestMalformed, err)
		}
		out.ASSets = append(out.ASSets, set)
	}
	return out, nil
}
