// Design: docs/functional-tests.md -- fault injection in the VPP stub.
// Related: cmd_vpp_stub.go -- the stub that reads one request at a time.

package vppstub

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"go.fd.io/govpp/api"
)

const (
	vppStubInjectNoReply    = ":no-reply:while="
	vppStubInjectRefuse     = ":refuse:while="
	vppStubInjectRefuseOnce = ":refuse-once:while="
	vppStubInjectRetval     = ":retval="
	vppStubInjectAfter      = ":after="
	vppStubInjectWhile      = ":while="
)

// vppStubFaultKind identifies the fault injected for one message while its
// trigger condition holds. Zero is invalid so an unset map lookup means no fault.
type vppStubFaultKind uint8

const (
	vppStubFaultUnspecified vppStubFaultKind = iota
	vppStubFaultNoReply
	vppStubFaultRefuse
	vppStubFaultRefuseOnce
	vppStubFaultRetvalAfter
)

type vppStubFaultState struct {
	mu    sync.Mutex
	calls int
}

type vppStubFault struct {
	kind   vppStubFaultKind
	path   string
	retval int32
	after  int
	state  *vppStubFaultState
}

// vppStubSilence maps a message name to the fault rule armed for it (--inject):
// while its trigger file exists (or unconditionally for :retval=N:after=K),
// the stub either leaves the request unanswered (:no-reply:while=<path>) or
// replies with a refusal retval (:refuse:while=<path>, :refuse-once:while=<path>,
// or :retval=<i32>:after=<uint>[:while=<path>]).
type vppStubSilence map[string]vppStubFault

// add reads one --inject value. The stub cannot tell here if the message
// exists: check does, once the message table is there.
func (silence vppStubSilence) add(value string) error {
	name, rule, err := parseVPPStubFault(value)
	if err != nil {
		return err
	}
	if _, twice := silence[name]; twice {
		return fmt.Errorf("%s is named twice", name)
	}
	silence[name] = rule
	return nil
}

func parseVPPStubFault(value string) (string, vppStubFault, error) {
	if name, path, found := strings.Cut(value, vppStubInjectNoReply); found {
		return validateVPPStubFault(name, vppStubFaultNoReply, path, vppStubInjectNoReply)
	}
	if name, path, found := strings.Cut(value, vppStubInjectRefuseOnce); found {
		return validateVPPStubFault(name, vppStubFaultRefuseOnce, path, vppStubInjectRefuseOnce)
	}
	if name, path, found := strings.Cut(value, vppStubInjectRefuse); found {
		return validateVPPStubFault(name, vppStubFaultRefuse, path, vppStubInjectRefuse)
	}
	if name, rest, found := strings.Cut(value, vppStubInjectRetval); found {
		return parseVPPStubRetvalAfterFault(name, rest)
	}
	return "", vppStubFault{}, fmt.Errorf("want <message>%s<path>, <message>%s<path>, <message>%s<path>, or <message>%s<i32>%s<uint>",
		vppStubInjectNoReply, vppStubInjectRefuse, vppStubInjectRefuseOnce, vppStubInjectRetval, vppStubInjectAfter)
}

func parseVPPStubRetvalAfterFault(name, rest string) (string, vppStubFault, error) {
	if name == "" {
		return "", vppStubFault{}, fmt.Errorf("want <message>%s<i32>%s<uint>, and the message is empty", vppStubInjectRetval, vppStubInjectAfter)
	}
	retvalText, afterRest, found := strings.Cut(rest, vppStubInjectAfter)
	if !found {
		return "", vppStubFault{}, fmt.Errorf("want <message>%s<i32>%s<uint>", vppStubInjectRetval, vppStubInjectAfter)
	}
	retval64, err := strconv.ParseInt(retvalText, 10, 64)
	if err != nil {
		return "", vppStubFault{}, fmt.Errorf("invalid int32 retval %q in --inject: %w", retvalText, err)
	}
	if retval64 < math.MinInt32 {
		return "", vppStubFault{}, fmt.Errorf("invalid int32 retval %q in --inject: below min int32", retvalText)
	}
	if retval64 > math.MaxInt32 {
		return "", vppStubFault{}, fmt.Errorf("invalid int32 retval %q in --inject: exceeds max int32", retvalText)
	}
	afterText, whilePath, hasWhile := strings.Cut(afterRest, vppStubInjectWhile)
	if hasWhile && whilePath == "" {
		return "", vppStubFault{}, fmt.Errorf("want %s<path>, and the path is empty", vppStubInjectWhile)
	}
	if afterText == "" {
		return "", vppStubFault{}, fmt.Errorf("invalid after count %q in --inject: empty", afterText)
	}
	if strings.HasPrefix(afterText, "+") {
		return "", vppStubFault{}, fmt.Errorf("invalid after count %q in --inject: unexpected sign", afterText)
	}
	after64, err := strconv.ParseUint(afterText, 10, 64)
	if err != nil {
		return "", vppStubFault{}, fmt.Errorf("invalid after count %q in --inject: %w", afterText, err)
	}
	if after64 > uint64(math.MaxInt) {
		return "", vppStubFault{}, fmt.Errorf("invalid after count %q in --inject: exceeds maxInt", afterText)
	}
	return name, vppStubFault{
		kind:   vppStubFaultRetvalAfter,
		path:   whilePath,
		retval: int32(retval64), //nolint:gosec // bounded by math.MinInt32..math.MaxInt32 above
		after:  int(after64),
		state:  &vppStubFaultState{},
	}, nil
}

func validateVPPStubFault(name string, kind vppStubFaultKind, path, marker string) (string, vppStubFault, error) {
	if name == "" {
		return "", vppStubFault{}, fmt.Errorf("want <message>%s<path>, and the message is empty", marker)
	}
	if path == "" {
		return "", vppStubFault{}, fmt.Errorf("want <message>%s<path>, and the path is empty", marker)
	}
	return name, vppStubFault{kind: kind, path: path, state: &vppStubFaultState{}}, nil
}

// check refuses a message the stub does not know, one that has no reply of its
// own, and a refusal fault whose reply carries no Retval field. A dump has no
// single reply: GoVPP ends it with a control_ping, which the stub still
// answers, so a silent dump reads as an empty one and not as a missing answer.
func (silence vppStubSilence) check(messages map[string]vppStubMessage) error {
	for name, rule := range silence {
		if _, ok := messages[name]; !ok {
			return fmt.Errorf("--inject: the stub knows no message %s", name)
		}
		replyMsg, ok := messages[name+"_reply"]
		if !ok {
			return fmt.Errorf("--inject: %s has no %s_reply to intercept", name, name)
		}
		switch rule.kind {
		case vppStubFaultRefuse, vppStubFaultRefuseOnce:
			if _, err := refusalReplyBody(replyMsg); err != nil {
				return fmt.Errorf("--inject: %s cannot be refused: %w", name, err)
			}
		case vppStubFaultRetvalAfter:
			if _, err := refusalReplyBodyWithRetval(replyMsg, rule.retval); err != nil {
				return fmt.Errorf("--inject: %s cannot return retval %d: %w", name, rule.retval, err)
			}
		case vppStubFaultUnspecified, vppStubFaultNoReply:
		default:
			return fmt.Errorf("--inject: unknown fault kind %d for %s", rule.kind, name)
		}
	}
	return nil
}

// active reports which fault (if any) and retval apply to name right now. A
// trigger file the stub cannot stat (other than ENOENT) is an error, never an
// answer.
func (silence vppStubSilence) active(name string) (vppStubFaultKind, int32, error) {
	rule, ok := silence[name]
	// refuse-by-default: guards serveVPPClient -- an uninjected message runs its normal handler
	if !ok {
		return vppStubFaultUnspecified, 0, nil
	}
	if rule.path != "" {
		_, err := os.Stat(rule.path) //nolint:gosec // the path is the test's own scratch file
		if errors.Is(err, fs.ErrNotExist) {
			return vppStubFaultUnspecified, 0, nil
		}
		if err != nil {
			return vppStubFaultUnspecified, 0, fmt.Errorf("look up the fault file of %s: %w", name, err)
		}
	}
	switch rule.kind {
	case vppStubFaultNoReply:
		return vppStubFaultNoReply, 0, nil
	case vppStubFaultRefuse:
		return vppStubFaultRefuse, int32(api.UNSPECIFIED), nil
	case vppStubFaultRefuseOnce:
		_ = os.Remove(rule.path) //nolint:errcheck // best-effort one-shot consumption
		return vppStubFaultRefuse, int32(api.UNSPECIFIED), nil
	case vppStubFaultRetvalAfter:
		calls := 1
		if rule.state != nil {
			rule.state.mu.Lock()
			rule.state.calls++
			calls = rule.state.calls
			rule.state.mu.Unlock()
		}
		if calls <= rule.after {
			return vppStubFaultUnspecified, 0, nil
		}
		return vppStubFaultRetvalAfter, rule.retval, nil
	case vppStubFaultUnspecified:
		return vppStubFaultUnspecified, 0, nil
	default:
		return vppStubFaultUnspecified, 0, fmt.Errorf("unknown fault kind %d for %s", rule.kind, name)
	}
}

// refusalReplyBody encodes a fresh reply message with Retval set to
// api.UNSPECIFIED (-1). Using the registered GoVPP reply type preserves exact
// field offsets for replies whose Retval is not at byte 0 (such as
// acl_add_replace_reply, where acl_index precedes retval).
func refusalReplyBody(message vppStubMessage) ([]byte, error) {
	return refusalReplyBodyWithRetval(message, int32(api.UNSPECIFIED))
}

func refusalReplyBodyWithRetval(message vppStubMessage, retvalVal int32) ([]byte, error) {
	if message.prototype == nil {
		return nil, errors.New("reply message has no registered prototype")
	}
	typ := reflect.TypeOf(message.prototype)
	if typ.Kind() != reflect.Pointer {
		return nil, fmt.Errorf("reply prototype %T is not a pointer", message.prototype)
	}
	elem := typ.Elem()
	if elem.Kind() != reflect.Struct {
		return nil, fmt.Errorf("reply prototype %T is not a struct pointer", message.prototype)
	}
	instance := reflect.New(elem)
	retval := instance.Elem().FieldByName("Retval")
	if !retval.IsValid() {
		return nil, fmt.Errorf("reply %s has no Retval field", message.prototype.GetMessageName())
	}
	if !retval.CanSet() {
		return nil, fmt.Errorf("reply %s Retval field is not settable", message.prototype.GetMessageName())
	}
	if retval.Kind() != reflect.Int32 {
		return nil, fmt.Errorf("reply %s Retval field has kind %s, want int32", message.prototype.GetMessageName(), retval.Kind())
	}
	retval.SetInt(int64(retvalVal))
	if retvalVal != 0 {
		if aclIndex := instance.Elem().FieldByName("ACLIndex"); aclIndex.IsValid() {
			if aclIndex.CanSet() {
				if aclIndex.Kind() == reflect.Uint32 {
					aclIndex.SetUint(uint64(^uint32(0)))
				}
			}
		}
	}
	marshaler, ok := reflect.TypeAssert[interface{ Marshal([]byte) ([]byte, error) }](instance)
	if !ok {
		return nil, fmt.Errorf("reply %s does not implement Marshal", message.prototype.GetMessageName())
	}
	return marshaler.Marshal(nil)
}

// defaultReplyBody marshals a zero-valued reply matching message.prototype so
// unhandled requests whose reply struct is wider than 4 bytes (such as
// nat44_show_running_config_reply) decode cleanly in GoVPP instead of panicking
// on a truncated 4-byte body.
func defaultReplyBody(message vppStubMessage) []byte {
	if message.prototype != nil {
		typ := reflect.TypeOf(message.prototype)
		if typ.Kind() == reflect.Pointer && typ.Elem().Kind() == reflect.Struct {
			instance := reflect.New(typ.Elem())
			if marshaler, ok := reflect.TypeAssert[interface{ Marshal([]byte) ([]byte, error) }](instance); ok {
				if encoded, err := marshaler.Marshal(nil); err == nil {
					return encoded
				}
			}
		}
	}
	return []byte{0, 0, 0, 0}
}
