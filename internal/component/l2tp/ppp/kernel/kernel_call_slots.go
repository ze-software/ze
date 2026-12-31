// Design: docs/research/l2tpv2-ze-integration.md -- PPP descriptors and the runtime poller
// Related: original_pair_abi_linux.go -- pppPairPeerOperation, the call it bounds

package kernel

// maxKernelCalls is how many PPP pair operations run in the kernel at once.
// The kernel takes most of them one after the other, so more only wait there.
const maxKernelCalls = 64

// kernelCallSlots holds one token for each pair operation in the kernel.
var kernelCallSlots = make(chan struct{}, maxKernelCalls)

// withKernelCallSlot runs one kernel call in a slot, and waits for a free slot
// first. A goroutine that waits here holds no OS thread, and one that sleeps in
// the kernel does. When a tunnel or a power supply fails, every subscriber ends
// at the same moment: 6000 lines took more than 4000 threads, and Go ends a
// process at 10,000.
//
// call MUST be the system call alone. It MUST NOT wait for a lock, for another
// slot or for os.File.Close, which waits for the callers that hold the file and
// can themselves wait here.
func withKernelCallSlot(call func() error) error {
	kernelCallSlots <- struct{}{}
	defer func() { <-kernelCallSlots }()
	return call()
}
