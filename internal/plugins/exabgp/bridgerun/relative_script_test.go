package bridgerun

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/exabgp/bridge"
)

// TestFleetStartsAScriptNamedByARelativePath starts `./p1.sh`, the way an
// ExaBGP `run ./p1.sh` line names its program and migration keeps it. Every
// path here is relative, the files the script writes included.
//
// VALIDATES: the wrapper starts a script named relative to its own work
// directory, through the script's first line and execute bit. The script runs in
// that directory, its command reaches the engine, and it reads its ack.
// PREVENTS: a migrated configuration whose script starts only under an absolute
// path or from PATH.
func TestFleetStartsAScriptNamedByARelativePath(t *testing.T) {
	dir := t.TempDir()
	writeScript(t, dir, "p1.sh", "pwd -P > p1.directory\n"+
		"echo 'announce route 203.0.113.0/24 next-hop 192.0.2.10'\n"+
		"read -r ack\n"+
		"echo \"$ack\" > p1.ack\n")
	t.Chdir(dir)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rec := &recorder{}
	fleet := New(slogutil.DiscardLogger(), testFamilies, []Script{
		{Name: "p1", Argv: []string{"./p1.sh"}, Encoder: bridge.EncoderJSON},
	})
	if err := fleet.Start(ctx, rec); err != nil {
		t.Fatalf("Start of a script named ./p1.sh: %v", err)
	}
	waitFor(t, "the script to store its ack", func() bool {
		return lines(t, "p1.ack") > 0
	})

	cancel()
	fleet.Stop()

	// The temporary directory can be reached through a link, and pwd -P names
	// the directory behind it.
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve %s: %v", dir, err)
	}
	if got := readFile(t, "p1.directory"); got != want+"\n" {
		t.Errorf("the script ran in %q, want %q", got, want)
	}
	if got := readFile(t, "p1.ack"); got != "done\n" {
		t.Errorf("the script read %q for its announcement, want done", got)
	}
	if command := "send bgp * update text nhop 192.0.2.10 nlri add 203.0.113.0/24"; !rec.held(command) {
		t.Errorf("the engine got %q, want %q among them", rec.seen(), command)
	}
}
