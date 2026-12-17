package ssh

import (
	"context"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeSSHRunner struct {
	commands []string
	copied   []string
	stdin    []string
}

func (f *fakeSSHRunner) Run(_ context.Context, _, _, _, _, command string, stdin io.Reader) (string, error) {
	f.commands = append(f.commands, command)
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		f.stdin = append(f.stdin, string(b))
	}
	return "Linux x86_64\n", nil
}

func (f *fakeSSHRunner) Copy(_ context.Context, _, _, _, _, localPath, remotePath string) error {
	f.copied = append(f.copied, localPath+"->"+remotePath)
	return nil
}

type fakeNetMgr struct {
	createErr   error
	registerErr error
	registered  bool
}

func (f *fakeNetMgr) CreateIdentity(context.Context) (string, string, error) {
	if f.createErr != nil {
		return "", "", f.createErr
	}
	return "pub-key", "priv-key", nil
}

func (f *fakeNetMgr) RegisterPeer(context.Context, string, string, string, time.Duration) error {
	if f.registerErr != nil {
		return f.registerErr
	}
	f.registered = true
	return nil
}

func (f *fakeNetMgr) RemovePeer(context.Context, string) error { return nil }
func (f *fakeNetMgr) GetPeer(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (f *fakeNetMgr) GetNetworkStatus(context.Context) (*time.Time, string, bool, error) {
	return nil, "", true, nil
}
func (f *fakeNetMgr) ConfigureNode(context.Context, string, string, string, string, string, time.Duration) error {
	return nil
}

func TestSSHBootstrapperLifecycle(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("dummy-key"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	logger := log.New(io.Discard, "", 0)
	bs := NewSSHBootstrapper(ln.Addr().String(), keyPath, logger)
	runner := &fakeSSHRunner{}
	bs.SetRunner(runner)
	bs.SetAgentBinaryPath("/tmp/node-agent")

	// ConfigureNetwork without NetworkManager fails cleanly instead of panicking.
	res, err := bs.ConfigureNetwork(context.Background(), "node-1")
	if err != nil || res.Succeeded {
		t.Fatalf("expected failed result when netmgr is nil, got res=%+v err=%v", res, err)
	}

	// Wire NetworkManager and run full Bootstrap.
	nm := &fakeNetMgr{}
	bs.SetNetworkManager(nm)

	res, err = bs.Bootstrap(context.Background(), "node-1")
	if err != nil || !res.Succeeded {
		t.Fatalf("expected Bootstrap to succeed, got res=%+v err=%v", res, err)
	}
	if !nm.registered {
		t.Fatal("expected RegisterPeer to be called")
	}
	if len(runner.copied) != 1 || !strings.Contains(runner.copied[0], "/tmp/aether-agent") {
		t.Fatalf("expected agent binary scp, got %v", runner.copied)
	}
	if len(runner.commands) < 4 {
		t.Fatalf("expected Prepare + InstallAgent SSH commands, got %v", runner.commands)
	}

	// Missing private key fails Prepare cleanly.
	bad := NewSSHBootstrapper(ln.Addr().String(), filepath.Join(t.TempDir(), "missing"), logger)
	prep, err := bad.Prepare(context.Background(), "node-1")
	if err != nil || prep.Succeeded {
		t.Fatalf("expected Prepare to fail on missing key, got %+v err=%v", prep, err)
	}
}
