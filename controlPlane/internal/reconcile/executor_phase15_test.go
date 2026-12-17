package reconcile

import (
	"context"
	"errors"
	"testing"

	"AetherGrid/controlPlane/internal/domain"
)

type fakeNetworkReconciler struct {
	enabled  int
	disabled int
}

func (f *fakeNetworkReconciler) EnableWireGuard(_ context.Context, _ *domain.Node) error {
	f.enabled++
	return nil
}

func (f *fakeNetworkReconciler) DisableWireGuard(_ context.Context, _ *domain.Node) error {
	f.disabled++
	return nil
}

type fakeK8sEnabler struct {
	enabled int
}

func (f *fakeK8sEnabler) EnableKubernetes(_ context.Context, _ *domain.Node) error {
	f.enabled++
	return nil
}

type fakeNodeStore struct {
	node *domain.Node
}

func (f *fakeNodeStore) GetByID(_ context.Context, id string) (*domain.Node, error) {
	if f.node != nil && f.node.ID == id {
		return f.node, nil
	}
	return nil, errors.New("not found")
}
func (f *fakeNodeStore) GetAll(context.Context) ([]*domain.Node, error) { return nil, nil }
func (f *fakeNodeStore) Update(context.Context, *domain.Node) error    { return nil }
func (f *fakeNodeStore) UpdateReconciliation(context.Context, *domain.Node) error {
	return nil
}

func TestExecutorWireGuardAndKubernetesActions(t *testing.T) {
	store := &fakeNodeStore{node: &domain.Node{ID: "node-1", IPAddress: "10.0.0.1"}}
	exec := NewReconciliationExecutor(nil, nil, store)

	// Without handlers, actions remain UnsupportedActionError.
	for _, action := range []string{ActionEnableWireGuard, ActionDisableWireGuard, ActionEnableKubernetes} {
		err := exec.Execute(context.Background(), Plan{NodeID: "node-1", Action: action})
		var uErr *UnsupportedActionError
		if !errors.As(err, &uErr) {
			t.Fatalf("expected UnsupportedActionError for %s, got %v", action, err)
		}
	}

	netRec := &fakeNetworkReconciler{}
	k8sEn := &fakeK8sEnabler{}
	exec.SetNetworkReconciler(netRec)
	exec.SetKubernetesEnabler(k8sEn)

	if err := exec.Execute(context.Background(), Plan{NodeID: "node-1", Action: ActionEnableWireGuard}); err != nil {
		t.Fatalf("EnableWireGuard: %v", err)
	}
	if err := exec.Execute(context.Background(), Plan{NodeID: "node-1", Action: ActionDisableWireGuard}); err != nil {
		t.Fatalf("DisableWireGuard: %v", err)
	}
	if err := exec.Execute(context.Background(), Plan{NodeID: "node-1", Action: ActionEnableKubernetes}); err != nil {
		t.Fatalf("EnableKubernetes: %v", err)
	}

	if netRec.enabled != 1 || netRec.disabled != 1 || k8sEn.enabled != 1 {
		t.Fatalf("unexpected handler counts: net=(%d,%d) k8s=%d", netRec.enabled, netRec.disabled, k8sEn.enabled)
	}
}
