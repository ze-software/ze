// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- the tables of a batch whose answer is lost
// Related: backend_linux.go -- backend.Apply
// Related: backend_linux.go -- batchUnconfirmed

//go:build linux

package firewallnft

import (
	"errors"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"github.com/mdlayher/netlink/nltest"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
)

// tableKernel holds the names of the inet tables a batch made and did not delete. answer
// is what a sender gets back after its batch, and refuses makes the kernel drop the batch
// and answer EINVAL.
type tableKernel struct {
	names   []string
	refuses bool
	answer  error
}

func nftMessageType(message netlink.HeaderType) netlink.HeaderType {
	return unix.NFNL_SUBSYS_NFTABLES<<8 | message
}

// commit is the dial of a batch connection.
func (k *tableKernel) commit(batch []netlink.Message) ([]netlink.Message, error) {
	if k.refuses {
		if len(batch) == 0 {
			return nil, io.EOF // The answer was read.
		}
		return nltest.Error(int(unix.EINVAL), batch)
	}
	for _, message := range batch {
		made := message.Header.Type == nftMessageType(unix.NFT_MSG_NEWTABLE)
		if !made && message.Header.Type != nftMessageType(unix.NFT_MSG_DELTABLE) {
			continue
		}
		attributes, err := netlink.NewAttributeDecoder(message.Data[4:])
		if err != nil {
			return nil, err
		}
		for attributes.Next() {
			if attributes.Type() != unix.NFTA_TABLE_NAME {
				continue
			}
			name := attributes.String()
			k.names = slices.DeleteFunc(k.names, func(held string) bool { return held == name })
			if made {
				k.names = append(k.names, name)
			}
		}
	}
	return nil, k.answer
}

// list is the dial of the connection that asks for the tables.
func (k *tableKernel) list(request []netlink.Message) ([]netlink.Message, error) {
	if len(request) == 0 {
		return nil, io.EOF
	}
	var answers []netlink.Message
	for _, name := range k.names {
		data, err := netlink.MarshalAttributes([]netlink.Attribute{{Type: unix.NFTA_TABLE_NAME, Data: []byte(name + "\x00")}})
		if err != nil {
			return nil, err
		}
		answers = append(answers, netlink.Message{
			Header: netlink.Header{
				Type:     nftMessageType(unix.NFT_MSG_NEWTABLE),
				Sequence: request[0].Header.Sequence,
				PID:      request[0].Header.PID,
			},
			Data: append([]byte{byte(nftables.TableFamilyINet), unix.NFNETLINK_V0, 0, 0}, data...),
		})
	}
	if len(answers) == 0 {
		return nil, io.EOF
	}
	return answers, nil
}

func (k *tableKernel) backend(t *testing.T) *backend {
	t.Helper()
	conn, err := nftables.New(nftables.WithTestDial(k.list))
	require.NoError(t, err)
	return &backend{
		conn: conn,
		newBatchConn: func(*batchBufferSpec) (*nftables.Conn, error) {
			return nftables.New(nftables.WithTestDial(k.commit))
		},
		applied: map[string]struct{}{},
	}
}

// VALIDATES: spec-vrf-3-linux-instances -- a batch that the kernel took and whose answer
// passed the deadline leaves its tables known, so the next Apply without them deletes them.
// A batch the kernel refused makes no table known.
// PREVENTS: a table that keeps acting on packets because no later reconcile knows that Ze
// made it.
func TestNftApplyLateAnswerKeepsTheTablesKnown(t *testing.T) {
	desired := []firewall.Table{{Name: "ze_new", Family: firewall.FamilyInet}}

	t.Run("the kernel took the batch", func(t *testing.T) {
		k := &tableKernel{answer: os.ErrDeadlineExceeded}
		b := k.backend(t)
		err := b.Apply(desired)
		require.ErrorIs(t, err, firewall.ErrKernelTimeout)
		require.Equal(t, []string{"ze_new"}, k.names)

		k.answer = io.EOF // An acknowledgement with no message.
		require.NoError(t, b.Apply(nil))
		require.Empty(t, k.names, "the table stays with no owner")
	})

	t.Run("the kernel refused the batch", func(t *testing.T) {
		k := &tableKernel{refuses: true}
		b := k.backend(t)
		err := b.Apply(desired)
		require.ErrorIs(t, err, unix.EINVAL)
		require.NotErrorIs(t, err, firewall.ErrApplyUnconfirmed)
		require.Empty(t, b.applied)
	})

	// One of the failures to receive that is neither a deadline nor a full buffer.
	t.Run("the answer could not be read", func(t *testing.T) {
		k := &tableKernel{answer: unix.ENOMEM}
		b := k.backend(t)
		require.ErrorIs(t, b.Apply(desired), firewall.ErrApplyUnconfirmed)

		k.answer = io.EOF
		require.NoError(t, b.Apply(nil))
		require.Empty(t, k.names, "the table stays with no owner")
	})
}

// VALIDATES: after a batch whose answer is lost, an external set with the attributes of
// either configuration is one that Ze made, so an Apply that goes back recreates it. The
// same lost batch again notes nothing new. A set with other attributes stays refused.
// PREVENTS: a rollback refused as if another program had changed the set.
// MUTATION: noteLostBatch without its loop over the sets turns "the new attributes" red, and
// one that replaces the earlier sets turns "the old attributes" red. Without known the count
// is red.
func TestNftLostBatchKeepsTheSetsKnown(t *testing.T) {
	table := func(size uint32) firewall.Table {
		return firewall.Table{Name: "ze_edge", Family: firewall.FamilyInet, Sets: []firewall.Set{{
			Name: "pg4_bypass", Type: firewall.SetTypeIPv4, Flags: firewall.SetFlagExternal, Size: size,
			Elements: []firewall.SetElement{{Value: "10.0.0.1"}},
		}}}
	}
	previous, lost := table(1024), table(2048)
	b := &backend{applied: map[string]struct{}{}, appliedSets: indexTableSetsByKey([]firewall.Table{previous})}
	b.noteLostBatch([]firewall.Table{lost})
	b.noteLostBatch([]firewall.Table{lost})
	known := b.appliedSets[tableKey{name: "ze_edge", family: nftables.TableFamilyINet}]
	require.Len(t, known, 2)

	wanted := table(4096)
	for name, test := range map[string]struct {
		held    firewall.Table
		refused bool
	}{
		"the old attributes":     {previous, false},
		"the new attributes":     {lost, false},
		"those of another owner": {table(512), true},
	} {
		inKernel, _, err := lowerSet(&nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}, &test.held.Sets[0])
		require.NoError(t, err)
		_, err = findSurvivingStatefulSets(&wanted, known, []*nftables.Set{inKernel})
		require.Equal(t, test.refused, err != nil, "%s: %v", name, err)
	}
}

// VALIDATES: a filter restore after a batch whose answer is lost knows the external set of
// that batch and the one from before it, so it recreates either. It knows the set also when
// Ze had no such table before the batch. A set with other attributes stays refused.
// PREVENTS: a restore refused because the kernel holds a set that Ze itself made.
// MUTATION: setsKnownBeforeRestore that answers previous.Sets alone turns the "lost batch"
// cases red.
func TestNftRestoreKnowsTheSetsOfALostBatch(t *testing.T) {
	table := func(size uint32) firewall.Table {
		return firewall.Table{Name: "ze_edge", Family: firewall.FamilyInet, Sets: []firewall.Set{{
			Name: "pg4_bypass", Type: firewall.SetTypeIPv4, Flags: firewall.SetFlagExternal, Size: size,
		}}}
	}
	previous, lost, candidate, foreign := table(1024), table(2048), table(4096), table(512)
	key := tableKey{name: "ze_edge", family: nftables.TableFamilyINet}
	for name, test := range map[string]struct {
		previous *firewall.Table
		held     *firewall.Table
		refused  bool
	}{
		"the set of the lost batch":                   {&previous, &lost, false},
		"the set of the lost batch, no earlier table": {nil, &lost, false},
		"the set from before the lost batch":          {&previous, &previous, false},
		"the set of another program":                  {&previous, &foreign, true},
		"the set of another program, no earlier":      {nil, &foreign, true},
	} {
		t.Run(name, func(t *testing.T) {
			var confirmed []firewall.Table
			if test.previous != nil {
				confirmed = append(confirmed, *test.previous)
			}
			b := &backend{applied: map[string]struct{}{}, appliedSets: indexTableSetsByKey(confirmed)}
			b.noteLostBatch([]firewall.Table{lost})

			inKernel, _, err := lowerSet(&nftables.Table{Name: key.name, Family: key.family}, &test.held.Sets[0])
			require.NoError(t, err)
			surviving, err := findSurvivingStatefulSets(&candidate, b.setsKnownBeforeRestore(key, test.previous), []*nftables.Set{inKernel})
			require.Empty(t, surviving)
			if test.refused {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

// VALIDATES: the error of a late answer says that the new rules may be active, and how to
// look, and is still a kernel timeout.
// PREVENTS: an operator who takes a late answer for a refusal.
// MUTATION: unconfirmedBatchError without asKernelTimeout turns this red.
func TestNftLateAnswerSaysTheRulesMayBeActive(t *testing.T) {
	err := nftApplyBatchError(&netlink.OpError{Op: "receive", Err: os.ErrDeadlineExceeded}, &batchBufferSpec{})
	require.ErrorIs(t, err, firewall.ErrKernelTimeout)
	require.ErrorContains(t, err, "may already be active")
	require.ErrorContains(t, err, "nft list ruleset")
}

// VALIDATES: a receive that failed, with no refusal before it, counts as a batch with no
// answer. An error that is no netlink error counts only when the socket was opened.
// PREVENTS: a batch that was refused, or never sent, taken for one the kernel can hold.
func TestBatchUnconfirmed(t *testing.T) {
	dialed := &batchBufferSpec{actualRecv: 1}
	late := &netlink.OpError{Op: "receive", Err: os.ErrDeadlineExceeded}
	refused := &netlink.OpError{Op: "receive", Err: unix.EINVAL, Sequence: 2}
	for name, test := range map[string]struct {
		err  error
		want bool
	}{
		"late":                  {late, true},
		"each answer late":      {errors.Join(late, late), true},
		"refused":               {refused, false},
		"refused and then late": {errors.Join(refused, late), false},
		"not sent in time":      {&netlink.OpError{Op: "send-messages", Err: os.ErrDeadlineExceeded}, false},
		"no netlink error":      {errors.New("expected header error, but got done"), true},
	} {
		require.Equal(t, test.want, batchUnconfirmed(test.err, dialed), name)
	}
	require.False(t, batchUnconfirmed(errors.New("attribute too long"), &batchBufferSpec{}), "the socket was never opened")

	// The shape of a refusal as the library builds it.
	conn := nltest.Dial(func(request []netlink.Message) ([]netlink.Message, error) {
		return nltest.Error(int(unix.EINVAL), request)
	})
	_, err := conn.Execute(netlink.Message{Header: netlink.Header{Flags: netlink.Request | netlink.Acknowledge}})
	require.ErrorIs(t, err, unix.EINVAL)
	require.False(t, batchUnconfirmed(errors.Join(err, late), dialed))
	require.NoError(t, conn.Close())
}
