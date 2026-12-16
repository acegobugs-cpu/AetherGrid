package wg

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFakeWG(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "wg")
	script := `#!/bin/sh
case "$1" in
  genkey)
    echo "fake-private-key"
    ;;
  pubkey)
    echo "fake-public-key"
    ;;
  setconf)
    cat >/dev/null
    ;;
  set|remove)
    exit 0
    ;;
  show)
    if [ "$3" = "latest-handshakes" ]; then
      echo "fake-public-key	$(date +%s)"
    else
      echo "interface: wg0"
    fi
    ;;
  *)
    exit 1
    ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake wg: %v", err)
	}
	return bin
}

func TestProvisioner(t *testing.T) {
	ctx := context.Background()
	if p := NewProvisioner(""); p.bin != "wg" {
		t.Fatalf("expected default bin 'wg', got %q", p.bin)
	}

	fakeBin := writeFakeWG(t)
	// Put fakeBin's dir on PATH so derivePublicKey (which calls "wg pubkey") also uses it.
	t.Setenv("PATH", filepath.Dir(fakeBin)+string(os.PathListSeparator)+os.Getenv("PATH"))

	p := NewProvisioner(fakeBin)

	pub, priv, err := p.CreateIdentity(ctx)
	if err != nil {
		t.Fatalf("CreateIdentity: %v", err)
	}
	if pub != "fake-public-key" || priv != "fake-private-key" {
		t.Fatalf("unexpected keys: pub=%q priv=%q", pub, priv)
	}

	if err := p.RegisterPeer(ctx, pub, "10.0.0.1:51820", "10.42.0.0/16", 25*time.Second); err != nil {
		t.Fatalf("RegisterPeer: %v", err)
	}

	if _, _, _, err := p.GetNetworkStatus(ctx); err != nil {
		t.Fatalf("GetNetworkStatus: %v", err)
	}

	if err := p.RemovePeer(ctx, pub); err != nil {
		t.Fatalf("RemovePeer: %v", err)
	}
}
