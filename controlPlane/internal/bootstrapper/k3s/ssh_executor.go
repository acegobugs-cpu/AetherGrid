package k3s

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// SystemSSHExecutor implements SSHExecutor and stdinExecutor using the local
// `ssh` and `scp` binaries with strict non-interactive options.
type SystemSSHExecutor struct {
	sshBin string
	scpBin string
}

// NewSystemSSHExecutor constructs a SystemSSHExecutor using `ssh` and `scp`
// from $PATH.
func NewSystemSSHExecutor() *SystemSSHExecutor {
	return &SystemSSHExecutor{
		sshBin: "ssh",
		scpBin: "scp",
	}
}

func (e *SystemSSHExecutor) sshArgs(host string, port int, user, privateKeyPath string) []string {
	if port <= 0 {
		port = 22
	}
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ConnectTimeout=10",
		"-p", strconv.Itoa(port),
	}
	if strings.TrimSpace(privateKeyPath) != "" {
		args = append(args, "-i", privateKeyPath)
	}
	target := host
	if strings.TrimSpace(user) != "" {
		target = user + "@" + host
	}
	return append(args, target)
}

// RunCommand executes a command on the remote node over SSH.
func (e *SystemSSHExecutor) RunCommand(ctx context.Context, host string, port int, user, privateKeyPath, command string) (string, error) {
	return e.RunCommandStdin(ctx, host, port, user, privateKeyPath, command, nil)
}

// RunCommandStdin executes a command on the remote node over SSH while
// streaming stdin without placing secret data in argv.
func (e *SystemSSHExecutor) RunCommandStdin(ctx context.Context, host string, port int, user, privateKeyPath, command string, stdin io.Reader) (string, error) {
	args := append(e.sshArgs(host, port, user, privateKeyPath), command)
	cmd := exec.CommandContext(ctx, e.sshBin, args...)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// CopyFile transfers a local file to the remote node using scp.
func (e *SystemSSHExecutor) CopyFile(ctx context.Context, host string, port int, user, privateKeyPath, localPath, remotePath string) error {
	if port <= 0 {
		port = 22
	}
	args := []string{
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ConnectTimeout=10",
		"-P", strconv.Itoa(port),
	}
	if strings.TrimSpace(privateKeyPath) != "" {
		args = append(args, "-i", privateKeyPath)
	}
	target := host
	if strings.TrimSpace(user) != "" {
		target = user + "@" + host
	}
	args = append(args, localPath, target+":"+remotePath)
	cmd := exec.CommandContext(ctx, e.scpBin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("scp %s: %w: %s", remotePath, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

var (
	_ SSHExecutor   = (*SystemSSHExecutor)(nil)
	_ stdinExecutor = (*SystemSSHExecutor)(nil)
)
