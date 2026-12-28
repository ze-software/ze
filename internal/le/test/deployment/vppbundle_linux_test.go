//go:build linux

package testdeployment

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestVPPBundleQueryCLISockOverLongPath(t *testing.T) {
	shortDir, err := os.MkdirTemp("", "zbt-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shortDir) })

	var lc net.ListenConfig
	realSock := filepath.Join(shortDir, "r.sock")
	ln, err := lc.Listen(t.Context(), "unix", realSock)
	if err != nil {
		t.Fatalf("listen unix %s: %v", realSock, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			buf := make([]byte, 64)
			_, _ = conn.Read(buf)
			_, _ = conn.Write([]byte("pong"))
			_ = conn.Close()
		}
	}()

	nested := shortDir
	for range 8 {
		nested = filepath.Join(nested, "nested-subdir")
	}
	if err := os.MkdirAll(filepath.Dir(nested), 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	hop := filepath.Join(filepath.Dir(nested), "dir")
	if err := os.Symlink(shortDir, hop); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	longSock := filepath.Join(hop, "r.sock")
	if len(longSock) <= unixSocketMaxLen {
		t.Fatalf("expected socket path > %d bytes, got %d: %s", unixSocketMaxLen, len(longSock), longSock)
	}

	out, err := queryVPPCLISock(t.Context(), longSock, "ping")
	if err != nil {
		t.Fatalf("queryVPPCLISock over long path %s: %v", longSock, err)
	}
	if out != "pong" {
		t.Fatalf("got %q, want pong", out)
	}
}
