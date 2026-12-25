// Design: docs/architecture/config/transaction-protocol.md -- which copy of a plugin a transaction means

package transaction

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// ownerPlugin is the plugin that every payload of ownerPayloads names.
const ownerPlugin = "role"

// ownerField is the name of the field as it is on the wire.
const ownerField = `"owner-instance"`

// ownerPayload is one payload that says which copy of a plugin it means.
type ownerPayload struct {
	name  string
	build func(owner *string) any
	read  func(raw []byte) (instancekey.Scope, error)
}

// readScope decodes a payload and reads the scope of the copy it means.
func readScope[T any](scope func(*T) (instancekey.Scope, error)) func([]byte) (instancekey.Scope, error) {
	return func(raw []byte) (instancekey.Scope, error) {
		var payload T
		if err := json.Unmarshal(raw, &payload); err != nil {
			return instancekey.Scope{}, err
		}
		return scope(&payload)
	}
}

// readKey is readScope for a payload that names the plugin too.
func readKey[T any](key func(*T) (instancekey.Key, error)) func([]byte) (instancekey.Scope, error) {
	return readScope(func(payload *T) (instancekey.Scope, error) {
		owner, err := key(payload)
		if err != nil {
			return instancekey.Scope{}, err
		}
		if owner.Name() != ownerPlugin {
			return instancekey.Scope{}, fmt.Errorf("the key names the plugin %q, want %q", owner.Name(), ownerPlugin)
		}
		return owner.Scope(), nil
	})
}

func ownerPayloads() []ownerPayload {
	return []ownerPayload{
		{"VerifyEvent", func(o *string) any { return VerifyEvent{OwnerInstance: o} }, readScope((*VerifyEvent).Scope)},
		{"ApplyEvent", func(o *string) any { return ApplyEvent{OwnerInstance: o} }, readScope((*ApplyEvent).Scope)},
		{"ConfigOperationDecomposeEvent", func(o *string) any {
			return ConfigOperationDecomposeEvent{OwnerInstance: o}
		}, readScope((*ConfigOperationDecomposeEvent).Scope)},
		{"ConfigOperationCommitEvent", func(o *string) any {
			return ConfigOperationCommitEvent{OwnerInstance: o}
		}, readScope((*ConfigOperationCommitEvent).Scope)},
		{"ConfigOperationRollbackEvent", func(o *string) any {
			return ConfigOperationRollbackEvent{OwnerInstance: o}
		}, readScope((*ConfigOperationRollbackEvent).Scope)},
		{"ConfigOperation", func(o *string) any {
			return ConfigOperation{Owner: ownerPlugin, OwnerInstance: o}
		}, readKey(OwnerOf)},
		{"ConfigOperationVerifyEvent", func(o *string) any {
			return ConfigOperationVerifyEvent{Operation: ConfigOperation{Owner: ownerPlugin, OwnerInstance: o}}
		}, readKey(func(e *ConfigOperationVerifyEvent) (instancekey.Key, error) { return OwnerOf(&e.Operation) })},
		{"ConfigOperationApplyEvent", func(o *string) any {
			return ConfigOperationApplyEvent{Operation: ConfigOperation{Owner: ownerPlugin, OwnerInstance: o}}
		}, readKey(func(e *ConfigOperationApplyEvent) (instancekey.Key, error) { return OwnerOf(&e.Operation) })},
		{"VerifyAck", func(o *string) any {
			return VerifyAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*VerifyAck).Key)},
		{"ApplyAck", func(o *string) any {
			return ApplyAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*ApplyAck).Key)},
		{"ConfigOperationApplyAck", func(o *string) any {
			return ConfigOperationApplyAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*ConfigOperationApplyAck).Key)},
		{"ConfigOperationDecomposeAck", func(o *string) any {
			return ConfigOperationDecomposeAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*ConfigOperationDecomposeAck).Key)},
		{"ConfigOperationVerifyAck", func(o *string) any {
			return ConfigOperationVerifyAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*ConfigOperationVerifyAck).Key)},
		{"ConfigOperationCommitAck", func(o *string) any {
			return ConfigOperationCommitAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*ConfigOperationCommitAck).Key)},
		{"ConfigOperationRollbackAck", func(o *string) any {
			return ConfigOperationRollbackAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*ConfigOperationRollbackAck).Key)},
		{"RollbackAck", func(o *string) any {
			return RollbackAck{Plugin: ownerPlugin, OwnerInstance: o}
		}, readKey((*RollbackAck).Key)},
	}
}

func marshalOwner(t *testing.T, payload any) []byte {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// VALIDATES: a payload of the default instance holds no field owner-instance, one of a
// named instance says which, and a field that is present and empty is refused.
// PREVENTS: a payload of the default instance whose bytes change, and an empty field that
// reaches the copy of the default instance.
//
// MUTATION: drop omitempty from the tag of owner-instance on any one of the types; change
// the tag of one type to network-instance; answer Default for an empty field in ownerScope.
func TestPayloadNamesTheCopyOfItsPlugin(t *testing.T) {
	red := keytest.Named("red", ownerPlugin).Scope()
	for _, payload := range ownerPayloads() {
		t.Run(payload.name, func(t *testing.T) {
			for _, scope := range []instancekey.Scope{keytest.Default(ownerPlugin).Scope(), red} {
				field, err := scope.Wire()
				if err != nil {
					t.Fatal(err)
				}
				raw := marshalOwner(t, payload.build(field))
				if written := bytes.Contains(raw, []byte(ownerField)); written == scope.IsDefault() {
					t.Errorf("the instance %q: the field is written: %v, in %s", scope.Name(), written, raw)
				}
				got, err := payload.read(raw)
				if err != nil {
					t.Fatalf("the instance %q is refused: %v", scope.Name(), err)
				}
				if got != scope {
					t.Errorf("%s means the instance %q, want %q", raw, got.Name(), scope.Name())
				}
			}

			empty := ""
			raw := marshalOwner(t, payload.build(&empty))
			if got, err := payload.read(raw); !errors.Is(err, errEmptyOwnerInstance) {
				t.Errorf("%s means the instance %q, %v, want errEmptyOwnerInstance", raw, got.Name(), err)
			}
		})
	}
}

// VALIDATES: a transaction of participants of the default instance publishes no field
// owner-instance.
// PREVENTS: a plugin that sees a new field although no instance runs a copy of its own.
//
// MUTATION: write the field in the VerifyEvent or the ApplyEvent that the coordinator
// publishes, with "default" as its value; or drop omitempty from the tag of either type.
func TestTransactionOfDefaultInstanceWritesNoOwnerInstance(t *testing.T) {
	gw := newTestGateway()
	participant := testParticipant{name: "bgp", configRoots: []string{"bgp"}, applyBudget: 1}
	orch := newTestOrchestrator(t, gw, []testParticipant{participant})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resultCh := make(chan *TxResult, 1)
	go func() {
		resultCh <- orch.Execute(ctx, map[string][]DiffSection{"bgp": {{Root: "bgp", Added: `{"peer":"1.2.3.4"}`}}})
	}()
	waitForEmit(t, gw, EventVerifyFor("bgp"))
	participant.respondVerify(gw, orch.TransactionID())
	waitForEmit(t, gw, EventApplyFor("bgp"))
	participant.respondApply(gw, orch.TransactionID())

	select {
	case result := <-resultCh:
		if result.State != StateCommitted {
			t.Fatalf("state %s, %v, want %s", result.State, result.Err, StateCommitted)
		}
	case <-ctx.Done():
		t.Fatal("the transaction did not end")
	}

	gw.mu.Lock()
	defer gw.mu.Unlock()
	for _, event := range gw.emitted {
		if bytes.Contains(event.Payload, []byte(ownerField)) {
			t.Errorf("%s holds the field: %s", event.EventType, event.Payload)
		}
	}
}

// VALIDATES: a participant that states no scope has no key, and two copies of one plugin
// have two keys.
// PREVENTS: a caller that forgot the scope and commits to the copy of the default instance.
//
// MUTATION: pass instancekey.Default() in place of p.Scope in Participant.Key.
func TestParticipantStatesItsScope(t *testing.T) {
	if key, err := (Participant{Name: ownerPlugin}).Key(); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("a participant with no scope is the plugin %q, %v, want ErrUnstated", key.Name(), err)
	}
	for _, want := range []instancekey.Key{keytest.Default(ownerPlugin), keytest.Named("red", ownerPlugin)} {
		key, err := Participant{Name: ownerPlugin, Scope: want.Scope()}.Key()
		if err != nil {
			t.Fatalf("the copy of %q is refused: %v", want.Scope().Name(), err)
		}
		if key != want {
			t.Errorf("the copy of %q has the key of the instance %q", want.Scope().Name(), key.Scope().Name())
		}
	}
}
