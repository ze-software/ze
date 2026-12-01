//go:build linux

// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- atomic nftables restore receipt.

package firewallnft

import (
	"context"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/test/userns"
)

// The fixture executes real nftables batches in a disposable namespace. It
// drops the completion result after an actual acknowledged commit to exercise
// ordered receipt readback, and makes the kernel reject a batch containing an
// invalid deletion to prove that no subset of the attempted merge lands.
func TestNftRestoreKernelReceiptAndBootIsolation(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		ns, err := netns.Get()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, ns.Close()) })
		newConn := func(deadline time.Time) (*nftables.Conn, error) {
			// Select dispatches on a worker that may run on a different OS thread.
			return nftables.New(nftables.WithNetNSFd(int(ns)), nftables.WithSockOptions(func(c *netlink.Conn) error {
				return c.SetDeadline(deadline)
			}))
		}
		deadline, _ := ctx.Deadline()
		currentReceipt := func(end time.Time) (string, error) {
			reader, err := newConn(end)
			if err != nil {
				return "", err
			}
			receipt, err := readNftRestoreReceiptState(reader)
			return receipt.generation, err
		}
		const installedIntent = "0123456789abcdef0123456789abcdef"
		const otherIntent = "fedcba9876543210fedcba9876543210"
		const candidateTable = "ze_tentative_filter"
		const outsideTable = "ze_sibling_filter"
		addNftIntegrationTable(t, outsideTable)
		candidate := []firewall.Table{{Name: candidateTable, Family: firewall.FamilyInet}}

		refusedConn, err := newConn(deadline)
		require.NoError(t, err)
		missing := &nftables.Table{Name: "unowned_missing_table", Family: nftables.TableFamilyINet}
		refusedGeneration, err := stageNftRestoreBatch(refusedConn, []*nftables.Table{missing}, candidate,
			nftRestoreIdentity{intent: installedIntent, tentative: true})
		require.NoError(t, err)
		refused := nftRestorePlan{
			candidateBatch: nftRestoreBatch{receipt: refusedGeneration, flush: func(time.Time) error { return refusedConn.Flush() }},
			read:           currentReceipt,
		}
		outcome, err := refused.Select(ctx, true)
		require.Error(t, err)
		require.Equal(t, firewall.TableRestorePrevious, outcome)
		requireNftTableAbsent(t, candidateTable)
		requireNftTableAbsent(t, restoreReceiptTable)
		requireNftTablePresent(t, outsideTable)

		committedConn, err := newConn(deadline)
		require.NoError(t, err)
		generation, err := stageNftRestoreBatch(committedConn, nil, candidate,
			nftRestoreIdentity{intent: installedIntent, tentative: true})
		require.NoError(t, err)
		committed := nftRestorePlan{
			candidateBatch: nftRestoreBatch{receipt: generation, flush: func(time.Time) error {
				if err := committedConn.Flush(); err != nil {
					return err
				}
				return unix.ENOBUFS
			}},
			read: currentReceipt,
		}
		outcome, err = committed.Select(ctx, true)
		require.NoError(t, err)
		require.Equal(t, firewall.TableRestoreCandidate, outcome)
		requireNftTablePresent(t, candidateTable)
		requireNftTablePresent(t, restoreReceiptTable)

		boot := newNftIntegrationBackend(t)
		require.NoError(t, boot.RecoverPreviousTableRestore(ctx, otherIntent))
		requireNftTablePresent(t, candidateTable)
		require.NoError(t, boot.RecoverPreviousTableRestore(ctx, installedIntent))
		requireNftTableAbsent(t, candidateTable)
		requireNftTableAbsent(t, restoreReceiptTable)
		requireNftTablePresent(t, outsideTable)
	})
}
