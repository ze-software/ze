package fakel2tp

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// tableBus records the table of each route the producer emits.
type tableBus struct {
	tables map[netip.Prefix][]uint32
}

func (b *tableBus) Emit(_, _ string, payload any) (int, error) {
	if batch, ok := payload.(*redistevents.RouteChangeBatch); ok {
		for _, entry := range batch.Entries {
			b.tables[entry.Prefix] = append(b.tables[entry.Prefix], entry.Table)
		}
	}
	return 0, nil
}

func (b *tableBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

// TestEmitStatesMainTable emits an add and a remove.
//
// VALIDATES: K-9 (1) -- the test producer states 254, as the real one does.
// PREVENTS: every redistribution test that uses it going red, because an entry
// with no table is dropped.
//
// MUTATION: remove Table from the entry the producer emits, and it is red.
func TestEmitStatesMainTable(t *testing.T) {
	bus := &tableBus{tables: map[netip.Prefix][]uint32{}}
	previous := eventBusPtr.Load()
	setEventBus(bus)
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	for _, action := range []redistevents.RouteAction{redistevents.ActionAdd, redistevents.ActionRemove} {
		if _, err := emitOnce(action, family.IPv4Unicast, netip.MustParsePrefix("10.0.0.0/24")); err != nil {
			t.Fatal(err)
		}
	}
	if len(bus.tables) == 0 {
		t.Fatal("the producer emitted no route")
	}
	for prefix, tables := range bus.tables {
		if len(tables) != 2 || tables[0] != networkinstance.DefaultTableID || tables[1] != networkinstance.DefaultTableID {
			t.Fatalf("%v states tables %v, want %d for the add and the remove", prefix, tables, networkinstance.DefaultTableID)
		}
	}
}
