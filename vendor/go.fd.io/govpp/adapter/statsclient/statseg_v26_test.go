// Copyright (c) 2026 Ze Contributors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at:
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package statsclient

import (
	"encoding/binary"
	"runtime"
	"testing"
	"unsafe"

	"go.fd.io/govpp/adapter"
)

type testDirEntrySpec struct {
	name      string
	dirType   dirType
	unionData uint64
}

type testStatSegV2 struct {
	t       *testing.T
	buf     []byte
	base    uint64
	nextOff int
}

func newTestStatSegV2(t *testing.T) *testStatSegV2 {
	t.Helper()
	buf := make([]byte, 16384)
	return &testStatSegV2{
		t:       t,
		buf:     buf,
		base:    uint64(uintptr(unsafe.Pointer(&buf[0]))),
		nextOff: 64, // past 48-byte sharedHeaderV2, 8-byte aligned
	}
}

func (s *testStatSegV2) alloc(size int) int {
	s.t.Helper()
	if rem := s.nextOff % 8; rem != 0 {
		s.nextOff += 8 - rem
	}
	if s.nextOff+size > len(s.buf) {
		s.t.Fatalf("test statseg buffer exhausted (need %d, have %d)", s.nextOff+size, len(s.buf))
	}
	off := s.nextOff
	s.nextOff += size
	return off
}

func (s *testStatSegV2) allocVecHeader(length uint32, payloadBytes int) int {
	s.t.Helper()
	hdrOff := s.alloc(8 + payloadBytes)
	binary.LittleEndian.PutUint64(s.buf[hdrOff:], uint64(length))
	return hdrOff + 8
}

func (s *testStatSegV2) addSimpleCounterVector(threads [][]uint64) (vecDataOff int, cellOffsets [][]int) {
	s.t.Helper()
	vecDataOff = s.allocVecHeader(uint32(len(threads)), len(threads)*8)
	cellOffsets = make([][]int, len(threads))
	for i, row := range threads {
		innerOff := s.allocVecHeader(uint32(len(row)), len(row)*8)
		binary.LittleEndian.PutUint64(s.buf[vecDataOff+i*8:], s.base+uint64(innerOff))
		cellOffsets[i] = make([]int, len(row))
		for j, v := range row {
			cellOff := innerOff + j*8
			binary.LittleEndian.PutUint64(s.buf[cellOff:], v)
			cellOffsets[i][j] = cellOff
		}
	}
	return vecDataOff, cellOffsets
}

func (s *testStatSegV2) writeDirEntries(entries []testDirEntrySpec) []int {
	s.t.Helper()
	entrySize := int(unsafe.Sizeof(statSegDirectoryEntryV2{}))
	typeOff := int(unsafe.Offsetof(statSegDirectoryEntryV2{}.directoryType))
	unionOff := int(unsafe.Offsetof(statSegDirectoryEntryV2{}.unionData))
	nameOff := int(unsafe.Offsetof(statSegDirectoryEntryV2{}.name))

	dirVecOff := s.allocVecHeader(uint32(len(entries)), len(entries)*entrySize)
	offsets := make([]int, len(entries))
	for i, e := range entries {
		off := dirVecOff + i*entrySize
		offsets[i] = off
		binary.LittleEndian.PutUint32(s.buf[off+typeOff:], uint32(e.dirType))
		binary.LittleEndian.PutUint64(s.buf[off+unionOff:], e.unionData)
		copy(s.buf[off+nameOff:off+nameOff+127], e.name)
	}

	binary.LittleEndian.PutUint64(s.buf[unsafe.Offsetof(sharedHeaderV2{}.version):], 2)
	binary.LittleEndian.PutUint64(s.buf[unsafe.Offsetof(sharedHeaderV2{}.base):], s.base)
	binary.LittleEndian.PutUint64(s.buf[unsafe.Offsetof(sharedHeaderV2{}.epoch):], 1)
	binary.LittleEndian.PutUint64(s.buf[unsafe.Offsetof(sharedHeaderV2{}.inProgress):], 0)
	binary.LittleEndian.PutUint64(s.buf[unsafe.Offsetof(sharedHeaderV2{}.dirVector):], s.base+uint64(dirVecOff))
	binary.LittleEndian.PutUint64(s.buf[unsafe.Offsetof(sharedHeaderV2{}.errorVector):], 0)
	return offsets
}

func (s *testStatSegV2) setEntryUnionData(entryOff int, val uint64) {
	unionOff := int(unsafe.Offsetof(statSegDirectoryEntryV2{}.unionData))
	binary.LittleEndian.PutUint64(s.buf[entryOff+unionOff:], val)
}

func (s *testStatSegV2) client() *StatsClient {
	return &StatsClient{
		headerData:  s.buf,
		connected:   1,
		statSegment: newStatSegmentV2(s.buf, int64(len(s.buf))),
	}
}

func packSymlink(index1, index2 uint32) uint64 {
	return uint64(index1) | (uint64(index2) << 32)
}

func TestStatSegmentGaugeMapping(t *testing.T) {
	if got := getStatType(9, false); got != adapter.ScalarIndex {
		t.Fatalf("getStatType(9, false) = %q, want %q", got, adapter.ScalarIndex)
	}

	seg := newTestStatSegV2(t)
	defer runtime.KeepAlive(seg.buf)

	offsets := seg.writeDirEntries([]testDirEntrySpec{
		{name: "/buffer-pools/default-numa-0/available", dirType: 9, unionData: 16384},
		{name: "/buffer-pools/default-numa-0/cached", dirType: 9, unionData: 0},
	})
	sc := seg.client()

	dir, err := sc.PrepareDir("/buffer-pools/")
	if err != nil {
		t.Fatalf("PrepareDir failed: %v", err)
	}
	if len(dir.Entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(dir.Entries))
	}
	if dir.Entries[0].Type != adapter.ScalarIndex || dir.Entries[0].Data != adapter.ScalarStat(16384) {
		t.Fatalf("entry 0 = (%v, %#v), want (ScalarIndex, 16384)", dir.Entries[0].Type, dir.Entries[0].Data)
	}
	if dir.Entries[1].Type != adapter.ScalarIndex || dir.Entries[1].Data != adapter.ScalarStat(0) {
		t.Fatalf("entry 1 = (%v, %#v), want (ScalarIndex, 0)", dir.Entries[1].Type, dir.Entries[1].Data)
	}

	seg.setEntryUnionData(offsets[0], 12000)
	seg.setEntryUnionData(offsets[1], 256)
	if err := sc.UpdateDir(dir); err != nil {
		t.Fatalf("UpdateDir failed: %v", err)
	}
	if dir.Entries[0].Data != adapter.ScalarStat(12000) {
		t.Fatalf("updated entry 0 = %#v, want 12000", dir.Entries[0].Data)
	}
	if dir.Entries[1].Data != adapter.ScalarStat(256) {
		t.Fatalf("updated entry 1 = %#v, want 256", dir.Entries[1].Data)
	}
}

func TestStatSegmentV2UpdateDirSymlink(t *testing.T) {
	t.Run("updates symlinked error counter across polls", func(t *testing.T) {
		seg := newTestStatSegV2(t)
		defer runtime.KeepAlive(seg.buf)

		errVecOff, cells := seg.addSimpleCounterVector([][]uint64{
			{5, 10, 20},
			{3, 7, 11},
		})
		seg.writeDirEntries([]testDirEntrySpec{
			{name: "/sys/err_counters", dirType: 2, unionData: seg.base + uint64(errVecOff)},
			{name: "/err/ip4-input/ip4_drops", dirType: 6, unionData: packSymlink(0, 1)},
			{name: "/err/ip4-input/first_slot", dirType: 6, unionData: packSymlink(0, 0)},
		})
		sc := seg.client()

		dir, err := sc.PrepareDir("/err/")
		if err != nil {
			t.Fatalf("PrepareDir failed: %v", err)
		}
		if len(dir.Entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(dir.Entries))
		}
		assertSimple := func(idx int, want0, want1 adapter.Counter) {
			t.Helper()
			got, ok := dir.Entries[idx].Data.(adapter.SimpleCounterStat)
			if !ok {
				t.Fatalf("entry %d data type = %T, want SimpleCounterStat", idx, dir.Entries[idx].Data)
			}
			if len(got) != 2 || len(got[0]) != 1 || len(got[1]) != 1 || got[0][0] != want0 || got[1][0] != want1 {
				t.Fatalf("entry %d data = %v, want [[%d] [%d]]", idx, got, want0, want1)
			}
		}
		if !dir.Entries[0].Symlink || !dir.Entries[1].Symlink {
			t.Fatalf("expected symlink flags set on both /err/ entries")
		}
		assertSimple(0, 10, 7)
		assertSimple(1, 5, 3)

		binary.LittleEndian.PutUint64(seg.buf[cells[0][1]:], 42)
		binary.LittleEndian.PutUint64(seg.buf[cells[1][1]:], 19)
		binary.LittleEndian.PutUint64(seg.buf[cells[0][0]:], 8)
		binary.LittleEndian.PutUint64(seg.buf[cells[1][0]:], 9)

		if err := sc.UpdateDir(dir); err != nil {
			t.Fatalf("UpdateDir failed: %v", err)
		}
		assertSimple(0, 42, 19)
		assertSimple(1, 8, 9)
	})

	t.Run("rejects out-of-bounds symlink without panicking", func(t *testing.T) {
		seg := newTestStatSegV2(t)
		defer runtime.KeepAlive(seg.buf)

		errVecOff, _ := seg.addSimpleCounterVector([][]uint64{{1, 2}, {3, 4}})
		offsets := seg.writeDirEntries([]testDirEntrySpec{
			{name: "/sys/err_counters", dirType: 2, unionData: seg.base + uint64(errVecOff)},
			{name: "/err/bad/oob_dir", dirType: 6, unionData: packSymlink(999, 0)},
			{name: "/err/bad/oob_item", dirType: 6, unionData: packSymlink(0, 99)},
			{name: "/err/good/becomes_oob", dirType: 6, unionData: packSymlink(0, 1)},
		})
		sc := seg.client()

		dir, err := sc.PrepareDir("/err/")
		if err != nil {
			t.Fatalf("PrepareDir failed: %v", err)
		}
		if dir.Entries[0].Data != nil {
			t.Fatalf("expected nil data for out-of-bounds symlink, got %#v", dir.Entries[0].Data)
		}
		if got, ok := dir.Entries[1].Data.(adapter.SimpleCounterStat); !ok || len(got) != 2 || got[0][0] != 0 || got[1][0] != 0 {
			t.Fatalf("expected zeroed counter for out-of-bounds item index, got %#v", dir.Entries[1].Data)
		}

		seg.setEntryUnionData(offsets[3], packSymlink(999, 0))
		if err := sc.UpdateDir(dir); err == nil {
			t.Fatalf("expected UpdateDir error when symlink mutates out of bounds")
		}
	})

	t.Run("rejects cyclic and self-referential symlinks without panicking", func(t *testing.T) {
		seg := newTestStatSegV2(t)
		defer runtime.KeepAlive(seg.buf)

		errVecOff, _ := seg.addSimpleCounterVector([][]uint64{{11}, {22}})
		offsets := seg.writeDirEntries([]testDirEntrySpec{
			{name: "/err/cycle/self_whole", dirType: 6, unionData: packSymlink(0, ^uint32(0))},
			{name: "/err/cycle/self_item", dirType: 6, unionData: packSymlink(1, 0)},
			{name: "/err/cycle/a", dirType: 6, unionData: packSymlink(3, ^uint32(0))},
			{name: "/err/cycle/b", dirType: 6, unionData: packSymlink(2, ^uint32(0))},
			{name: "/sys/err_counters", dirType: 2, unionData: seg.base + uint64(errVecOff)},
			{name: "/err/cycle/becomes_self", dirType: 6, unionData: packSymlink(4, 0)},
		})
		sc := seg.client()

		dir, err := sc.PrepareDir("/err/")
		if err != nil {
			t.Fatalf("PrepareDir failed: %v", err)
		}
		for i := 0; i < 4; i++ {
			if dir.Entries[i].Data != nil {
				t.Fatalf("cyclic entry %d expected nil data, got %#v", i, dir.Entries[i].Data)
			}
		}

		seg.setEntryUnionData(offsets[5], packSymlink(5, ^uint32(0)))
		if err := sc.UpdateDir(dir); err == nil {
			t.Fatalf("expected UpdateDir error when symlink mutates into self-cycle")
		}
	})
}
