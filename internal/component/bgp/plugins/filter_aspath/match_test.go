package filter_aspath

import (
	"regexp"
	"testing"
)

// TestEvaluateASPath verifies pure-data AS-path regex membership matching.
//
// VALIDATES: Pure membership returns true iff any entry regex matches the
// space-separated AS-path string, including empty paths (^$), multi-hop paths,
// and partial matches; empty lists and unmatched paths return false.
// PREVENTS: Regex match regressions or missed entries in pure-data lists.
func TestEvaluateASPath(t *testing.T) {
	tests := []struct {
		name      string
		entries   []aspathEntry
		asPathStr string
		want      bool
	}{
		{
			name:      "single_asn_match",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^65001$`)}},
			asPathStr: "65001",
			want:      true,
		},
		{
			name:      "multi_asn_match",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^65001 65002`)}},
			asPathStr: "65001 65002 65003",
			want:      true,
		},
		{
			name:      "no_match",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^65001$`)}},
			asPathStr: "65002",
			want:      false,
		},
		{
			name: "second_entry_matches",
			entries: []aspathEntry{
				{regex: regexp.MustCompile(`^99998$`)},
				{regex: regexp.MustCompile(`^65001$`)},
			},
			asPathStr: "65001",
			want:      true,
		},
		{
			name:      "empty_aspath_matches_caret_dollar",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^$`)}},
			asPathStr: "",
			want:      true,
		},
		{
			name:      "empty_aspath_no_match",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^65001`)}},
			asPathStr: "",
			want:      false,
		},
		{
			name:      "no_entries_no_match",
			entries:   nil,
			asPathStr: "65001",
			want:      false,
		},
		{
			name:      "partial_match_in_middle",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`65002`)}},
			asPathStr: "65001 65002 65003",
			want:      true,
		},
		{
			name:      "transit_path_regex",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^\d+ \d+`)}},
			asPathStr: "65001 65002",
			want:      true,
		},
		{
			name:      "single_hop_only",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^\d+$`)}},
			asPathStr: "65001",
			want:      true,
		},
		{
			name:      "single_hop_rejects_multi",
			entries:   []aspathEntry{{regex: regexp.MustCompile(`^\d+$`)}},
			asPathStr: "65001 65002",
			want:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := matchesASPathText(tt.entries, []byte(tt.asPathStr)); got != tt.want {
				t.Errorf("matchesASPathText() = %v, want %v", got, tt.want)
			}
			l := &aspathList{name: tt.name, entries: tt.entries}
			if got := l.Matches(tt.asPathStr); got != tt.want {
				t.Errorf("aspathList.Matches() = %v, want %v", got, tt.want)
			}
		})
	}
}
