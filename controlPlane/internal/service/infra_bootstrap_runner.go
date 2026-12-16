package service

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"

	"AetherGrid/controlPlane/internal/bootstrapper/ssh"
	"AetherGrid/controlPlane/internal/domain"
	"AetherGrid/controlPlane/internal/networkmanager"
)

// InfraSSHBootstrapRunner implements BootstrapRunner by executing SSH +
// WireGuard bootstrap against each provisioned node in an infrastructure
// deployment.
type InfraSSHBootstrapRunner struct {
	netmgr         networkmanager.NetworkManager
	privateKeyPath string
	sshPort        string
	logger         *log.Logger
}

// NewInfraSSHBootstrapRunner constructs an InfraSSHBootstrapRunner.
func NewInfraSSHBootstrapRunner(netmgr networkmanager.NetworkManager, privateKeyPath string, logger *log.Logger) *InfraSSHBootstrapRunner {
	return &InfraSSHBootstrapRunner{
		netmgr:         netmgr,
		privateKeyPath: privateKeyPath,
		sshPort:        "22",
		logger:         logger,
	}
}

// BootstrapInfrastructure runs SSHBootstrapper.Bootstrap for each node in
// infra.Status.Nodes.
func (r *InfraSSHBootstrapRunner) BootstrapInfrastructure(ctx context.Context, infra *domain.Infrastructure) error {
	if infra == nil {
		return fmt.Errorf("infrastructure is required")
	}
	if len(infra.Status.Nodes) == 0 {
		return fmt.Errorf("infrastructure %s has no provisioned nodes to bootstrap", infra.ID)
	}
	keyPath := r.privateKeyPath
	if keyPath == "" {
		keyPath = os.Getenv("SSH_PRIVATE_KEY_PATH")
	}
	for _, n := range infra.Status.Nodes {
		endpoint := net.JoinHostPort(n.IP, r.sshPort)
		bs := ssh.NewSSHBootstrapper(endpoint, keyPath, r.logger)
		bs.SetNetworkManager(r.netmgr)
		res, err := bs.Bootstrap(ctx, n.ID)
		if err != nil {
			return fmt.Errorf("bootstrapping node %s (%s): %w", n.Name, endpoint, err)
		}
		if res != nil && !res.Succeeded {
			return fmt.Errorf("bootstrapping node %s (%s) at step %s: %s", n.Name, endpoint, res.Step, res.Error)
		}
	}
	return nil
}

var _ BootstrapRunner = (*InfraSSHBootstrapRunner)(nil)
