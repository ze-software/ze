// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the one GoVPP channel of the writer
// Related: doctor_table.go -- tableIDDoctorFindings

package fibvpp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip"
)

// heldChannel is a testChannel whose dumps answer nothing until answer closes. It reports
// each dump on asked.
type heldChannel struct {
	*testChannel
	asked  chan struct{}
	answer chan struct{}
}

func (c *heldChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	ctx := c.testChannel.SendMultiRequest(msg)
	c.asked <- struct{}{}
	return heldDump{ctx: ctx, answer: c.answer}
}

type heldDump struct {
	ctx    api.MultiRequestCtx
	answer chan struct{}
}

func (d heldDump) ReceiveReply(details api.Message) (bool, error) {
	<-d.answer
	return d.ctx.ReceiveReply(details)
}

// TestTableIDCheckKeepsTheWriterOffItsChannel holds the answer of VPP to the
// ip_table_dump of the fib-vpp-table-id check, and asks whether the writer could send a
// request meanwhile. The writer sends each one under f.mu.
//
// VALIDATES: the check holds f.mu from its request until the answer of VPP.
// PREVENTS: a route or label request beside the check on the one GoVPP channel, where each
// reader takes what comes first: one of the two then fails and the other waits for the whole
// reply bound (TestFibVPPConformanceTableIDPendingThenRestart ran out of its 10 seconds).
func TestTableIDCheckKeepsTheWriterOffItsChannel(t *testing.T) {
	ch := &testChannel{ipTables: append(bothFamilies(), ip.IPTable{TableID: 100})}
	f := newStaleRouteWriter(ch)
	f.ipTableID = 100
	held := &heldChannel{testChannel: ch, asked: make(chan struct{}, 1), answer: make(chan struct{})}
	f.routes.ch = held

	findings := make(chan int, 1)
	go func() { findings <- len(tableIDDoctorFindings(f, 100)) }()
	select {
	case <-held.asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the check did not ask VPP for its tables")
	}
	free := f.mu.TryLock()
	if free {
		f.mu.Unlock()
	}
	close(held.answer)
	require.Zero(t, <-findings, "VPP holds table 100")
	require.False(t, free, "the writer could send a request while the check waited for VPP on the same channel")
}
