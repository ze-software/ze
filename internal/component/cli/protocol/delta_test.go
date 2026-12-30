// Design: docs/architecture/api/ipc_protocol.md -- ze-cli config tree delta tests.
// Related: delta.go -- HashLines, ComputeTreeDelta, ApplyTreeDelta.
// Related: client.go -- ClientSession candidate mirror synchronization.

package protocol

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type stubEditor struct {
	lines []string
	gen   uint64
}

func (e *stubEditor) Enter(_ context.Context, _ ConfigEnterRequest) (ConfigEnterResponse, error) {
	return ConfigEnterResponse{
		SessionID:    "sess-1",
		Generation:   e.gen,
		BaselineHash: HashLines(e.lines),
		Lines:        slices.Clone(e.lines),
	}, nil
}

func (e *stubEditor) Exec(_ context.Context, req ConfigExecRequest) (ConfigExecResponse, error) {
	oldLines := slices.Clone(e.lines)
	oldGen := e.gen
	switch req.Line {
	case "set hostname edge2":
		for i, l := range e.lines {
			if strings.Contains(l, "hostname ") {
				e.lines[i] = "    hostname edge2;"
			}
		}
		e.gen++
	case "replace bulk":
		next := make([]string, 0, 20)
		for i := range 20 {
			next = append(next, "set interfaces dummy d"+strconv.Itoa(i)+" mtu 1500")
		}
		e.lines = next
		e.gen++
	}
	delta := ComputeTreeDelta(req.Generation, e.gen, oldLines, e.lines)
	if req.Generation != oldGen {
		delta = TreeDelta{FromGeneration: req.Generation, ToGeneration: e.gen, FullResync: true}
	}
	return ConfigExecResponse{
		Generation: e.gen,
		TreeDelta:  &delta,
	}, nil
}

func (e *stubEditor) Tree(_ context.Context, _ ConfigTreeRequest) (ConfigTreeResponse, error) {
	return ConfigTreeResponse{
		Generation:   e.gen,
		BaselineHash: HashLines(e.lines),
		Lines:        slices.Clone(e.lines),
	}, nil
}

func (e *stubEditor) Exit(_ context.Context, _ ConfigExitRequest) (ConfigExitResponse, error) {
	return ConfigExitResponse{Exited: true}, nil
}

// VALIDATES: AC-4 -- canonical hashing, incremental tree-delta patches, exact
// candidate text reconstruction, generation mismatch refusal, and full-resync
// threshold fallback.
// PREVENTS: patch coordinate drift corrupting local candidate text or silent
// application across mismatched generations.
func TestConfigTreeDeltaPatchesAndResync(t *testing.T) {
	t.Run("incremental_insert_delete_replace_reconstructs_exact_text", func(t *testing.T) {
		baseline := []string{
			"system {",
			"    hostname r1;",
			"    domain-name example.com;",
			"}",
			"bgp {",
			"    local-as 65001;",
			"    router-id 192.0.2.1;",
			"    peer edge1 {",
			"        remote {",
			"            ip 192.0.2.2;",
			"            as 65002;",
			"        }",
			"    }",
			"}",
		}
		candidate := []string{
			"system {",
			"    hostname r2;",
			"}",
			"bgp {",
			"    local-as 65001;",
			"    router-id 192.0.2.1;",
			"    peer edge1 {",
			"        remote {",
			"            ip 192.0.2.2;",
			"            as 65002;",
			"            description transit;",
			"        }",
			"    }",
			"}",
		}

		delta := ComputeTreeDelta(1, 2, baseline, candidate)
		if delta.FullResync {
			t.Fatalf("small multi-hunk edit triggered FullResync unexpectedly")
		}
		if len(delta.Patches) == 0 {
			t.Fatal("expected non-empty patches for changed lines")
		}

		reconstructed, nextGen, err := ApplyTreeDelta(baseline, 1, delta)
		if err != nil {
			t.Fatalf("ApplyTreeDelta: %v", err)
		}
		if nextGen != 2 {
			t.Fatalf("nextGen = %d, want 2", nextGen)
		}
		if !slices.Equal(reconstructed, candidate) {
			t.Fatalf("reconstructed mismatch:\ngot:  %q\nwant: %q", reconstructed, candidate)
		}
		if HashLines(reconstructed) != HashLines(candidate) {
			t.Fatalf("canonical hash mismatch after ApplyTreeDelta")
		}
	})

	t.Run("generation_mismatch_and_full_resync_threshold", func(t *testing.T) {
		oldLines := make([]string, 0, 20)
		newLines := make([]string, 0, 20)
		for i := range 20 {
			oldLines = append(oldLines, "set bgp peer p"+strconv.Itoa(i)+" remote as 65001")
			newLines = append(newLines, "set interfaces eth"+strconv.Itoa(i)+" mtu 9000")
		}

		resyncDelta := ComputeTreeDelta(1, 2, oldLines, newLines)
		if !resyncDelta.FullResync {
			t.Fatal("100% replacement should trigger FullResync")
		}
		if len(resyncDelta.Patches) != 0 {
			t.Fatalf("FullResync delta should omit patches, got %d", len(resyncDelta.Patches))
		}
		if _, _, err := ApplyTreeDelta(oldLines, 1, resyncDelta); !errors.Is(err, ErrFullResyncRequired) {
			t.Fatalf("ApplyTreeDelta on FullResync = %v, want ErrFullResyncRequired", err)
		}

		gapDelta := ComputeTreeDelta(1, 3, oldLines, oldLines)
		if !gapDelta.FullResync {
			t.Fatal("non-consecutive generation 1->3 should trigger FullResync")
		}

		smallDelta := ComputeTreeDelta(2, 3, oldLines, append(slices.Clone(oldLines), "set system hostname r9"))
		if _, _, err := ApplyTreeDelta(oldLines, 1, smallDelta); !errors.Is(err, ErrGenerationMismatch) {
			t.Fatalf("ApplyTreeDelta generation mismatch = %v, want ErrGenerationMismatch", err)
		}
	})

	t.Run("client_server_config_enter_exec_tree_resync_flow", func(t *testing.T) {
		editor := &stubEditor{
			gen: 1,
			lines: []string{
				"system {",
				"    hostname edge1;",
				"}",
				"bgp {",
				"    local-as 65001;",
				"    router-id 192.0.2.1;",
				"    peer core1 {",
				"        remote { ip 192.0.2.2; as 65002; }",
				"    }",
				"}",
			},
		}
		serverConn, clientConn := net.Pipe()
		srv, err := NewServerSession(serverConn, &stubBackend{editor: editor})
		if err != nil {
			t.Fatalf("NewServerSession: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		srvDone := make(chan error, 1)
		go func() {
			srvDone <- srv.Run(ctx)
		}()

		cli, err := NewClientSession(clientConn)
		if err != nil {
			t.Fatalf("NewClientSession: %v", err)
		}
		defer func() {
			if closeErr := cli.Close(); closeErr != nil {
				t.Errorf("cli.Close: %v", closeErr)
			}
			if srvErr := <-srvDone; srvErr != nil {
				t.Errorf("ServerSession.Run: %v", srvErr)
			}
		}()

		if _, err := cli.Hello(t.Context(), HelloRequest{ProtocolVersion: ProtocolVersion, Gzip: true}); err != nil {
			t.Fatalf("Hello: %v", err)
		}
		enterResp, err := cli.ConfigEnter(t.Context(), ConfigEnterRequest{})
		if err != nil {
			t.Fatalf("ConfigEnter: %v", err)
		}
		if enterResp.Generation != 1 {
			t.Fatalf("enter generation = %d, want 1", enterResp.Generation)
		}

		execResp, err := cli.ConfigExec(t.Context(), ConfigExecRequest{Line: "set hostname edge2", Generation: 1})
		if err != nil {
			t.Fatalf("ConfigExec patch: %v", err)
		}
		if execResp.TreeDelta == nil || execResp.TreeDelta.FullResync {
			t.Fatalf("expected incremental patch delta, got %+v", execResp.TreeDelta)
		}

		lines, gen, hash, needsResync := cli.ConfigMirror()
		if needsResync || gen != 2 {
			t.Fatalf("after patch: gen=%d needsResync=%v", gen, needsResync)
		}
		if !slices.Equal(lines, editor.lines) || hash != HashLines(editor.lines) {
			t.Fatalf("mirror lines/hash mismatch after patch")
		}

		bulkResp, err := cli.ConfigExec(t.Context(), ConfigExecRequest{Line: "replace bulk", Generation: 2})
		if err != nil {
			t.Fatalf("ConfigExec bulk: %v", err)
		}
		if bulkResp.TreeDelta == nil || !bulkResp.TreeDelta.FullResync {
			t.Fatalf("expected FullResync delta for bulk replacement, got %+v", bulkResp.TreeDelta)
		}
		_, _, _, needsResync = cli.ConfigMirror()
		if !needsResync {
			t.Fatal("expected ConfigMirror to flag needsResync after FullResync delta")
		}

		treeResp, err := cli.ConfigTree(t.Context(), ConfigTreeRequest{Gzip: true})
		if err != nil {
			t.Fatalf("ConfigTree resync: %v", err)
		}
		lines, gen, hash, needsResync = cli.ConfigMirror()
		if needsResync || gen != treeResp.Generation || !slices.Equal(lines, editor.lines) || hash != HashLines(editor.lines) {
			t.Fatalf("ConfigTree resync did not restore authoritative mirror")
		}

		exitResp, err := cli.ConfigExit(t.Context(), ConfigExitRequest{})
		if err != nil || !exitResp.Exited {
			t.Fatalf("ConfigExit = (%+v, %v), want Exited=true", exitResp, err)
		}
	})
}
