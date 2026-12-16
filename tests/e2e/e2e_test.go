package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	adminKey    = "e2e-admin-secret-token-0001"
	operatorKey = "e2e-operator-secret-token-1"
	viewerKey   = "e2e-viewer-secret-token-001"
)

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocating free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	_, port, _ := net.SplitHostPort(addr)
	return port
}

func buildBinary(t *testing.T, moduleDir, pkg, outPath string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", outPath, pkg)
	cmd.Dir = moduleDir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("building %s in %s: %v\n%s", pkg, moduleDir, err, stderr.String())
	}
}

func doJSON(t *testing.T, method, url, token string, body any) (int, []byte) {
	t.Helper()
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("HTTP %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	return resp.StatusCode, raw
}

func waitForReady(t *testing.T, url string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", url)
}

func pollUntil(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func TestEndToEndControlPlaneAndAgent(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolving repo root: %v", err)
	}

	tmpDir := t.TempDir()
	cpBin := filepath.Join(tmpDir, "control-plane")
	agentBin := filepath.Join(tmpDir, "node-agent")
	buildBinary(t, filepath.Join(repoRoot, "controlPlane"), "./cmd/control-plane", cpBin)
	buildBinary(t, filepath.Join(repoRoot, "nodeAgent"), "./cmd/node-agent", agentBin)

	cpPort := freePort(t)
	cpURL := "http://127.0.0.1:" + cpPort
	dbPath := filepath.Join(tmpDir, "aether-e2e.db")
	tfWorkDir := filepath.Join(tmpDir, "tf-work")

	cpCtx, cpCancel := context.WithCancel(context.Background())
	defer cpCancel()

	cpCmd := exec.CommandContext(cpCtx, cpBin)
	cpCmd.Dir = filepath.Join(repoRoot, "controlPlane")
	cpCmd.Env = append(os.Environ(),
		"AETHERGRID_ENV=development",
		"SERVER_HOST=127.0.0.1",
		"SERVER_PORT="+cpPort,
		"DATABASE_PATH="+dbPath,
		"AUTH_STATIC_KEYS="+fmt.Sprintf("%s:admin,%s:operator,%s:viewer", adminKey, operatorKey, viewerKey),
		"AUTH_OPEN_REGISTRATION=false",
		"RECONCILIATION_INTERVAL=2s",
		"NODE_HEARTBEAT_TIMEOUT=15s",
		"TERRAFORM_WORK_DIR="+tfWorkDir,
	)
	var cpLogs bytes.Buffer
	cpCmd.Stdout = &cpLogs
	cpCmd.Stderr = &cpLogs
	if err := cpCmd.Start(); err != nil {
		t.Fatalf("starting control-plane: %v", err)
	}
	defer func() {
		cpCancel()
		_ = cpCmd.Wait()
		if t.Failed() {
			t.Logf("control-plane logs:\n%s", cpLogs.String())
		}
	}()

	waitForReady(t, cpURL+"/nodes", 15*time.Second)

	// 1. Security checks: unauthenticated fails 401; viewer cannot create nodes (403).
	code, _ := doJSON(t, http.MethodGet, cpURL+"/nodes", "", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated GET /nodes, got %d", code)
	}
	code, _ = doJSON(t, http.MethodPost, cpURL+"/nodes", viewerKey, map[string]any{
		"name": "unauth-node", "location": "lab", "ip_address": "10.0.0.2",
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer POST /nodes, got %d", code)
	}

	// 2. Admin provisions node record + single-use bootstrap token.
	code, raw := doJSON(t, http.MethodPost, cpURL+"/nodes", adminKey, map[string]any{
		"name":               "e2e-edge-01",
		"location":           "addis-e2e",
		"ip_address":         "127.0.0.1",
		"kubernetes_enabled": false,
		"wireguard_enabled":  false,
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 creating node, got %d: %s", code, string(raw))
	}
	var created struct {
		ID             string `json:"id"`
		BootstrapToken string `json:"bootstrap_token"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("unmarshal created node: %v", err)
	}
	if created.ID == "" || created.BootstrapToken == "" {
		t.Fatalf("expected id and bootstrap_token, got %+v", created)
	}

	// 3. Start real node-agent binary with bootstrap token.
	agentDataDir := filepath.Join(tmpDir, "agent-data")
	agentPort := freePort(t)
	agentAddr := "127.0.0.1:" + agentPort

	startAgent := func(bootstrapToken string) (*exec.Cmd, context.CancelFunc, *bytes.Buffer) {
		ctx, cancel := context.WithCancel(context.Background())
		cmd := exec.CommandContext(ctx, agentBin)
		cmd.Env = append(os.Environ(),
			"CONTROL_PLANE_URL="+cpURL,
			"NODE_ID="+created.ID,
			"AETHER_BOOTSTRAP_TOKEN="+bootstrapToken,
			"NODE_NAME=e2e-edge-01",
			"NODE_LOCATION=addis-e2e",
			"AGENT_DATA_DIR="+agentDataDir,
			"AGENT_LISTEN_ADDR="+agentAddr,
			"HEARTBEAT_INTERVAL=500ms",
			"STATE_REPORT_INTERVAL=500ms",
			"COMMAND_POLL_INTERVAL=500ms",
			"KUBERNETES_ENABLED=false",
		)
		var logs bytes.Buffer
		cmd.Stdout = &logs
		cmd.Stderr = &logs
		if err := cmd.Start(); err != nil {
			t.Fatalf("starting node-agent: %v", err)
		}
		return cmd, cancel, &logs
	}

	agentCmd, agentCancel, agentLogs := startAgent(created.BootstrapToken)
	defer func() {
		agentCancel()
		_ = agentCmd.Wait()
		if t.Failed() {
			t.Logf("node-agent logs:\n%s", agentLogs.String())
		}
	}()

	// 4. Wait for node to register, heartbeat, and report READY.
	pollUntil(t, 15*time.Second, "node reaches READY", func() bool {
		c, b := doJSON(t, http.MethodGet, cpURL+"/nodes/"+created.ID, viewerKey, nil)
		if c != http.StatusOK {
			return false
		}
		var node struct {
			Status        string `json:"status"`
			LastHeartbeat string `json:"last_heartbeat"`
		}
		_ = json.Unmarshal(b, &node)
		return node.Status == "READY" && node.LastHeartbeat != ""
	})

	// 5. Reconcile synchronously and verify IN_SYNC.
	code, raw = doJSON(t, http.MethodPost, cpURL+"/nodes/"+created.ID+"/reconcile", operatorKey, nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 reconcile, got %d: %s", code, string(raw))
	}
	var recRes struct {
		Result string `json:"result"`
	}
	_ = json.Unmarshal(raw, &recRes)
	if recRes.Result != "IN_SYNC" {
		t.Fatalf("expected IN_SYNC, got %s (%s)", recRes.Result, string(raw))
	}

	// 6. Phase 11 Observability: scrape /metrics on both control-plane and node-agent.
	code, raw = doJSON(t, http.MethodGet, cpURL+"/metrics", viewerKey, nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 GET /metrics on control-plane, got %d", code)
	}
	cpMetrics := string(raw)
	for _, want := range []string{
		`aether_nodes_total{status="READY"} 1`,
		"aether_http_requests_total",
		"aether_reconcile_nodes_total",
	} {
		if !strings.Contains(cpMetrics, want) {
			t.Fatalf("control-plane /metrics missing %q:\n%s", want, cpMetrics)
		}
	}

	code, raw = doJSON(t, http.MethodGet, "http://"+agentAddr+"/metrics", "", nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 GET /metrics on node-agent, got %d", code)
	}
	if !strings.Contains(string(raw), "aether_agent_ready 1") {
		t.Fatalf("node-agent /metrics missing aether_agent_ready 1:\n%s", string(raw))
	}

	// 7. Dispatch RESTART_AGENT command; agent executes it, reports SUCCEEDED, and exits cleanly.
	code, raw = doJSON(t, http.MethodPost, cpURL+"/nodes/"+created.ID+"/commands", operatorKey, map[string]any{
		"type": "RESTART_AGENT",
	})
	if code != http.StatusCreated && code != http.StatusAccepted {
		t.Fatalf("expected 201/202 dispatching command, got %d: %s", code, string(raw))
	}
	var cmdResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &cmdResp)

	pollUntil(t, 15*time.Second, "RESTART_AGENT command succeeds", func() bool {
		c, b := doJSON(t, http.MethodGet, cpURL+"/nodes/"+created.ID+"/commands", operatorKey, nil)
		if c != http.StatusOK {
			return false
		}
		var cmds []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		_ = json.Unmarshal(b, &cmds)
		for _, item := range cmds {
			if item.ID == cmdResp.ID && item.Status == "SUCCEEDED" {
				return true
			}
		}
		return false
	})

	// Wait for the agent process to exit cleanly after RESTART_AGENT.
	if err := agentCmd.Wait(); err != nil {
		t.Fatalf("expected clean agent exit on RESTART_AGENT, got %v", err)
	}

	// 8. Restart agent with persisted credentials (no bootstrap token) and verify reconnection.
	agentCmd2, agentCancel2, agentLogs2 := startAgent("")
	defer func() {
		agentCancel2()
		_ = agentCmd2.Wait()
		if t.Failed() {
			t.Logf("node-agent-2 logs:\n%s", agentLogs2.String())
		}
	}()

	pollUntil(t, 15*time.Second, "restarted agent serves /health 200", func() bool {
		resp, err := http.Get("http://" + agentAddr + "/health")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})

	// 9. Revoke node credentials; agent must fail closed and exit.
	code, _ = doJSON(t, http.MethodDelete, cpURL+"/nodes/"+created.ID+"/credentials", adminKey, nil)
	if code != http.StatusOK && code != http.StatusNoContent {
		t.Fatalf("expected 200/204 revoking credentials, got %d", code)
	}
	done := make(chan error, 1)
	go func() { done <- agentCmd2.Wait() }()
	select {
	case <-done:
		// Agent stopped as expected when credential was revoked.
	case <-time.After(15 * time.Second):
		t.Fatal("expected agent to stop after credential revocation")
	}
}
