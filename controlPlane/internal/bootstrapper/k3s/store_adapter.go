package k3s

import (
	"context"

	"AetherGrid/controlPlane/internal/domain"
	"AetherGrid/controlPlane/internal/repository"
)

// ClusterStoreAdapter adapts repository.ClusterRepository and
// repository.NodeRepository to k3s.ClusterStore.
type ClusterStoreAdapter struct {
	clusters repository.ClusterRepository
	nodes    repository.NodeRepository
}

// NewClusterStoreAdapter creates a ClusterStore backed by repositories.
func NewClusterStoreAdapter(clusters repository.ClusterRepository, nodes repository.NodeRepository) *ClusterStoreAdapter {
	return &ClusterStoreAdapter{clusters: clusters, nodes: nodes}
}

// GetCluster returns the cluster with the given ID.
func (a *ClusterStoreAdapter) GetCluster(ctx context.Context, clusterID string) (*domain.Cluster, error) {
	return a.clusters.GetByID(ctx, clusterID)
}

// UpdateCluster persists updates to a cluster.
func (a *ClusterStoreAdapter) UpdateCluster(ctx context.Context, cluster *domain.Cluster) error {
	return a.clusters.Update(ctx, cluster)
}

// GetNode returns the node with the given ID.
func (a *ClusterStoreAdapter) GetNode(ctx context.Context, nodeID string) (*domain.Node, error) {
	return a.nodes.GetByID(ctx, nodeID)
}

var _ ClusterStore = (*ClusterStoreAdapter)(nil)
