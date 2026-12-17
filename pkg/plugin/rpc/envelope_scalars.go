// Design: docs/architecture/api/ipc_protocol.md -- the envelope scalars an answer states after its rows
// Related: collapse.go -- CollapseRecordsScalars, the document that carries them beside the rows
// Related: answer_write.go -- WriteRecordAnswerFinal, the streamed answer whose terminator carries them
// Related: message.go -- AnswerKindSummary, the terminator kind that carries them on the wire

package rpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// EnvelopeScalar is one key an answer's envelope carries beside its rows: a
// counter of them, or another fact the producer knows only once the walk has
// ended. Key is a kebab-case name, as every JSON key Ze answers is. Value is
// one JSON scalar (a number, a string, a boolean or null), never an object or
// an array.
//
// A collapsed answer carries each one in its document, after the rows; a
// streamed one carries them all on its terminator (AnswerKindSummary), so both
// state the same keys (CollapseRecordsScalars).
type EnvelopeScalar struct {
	Key   string
	Value json.RawMessage
}

// Bounds for envelope scalars carried on an answer. Both the producer check
// (CheckEnvelopeScalars) and the wire reader (parseEnvelopeScalars) enforce
// these limits so an untrusted peer cannot exhaust memory or quadratic
// duplicate-key scanning on a summary terminator.
const (
	// EnvelopeScalarsMax bounds how many envelope scalars one answer may state
	// beside its rows.
	EnvelopeScalarsMax = 64

	// EnvelopeScalarKeyLenMax bounds the byte length of one envelope scalar key.
	EnvelopeScalarKeyLenMax = 128
)

// ErrEnvelopeScalar is what an envelope scalar no document can carry earns: a
// key that is not kebab-case or exceeds EnvelopeScalarKeyLenMax, more than
// EnvelopeScalarsMax scalars, a key the rows, the rejected rows or another
// scalar already hold, or a value that is not one JSON scalar.
var ErrEnvelopeScalar = errors.New("answer envelope scalar cannot stand beside the rows")

// CheckEnvelopeScalars refuses scalars no document can carry. envelope is the
// key the rows go under, empty while it is not known (a terminator read before
// its collapse).
func CheckEnvelopeScalars(envelope string, scalars []EnvelopeScalar) error {
	if len(scalars) > EnvelopeScalarsMax {
		return fmt.Errorf("%w: %d scalars exceeds maximum %d", ErrEnvelopeScalar, len(scalars), EnvelopeScalarsMax)
	}
	for i := range scalars {
		key := scalars[i].Key
		if len(key) > EnvelopeScalarKeyLenMax {
			return fmt.Errorf("%w: the key %q exceeds maximum length %d", ErrEnvelopeScalar, truncate(key, 40), EnvelopeScalarKeyLenMax)
		}
		if !envelopeScalarKey(key) {
			return fmt.Errorf("%w: the key %q is not lowercase letters, digits and hyphens", ErrEnvelopeScalar, truncate(key, 40))
		}
		switch key {
		case envelope, AnswerErrorsKey:
			return fmt.Errorf("%w: the key %q holds rows", ErrEnvelopeScalar, key)
		}
		for j := range i {
			if scalars[j].Key == key {
				return fmt.Errorf("%w: the key %q is stated twice", ErrEnvelopeScalar, key)
			}
		}
		if !json.Valid(scalars[i].Value) {
			return fmt.Errorf("%w: the value of %q is not JSON", ErrEnvelopeScalar, key)
		}
		switch bytes.TrimSpace(scalars[i].Value)[0] {
		case '{', '[':
			return fmt.Errorf("%w: the value of %q is a collection", ErrEnvelopeScalar, key)
		}
	}
	return nil
}

// envelopeScalarKey reports whether key is a kebab-case name, which a document
// spells between quotes with nothing to escape.
func envelopeScalarKey(key string) bool {
	if key == "" {
		return false
	}
	for i := range len(key) {
		switch c := key[i]; {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		case c == '-':
		default:
			return false
		}
	}
	return true
}

// appendEnvelopeScalars appends the members of scalars, each `"key":value`,
// with a comma between two. The caller MUST have passed them through
// CheckEnvelopeScalars and writes the object around them.
func appendEnvelopeScalars(buf []byte, scalars []EnvelopeScalar) []byte {
	for i := range scalars {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(append(append(buf, '"'), scalars[i].Key...), '"', ':')
		buf = append(buf, bytes.TrimSpace(scalars[i].Value)...)
	}
	return buf
}

// AppendScalarsObject appends scalars to buf as one JSON object, in the order
// the producer stated them: the form a reader writes after rows it rendered one
// at a time, where no document is left to carry them. envelope is the key the
// rows go under, which no scalar may name; what CollapseRecordsScalars refuses
// is refused here, and buf is then returned as it came. The caller MUST hand at
// least one scalar.
func AppendScalarsObject(buf []byte, envelope string, scalars []EnvelopeScalar) ([]byte, error) {
	if len(scalars) == 0 {
		return buf, fmt.Errorf("%w: no scalar stated", ErrEnvelopeScalar)
	}
	if err := CheckEnvelopeScalars(envelope, scalars); err != nil {
		return buf, err
	}
	return append(appendEnvelopeScalars(append(buf, '{'), scalars), '}'), nil
}

// parseEnvelopeScalars reads the object a summary terminator carries, keeping
// the order of its keys. An object that holds none, exceeds EnvelopeScalarsMax,
// or carries a key longer than EnvelopeScalarKeyLenMax is refused.
func parseEnvelopeScalars(object []byte) ([]EnvelopeScalar, error) {
	decoder := json.NewDecoder(bytes.NewReader(object))
	opening, err := decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("answer envelope scalars: %w", err)
	}
	if opening != json.Delim('{') {
		return nil, errors.New("answer envelope scalars are not a JSON object")
	}
	var scalars []EnvelopeScalar
	for decoder.More() {
		if len(scalars) >= EnvelopeScalarsMax {
			return nil, fmt.Errorf("%w: more than %d scalars", ErrEnvelopeScalar, EnvelopeScalarsMax)
		}
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("answer envelope scalars: %w", err)
		}
		key, isText := token.(string)
		if !isText {
			return nil, errors.New("answer envelope scalars hold a key that is not text")
		}
		if len(key) > EnvelopeScalarKeyLenMax {
			return nil, fmt.Errorf("%w: the key %q exceeds maximum length %d", ErrEnvelopeScalar, truncate(key, 40), EnvelopeScalarKeyLenMax)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("answer envelope scalar %q: %w", truncate(key, 40), err)
		}
		scalars = append(scalars, EnvelopeScalar{Key: key, Value: value})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("answer envelope scalars: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("answer envelope scalars carry bytes past their object")
	}
	if len(scalars) == 0 {
		return nil, errors.New("answer envelope scalars hold no key")
	}
	if err := CheckEnvelopeScalars("", scalars); err != nil {
		return nil, err
	}
	return scalars, nil
}

// EnvelopeScalars reports the keys the answer's envelope carries beside its
// rows, as its terminator stated them. It is empty for an answer that states
// none, for one whose document carries them itself (AnswerTypeDocument), and
// when no terminator arrived. MUST be read after the range over Records has
// returned.
func (a *Answer) EnvelopeScalars() []EnvelopeScalar {
	if a.terminator == nil {
		return nil
	}
	return a.terminator.Scalars
}

// AppendAnswerSummary appends the terminator of a streamed answer whose envelope
// carries scalars (#<id> sum <count> <faults> <n>:<message> <n>:<warnings>
// <n>:<scalars>) to buf and returns the extended slice. Newline is NOT appended.
//
// Its first three fields are AppendAnswerTerminator's. warnings is the warning
// lines as a compact JSON array of strings: empty when the command states no
// warning, and `[]` when it states one with no line. The last field is scalars
// as one JSON object, in the order the producer stated them. The caller MUST
// hand at least one scalar: an answer that states none ends on
// AnswerKindTerminator or AnswerKindWarning, and a reader refuses an empty
// object.
func AppendAnswerSummary(buf []byte, id, count, faults uint64, message, warnings string, scalars []EnvelopeScalar) []byte {
	buf = appendAnswerEnd(buf, id, AnswerKindSummary, count, faults, message)
	buf = append(buf, ' ')
	buf = appendCountedText(buf, warnings)
	buf = append(buf, ' ')
	object := append(appendEnvelopeScalars([]byte{'{'}, scalars), '}')
	return appendCountedBytes(buf, object)
}

// parseAnswerSummary reads the terminator AppendAnswerSummary writes: the
// terminator's fields, the warning lines, and the scalars. An empty warning
// field states no warning, and an array states one, its lines possibly none.
func parseAnswerSummary(payload []byte) (AnswerTail, error) {
	var b textbuf.Buffer
	b.Adopt(payload)
	tail, err := readTerminatorFields(&b)
	if err != nil {
		return AnswerTail{}, err
	}
	if err := readFieldSpace(&b); err != nil {
		return AnswerTail{}, fmt.Errorf("answer summary message: %w", err)
	}
	warnings, err := b.ReadCountedBytes()
	if err != nil {
		return AnswerTail{}, fmt.Errorf("answer summary warning lines: %w", wrapCountedError(err, b.RestBytes()))
	}
	if err := readFieldSpace(&b); err != nil {
		return AnswerTail{}, fmt.Errorf("answer summary warning lines: %w", err)
	}
	scalars, err := b.ReadCountedBytes()
	if err != nil {
		return AnswerTail{}, fmt.Errorf("answer summary envelope scalars: %w", wrapCountedError(err, b.RestBytes()))
	}
	if !b.EOF() {
		rest := b.RestBytes()
		return AnswerTail{}, fmt.Errorf("answer summary carries %d bytes past its last field: %q", len(rest), truncateBytes(rest, 40))
	}
	if len(warnings) > 0 {
		parsed, err := parseAnswerWarningLines("answer summary", warnings)
		if err != nil {
			return AnswerTail{}, err
		}
		tail.Warning = true
		tail.Warnings = parsed
	}
	if tail.Scalars, err = parseEnvelopeScalars(scalars); err != nil {
		return AnswerTail{}, err
	}
	return tail, nil
}
