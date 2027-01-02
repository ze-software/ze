//go:build linux

// Design: docs/functional-tests.md -- VPP v2 memfd statseg server for the VPP stub.
// Detail: docs/research/vpp-deployment-reference.md -- VPP v26.06 statseg wire layout facts.
// Related: cmd_vpp_stub.go -- VPP binary API stub running in the same OS process for SO_PEERPIDFD pinning.
// Related: cmd_vpp_stub_stats_other.go -- non-Linux refusal stub.

package vppstub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	vppStatsegVersionV2    = 2
	vppStatsegMemSize      = 64 * 1024
	vppStatsegInitialEpoch = 1

	vppStatDirTypeScalarIndex           int32 = 1
	vppStatDirTypeSimpleCounterVector   int32 = 2
	vppStatDirTypeCombinedCounterVector int32 = 3
	vppStatDirTypeNameVector            int32 = 4
	vppStatDirTypeSymlink               int32 = 6
	vppStatDirTypeGauge                 int32 = 9

	vppStatsegInvalidDirIndex  uint32 = 0xdeadbeef
	vppStatsegWatchInterval           = 25 * time.Millisecond
	vppStatsegSendTimeout             = 5 * time.Second
	vppStatsegDefaultErrorBump uint64 = 10

	vppStubErrTTLName    = "/err/ip4-input/ip4-ttl-exceeded"
	vppStubErrMACName    = "/err/ethernet-input/l3-mac-mismatch"
	vppStubPoolDefault   = "default"
	vppStubBufPoolPrefix = "/buffer-pools/" + vppStubPoolDefault + "/"
	vppStubPoolFaultName = vppStubBufPoolPrefix + "_fault"
	vppStubIfaceLocal0   = "local0"
	vppStubIfaceEth0     = "eth0"
	vppStubNodeIP4Input  = "ip4-input"
	vppStubNodeEthInput  = "ethernet-input"
	vppStubErrTTLThread0 = uint64(10)
	vppStubErrTTLThread1 = uint64(7)
	vppStubErrMACThread0 = uint64(3)
	vppStubErrMACThread1 = uint64(2)

	vppStubEth0RxOctetsThread0 = uint64(64000)
)

// vppStatsegHeaderV2 mirrors VPP's stat_segment_shared_header_t (v2) and
// GoVPP's sharedHeaderV2 so offsets match the 64-bit Linux ABI exactly.
type vppStatsegHeaderV2 struct {
	version     uint64
	base        uintptr
	epoch       int64
	inProgress  int64
	dirVector   uintptr
	errorVector uintptr
}

// vppStatsegDirEntryV2 mirrors VPP's stat_segment_directory_entry_t (v2) and
// GoVPP's statSegDirectoryEntryV2.
type vppStatsegDirEntryV2 struct {
	directoryType int32
	unionData     uint64
	name          [128]byte
}

type vppStatsegDirSpec struct {
	name      string
	dirType   int32
	unionData uint64
}

type vppStatsegFaultSlot struct {
	offset  int
	healthy uint64
	faulted uint64
}

type vppStatsegBuilder struct {
	mem     []byte
	nextOff int
}

// vppStubStatsServer owns one Linux memfd-backed VPP v2 statseg and a Unix
// SOCK_SEQPACKET listener in the same process as the binary API stub.
// Safe for concurrent use; callers MUST call Close when done.
type vppStubStatsServer struct {
	cfg      vppStubStatsConfig
	verbose  bool
	memfd    int
	mem      []byte
	listener *net.UnixListener

	mu           sync.Mutex
	faultSlots   map[string]vppStatsegFaultSlot
	activeFaults map[string]bool
	errCells     [][]int // [thread][errorSlot] byte offsets in mem
	lastBump     uint64
	// eth0RxOctetsCell is the byte offset in mem of the octets that eth0 received on thread 0.
	eth0RxOctetsCell int
	closed           bool

	cancel    context.CancelFunc
	wg        sync.WaitGroup
	closeOnce sync.Once
}

func startVPPStubStats(ctx context.Context, cfg *vppStubStatsConfig, verbose bool) (io.Closer, error) {
	return newVPPStubStatsServer(ctx, cfg, verbose)
}

func newVPPStubStatsServer(parent context.Context, cfg *vppStubStatsConfig, verbose bool) (*vppStubStatsServer, error) {
	memfd, err := unix.MemfdCreate("ze-vpp-stub-statseg", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, fmt.Errorf("create stats memfd: %w", err)
	}
	if err := unix.Ftruncate(memfd, vppStatsegMemSize); err != nil {
		_ = unix.Close(memfd) //nolint:errcheck // error path cleanup
		return nil, fmt.Errorf("size stats memfd: %w", err)
	}
	mem, err := unix.Mmap(memfd, 0, vppStatsegMemSize, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		_ = unix.Close(memfd) //nolint:errcheck // error path cleanup
		return nil, fmt.Errorf("mmap stats memfd: %w", err)
	}

	faultsCopy := make(vppStubStatsFaults, len(cfg.faults))
	maps.Copy(faultsCopy, cfg.faults)
	srv := &vppStubStatsServer{
		cfg: vppStubStatsConfig{
			socketPath:      cfg.socketPath,
			perNodeCounters: cfg.perNodeCounters,
			errorBumpFile:   cfg.errorBumpFile,
			trafficFile:     cfg.trafficFile,
			faults:          faultsCopy,
		},
		verbose:      verbose,
		memfd:        memfd,
		mem:          mem,
		faultSlots:   make(map[string]vppStatsegFaultSlot, 7),
		activeFaults: make(map[string]bool, len(cfg.faults)),
	}
	if err := srv.populateStatseg(); err != nil {
		_ = srv.releaseMemory() //nolint:errcheck // error path cleanup
		return nil, err
	}
	if err := srv.syncState(); err != nil {
		_ = srv.releaseMemory() //nolint:errcheck // error path cleanup
		return nil, err
	}

	_ = os.Remove(cfg.socketPath) //nolint:errcheck // stale socket cleanup before bind
	addr := &net.UnixAddr{Name: cfg.socketPath, Net: "unixpacket"}
	listener, err := net.ListenUnix("unixpacket", addr)
	if err != nil {
		_ = srv.releaseMemory() //nolint:errcheck // error path cleanup
		return nil, fmt.Errorf("listen stats socket %s: %w", cfg.socketPath, err)
	}
	if err := os.Chmod(cfg.socketPath, 0o600); err != nil {
		listener.Close()          //nolint:errcheck // error path cleanup
		os.Remove(cfg.socketPath) //nolint:errcheck // error path cleanup
		_ = srv.releaseMemory()   //nolint:errcheck // error path cleanup
		return nil, err
	}
	srv.listener = listener

	srvCtx, cancel := context.WithCancel(parent)
	srv.cancel = cancel

	// Long-lived lifecycle workers owned by srv and joined by Close.
	srv.wg.Add(1)
	go srv.closeOnCancel(srvCtx)

	srv.wg.Add(1)
	go srv.acceptLoop(srvCtx)

	if len(srv.cfg.faults) > 0 || srv.cfg.errorBumpFile != "" || srv.cfg.trafficFile != "" {
		srv.wg.Add(1)
		go srv.watchLoop(srvCtx)
	}

	return srv, nil
}

// Close stops the stats listener, unlinks the socket, joins worker goroutines,
// unmaps the memfd, and closes the descriptor. Safe to call multiple times.
func (s *vppStubStatsServer) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.listener != nil {
			_ = s.listener.Close() //nolint:errcheck // shutdown cleanup
		}
		s.wg.Wait()
		if s.cfg.socketPath != "" {
			_ = os.Remove(s.cfg.socketPath) //nolint:errcheck // shutdown cleanup
		}
		s.mu.Lock()
		s.closed = true
		closeErr = s.releaseMemory()
		s.mu.Unlock()
	})
	return closeErr
}

func (s *vppStubStatsServer) closeOnCancel(ctx context.Context) {
	defer s.wg.Done()
	<-ctx.Done()
	_ = s.listener.Close() //nolint:errcheck // unblocks AcceptUnix on shutdown
}

func (s *vppStubStatsServer) releaseMemory() error {
	var errs []error
	if s.mem != nil {
		if err := unix.Munmap(s.mem); err != nil {
			errs = append(errs, err)
		}
		s.mem = nil
	}
	if s.memfd >= 0 {
		if err := unix.Close(s.memfd); err != nil {
			errs = append(errs, err)
		}
		s.memfd = -1
	}
	return errors.Join(errs...)
}

func (s *vppStubStatsServer) acceptLoop(ctx context.Context) {
	defer s.wg.Done()
	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if s.verbose {
				writeVPPStubStderr("vpp stub: stats accept error: ", err.Error())
			}
			return
		}
		if sendErr := sendStatsegFD(conn, s.memfd); sendErr != nil && s.verbose {
			writeVPPStubStderr("vpp stub: stats sendmsg error: ", sendErr.Error())
		}
		conn.Close() //nolint:errcheck // per-connection cleanup
	}
}

func (s *vppStubStatsServer) watchLoop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(vppStatsegWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.syncState(); err != nil && s.verbose {
				writeVPPStubStderr("vpp stub: stats watch error: ", err.Error())
			}
		}
	}
}

func sendStatsegFD(conn *net.UnixConn, memfd int) error {
	if err := conn.SetWriteDeadline(time.Now().Add(vppStatsegSendTimeout)); err != nil {
		return err
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	rights := unix.UnixRights(memfd)
	var payload [1]byte
	var sendErr error
	if err := raw.Write(func(sockFD uintptr) bool {
		sendErr = unix.Sendmsg(int(sockFD), payload[:], rights, nil, 0)
		if errors.Is(sendErr, unix.EAGAIN) {
			return false
		}
		if errors.Is(sendErr, unix.EWOULDBLOCK) {
			return false
		}
		return true
	}); err != nil {
		return err
	}
	return sendErr
}

func (b *vppStatsegBuilder) alloc(size int) (int, error) {
	if rem := b.nextOff % 8; rem != 0 {
		b.nextOff += 8 - rem
	}
	if b.nextOff+size > len(b.mem) {
		return 0, fmt.Errorf("vpp stub statseg buffer exhausted: need %d bytes, capacity %d", b.nextOff+size, len(b.mem))
	}
	off := b.nextOff
	b.nextOff += size
	return off, nil
}

func (b *vppStatsegBuilder) allocVecHeader(length uint32, payloadBytes int) (hdrOff, dataOff int, err error) {
	hdrOff, err = b.alloc(8 + payloadBytes)
	if err != nil {
		return 0, 0, err
	}
	*(*uint64)(unsafe.Pointer(&b.mem[hdrOff])) = uint64(length) //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
	return hdrOff, hdrOff + 8, nil
}

func (b *vppStatsegBuilder) addNameVector(names []string) (int, error) {
	_, outerDataOff, err := b.allocVecHeader(uint32(len(names)), len(names)*8) //nolint:gosec // small fixed test vector
	if err != nil {
		return 0, err
	}
	for i, name := range names {
		// GoVPP UpdateEntryData requires trailing NUL (nameVectorLen == len(name)+1).
		withNul := len(name) + 1
		_, innerDataOff, err := b.allocVecHeader(uint32(withNul), withNul) //nolint:gosec // short fixed name
		if err != nil {
			return 0, err
		}
		copy(b.mem[innerDataOff:innerDataOff+len(name)], name)
		b.mem[innerDataOff+len(name)] = 0
		*(*uint64)(unsafe.Pointer(&b.mem[outerDataOff+i*8])) = uint64(innerDataOff) //nolint:gosec // offset within 64 KiB buffer
	}
	return outerDataOff, nil
}

func (b *vppStatsegBuilder) addSimpleCounterVector(rows [][]uint64, initialLen uint32) (hdrOff, dataOff int, cellOffsets [][]int, err error) {
	hdrOff, dataOff, err = b.allocVecHeader(initialLen, len(rows)*8)
	if err != nil {
		return 0, 0, nil, err
	}
	cellOffsets = make([][]int, len(rows))
	for i, row := range rows {
		_, innerDataOff, err := b.allocVecHeader(uint32(len(row)), len(row)*8) //nolint:gosec // small fixed test vector
		if err != nil {
			return 0, 0, nil, err
		}
		*(*uint64)(unsafe.Pointer(&b.mem[dataOff+i*8])) = uint64(innerDataOff) //nolint:gosec // offset within 64 KiB buffer
		cellOffsets[i] = make([]int, len(row))
		for j, val := range row {
			cellOff := innerDataOff + j*8
			*(*uint64)(unsafe.Pointer(&b.mem[cellOff])) = val //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
			cellOffsets[i][j] = cellOff
		}
	}
	return hdrOff, dataOff, cellOffsets, nil
}

func (b *vppStatsegBuilder) addCombinedCounterVector(rows [][][2]uint64) (int, error) {
	_, outerDataOff, err := b.allocVecHeader(uint32(len(rows)), len(rows)*8) //nolint:gosec // small fixed test vector
	if err != nil {
		return 0, err
	}
	for i, row := range rows {
		_, innerDataOff, err := b.allocVecHeader(uint32(len(row)), len(row)*16) //nolint:gosec // small fixed test vector
		if err != nil {
			return 0, err
		}
		*(*uint64)(unsafe.Pointer(&b.mem[outerDataOff+i*8])) = uint64(innerDataOff) //nolint:gosec // offset within 64 KiB buffer
		for j, pair := range row {
			pairOff := innerDataOff + j*16
			*(*uint64)(unsafe.Pointer(&b.mem[pairOff])) = pair[0]   //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
			*(*uint64)(unsafe.Pointer(&b.mem[pairOff+8])) = pair[1] //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
		}
	}
	return outerDataOff, nil
}

func packVPPStatsegSymlink(dirIndex, itemIndex uint32) uint64 {
	return uint64(dirIndex) | (uint64(itemIndex) << 32)
}

func (s *vppStubStatsServer) populateStatseg() error {
	b := &vppStatsegBuilder{
		mem:     s.mem,
		nextOff: 64, // past 48-byte vppStatsegHeaderV2, 8-byte aligned
	}

	// 1. Interfaces (/if/*): 2 interfaces (local0, eth0) across 2 threads.
	ifNamesOff, err := b.addNameVector([]string{vppStubIfaceLocal0, vppStubIfaceEth0})
	if err != nil {
		return err
	}
	ifRxOff, err := b.addCombinedCounterVector([][][2]uint64{
		{{10, 640}, {100, vppStubEth0RxOctetsThread0}},
		{{5, 320}, {50, 32000}},
	})
	if err != nil {
		return err
	}
	// The row of thread 0 has a pair of packets and octets for each interface, and eth0
	// is the second.
	thread0 := int(*(*uint64)(unsafe.Pointer(&s.mem[ifRxOff]))) //nolint:gosec // offset within 64 KiB buffer
	s.eth0RxOctetsCell = thread0 + 16 + 8
	ifTxOff, err := b.addCombinedCounterVector([][][2]uint64{
		{{4, 256}, {80, 51200}},
		{{2, 128}, {40, 25600}},
	})
	if err != nil {
		return err
	}
	ifDropsHdrOff, ifDropsOff, _, err := b.addSimpleCounterVector([][]uint64{
		{1, 3},
		{0, 2},
	}, 2)
	if err != nil {
		return err
	}
	_, ifRxErrOff, _, err := b.addSimpleCounterVector([][]uint64{
		{0, 2},
		{0, 1},
	}, 2)
	if err != nil {
		return err
	}
	_, ifTxErrOff, _, err := b.addSimpleCounterVector([][]uint64{
		{0, 1},
		{0, 1},
	}, 2)
	if err != nil {
		return err
	}

	// 2. Workers (/sys/vector_rate_per_worker): VPP v26.06 [1][n_threads]
	// layout with 2 threads (main "0" = 12, worker "1" = 34). A second row is
	// pre-allocated so fault injection can flip outer length 1 -> 2 safely.
	workerRateHdrOff, workerRateOff, _, err := b.addSimpleCounterVector([][]uint64{
		{12, 34},
		{12, 34},
	}, 1)
	if err != nil {
		return err
	}

	// 3. Errors: backing vector "/err" (no trailing slash so GetErrorStats's
	// "/err/" pattern matches only the symlinks below), 2 threads x 2 slots.
	_, errVecOff, errCells, err := b.addSimpleCounterVector([][]uint64{
		{vppStubErrTTLThread0, vppStubErrMACThread0},
		{vppStubErrTTLThread1, vppStubErrMACThread1},
	}, 2)
	if err != nil {
		return err
	}
	s.errCells = errCells

	// 4. Buffer pools fault backing vector ("/stub/buf_fault" matches no group
	// pattern; referenced by /buffer-pools/default/_fault symlink).
	_, bufFaultVecOff, _, err := b.addSimpleCounterVector([][]uint64{{0}}, 1)
	if err != nil {
		return err
	}

	// 5. Memory (/mem/main heap, /mem/stat segment, /mem/statseg/{total,used}).
	// Main heap pre-allocates 2 rows with initial length 1 so fault injection
	// can flip outer length 1 -> 2 safely.
	mainHeapRow := []uint64{67108864, 16777216, 50331648, 0, 16777216, 4, 0}
	mainHeapHdrOff, mainHeapOff, _, err := b.addSimpleCounterVector([][]uint64{
		mainHeapRow,
		mainHeapRow,
	}, 1)
	if err != nil {
		return err
	}
	statHeapRow := []uint64{33554432, 4194304, 29360128, 0, 4194304, 2, 0}
	_, statHeapOff, _, err := b.addSimpleCounterVector([][]uint64{statHeapRow}, 1)
	if err != nil {
		return err
	}

	entries := []vppStatsegDirSpec{
		// Backing vectors first so their directory indices are known for symlinks.
		{name: "/err", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(errVecOff)},                 //nolint:gosec // buffer offset
		{name: "/stub/buf_fault", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(bufFaultVecOff)}, //nolint:gosec // buffer offset

		// Interfaces.
		{name: "/if/names", dirType: vppStatDirTypeNameVector, unionData: uint64(ifNamesOff)},             //nolint:gosec // buffer offset
		{name: "/if/rx", dirType: vppStatDirTypeCombinedCounterVector, unionData: uint64(ifRxOff)},        //nolint:gosec // buffer offset
		{name: "/if/tx", dirType: vppStatDirTypeCombinedCounterVector, unionData: uint64(ifTxOff)},        //nolint:gosec // buffer offset
		{name: "/if/drops", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(ifDropsOff)},    //nolint:gosec // buffer offset
		{name: "/if/rx-error", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(ifRxErrOff)}, //nolint:gosec // buffer offset
		{name: "/if/tx-error", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(ifTxErrOff)}, //nolint:gosec // buffer offset

		// System & workers.
		{name: "/sys/vector_rate", dirType: vppStatDirTypeGauge, unionData: 42},
		{name: "/sys/input_rate", dirType: vppStatDirTypeScalarIndex, unionData: 1000},
		{name: "/sys/num_worker_threads", dirType: vppStatDirTypeGauge, unionData: 1},
		{name: "/sys/heartbeat", dirType: vppStatDirTypeScalarIndex, unionData: 1},
		{name: "/sys/vector_rate_per_worker", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(workerRateOff)}, //nolint:gosec // buffer offset

		// Errors (symlinks into directory entry 0 "/err").
		{name: vppStubErrTTLName, dirType: vppStatDirTypeSymlink, unionData: packVPPStatsegSymlink(0, 0)},
		{name: vppStubErrMACName, dirType: vppStatDirTypeSymlink, unionData: packVPPStatsegSymlink(0, 1)},

		// Buffer pools (STAT_DIR_TYPE_GAUGE = 9 plus fault-injection symlink to entry 1).
		{name: vppStubBufPoolPrefix + "cached", dirType: vppStatDirTypeGauge, unionData: 256},
		{name: vppStubBufPoolPrefix + "used", dirType: vppStatDirTypeGauge, unionData: 1024},
		{name: vppStubBufPoolPrefix + "available", dirType: vppStatDirTypeGauge, unionData: 15104},
		{name: vppStubPoolFaultName, dirType: vppStatDirTypeSymlink, unionData: packVPPStatsegSymlink(1, 0)},

		// Memory.
		{name: "/mem/main heap", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(mainHeapOff)},    //nolint:gosec // buffer offset
		{name: "/mem/stat segment", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(statHeapOff)}, //nolint:gosec // buffer offset
		{name: "/mem/statseg/total", dirType: vppStatDirTypeGauge, unionData: 33554432},
		{name: "/mem/statseg/used", dirType: vppStatDirTypeGauge, unionData: 4194304},
	}

	var nodeClocksHdrOff int
	if s.cfg.perNodeCounters {
		nodeNamesOff, err := b.addNameVector([]string{vppStubNodeIP4Input, vppStubNodeEthInput})
		if err != nil {
			return err
		}
		var nodeClocksOff int
		nodeClocksHdrOff, nodeClocksOff, _, err = b.addSimpleCounterVector([][]uint64{
			{5000, 3000},
			{4000, 2000},
		}, 2)
		if err != nil {
			return err
		}
		_, nodeVectorsOff, _, err := b.addSimpleCounterVector([][]uint64{
			{200, 150},
			{100, 50},
		}, 2)
		if err != nil {
			return err
		}
		_, nodeCallsOff, _, err := b.addSimpleCounterVector([][]uint64{
			{50, 40},
			{25, 20},
		}, 2)
		if err != nil {
			return err
		}
		entries = append(entries,
			vppStatsegDirSpec{name: "/sys/node/names", dirType: vppStatDirTypeNameVector, unionData: uint64(nodeNamesOff)},              //nolint:gosec // buffer offset
			vppStatsegDirSpec{name: "/sys/node/clocks", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(nodeClocksOff)},   //nolint:gosec // buffer offset
			vppStatsegDirSpec{name: "/sys/node/vectors", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(nodeVectorsOff)}, //nolint:gosec // buffer offset
			vppStatsegDirSpec{name: "/sys/node/calls", dirType: vppStatDirTypeSimpleCounterVector, unionData: uint64(nodeCallsOff)},     //nolint:gosec // buffer offset
		)
	}

	entrySize := int(unsafe.Sizeof(vppStatsegDirEntryV2{}))
	unionOff := int(unsafe.Offsetof(vppStatsegDirEntryV2{}.unionData))
	_, dirVecDataOff, err := b.allocVecHeader(uint32(len(entries)), len(entries)*entrySize) //nolint:gosec // small fixed directory
	if err != nil {
		return err
	}

	errTTLUnionOff := 0
	bufFaultUnionOff := 0
	for i, spec := range entries {
		entryOff := dirVecDataOff + i*entrySize
		entry := (*vppStatsegDirEntryV2)(unsafe.Pointer(&s.mem[entryOff])) //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
		entry.directoryType = spec.dirType
		entry.unionData = spec.unionData
		copy(entry.name[:len(entry.name)-1], spec.name)
		switch spec.name {
		case vppStubErrTTLName:
			errTTLUnionOff = entryOff + unionOff
		case vppStubPoolFaultName:
			bufFaultUnionOff = entryOff + unionOff
		}
	}

	s.faultSlots[vppStubStatsGroupInterfaces] = vppStatsegFaultSlot{
		offset:  ifDropsHdrOff,
		healthy: 2,
		faulted: 1,
	}
	s.faultSlots[vppStubStatsGroupSystem] = vppStatsegFaultSlot{
		offset:  workerRateHdrOff,
		healthy: 1,
		faulted: 2,
	}
	s.faultSlots[vppStubStatsGroupWorkers] = vppStatsegFaultSlot{
		offset:  workerRateHdrOff,
		healthy: 1,
		faulted: 2,
	}
	s.faultSlots[vppStubStatsGroupErrors] = vppStatsegFaultSlot{
		offset:  errTTLUnionOff,
		healthy: packVPPStatsegSymlink(0, 0),
		faulted: packVPPStatsegSymlink(vppStatsegInvalidDirIndex, 0),
	}
	s.faultSlots[vppStubStatsGroupBufferPools] = vppStatsegFaultSlot{
		offset:  bufFaultUnionOff,
		healthy: packVPPStatsegSymlink(1, 0),
		faulted: packVPPStatsegSymlink(vppStatsegInvalidDirIndex, 0),
	}
	s.faultSlots[vppStubStatsGroupMemory] = vppStatsegFaultSlot{
		offset:  mainHeapHdrOff,
		healthy: 1,
		faulted: 2,
	}
	if s.cfg.perNodeCounters {
		s.faultSlots[vppStubStatsGroupNodes] = vppStatsegFaultSlot{
			offset:  nodeClocksHdrOff,
			healthy: 2,
			faulted: 1,
		}
	}

	// Publish the v2 shared header with base=0 so every stored pointer is a
	// direct byte offset valid across any client mmap address, and
	// errorVector=0 so GoVPP selects VPP v2 dirTypeMapping (including GAUGE 9).
	hdr := (*vppStatsegHeaderV2)(unsafe.Pointer(&s.mem[0])) //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
	hdr.version = vppStatsegVersionV2
	hdr.base = 0
	hdr.epoch = vppStatsegInitialEpoch
	hdr.inProgress = 0
	hdr.dirVector = uintptr(dirVecDataOff)
	hdr.errorVector = 0
	return nil
}

// syncState reads the error bump file and fault trigger files and atomically
// applies any state transitions to the shared memfd.
func (s *vppStubStatsServer) syncState() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if s.mem == nil {
		return nil
	}
	if err := s.syncErrorBumpLocked(); err != nil {
		return err
	}
	if err := s.syncTrafficLocked(); err != nil {
		return err
	}
	return s.syncFaultsLocked()
}

// syncTrafficLocked gives eth0 the octets of the traffic file on top of those it
// starts with. A file without a number is an error: the caller that wrote it in
// two steps would otherwise see a count that nobody asked for.
func (s *vppStubStatsServer) syncTrafficLocked() error {
	if s.cfg.trafficFile == "" {
		return nil
	}
	raw, err := os.ReadFile(s.cfg.trafficFile) //nolint:gosec // test-controlled scratch file
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read stats traffic file %s: %w", s.cfg.trafficFile, err)
	}
	octets, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return fmt.Errorf("parse stats traffic file %s: %w", s.cfg.trafficFile, err)
	}
	s.storeUint64(s.eth0RxOctetsCell, vppStubEth0RxOctetsThread0+octets)
	return nil
}

func (s *vppStubStatsServer) syncErrorBumpLocked() error {
	if s.cfg.errorBumpFile == "" {
		return nil
	}
	bump, err := readVPPErrorBump(s.cfg.errorBumpFile)
	if err != nil {
		return err
	}
	if bump == s.lastBump {
		return nil
	}
	add0 := bump - bump/2
	add1 := bump / 2
	// Update counter cells atomically without bumping epoch so GoVPP polls 2+
	// exercise the patched UpdateDir symlink path rather than PrepareDir.
	s.storeUint64(s.errCells[0][0], vppStubErrTTLThread0+add0)
	s.storeUint64(s.errCells[1][0], vppStubErrTTLThread1+add1)
	s.storeUint64(s.errCells[0][1], vppStubErrMACThread0+add0)
	s.storeUint64(s.errCells[1][1], vppStubErrMACThread1+add1)
	s.lastBump = bump
	return nil
}

func readVPPErrorBump(path string) (uint64, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // test-controlled scratch file
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read stats error bump file %s: %w", path, err)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return vppStatsegDefaultErrorBump, nil
	}
	val, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse stats error bump file %s: %w", path, err)
	}
	return val, nil
}

func (s *vppStubStatsServer) syncFaultsLocked() error {
	if len(s.cfg.faults) == 0 {
		return nil
	}
	// Track whether any slot transitioned so idle watch ticks write nothing,
	// and recovery bumps epoch once to trigger clean PrepareDir refreshes.
	changed := false
	recovered := false
	desiredByOffset := make(map[int]vppStatsegFaultSlot, len(s.cfg.faults))
	activeByOffset := make(map[int]bool, len(s.cfg.faults))
	for group, path := range s.cfg.faults {
		slot, ok := s.faultSlots[group]
		if !ok {
			return fmt.Errorf("vpp stub: no fault slot registered for stats group %s", group)
		}
		_, err := os.Stat(path) //nolint:gosec // test-controlled scratch file
		active := true
		if errors.Is(err, fs.ErrNotExist) {
			active = false
		} else if err != nil {
			return fmt.Errorf("stat fault file for stats group %s: %w", group, err)
		}
		prev := s.activeFaults[group]
		if prev != active {
			changed = true
		}
		if prev && !active {
			recovered = true
		}
		s.activeFaults[group] = active
		desiredByOffset[slot.offset] = slot
		if active {
			activeByOffset[slot.offset] = true
		}
	}
	if !changed {
		return nil
	}

	if recovered {
		s.storeInProgress(1)
	}
	for offset, slot := range desiredByOffset {
		if activeByOffset[offset] {
			// Activate fault without bumping epoch so GoVPP's UpdateDir hits
			// the mismatch/invalid symlink directly on the targeted group.
			s.storeUint64(offset, slot.faulted)
		} else {
			s.storeUint64(offset, slot.healthy)
		}
	}
	if recovered {
		s.bumpEpoch()
		s.storeInProgress(0)
	}
	return nil
}

func (s *vppStubStatsServer) storeUint64(off int, val uint64) {
	atomic.StoreUint64((*uint64)(unsafe.Pointer(&s.mem[off])), val) //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
}

func (s *vppStubStatsServer) storeInProgress(val int64) {
	off := int(unsafe.Offsetof(vppStatsegHeaderV2{}.inProgress))
	atomic.StoreInt64((*int64)(unsafe.Pointer(&s.mem[off])), val) //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
}

func (s *vppStubStatsServer) bumpEpoch() {
	off := int(unsafe.Offsetof(vppStatsegHeaderV2{}.epoch))
	atomic.AddInt64((*int64)(unsafe.Pointer(&s.mem[off])), 1) //nolint:gosec // bounded offset in 64 KiB statseg mmap buffer
}
