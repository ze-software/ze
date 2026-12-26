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

package core

import (
	"reflect"
	"testing"
	"time"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/api"
)

type stubStatsAPI struct {
	dir *adapter.StatDir
}

func (s *stubStatsAPI) Connect() error                                        { return nil }
func (s *stubStatsAPI) Disconnect() error                                     { return nil }
func (s *stubStatsAPI) ListStats(...string) ([]adapter.StatIdentifier, error) { return nil, nil }
func (s *stubStatsAPI) DumpStats(...string) ([]adapter.StatEntry, error)      { return nil, nil }
func (s *stubStatsAPI) PrepareDir(...string) (*adapter.StatDir, error)        { return s.dir, nil }
func (s *stubStatsAPI) PrepareDirOnIndex(...uint32) (*adapter.StatDir, error) { return s.dir, nil }
func (s *stubStatsAPI) UpdateDir(*adapter.StatDir) error                      { return nil }

func TestGetSystemStatsVectorRatePerWorkerShape(t *testing.T) {
	cases := []struct {
		name string
		data adapter.SimpleCounterStat
		want []uint64
	}{
		{
			name: "v26.06 [1][4] layout",
			data: adapter.SimpleCounterStat{{10, 20, 30, 40}},
			want: []uint64{10, 20, 30, 40},
		},
		{
			name: "legacy [3][1] layout",
			data: adapter.SimpleCounterStat{{10}, {20}, {30}},
			want: []uint64{10, 20, 30},
		},
		{
			name: "single thread [1][1] layout",
			data: adapter.SimpleCounterStat{{42}},
			want: []uint64{42},
		},
		{
			name: "empty outer slice",
			data: adapter.SimpleCounterStat{},
			want: nil,
		},
		{
			name: "empty inner slice single row",
			data: adapter.SimpleCounterStat{{}},
			want: nil,
		},
		{
			name: "nil inner slice single row",
			data: adapter.SimpleCounterStat{nil},
			want: nil,
		},
		{
			name: "empty inner slices multi row",
			data: adapter.SimpleCounterStat{nil, {}, {77}},
			want: []uint64{0, 0, 77},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := &adapter.StatDir{
				Epoch: 1,
				Entries: []adapter.StatEntry{
					{
						StatIdentifier: adapter.StatIdentifier{Name: []byte(SystemStats_VectorRate)},
						Type:           adapter.ScalarIndex,
						Data:           adapter.ScalarStat(123),
					},
					{
						StatIdentifier: adapter.StatIdentifier{Name: []byte(SystemStats_NumWorkerThreads)},
						Type:           adapter.ScalarIndex,
						Data:           adapter.ScalarStat(3),
					},
					{
						StatIdentifier: adapter.StatIdentifier{Name: []byte(SystemStats_VectorRatePerWorker)},
						Type:           adapter.SimpleCounterVector,
						Data:           tc.data,
					},
				},
			}
			conn := newStatsConnection(&stubStatsAPI{dir: dir}, 1, time.Millisecond)
			var got api.SystemStats
			if err := conn.GetSystemStats(&got); err != nil {
				t.Fatalf("GetSystemStats failed: %v", err)
			}
			if !reflect.DeepEqual(got.VectorRatePerWorker, tc.want) {
				t.Fatalf("VectorRatePerWorker = %v, want %v", got.VectorRatePerWorker, tc.want)
			}
		})
	}
}
