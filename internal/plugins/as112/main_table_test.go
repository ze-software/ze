package as112

import (
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// tableBus records the action and the table of each route the producer emits.
type tableBus struct {
	tables map[redistevents.RouteAction][]uint32
}

func (b *tableBus) Emit(_, _ string, payload any) (int, error) {
	if batch, ok := payload.(*redistevents.RouteChangeBatch); ok {
		for _, entry := range batch.Entries {
			b.tables[entry.Action] = append(b.tables[entry.Action], entry.Table)
		}
	}
	return 0, nil
}

func (b *tableBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

// TestAS112StatesMainTable announces, replays and withdraws the AS112 prefixes.
//
// VALIDATES: K-9 (1) -- each entry states 254.
// PREVENTS: the prefixes lost to redistribution, because an entry with no table
// is dropped.
//
// MUTATION: remove Table from the entry of emit, and it is red.
func TestAS112StatesMainTable(t *testing.T) {
	bus := &tableBus{tables: map[redistevents.RouteAction][]uint32{}}
	setBusForTest(t, bus)
	prod := newAS112Producer()
	prod.apply(as112Config{Enabled: true, Watchdog: true, ASN: 112, AddressFamily: addressFamilyBoth}, true)
	prod.reemitAll(7)
	prod.setServing(false)

	for action, want := range map[redistevents.RouteAction]int{redistevents.ActionAdd: 8, redistevents.ActionRemove: 4} {
		if got := len(bus.tables[action]); got != want {
			t.Fatalf("%v entries = %d, want %d", action, got, want)
		}
		for _, table := range bus.tables[action] {
			if table != networkinstance.DefaultTableID {
				t.Fatalf("%v entry states table %d, want %d", action, table, networkinstance.DefaultTableID)
			}
		}
	}
}
