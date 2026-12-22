package fakefib

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
)

func TestParseRouteType(t *testing.T) {
	tests := []struct {
		input string
		want  sysribevents.RouteType
		err   bool
	}{
		{"blackhole", sysribevents.RouteTypeBlackhole, false},
		{"unreachable", sysribevents.RouteTypeUnreachable, false},
		{"prohibit", sysribevents.RouteTypeProhibit, false},
		{"invalid", 0, true},
	}
	for _, tt := range tests {
		got, err := parseRouteType(tt.input)
		if tt.err {
			assert.Error(t, err, "input=%q", tt.input)
		} else {
			require.NoError(t, err, "input=%q", tt.input)
			assert.Equal(t, tt.want, got, "input=%q", tt.input)
		}
	}
}

func TestParseLabels(t *testing.T) {
	got, err := parseLabels("100,200,300")
	require.NoError(t, err)
	assert.Equal(t, []uint32{100, 200, 300}, got)

	_, err = parseLabels("abc")
	assert.Error(t, err)
}

func TestRunEmitNoArgs(t *testing.T) {
	_, err := runEmit(nil)
	assert.ErrorIs(t, err, errUsageEmit)
}

func TestRunEmitNoEventBus(t *testing.T) {
	_, err := runEmit([]string{"add", "ipv4/unicast", "10.0.0.0/24", "tableid", "254"})
	assert.ErrorIs(t, err, errNoEventBus)
}

// TestRunEmitWithdrawRefusesAnAttribute proves a withdraw refuses an attribute
// rather than dropping it unread.
//
// VALIDATES: `withdraw <fam> <prefix> tableid 254 nexthop <ip>` is refused before any
// emit, naming the attribute.
// PREVENTS: an attribute typed after a withdraw silently ignored.
func TestRunEmitWithdrawRefusesAnAttribute(t *testing.T) {
	_, err := runEmit([]string{"withdraw", "ipv4/unicast", "10.0.0.0/24", "tableid", "254", "nexthop", "192.0.2.1"})
	require.Error(t, err)
	assert.NotErrorIs(t, err, errNoEventBus)
	assert.Contains(t, err.Error(), "nexthop")
}

// recordingBus keeps the last payload emitted on it.
type recordingBus struct{ payload any }

func (b *recordingBus) Emit(_, _ string, payload any) (int, error) {
	b.payload = payload
	return 1, nil
}

func (b *recordingBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

// TestRunEmitRefusesAMissingTable proves the emitter never sends a change that
// names no table, and sends the table the line names.
//
// VALIDATES: an add and a withdraw with no tableid, or with 0, are refused
// before any emit; with tableid 1001 or 254 the batch carries that number.
// PREVENTS: a functional test whose route reaches a FIB writer with no table,
// which the writers read as the main table today and refuse later.
func TestRunEmitRefusesAMissingTable(t *testing.T) {
	previous := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	bus := &recordingBus{}
	setEventBus(bus)

	for _, action := range []string{"add", "withdraw"} {
		for _, attributes := range [][]string{nil, {"tableid", "0"}} {
			_, err := runEmit(append([]string{action, "ipv4/unicast", "10.0.0.0/24"}, attributes...))
			require.ErrorIs(t, err, errNoTable, "%s %v", action, attributes)
			require.Nil(t, bus.payload, "%s %v reached the bus", action, attributes)
		}
	}
	for _, action := range []string{"add", "withdraw"} {
		for word, want := range map[string]uint32{"1001": 1001, "254": 254} {
			_, err := runEmit([]string{action, "ipv4/unicast", "10.0.0.0/24", "tableid", word})
			require.NoError(t, err, "%s tableid %s", action, word)
			batch, ok := bus.payload.(*sysribevents.BestChangeBatch)
			require.True(t, ok, "payload is %T", bus.payload)
			require.Len(t, batch.Changes, 1)
			assert.Equal(t, want, batch.Changes[0].TableID, "%s tableid %s", action, word)
		}
	}
}

// TestRunEmitReadsAttributeKeywordsWithoutRegardToCase proves the attributes
// are read as the dispatcher's binder claims them: a keyword in any case.
//
// VALIDATES: `NEXTHOP` and `TableID` parse, so the call reaches the emit,
// which fails only for want of an event bus.
// PREVENTS: a line the dispatcher accepted refused by the handler as an
// unknown attribute.
func TestRunEmitReadsAttributeKeywordsWithoutRegardToCase(t *testing.T) {
	_, err := runEmit([]string{"add", "ipv4/unicast", "10.0.0.0/24", "NEXTHOP", "192.0.2.1", "TableID", "1001"})
	assert.ErrorIs(t, err, errNoEventBus)
}
