package service

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"AetherGrid/controlPlane/internal/domain"
	"AetherGrid/controlPlane/internal/reconcile"
	"AetherGrid/controlPlane/internal/repository"

	"github.com/google/uuid"
)

// InfrastructureReplacementProvisioner implements reconcile.ReplacementProvisioner
// by delegating machine provisioning to the Phase 6 InfrastructureService and
// registering the replacement node record in NodeRepository.
type InfrastructureReplacementProvisioner struct {
	infra *InfrastructureService
	nodes repository.NodeRepository
	logger *log.Logger
}

// NewReplacementProvisioner constructs an InfrastructureReplacementProvisioner.
func NewReplacementProvisioner(
	infra *InfrastructureService,
	nodes repository.NodeRepository,
	logger *log.Logger,
) *InfrastructureReplacementProvisioner {
	return &InfrastructureReplacementProvisioner{
		infra:  infra,
		nodes:  nodes,
		logger: logger,
	}
}

// ProvisionReplacement provisions a single replacement node via InfrastructureService
// and registers a corresponding node record in NodeRepository.
func (p *InfrastructureReplacementProvisioner) ProvisionReplacement(ctx context.Context, failed *domain.Node) (*domain.Node, error) {
	if failed == nil {
		return nil, fmt.Errorf("failed node is required")
	}
	if p.infra == nil || p.nodes == nil {
		return nil, fmt.Errorf("replacement provisioner dependencies are not configured")
	}

	suffix := uuid.NewString()[:8]
	baseName := strings.TrimSpace(failed.Name)
	if baseName == "" {
		baseName = "node"
	}
	name := fmt.Sprintf("rep-%s-%s", baseName, suffix)
	if len(name) > 63 {
		name = name[:63]
	}

	spec := domain.InfrastructureSpec{
		Name:      name,
		NodeCount: 1,
		CPU:       2,
		MemoryMB:  2048,
		DiskGB:    20,
		Image:     "ubuntu-24.04",
		Provider:  "local",
	}

	infra, err := p.infra.Create(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("creating replacement infrastructure: %w", err)
	}
	if _, err := p.infra.StartOperation(ctx, infra.ID, domain.OperationApply); err != nil {
		return nil, fmt.Errorf("starting replacement apply: %w", err)
	}

	now := time.Now().UTC()
	replacement := &domain.Node{
		ID:                          uuid.NewString(),
		Name:                        name,
		Location:                    failed.Location,
		IPAddress:                   failed.IPAddress,
		Status:                      domain.InitialStatus,
		DesiredStatus:               domain.DesiredInitialStatus,
		KubernetesEnabled:           failed.KubernetesEnabled,
		KubernetesMinimumReadyNodes: failed.KubernetesMinimumReadyNodes,
		WireGuardEnabled:            failed.WireGuardEnabled,
		Role:                        failed.Role,
		CreatedAt:                   now,
		UpdatedAt:                   now,
	}
	if err := p.nodes.Create(ctx, replacement); err != nil {
		return nil, fmt.Errorf("registering replacement node: %w", err)
	}

	if p.logger != nil {
		p.logger.Printf("replacement provisioned: failed=%s replacement=%s infra=%s", failed.ID, replacement.ID, infra.ID)
	}
	return replacement, nil
}

var _ reconcile.ReplacementProvisioner = (*InfrastructureReplacementProvisioner)(nil)
