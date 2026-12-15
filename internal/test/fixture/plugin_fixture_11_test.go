package fixture

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVerifyPartialFault(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	path := filepath.Join(directory, "fault.json")
	rows := make([]map[string]any, 0, 11)
	for index := range 12 {
		if index != 6 {
			rows = append(rows, map[string]any{"index": index, "fill": "payload"})
		}
	}
	document := map[string]any{
		"rows": rows,
		"errors": []map[string]any{{
			"encoded-bytes": 16777217,
			"limit-bytes":   16777216,
			"message":       "answer record does not fit one wire message",
			"record":        7,
		}},
	}
	writeFixtureJSON(t, path, document)
	if err := verifyPartialFault(context.Background(), []string{path}); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyCommandStream(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "walk.ndjson")
	var content strings.Builder
	for index := range 300 {
		row, err := json.Marshal(map[string]any{"index": index, "fill": "payload"})
		if err != nil {
			t.Fatal(err)
		}
		content.Write(row)
		content.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(content.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyCommandStream(context.Background(), []string{path}); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyEngineAnswer(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "reading.json")
	writeFixtureJSON(t, path, map[string]any{
		"engine-answer": map[string]any{
			"type":    "map",
			"key":     "commands",
			"verdict": "done",
			"rows":    300,
			"first":   "show first",
			"last":    "show last",
		},
	})
	if err := verifyEngineAnswer(context.Background(), []string{path, strconv.Itoa(300)}); err != nil {
		t.Fatal(err)
	}
}

func TestEOFNoSpin(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := eofNoSpin(ctx, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAliasConfigsUseNativeProvider(t *testing.T) {
	t.Parallel()
	for which := aliasCaseBasic; which <= aliasCaseShape; which++ {
		config := aliasConfig(which)
		if !strings.Contains(config, `run "le test fixture plugin/`) {
			t.Fatalf("case %d has no native provider: %s", which, config)
		}
	}
}

func TestRefusedAliasCatalog(t *testing.T) {
	t.Parallel()
	const host = `{"value":"show host","description":"show shape typo is a different command"}`
	for _, tc := range []struct {
		name string
		rows string
		ok   bool
	}{
		{"original command survives", host, true},
		{"sibling still registered", host + `,{"value":"show alias generation"}`, false},
		{"malformed command still registered", host + `,{"value":"show shape typo"}`, false},
		{"only an unrelated child survived", `{"value":"show host cpu"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkRefusedAliasCatalog(`{"commands":[`+tc.rows+`]}`, aliasCaseShape)
			if (err == nil) != tc.ok {
				t.Fatalf("catalog check returned %v, want success=%t", err, tc.ok)
			}
		})
	}
}

func TestAliasRefusalNamesOneDeclaration(t *testing.T) {
	t.Parallel()
	// The words aliasDriver expects for the collision case: the thief claims
	// ze's own `show host` and its `| cpu` alias.
	words := []string{"pipe alias refused", caseNamePipeAliasThief, aliasCPU, cmdShowHost, "already registered"}
	if err := aliasRefusalInLog("plugin pipe alias refused: pipe-alias-thief: show host: pipe alias cpu is already registered", words); err != nil {
		t.Fatal(err)
	}
	if err := aliasRefusalInLog("pipe-alias-thief started\nplugin pipe alias refused: another provider: show host: pipe alias cpu is already registered", words); err == nil {
		t.Fatal("a different provider's refusal was attributed to the running plugin")
	}
}

func writeFixtureJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
