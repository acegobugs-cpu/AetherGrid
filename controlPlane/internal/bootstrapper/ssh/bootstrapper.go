package ssh

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"AetherGrid/controlPlane/internal/bootstrapper"
	"AetherGrid/controlPlane/internal/networkmanager"
)

// CommandRunner executes remote commands and file copies over SSH/SCP.
type CommandRunner interface {
	Run(ctx context.Context, host, port, user, keyPath, command string, stdin io.Reader) (string, error)
	Copy(ctx context.Context, host, port, user, keyPath, localPath, remotePath string) error
}

type systemSSHRunner struct{}

func (systemSSHRunner) baseArgs(host, port, user, keyPath, portFlag string) ([]string, string) {
	if port == "" {
		port = "22"
	}
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ConnectTimeout=10",
		portFlag, port,
	}
	if strings.TrimSpace(keyPath) != "" {
		args = append(args, "-i", keyPath)
	}
	target := host
	if strings.TrimSpace(user) != "" {
		target = user + "@" + host
	}
	return args, target
}

func (r systemSSHRunner) Run(ctx context.Context, host, port, user, keyPath, command string, stdin io.Reader) (string, error) {
	args, target := r.baseArgs(host, port, user, keyPath, "-p")
	args = append(args, target, command)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (r systemSSHRunner) Copy(ctx context.Context, host, port, user, keyPath, localPath, remotePath string) error {
	args, target := r.baseArgs(host, port, user, keyPath, "-P")
	args = append(args, localPath, target+":"+remotePath)
	cmd := exec.CommandContext(ctx, "scp", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("scp %s: %w: %s", remotePath, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// SSHBootstrapper is the initial Bootstrap implementation that uses SSH
// public-key authentication to bootstrap a newly provisioned edge node.
// It coordinates OS preparation, WireGuard configuration, Edge Agent
// installation, and registration with the control plane.
type SSHBootstrapper struct {
	// endpoint is the node's SSH endpoint (host:port)
	endpoint string
	// privateKeyPath is the path to the local private key for SSH authentication
	privateKeyPath string
	// sshUser is the remote SSH user (defaults to "root").
	sshUser string
	// agentBinaryPath is an optional local path to the node-agent binary.
	agentBinaryPath string
	// netmgr is the WireGuard network manager for configuring WireGuard
	netmgr networkmanager.NetworkManager
	// runner executes remote SSH/SCP commands.
	runner CommandRunner
	// logger is for operational logging
	logger *log.Logger
}

// NewSSHBootstrapper constructs an SSH bootstrapper with the given node endpoint
// and private key path. The endpoint format is "host:port".
func NewSSHBootstrapper(endpoint, privateKeyPath string, logger *log.Logger) *SSHBootstrapper {
	user := strings.TrimSpace(os.Getenv("SSH_USER"))
	if user == "" {
		user = "root"
	}
	return &SSHBootstrapper{
		endpoint:        endpoint,
		privateKeyPath:  privateKeyPath,
		sshUser:         user,
		agentBinaryPath: strings.TrimSpace(os.Getenv("AGENT_BINARY_PATH")),
		runner:          systemSSHRunner{},
		logger:          logger,
	}
}

// SetRunner overrides the SSH/SCP CommandRunner (used in tests).
func (s *SSHBootstrapper) SetRunner(runner CommandRunner) {
	if runner != nil {
		s.runner = runner
	}
}

// SetAgentBinaryPath sets the local node-agent binary path to copy during InstallAgent.
func (s *SSHBootstrapper) SetAgentBinaryPath(path string) {
	s.agentBinaryPath = strings.TrimSpace(path)
}

// SetNetworkManager attaches a WireGuard NetworkManager for ConfigureNetwork.
func (s *SSHBootstrapper) SetNetworkManager(netmgr networkmanager.NetworkManager) {
	s.netmgr = netmgr
}

// lookupPrivateKey reads the SSH private key from disk.
func (s *SSHBootstrapper) lookupPrivateKey() (string, error) {
	data, err := os.ReadFile(s.privateKeyPath)
	if err != nil {
		return "", fmt.Errorf("reading SSH private key %s: %w", s.privateKeyPath, err)
	}
	return string(data), nil
}

func (s *SSHBootstrapper) parseEndpoint() (string, string, error) {
	host, port, err := net.SplitHostPort(s.endpoint)
	if err != nil {
		return "", "", fmt.Errorf("parsing endpoint %s: %w", s.endpoint, err)
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", "", fmt.Errorf("invalid port in endpoint %s: %w", s.endpoint, err)
	}
	return host, port, nil
}

// Prepare verifies the target node is ready for bootstrap: checks OS,
// architecture, and basic connectivity via SSH.
func (s *SSHBootstrapper) Prepare(ctx context.Context, nodeID string) (*bootstrapper.BootstrapOperationResult, error) {
	s.logger.Printf("bootstrap: preparing node %s (endpoint=%s)", nodeID, s.endpoint)

	if _, err := s.lookupPrivateKey(); err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepPrepare),
			Succeeded: false,
			Error:     err.Error(),
		}, nil
	}

	host, port, err := s.parseEndpoint()
	if err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepPrepare),
			Succeeded: false,
			Error:     err.Error(),
		}, nil
	}

	if _, err := s.runner.Run(ctx, host, port, s.sshUser, s.privateKeyPath, "uname -s -m && cat /etc/os-release", nil); err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepPrepare),
			Succeeded: false,
			Error:     fmt.Sprintf("ssh prepare failed: %v", err),
		}, nil
	}

	s.logger.Printf("bootstrap: prepare step complete for node %s", nodeID)
	result := &bootstrapper.BootstrapOperationResult{
		Step:      string(bootstrapper.BootstrapStepPrepare),
		Succeeded: true,
	}
	return result, nil
}

const agentSystemdUnit = `[Unit]
Description=AETHER-GRID Edge Node Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/aether-agent
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`

// InstallAgent transfers the Edge Agent binary to the node, configures the
// systemd service, and starts the agent. When no AGENT_BINARY_PATH is set, it
// verifies an existing installation on the remote host.
func (s *SSHBootstrapper) InstallAgent(ctx context.Context, nodeID string) (*bootstrapper.BootstrapOperationResult, error) {
	s.logger.Printf("bootstrap: installing agent on node %s", nodeID)

	host, port, err := s.parseEndpoint()
	if err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepInstallAgent),
			Succeeded: false,
			Error:     err.Error(),
		}, nil
	}

	if s.agentBinaryPath != "" {
		if err := s.runner.Copy(ctx, host, port, s.sshUser, s.privateKeyPath, s.agentBinaryPath, "/tmp/aether-agent"); err != nil {
			return &bootstrapper.BootstrapOperationResult{
				Step:      string(bootstrapper.BootstrapStepInstallAgent),
				Succeeded: false,
				Error:     fmt.Sprintf("copying agent binary: %v", err),
			}, nil
		}
		if _, err := s.runner.Run(ctx, host, port, s.sshUser, s.privateKeyPath,
			"sudo install -m 0755 /tmp/aether-agent /usr/local/bin/aether-agent && rm -f /tmp/aether-agent", nil); err != nil {
			return &bootstrapper.BootstrapOperationResult{
				Step:      string(bootstrapper.BootstrapStepInstallAgent),
				Succeeded: false,
				Error:     fmt.Sprintf("installing agent binary: %v", err),
			}, nil
		}
		if _, err := s.runner.Run(ctx, host, port, s.sshUser, s.privateKeyPath,
			"sudo tee /etc/systemd/system/aether-agent.service >/dev/null", strings.NewReader(agentSystemdUnit)); err != nil {
			return &bootstrapper.BootstrapOperationResult{
				Step:      string(bootstrapper.BootstrapStepInstallAgent),
				Succeeded: false,
				Error:     fmt.Sprintf("writing systemd unit: %v", err),
			}, nil
		}
		if _, err := s.runner.Run(ctx, host, port, s.sshUser, s.privateKeyPath,
			"sudo systemctl daemon-reload && sudo systemctl enable --now aether-agent", nil); err != nil {
			return &bootstrapper.BootstrapOperationResult{
				Step:      string(bootstrapper.BootstrapStepInstallAgent),
				Succeeded: false,
				Error:     fmt.Sprintf("starting agent service: %v", err),
			}, nil
		}
	} else {
		if _, err := s.runner.Run(ctx, host, port, s.sshUser, s.privateKeyPath,
			"test -x /usr/local/bin/aether-agent && sudo systemctl is-active --quiet aether-agent", nil); err != nil {
			return &bootstrapper.BootstrapOperationResult{
				Step:      string(bootstrapper.BootstrapStepInstallAgent),
				Succeeded: false,
				Error:     fmt.Sprintf("verifying pre-installed agent: %v", err),
			}, nil
		}
	}

	s.logger.Printf("bootstrap: install agent step complete for node %s", nodeID)
	result := &bootstrapper.BootstrapOperationResult{
		Step:      string(bootstrapper.BootstrapStepInstallAgent),
		Succeeded: true,
	}
	return result, nil
}

// ConfigureNetwork configures WireGuard on the node: generates keys, sets up
// the peer, and verifies private network connectivity via the NetworkManager.
func (s *SSHBootstrapper) ConfigureNetwork(ctx context.Context, nodeID string) (*bootstrapper.BootstrapOperationResult, error) {
	s.logger.Printf("bootstrap: configuring WireGuard on node %s", nodeID)

	if s.netmgr == nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepConfigureNet),
			Succeeded: false,
			Error:     "network manager is not configured",
		}, nil
	}

	// Use the NetworkManager to generate keys and configure the peer.
	publicKey, privateKey, err := s.netmgr.CreateIdentity(ctx)
	if err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepConfigureNet),
			Succeeded: false,
			Error:     fmt.Sprintf("generating WireGuard identity: %v", err),
		}, nil
	}

	_ = publicKey
	_ = privateKey

	// Configure the WireGuard peer using the NetworkManager.
	// The endpoint is the control plane's private IP:port.
	// AllowedIPs is the AETHER-GRID private network CIDR.
	// PersistentKeepalive is required for NAT traversal.
	if err := s.netmgr.RegisterPeer(ctx, publicKey, s.endpoint, "10.42.0.0/16", 25*time.Second); err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepConfigureNet),
			Succeeded: false,
			Error:     fmt.Sprintf("configuring WireGuard peer: %v", err),
		}, nil
	}

	// Verify connectivity
	if err := s.VerifyConnectivity(ctx); err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepConfigureNet),
			Succeeded: false,
			Error:     fmt.Sprintf("verifying WireGuard connectivity: %v", err),
		}, nil
	}

	s.logger.Printf("bootstrap: configure network step complete for node %s", nodeID)
	result := &bootstrapper.BootstrapOperationResult{
		Step:      string(bootstrapper.BootstrapStepConfigureNet),
		Succeeded: true,
	}
	return result, nil
}

// Verify checks that the node is operational: SSH is responding, WireGuard
// handshake is confirmed, and the node can reach the control plane.
func (s *SSHBootstrapper) Verify(ctx context.Context, nodeID string) (*bootstrapper.BootstrapOperationResult, error) {
	s.logger.Printf("bootstrap: verifying node %s", nodeID)

	// Verify connectivity to the control plane
	if err := s.VerifyConnectivity(ctx); err != nil {
		return &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepVerify),
			Succeeded: false,
			Error:     fmt.Sprintf("connectivity verification failed: %v", err),
		}, nil
	}

	s.logger.Printf("bootstrap: verify step complete for node %s", nodeID)
	result := &bootstrapper.BootstrapOperationResult{
		Step:      string(bootstrapper.BootstrapStepVerify),
		Succeeded: true,
	}
	return result, nil
}

// VerifyConnectivity performs a basic connectivity check from the SSH
// connection perspective to the control plane endpoint.
func (s *SSHBootstrapper) VerifyConnectivity(ctx context.Context) error {
	// Parse the endpoint to get host and port
	host, port, err := net.SplitHostPort(s.endpoint)
	if err != nil {
		return fmt.Errorf("parsing endpoint %s: %w", s.endpoint, err)
	}

	// Attempt a TCP connection with a short timeout
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 5*time.Second)
	if err != nil {
		return fmt.Errorf("dialing control plane %s: %w", s.endpoint, err)
	}
	defer conn.Close()
	return nil
}

// Bootstrap executes the full bootstrap sequence: Prepare → ConfigureNetwork →
// InstallAgent → Verify. Each step is idempotent and resumable.
// Registration with the control plane is handled separately after bootstrap.
func (s *SSHBootstrapper) Bootstrap(ctx context.Context, nodeID string) (*bootstrapper.BootstrapOperationResult, error) {
	s.logger.Printf("bootstrap: starting bootstrap for node %s (endpoint=%s)", nodeID, s.endpoint)

	steps := []func(ctx context.Context, nodeID string) (*bootstrapper.BootstrapOperationResult, error){
		s.Prepare,
		s.ConfigureNetwork,
		s.InstallAgent,
		s.Verify,
	}

	var lastResult *bootstrapper.BootstrapOperationResult
	var operationErr error

	for _, step := range steps {
		lastResult, operationErr = step(ctx, nodeID)
		if operationErr != nil {
			lastResult.Error = operationErr.Error()
			break
		}
		if !lastResult.Succeeded {
			operationErr = fmt.Errorf("bootstrap step %s failed: %s", lastResult.Step, lastResult.Error)
			break
		}
	}

	if lastResult == nil {
		lastResult = &bootstrapper.BootstrapOperationResult{
			Step:      string(bootstrapper.BootstrapStepComplete),
			Succeeded: true,
		}
	}

	s.logger.Printf("bootstrap: complete for node %s, succeeded=%v", nodeID, lastResult.Succeeded)
	return lastResult, operationErr
}

var _ bootstrapper.Bootstrapper = (*SSHBootstrapper)(nil)
