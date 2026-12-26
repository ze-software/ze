// Design: docs/architecture/api/process-protocol.md -- optional network-instance wire contract
// Related: types.go -- BGP plugin RPC and callback carriers using checkWireNetworkInstance

package rpc

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// NetworkInstanceLabelMax is the maximum length in bytes of a wire
// network-instance label, matching YANG network-instance-label (1..15 bytes;
// Linux IFNAMSIZ minus NUL).
const NetworkInstanceLabelMax = 15

const (
	defaultNetworkInstanceWire   = "default"
	networkInstanceJSONKey       = "network-instance"
	sourceNetworkInstanceJSONKey = "source-network-instance"
)

var (
	errNetworkInstanceEmpty = opererr.New(
		"network-instance must not be empty; omit the field for the default network instance",
		"an absent field means the default network instance, and an empty or null value names no instance",
		"omit network-instance for the default network instance, or set it to a configured network instance name",
	)
	errSourceNetworkInstanceEmpty = opererr.New(
		"source-network-instance must not be empty; omit the field for the default network instance",
		"an absent field means the default network instance, and an empty or null value names no instance",
		"omit source-network-instance for the default network instance, or set it to a configured network instance name",
	)
)

// ValidateNetworkInstance checks a programmatic network-instance name on both
// DirectBridge and wire paths. Empty string means the default network instance
// and allocates nothing. Non-empty names must satisfy network-instance-label
// (1..15 bytes, starting with [a-zA-Z0-9_], continuing with [a-zA-Z0-9_.-], with
// no consecutive dots).
func ValidateNetworkInstance(name string) error {
	if name == "" {
		return nil
	}
	return validateNetworkInstanceLabel(networkInstanceJSONKey, name)
}

// NormalizeWireNetworkInstance validates name and maps "default" to "" so
// default-instance values stay zero-valued and omitempty omits them on encode.
// Empty string passes through as "" with zero allocations.
func NormalizeWireNetworkInstance(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	if err := validateNetworkInstanceLabel(networkInstanceJSONKey, name); err != nil {
		return "", err
	}
	if name == defaultNetworkInstanceWire {
		return "", nil
	}
	return name, nil
}

var jsonUnicodeEscape = []byte(`\u`)

// checkWireNetworkInstance validates an optional "network-instance" key in a
// raw JSON object payload. Absent decodes as "" (default); "default" normalizes
// to ""; explicit "", null, non-string, overlong (>15 bytes), or invalid label
// syntax is refused with an operator error.
func checkWireNetworkInstance(data []byte) (string, error) {
	return checkWireNetworkInstanceKey(data, networkInstanceJSONKey)
}

// checkWireNetworkInstanceKey validates an optional network-instance key named
// key in a raw JSON object payload.
func checkWireNetworkInstanceKey(data []byte, key string) (string, error) {
	if !mayContainJSONKey(data, key) {
		return "", nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	return checkWireNetworkInstanceFields(fields, key)
}

// checkWireNetworkInstanceFields validates an optional network-instance key
// from an already-decoded raw JSON field map.
func checkWireNetworkInstanceFields(fields map[string]json.RawMessage, key string) (string, error) {
	if raw, present := fields[key]; present {
		return checkWireNetworkInstanceRaw(raw, key)
	}
	for fieldKey, raw := range fields {
		if strings.EqualFold(fieldKey, key) {
			return checkWireNetworkInstanceRaw(raw, key)
		}
	}
	return "", nil
}

// mayContainJSONKey reports whether raw JSON data could contain an object key
// matching lowerKey (ASCII lowercase), either literally (any ASCII case) or
// via a JSON \uXXXX escape. Returns false with zero heap allocations on the
// common default-instance path where the key is absent.
func mayContainJSONKey(data []byte, lowerKey string) bool {
	if bytes.Contains(data, jsonUnicodeEscape) {
		return true
	}
	return containsASCIIFold(data, lowerKey)
}

func containsASCIIFold(data []byte, lowerKey string) bool {
	n := len(lowerKey)
	if n == 0 {
		return true
	}
	if len(data) < n {
		return false
	}
	first := lowerKey[0]
	limit := len(data) - n
	for i := 0; i <= limit; i++ {
		if asciiLowerByte(data[i]) != first {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			if asciiLowerByte(data[i+j]) != lowerKey[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// checkWireNetworkInstanceRaw validates the raw JSON value of an explicitly
// present network-instance key.
func checkWireNetworkInstanceRaw(raw json.RawMessage, key string) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", errWireNetworkInstanceEmpty(key)
	}
	if bytes.Equal(trimmed, []byte(jsonNull)) {
		return "", errWireNetworkInstanceEmpty(key)
	}
	var name string
	if err := json.Unmarshal(trimmed, &name); err != nil {
		return "", errWireNetworkInstanceEmpty(key)
	}
	if name == "" {
		return "", errWireNetworkInstanceEmpty(key)
	}
	if err := validateNetworkInstanceLabel(key, name); err != nil {
		return "", err
	}
	if name == defaultNetworkInstanceWire {
		return "", nil
	}
	return name, nil
}

func errWireNetworkInstanceEmpty(key string) error {
	if key == sourceNetworkInstanceJSONKey {
		return errSourceNetworkInstanceEmpty
	}
	return errNetworkInstanceEmpty
}

// validateNetworkInstanceLabel enforces YANG network-instance-label syntax
// self-contained in pkg/plugin/rpc: 1..15 bytes, matching
// [a-zA-Z0-9_][a-zA-Z0-9_.-]* with no consecutive dots ("..").
func validateNetworkInstanceLabel(key, name string) error {
	if len(name) > NetworkInstanceLabelMax {
		var problem, why, fix textbuf.Buffer
		problem.Str(key).Str(" ").Quoted(name).Str(" exceeds ").Int(NetworkInstanceLabelMax).Str(" bytes")
		why.Str("a network-instance label holds at most ").Int(NetworkInstanceLabelMax).Str(" bytes (Linux IFNAMSIZ limit)")
		fix.Str("use a configured network instance name of 1 to ").Int(NetworkInstanceLabelMax).Str(" bytes, or omit ").Str(key).Str(" for the default instance")
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	if !isNetworkInstanceLeadByte(name[0]) {
		return errInvalidNetworkInstanceLabel(key, name)
	}
	for i := 1; i < len(name); i++ {
		if !isNetworkInstanceBodyByte(name[i]) {
			return errInvalidNetworkInstanceLabel(key, name)
		}
	}
	if strings.Contains(name, "..") {
		return errInvalidNetworkInstanceLabel(key, name)
	}
	return nil
}

func isNetworkInstanceLeadByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func isNetworkInstanceBodyByte(c byte) bool {
	return isNetworkInstanceLeadByte(c) || c == '-' || c == '.'
}

func errInvalidNetworkInstanceLabel(key, name string) error {
	var problem, fix textbuf.Buffer
	problem.Str(key).Str(" ").Quoted(name).Str(" is not a valid network-instance label")
	fix.Str("use a name of 1 to 15 ASCII letters, digits, '_', '-' or '.' starting with a letter, digit or '_' (no '..'), or omit ").Str(key).Str(" for the default instance")
	return opererr.New(
		problem.String(),
		"a network-instance name must match network-instance-label syntax (1..15 bytes, [a-zA-Z0-9_][a-zA-Z0-9_.-]*, no '..')",
		fix.String(),
	)
}
