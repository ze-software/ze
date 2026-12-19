// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: replay_wait.go -- the wait under test.
package ribevents

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func replayWaitSources(count int) []ReplaySource {
	sources := make([]ReplaySource, count)
	for i := range sources {
		sources[i] = ReplaySource{Address: netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}), PeerOwner: uint64(700 + i), ConnectionID: uint64(40 + i), MessageID: 80}
	}
	return sources
}

// replayWaitStore answers the progress question from the owners that are behind.
type replayWaitStore struct {
	t      *testing.T
	behind map[uint64]bool
	silent bool // answers no names, as a store without them does
	asked  [][]uint64
	after  func(asked int)
}

func (s *replayWaitStore) dispatch(_ context.Context, _ string, args ...string) (string, json.RawMessage, error) {
	var sources []ReplaySource
	require.NoError(s.t, json.Unmarshal([]byte(args[len(args)-1]), &sources))
	var owners []uint64
	progress := ReplaySourceProgress{}
	for position, source := range sources {
		owners = append(owners, source.PeerOwner)
		if s.behind[source.PeerOwner] {
			progress.Behind = append(progress.Behind, position)
		}
	}
	s.asked = append(s.asked, owners)
	covered := len(progress.Behind) == 0
	progress.Covered = &covered
	if s.silent {
		progress.Behind = nil
	}
	if s.after != nil {
		s.after(len(s.asked))
	}
	data, err := json.Marshal(progress)
	return "done", data, err
}

// VALIDATES: the wait asks again only about the sources that are behind, and it
// ends when the last one is covered.
// PREVENTS: each waiting client asking about every source at every round.
func TestReplayWaitAsksAgainOnlyAboutTheSourcesBehind(t *testing.T) {
	store := &replayWaitStore{t: t, behind: map[uint64]bool{701: true}}
	store.after = func(asked int) {
		if asked == 2 {
			store.behind = nil
		}
	}
	sources := replayWaitSources(3)
	current, err := ReplaySourceWait{Dispatch: store.dispatch, Destination: "192.0.2.99",
		Owed: func() ([]ReplaySource, []netip.Addr, bool) { return sources, nil, true }}.Run(t.Context())
	require.NoError(t, err)
	require.True(t, current)
	require.Equal(t, [][]uint64{{700, 701, 702}, {701}, {701}}, store.asked)
}

// VALIDATES: the time between two questions doubles.
// PREVENTS: clients that come up together adding a steady load to a store that
// is behind.
func TestReplayWaitBacksOff(t *testing.T) {
	store := &replayWaitStore{t: t, behind: map[uint64]bool{700: true}}
	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()
	_, err := ReplaySourceWait{Dispatch: store.dispatch, Destination: "192.0.2.99",
		Owed: func() ([]ReplaySource, []netip.Addr, bool) { return replayWaitSources(1), nil, true }}.Run(ctx)
	require.Error(t, err)
	// 20, 40, 80 and 160 ms end at 300 ms, and the next pause passes the bound.
	// A fixed 20 ms asks about 20 times. A busy machine only lowers the count.
	require.LessOrEqual(t, len(store.asked), 5)
	require.Greater(t, len(store.asked), 1)
}

// VALIDATES: a wait that runs out names the sources still owed, at most eight of
// each kind, and who owes their last UPDATE. The first one is the source to reset.
// PREVENTS: a report that tells the operator that something is behind and not what.
func TestReplayWaitNamesWhatWasStillOwed(t *testing.T) {
	for _, test := range []struct {
		name     string
		sources  int
		behind   []uint64
		silent   bool
		applying []netip.Addr
		first    string
		want     string
	}{
		{name: "store behind for one of three", sources: 3, behind: []uint64{702}, first: "192.0.2.3",
			want: "the receive store has not confirmed the last UPDATE of 192.0.2.3: context deadline exceeded"},
		{name: "store names none", sources: 2, behind: []uint64{701}, silent: true, first: "192.0.2.1",
			want: "the receive store has not confirmed the last UPDATE of 192.0.2.1, 192.0.2.2: context deadline exceeded"},
		{name: "plugin behind", applying: []netip.Addr{netip.MustParseAddr("192.0.2.7")}, first: "192.0.2.7",
			want: "this plugin has not applied the last UPDATE of 192.0.2.7: context deadline exceeded"},
		{name: "both", sources: 1, behind: []uint64{700}, applying: []netip.Addr{netip.MustParseAddr("192.0.2.7")}, first: "192.0.2.1",
			want: "the receive store has not confirmed the last UPDATE of 192.0.2.1; this plugin has not applied the last UPDATE of 192.0.2.7: context deadline exceeded"},
		{name: "ten behind", sources: 10, behind: []uint64{700, 701, 702, 703, 704, 705, 706, 707, 708, 709}, first: "192.0.2.1",
			want: "the receive store has not confirmed the last UPDATE of 192.0.2.1, 192.0.2.2, 192.0.2.3, 192.0.2.4, 192.0.2.5, 192.0.2.6, 192.0.2.7, 192.0.2.8 and 2 more: context deadline exceeded"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &replayWaitStore{t: t, behind: make(map[uint64]bool), silent: test.silent}
			for _, owner := range test.behind {
				store.behind[owner] = true
			}
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			_, err := ReplaySourceWait{Dispatch: store.dispatch, Destination: "192.0.2.99",
				Owed: func() ([]ReplaySource, []netip.Addr, bool) {
					return replayWaitSources(test.sources), test.applying, true
				}}.Run(ctx)
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.EqualError(t, err, test.want)
			behind, ok := errors.AsType[*ReplaySourcesBehindError](err)
			require.True(t, ok)
			require.Equal(t, test.first, behind.First().String())
		})
	}
}

// VALIDATES: a question the bound cut off names the sources it asked about, a
// refused question keeps its own error, and a replay with no session left ends
// the wait without one.
// PREVENTS: a refusal reported as a store that is behind.
func TestReplayWaitEndsOnRefusalAndDeparture(t *testing.T) {
	owed := func() ([]ReplaySource, []netip.Addr, bool) { return replayWaitSources(1), nil, true }

	ctx, cancel := context.WithCancel(t.Context())
	_, err := ReplaySourceWait{Owed: owed, Dispatch: func(context.Context, string, ...string) (string, json.RawMessage, error) {
		cancel()
		return "", nil, errors.New("call ended")
	}}.Run(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "192.0.2.1")

	refusal := errors.New("receive store stopped")
	_, err = ReplaySourceWait{Owed: owed, Dispatch: func(context.Context, string, ...string) (string, json.RawMessage, error) {
		return "", nil, refusal
	}}.Run(t.Context())
	require.ErrorIs(t, err, refusal)
	_, behind := errors.AsType[*ReplaySourcesBehindError](err)
	require.False(t, behind)

	current, err := ReplaySourceWait{Owed: func() ([]ReplaySource, []netip.Addr, bool) { return nil, nil, false }}.Run(t.Context())
	require.NoError(t, err)
	require.False(t, current)

	_, err = ReplaySourceWait{Owed: owed, Dispatch: func(context.Context, string, ...string) (string, json.RawMessage, error) {
		return "done", json.RawMessage(`{"covered":false,"behind":[1]}`), nil
	}}.Run(t.Context())
	require.ErrorContains(t, err, "named replay source 1 of 1", "a position outside the question names nobody")
}
