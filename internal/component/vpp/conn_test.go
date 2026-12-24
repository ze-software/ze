package vpp

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestEveryVPPChannelHasReplyDeadline covers the users of VPP that are not written
// yet: a channel can only come from NewChannel, which sets the limit, because nothing
// else in Ze asks GoVPP for a channel or opens a connection to VPP.
//
// VALIDATES: AC-11 -- each channel that Ze code gets carries the reply limit.
// PREVENTS: a plugin that opens its own channel, and waits forever for a silent VPP.
// MUTATION: call NewAPIChannel in any other file that is not a test, and it is red.
func TestEveryVPPChannelHasReplyDeadline(t *testing.T) {
	want := []string{
		"internal/component/vpp/conn.go: NewAPIChannel",
		"internal/component/vpp/conn_health.go: Connect",
	}
	root := filepath.Join("..", "..", "..")
	var found []string
	for _, top := range []string{"cmd", "internal", "pkg"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			openers, err := vppOpenersIn(path)
			for _, opener := range openers {
				found = append(found, filepath.ToSlash(name)+": "+opener)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(found)
	if !slices.Equal(found, want) {
		t.Errorf("Ze opens VPP channels or connections in %q, want only %q: use Connector.NewChannel, which sets the reply limit", found, want)
	}
}

// vppOpenersIn answers each call in the Go file at path that opens a GoVPP channel or a
// connection to VPP.
func vppOpenersIn(path string) ([]string, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Each such call names one of these, and to parse every file of Ze takes 20 s.
	if !bytes.Contains(source, []byte("NewAPIChannel")) && !bytes.Contains(source, []byte("go.fd.io/govpp")) {
		return nil, nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	govpp := map[string]bool{}
	for _, imported := range file.Imports {
		of, err := strconv.Unquote(imported.Path.Value)
		if err != nil {
			return nil, err
		}
		if of != "go.fd.io/govpp" && of != "go.fd.io/govpp/core" {
			continue
		}
		name := of[strings.LastIndexByte(of, '/')+1:]
		if imported.Name != nil {
			name = imported.Name.Name
		}
		govpp[name] = true
	}
	var openers []string
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch selector.Sel.Name {
		case "NewAPIChannel", "NewAPIChannelBuffered":
			openers = append(openers, selector.Sel.Name)
		case "Connect", "AsyncConnect":
			if from, ok := selector.X.(*ast.Ident); ok && govpp[from.Name] {
				openers = append(openers, selector.Sel.Name)
			}
		}
		return true
	})
	return openers, nil
}

func TestWaitConnectedImmediate(t *testing.T) {
	c := &Connector{connected: true}
	if err := c.WaitConnected(context.Background(), 100*time.Millisecond); err != nil {
		t.Fatalf("WaitConnected on already-connected Connector: %v", err)
	}
}

func TestWaitConnectedTimeout(t *testing.T) {
	c := NewConnector("/does/not/matter")
	start := time.Now()
	err := c.WaitConnected(context.Background(), 120*time.Millisecond)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if elapsed < 100*time.Millisecond {
		t.Fatalf("returned too early: %s", elapsed)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("returned too late: %s", elapsed)
	}
}

func TestWaitConnectedContextCancel(t *testing.T) {
	c := NewConnector("/does/not/matter")
	ctx, cancel := context.WithCancel(context.Background())
	// Run WaitConnected (never connects) in a goroutine and cancel the context
	// from the test body. WaitConnected observes ctx.Done() in its select loop
	// and returns context.Canceled; no fixed delay needed.
	errc := make(chan error, 1)
	go func() {
		errc <- c.WaitConnected(ctx, 5*time.Second)
	}()
	cancel()
	err := <-errc
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestWaitConnectedPreCancelledContext(t *testing.T) {
	// VALIDATES: the upfront ctx.Err() check short-circuits before the
	// 50ms polling loop would fire. Without it, a canceled ctx would
	// still wait one tick before returning.
	c := NewConnector("/does/not/matter")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	err := c.WaitConnected(ctx, time.Second)
	elapsed := time.Since(start)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on pre-canceled ctx, got %v", err)
	}
	if elapsed > 20*time.Millisecond {
		t.Errorf("pre-canceled ctx should return immediately, took %s", elapsed)
	}
}

func TestWaitConnectedZeroTimeout(t *testing.T) {
	c := NewConnector("/does/not/matter")
	if err := c.WaitConnected(context.Background(), 0); err == nil {
		t.Fatal("expected error on zero timeout, got nil")
	}
}

func TestWaitConnectedBecomesConnected(t *testing.T) {
	c := NewConnector("/does/not/matter")
	// Run WaitConnected first (it is not connected yet, so it enters its 50ms
	// polling loop), then flip connected=true from the test body. The next
	// poll tick detects the transition and WaitConnected returns nil. No fixed
	// delay: the polling loop is the synchronization point being exercised.
	errc := make(chan error, 1)
	go func() {
		errc <- c.WaitConnected(context.Background(), 5*time.Second)
	}()
	c.mu.Lock()
	c.connected = true
	c.mu.Unlock()
	if err := <-errc; err != nil {
		t.Fatalf("WaitConnected should have succeeded: %v", err)
	}
}
