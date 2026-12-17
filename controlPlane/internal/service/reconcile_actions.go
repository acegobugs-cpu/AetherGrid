package service

import (
	"context"
	"fmt"
	"log"
	"net"
	"time"

	"AetherGrid/controlPlane/internal/domain"
	"AetherGrid/controlPlane/internal/networkmanager"
	"AetherGrid/controlPlane/internal/reconcile"
	"AetherGrid/controlPlane/internal/repository"
)

// WireGuardReconciler implements reconcile.NetworkReconciler using a
// networkmanager.NetworkManager and NodeRepository.
type WireGuardReconciler struct {
	netmgr networkmanager.NetworkManager
	nodes  repository.NodeRepository
	logger *log.Logger
}

// NewWireGuardReconciler constructs a WireGuardReconciler.
func NewWireGuardReconciler(netmgr networkmanager.NetworkManager, nodes repository.NodeRepository, logger *log.Logger) *WireGuardReconciler {
	return &WireGuardReconciler{netmgr: netmgr, nodes: nodes, logger: logger}
}

// EnableWireGuard generates a WireGuard identity if needed, registers the peer,
// and updates the node's WireGuardEnabled state.
func (w *WireGuardReconciler) EnableWireGuard(ctx context.Context, node *domain.Node) error {
	if w.netmgr == nil || w.nodes == nil {
		return fmt.Errorf("wireguard reconciler dependencies not configured")
	}
	pub, _, err := w.netmgr.CreateIdentity(ctx)
	if err != nil {
		return fmt.Errorf("creating wireguard identity: %w", err)
	}
	endpoint := net.JoinHostPort(node.IPAddress, "51820")
	if err := w.netmgr.RegisterPeer(ctx, pub, endpoint, "10.42.0.0/16", 25*time.Second); err != nil {
		return fmt.Errorf("registering wireguard peer: %w", err)
	}
	node.WireGuardEnabled = true
	node.UpdatedAt = time.Now().UTC()
	if err := w.nodes.Update(ctx, node); err != nil {
		return fmt.Errorf("updating node wireguard state: %w", err)
	}
	if w.logger != nil {
		w.logger.Printf("reconcile: enabled WireGuard on node %s (%s)", node.ID, endpoint)
	}
	return nil
}

// DisableWireGuard marks WireGuard disabled on the node.
func (w *WireGuardReconciler) DisableWireGuard(ctx context.Context, node *domain.Node) error {
	if w.nodes == nil {
		return fmt.Errorf("node repository not configured")
	}
	node.WireGuardEnabled = false
	node.UpdatedAt = time.Now().UTC()
	if err := w.nodes.Update(ctx, node); err != nil {
		return fmt.Errorf("updating node wireguard state: %w", err)
	}
	if w.logger != nil {
		w.logger.Printf("reconcile: disabled WireGuard on node %s", node.ID)
	}
	return nil
}

// CommandKubernetesEnabler implements reconcile.KubernetesEnabler by
// dispatching GET_KUBERNETES_STATUS to the edge agent and marking
// KubernetesEnabled on the node record.
type CommandKubernetesEnabler struct {
	commands *CommandService
	nodes    repository.NodeRepository
	logger   *log.Logger
}

// NewCommandKubernetesEnabler constructs a CommandKubernetesEnabler.
func NewCommandKubernetesEnabler(commands *CommandService, nodes repository.NodeRepository, logger *log.Logger) *CommandKubernetesEnabler {
	return &CommandKubernetesEnabler{commands: commands, nodes: nodes, logger: logger}
}

// EnableKubernetes dispatches a status probe to the edge agent and records
// KubernetesEnabled=true on the node.
func (k *CommandKubernetesEnabler) EnableKubernetes(ctx context.Context, node *domain.Node) error {
	if k.commands == nil || k.nodes == nil {
		return fmt.Errorf("kubernetes enabler dependencies not configured")
	}
	if _, err := k.commands.Create(ctx, CreateCommandInput{
		NodeID: node.ID,
		Type:   domain.CommandGetKubernetesStatus,
	}); err != nil {
		return fmt.Errorf("dispatching kubernetes status command: %w", err)
	}
	node.KubernetesEnabled = true
	node.UpdatedAt = time.Now().UTC()
	if err := k.nodes.Update(ctx, node); err != nil {
		return fmt.Errorf("updating node kubernetes state: %w", err)
	}
	if k.logger != nil {
		k.logger.Printf("reconcile: enabled Kubernetes observation on node %s", node.ID)
	}
	return nil
}

var (
	_ reconcile.NetworkReconciler = (*WireGuardReconciler)(nil)
	_ reconcile.KubernetesEnabler = (*CommandKubernetesEnabler)(nil)
)
