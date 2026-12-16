package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type memCredRepo struct {
	mu    sync.Mutex
	items map[string]*Credential
}

func newMemCredRepo() *memCredRepo {
	return &memCredRepo{items: make(map[string]*Credential)}
}

func (r *memCredRepo) Create(_ context.Context, c *Credential) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[c.TokenHash]; ok {
		return ErrTokenExists
	}
	cp := *c
	r.items[c.TokenHash] = &cp
	return nil
}

func (r *memCredRepo) GetByTokenHash(_ context.Context, hash string) (*Credential, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.items[hash]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (r *memCredRepo) UpdateStatus(_ context.Context, hash, status string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.items[hash]
	if !ok {
		return ErrNotFound
	}
	c.Status = status
	if status == StatusRevoked {
		c.RevokedAt = &at
	}
	return nil
}

func (r *memCredRepo) TouchLastUsed(_ context.Context, hash string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.items[hash]
	if !ok {
		return ErrNotFound
	}
	c.LastUsedAt = &at
	return nil
}

func (r *memCredRepo) ListByNode(_ context.Context, nodeID string) ([]*Credential, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*Credential
	for _, c := range r.items {
		if c.NodeID == nodeID {
			cp := *c
			out = append(out, &cp)
		}
	}
	return out, nil
}

func TestStaticKeyStore(t *testing.T) {
	store, err := NewStaticKeyStore([]string{
		"secret-admin-key-01:admin",
		"secret-op-key-0001:operator",
		"secret-view-key-01:viewer",
	})
	if err != nil {
		t.Fatalf("NewStaticKeyStore failed: %v", err)
	}
	if len(store.Roles()) != 3 {
		t.Fatalf("expected 3 roles, got %d", len(store.Roles()))
	}
	if p := store.Authenticate("secret-admin-key-01"); p == nil || p.Role != RoleAdmin {
		t.Fatalf("expected admin principal, got %+v", p)
	}
	if p := store.Authenticate("secret-view-key-01"); p == nil || p.Role != RoleViewer {
		t.Fatalf("expected viewer principal, got %+v", p)
	}
	if p := store.Authenticate("wrong-key"); p != nil {
		t.Fatalf("expected wrong-key to fail authentication, got %+v", p)
	}

	if _, err := NewStaticKeyStore([]string{"bad-format"}); err == nil {
		t.Fatal("expected error for malformed static key entry")
	}
	if _, err := NewStaticKeyStore([]string{"tok:superuser"}); err == nil {
		t.Fatal("expected error for unknown role")
	}
}

func TestCredentialLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newMemCredRepo()
	svc := NewService(repo)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })

	bootToken, _, err := svc.IssueBootstrap(ctx, "node-1")
	if err != nil {
		t.Fatalf("IssueBootstrap: %v", err)
	}

	// Wrong node must fail.
	if _, _, err := svc.RegisterWithBootstrap(ctx, bootToken, "node-2"); !errors.Is(err, ErrWrongNode) {
		t.Fatalf("expected ErrWrongNode, got %v", err)
	}

	// Valid exchange issues an agent token and consumes the bootstrap token.
	agentToken, _, err := svc.RegisterWithBootstrap(ctx, bootToken, "node-1")
	if err != nil {
		t.Fatalf("RegisterWithBootstrap: %v", err)
	}
	if _, _, err := svc.RegisterWithBootstrap(ctx, bootToken, "node-1"); err == nil {
		t.Fatal("expected replay of bootstrap token to fail")
	}

	cred, err := svc.Verify(ctx, agentToken)
	if err != nil || cred.NodeID != "node-1" {
		t.Fatalf("Verify failed: cred=%+v err=%v", cred, err)
	}

	// Rotate issues a new token and revokes the old one.
	rotatedToken, _, err := svc.Rotate(ctx, "node-1")
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if _, err := svc.Verify(ctx, agentToken); err == nil {
		t.Fatal("expected old agent token to be revoked after rotation")
	}
	if _, err := svc.Verify(ctx, rotatedToken); err != nil {
		t.Fatalf("expected rotated token to verify: %v", err)
	}

	// RevokeNode revokes all active credentials for node-1.
	revoked, err := svc.RevokeNode(ctx, "node-1")
	if err != nil || revoked != 1 {
		t.Fatalf("expected 1 revoked credential, got %d (err=%v)", revoked, err)
	}
	if _, err := svc.Verify(ctx, rotatedToken); err == nil {
		t.Fatal("expected revoked token to fail verification")
	}

	// Expiry check.
	boot2, _, err := svc.IssueBootstrap(ctx, "node-2")
	if err != nil {
		t.Fatalf("IssueBootstrap node-2: %v", err)
	}
	now = now.Add(20 * time.Minute)
	if _, _, err := svc.RegisterWithBootstrap(ctx, boot2, "node-2"); !errors.Is(err, ErrExpiredCredential) {
		t.Fatalf("expected ErrExpiredCredential, got %v", err)
	}
}
