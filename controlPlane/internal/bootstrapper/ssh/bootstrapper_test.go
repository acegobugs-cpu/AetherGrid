package ssh

import (
	"context"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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

	// Missing private key fails Prepare cleanly.
	bad := NewSSHBootstrapper(ln.Addr().String(), filepath.Join(t.TempDir(), "missing"), logger)
	prep, err := bad.Prepare(context.Background(), "node-1")
	if err != nil || prep.Succeeded {
		t.Fatalf("expected Prepare to fail on missing key, got %+v err=%v", prep, err)
	}
}
