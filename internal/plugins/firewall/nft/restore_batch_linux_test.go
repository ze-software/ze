//go:build linux

// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- one atomic reconcile per attempt.
// Related: backend_linux.go -- Apply buffers the complete kernel batch before submission.
// Upstream: github.com/google/nftables v0.3.0 and github.com/mdlayher/netlink v1.11.2.

package firewallnft

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"github.com/mdlayher/netlink/nltest"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
)

func TestNftRestoreReceiptCannotBeRegisteredAsPolicy(t *testing.T) {
	require.False(t, strings.HasPrefix(restoreReceiptTable, zeTablePrefix))
	require.Error(t, firewall.RegisterTables("test-owner", []firewall.Table{{Name: restoreReceiptTable, Family: firewall.FamilyInet}}))
}

func TestNftRestoreReceiptOnlyClaimsPublishedTables(t *testing.T) {
	marker := nftRestoreReceiptTable()
	owned := &nftables.Table{Name: "ze_tentative", Family: nftables.TableFamilyINet}
	otherFamily := &nftables.Table{Name: owned.Name, Family: nftables.TableFamilyIPv4}
	foreign := &nftables.Table{Name: "ze_foreign", Family: nftables.TableFamilyINet}
	receipt, err := parseNftRestoreReceipt([]*nftables.Chain{
		{Table: marker, Name: "generation_0123456789abcdef0123456789abcdef"},
		{Table: marker, Name: restoreReceiptTableClaimPrefix + restoreTableClaim(owned)},
	})
	require.NoError(t, err)
	require.True(t, receipt.orphan(owned), "boot must remove a tentative table absent from the selected config")
	require.False(t, receipt.orphan(otherFamily))
	require.False(t, receipt.orphan(foreign), "a name prefix alone must not authorize recovery deletion")
}

func TestNftRestoreSendsCompleteBatchWithOrderedRecovery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reject bool
	}{
		{name: "lost acknowledgement"},
		{name: "kernel rejection", reject: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var submitted [][]netlink.Message
			kernelReceipt := "previous"
			const newChain netlink.HeaderType = (unix.NFNL_SUBSYS_NFTABLES << 8) | unix.NFT_MSG_NEWCHAIN
			const newTable netlink.HeaderType = (unix.NFNL_SUBSYS_NFTABLES << 8) | unix.NFT_MSG_NEWTABLE
			conn, err := nftables.New(nftables.WithTestDial(func(messages []netlink.Message) ([]netlink.Message, error) {
				if len(messages) == 0 {
					return nil, io.EOF
				}
				submitted = append(submitted, messages)
				if tc.reject {
					return nltest.Error(int(unix.EINVAL), messages[1:2])
				}
				for _, msg := range messages {
					if msg.Header.Type != newChain {
						continue
					}
					attrs, err := netlink.NewAttributeDecoder(msg.Data[4:])
					if err != nil {
						return nil, err
					}
					for attrs.Next() {
						if attrs.Type() == unix.NFTA_CHAIN_NAME {
							name := attrs.String()
							if strings.HasPrefix(name, restoreReceiptGenerationPrefix) {
								kernelReceipt = name
							}
						}
					}
					if err := attrs.Err(); err != nil {
						return nil, err
					}
				}
				return nil, unix.ENOBUFS
			}))
			require.NoError(t, err)
			candidate := []firewall.Table{{Name: "ze_first", Family: firewall.FamilyInet}, {Name: "ze_second", Family: firewall.FamilyIP}}
			generation, err := stageNftRestoreBatch(conn, nil, candidate, nftRestoreIdentity{})
			require.NoError(t, err)
			require.Empty(t, submitted, "preparing a replacement cannot emit a netlink write")
			reads := 0
			plan := nftRestorePlan{
				priorReceipt:   "previous",
				candidateBatch: nftRestoreBatch{receipt: generation, flush: func(time.Time) error { return conn.Flush() }},
				read: func(time.Time) (string, error) {
					reads++
					return kernelReceipt, nil
				},
			}
			outcome, err := plan.Select(t.Context(), true)
			require.Len(t, submitted, 1, "complete candidate and generation must use one physical batch")
			messages := submitted[0]
			require.Equal(t, netlink.HeaderType(unix.NFNL_MSG_BATCH_BEGIN), messages[0].Header.Type)
			require.Equal(t, netlink.HeaderType(unix.NFNL_MSG_BATCH_END), messages[len(messages)-1].Header.Type)
			set := make(map[string]bool)
			for _, msg := range messages {
				if msg.Header.Type != newTable {
					continue
				}
				attrs, err := netlink.NewAttributeDecoder(msg.Data[4:])
				require.NoError(t, err)
				for attrs.Next() {
					if attrs.Type() == unix.NFTA_TABLE_NAME {
						set[attrs.String()] = true
					}
				}
				require.NoError(t, attrs.Err())
			}
			require.Equal(t, map[string]bool{"ze_first": true, "ze_second": true, restoreReceiptTable: true}, set)
			if tc.reject {
				require.Error(t, err)
				require.Equal(t, firewall.TableRestorePrevious, outcome)
				require.Zero(t, reads)
			} else {
				require.NoError(t, err)
				require.Equal(t, firewall.TableRestoreCandidate, outcome)
				require.Equal(t, 1, reads)
			}
		})
	}
}

func TestNftRestoreReadsReceiptOnlyAfterSubmissionSettles(t *testing.T) {
	submitted := make(chan struct{})
	finished := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-finished:
		default:
			close(finished)
		}
	})
	reads := 0
	var plan nftRestorePlan
	plan.priorReceipt = "old"
	plan.candidateBatch = nftRestoreBatch{receipt: "new", flush: func(time.Time) error {
		close(submitted)
		<-finished
		return io.ErrUnexpectedEOF
	}}
	plan.read = func(time.Time) (string, error) {
		reads++
		return "new", nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		<-submitted
		cancel()
	}()
	outcome, err := plan.Select(ctx, true)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, firewall.TableRestoreUnknown, outcome)
	require.Zero(t, reads, "a receipt cannot prove ordering while send may still be blocked")
	close(finished)
	outcome, err = plan.Select(t.Context(), true)
	require.NoError(t, err)
	require.Equal(t, firewall.TableRestoreCandidate, outcome)
	require.Equal(t, 1, reads)
}

func TestNftRestoreRequiresMatchingReceiptAfterLostAck(t *testing.T) {
	var plan nftRestorePlan
	plan.priorReceipt = "old"
	plan.candidateBatch = nftRestoreBatch{receipt: "new", flush: func(time.Time) error {
		return io.ErrUnexpectedEOF
	}}
	current := "unexpected"
	plan.read = func(time.Time) (string, error) { return current, nil }
	outcome, err := plan.Select(t.Context(), true)
	require.Error(t, err)
	require.Equal(t, firewall.TableRestoreUnknown, outcome)
	current = "old"
	plan.previousBatch = nftRestoreBatch{receipt: "compensation", flush: func(time.Time) error {
		return errors.New("already previous; must not submit compensation")
	}}
	outcome, err = plan.Select(t.Context(), false)
	require.NoError(t, err)
	require.Equal(t, firewall.TableRestorePrevious, outcome)
}

// VALIDATES: A first-ever live restore with no prior kernel receipt resolves a
// non-sequence Flush transport error to TableRestorePrevious when readback
// confirms the receipt table is still absent.
// PREVENTS: Wedging a box's first live restore in TableRestoreUnknown forever.
func TestNftRestoreFirstLiveRestoreResolvesEmptyPriorReceiptAfterLostAck(t *testing.T) {
	t.Run("immediate resolution", func(t *testing.T) {
		reads := 0
		plan := nftRestorePlan{
			priorReceipt: "",
			candidateBatch: nftRestoreBatch{
				receipt: "generation_0123456789abcdef0123456789abcdef",
				flush:   func(time.Time) error { return io.ErrUnexpectedEOF },
			},
			previousBatch: nftRestoreBatch{
				receipt: "generation_fedcba9876543210fedcba9876543210",
				flush:   func(time.Time) error { return errors.New("already previous; must not submit compensation") },
			},
			read: func(time.Time) (string, error) {
				reads++
				return "", nil
			},
		}

		outcome, err := plan.Select(t.Context(), true)
		require.Error(t, err)
		require.Equal(t, firewall.TableRestorePrevious, outcome)
		require.Equal(t, 1, reads)

		outcome, err = plan.Select(t.Context(), false)
		require.NoError(t, err)
		require.Equal(t, firewall.TableRestorePrevious, outcome)
		require.Equal(t, 1, reads)
	})

	t.Run("delayed resolution during abort", func(t *testing.T) {
		readStarted := make(chan struct{})
		releaseRead := make(chan struct{})
		plan := nftRestorePlan{
			priorReceipt: "",
			candidateBatch: nftRestoreBatch{
				receipt: "generation_0123456789abcdef0123456789abcdef",
				flush:   func(time.Time) error { return io.ErrUnexpectedEOF },
			},
			previousBatch: nftRestoreBatch{
				receipt: "generation_fedcba9876543210fedcba9876543210",
				flush:   func(time.Time) error { return errors.New("already previous; must not submit compensation") },
			},
			read: func(time.Time) (string, error) {
				close(readStarted)
				<-releaseRead
				return "", nil
			},
		}

		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			<-readStarted
			cancel()
		}()
		outcome, err := plan.Select(ctx, true)
		require.ErrorIs(t, err, context.Canceled)
		require.Equal(t, firewall.TableRestoreUnknown, outcome)

		close(releaseRead)
		outcome, err = plan.Select(t.Context(), false)
		require.NoError(t, err)
		require.Equal(t, firewall.TableRestorePrevious, outcome)
	})

	t.Run("missing expected receipt stays unknown", func(t *testing.T) {
		plan := nftRestorePlan{
			priorReceipt: "",
			candidateBatch: nftRestoreBatch{
				receipt: "",
				flush:   func(time.Time) error { return io.ErrUnexpectedEOF },
			},
			read: func(time.Time) (string, error) { return "", nil },
		}
		outcome, err := plan.Select(t.Context(), true)
		require.Error(t, err)
		require.Equal(t, firewall.TableRestoreUnknown, outcome)
	})
}

// VALIDATES: Refusing a partially prepared ruleset leaves the next atomic
// reconcile with only the tables it means to apply.
// PREVENTS: An abandoned candidate being flushed by a later owner.
func TestNftRefusedPreparationDiscardsItsBatch(t *testing.T) {
	var submitted []string
	dial := func(messages []netlink.Message) ([]netlink.Message, error) { //nolint:unparam // the netlink dial hook's signature; this fake answers no reply
		for _, message := range messages {
			const newTable netlink.HeaderType = (unix.NFNL_SUBSYS_NFTABLES << 8) | unix.NFT_MSG_NEWTABLE
			if message.Header.Type != newTable {
				continue
			}
			table, err := netlink.NewAttributeDecoder(message.Data[4:])
			require.NoError(t, err)
			for table.Next() {
				if table.Type() == unix.NFTA_TABLE_NAME {
					submitted = append(submitted, table.String())
				}
			}
			require.NoError(t, table.Err())
		}
		return nil, io.EOF
	}
	newConn := func(*batchBufferSpec) (*nftables.Conn, error) {
		return nftables.New(nftables.WithTestDial(nltest.Func(dial)))
	}
	conn, err := newConn(nil)
	require.NoError(t, err)
	b := &backend{conn: conn, newBatchConn: newConn, applied: make(map[string]struct{})}

	rejected := []firewall.Table{
		{Name: "ze_abandoned", Family: firewall.FamilyInet},
		{Name: "ze_invalid"},
	}
	require.Error(t, b.Apply(rejected))
	require.Empty(t, submitted)

	accepted := []firewall.Table{{Name: "ze_current", Family: firewall.FamilyInet}}
	require.NoError(t, b.Apply(accepted))
	require.Equal(t, []string{"ze_current"}, submitted)
}
