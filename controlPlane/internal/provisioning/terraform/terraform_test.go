package terraform

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"AetherGrid/controlPlane/internal/domain"
	"AetherGrid/controlPlane/internal/provisioning"
)

type fakeRunner struct {
	calls [][]string
	fn    func(args []string) (commandResult, error)
}

func (f *fakeRunner) run(_ context.Context, _ string, _ string, args ...string) (commandResult, error) {
	f.calls = append(f.calls, args)
	return f.fn(args)
}

func testInfra() *domain.Infrastructure {
	return &domain.Infrastructure{
		ID: "infra-1",
		Spec: domain.InfrastructureSpec{
			Name:      "edge-fleet",
			NodeCount: 2,
			CPU:       2,
			MemoryMB:  2048,
			DiskGB:    20,
			Image:     "ubuntu-24.04",
			Provider:  "local",
		},
	}
}

func TestTerraformPlanApplyDestroy(t *testing.T) {
	workDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)
	p := NewProvisioner("terraform", workDir, "/tmp/module", 5*time.Second, logger)

	fr := &fakeRunner{
		fn: func(args []string) (commandResult, error) {
			switch args[0] {
			case "init":
				return commandResult{exitCode: 0}, nil
			case "plan":
				return commandResult{exitCode: 2, stdout: "Plan: 2 to add, 0 to change, 0 to destroy."}, nil
			case "show":
				return commandResult{
					exitCode: 0,
					stdout:   `{"resource_changes":[{"change":{"actions":["create"]}}]}`,
				}, nil
			case "apply":
				return commandResult{exitCode: 0}, nil
			case "output":
				return commandResult{
					exitCode: 0,
					stdout: `{
						"node_ids": {"value": ["id-1", "id-2"]},
						"node_names": {"value": ["edge-fleet-1", "edge-fleet-2"]},
						"node_addresses": {"value": ["10.0.0.1", "10.0.0.2"]}
					}`,
				}, nil
			case "destroy":
				return commandResult{exitCode: 0}, nil
			default:
				return commandResult{exitCode: 1}, errors.New("unexpected command")
			}
		},
	}
	p.runner = fr

	infra := testInfra()
	ctx := context.Background()

	planRes, err := p.Plan(ctx, infra)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if planRes.Output == "" {
		t.Fatal("expected non-empty plan output")
	}

	// Verify main.tf was rendered inside the isolated workdir.
	if _, err := os.Stat(filepath.Join(workDir, infra.ID, "main.tf")); err != nil {
		t.Fatalf("expected rendered main.tf: %v", err)
	}

	applyRes, err := p.Apply(ctx, infra)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(applyRes.Nodes) != 2 || applyRes.Nodes[0].IP != "10.0.0.1" {
		t.Fatalf("unexpected applied nodes: %+v", applyRes.Nodes)
	}

	if err := p.Destroy(ctx, infra); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}

func TestTerraformInitFailureMapped(t *testing.T) {
	p := NewProvisioner("terraform", t.TempDir(), "/tmp/module", 5*time.Second, log.New(io.Discard, "", 0))
	p.runner = &fakeRunner{
		fn: func(args []string) (commandResult, error) {
			return commandResult{exitCode: 1, stderr: "init failed"}, errors.New("exit status 1")
		},
	}

	_, err := p.Plan(context.Background(), testInfra())
	var pErr *provisioning.Error
	if !errors.As(err, &pErr) || pErr.Kind != provisioning.KindTerraformInitFailed {
		t.Fatalf("expected KindTerraformInitFailed, got %v", err)
	}
}
