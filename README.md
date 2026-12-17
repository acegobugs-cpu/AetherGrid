# AETHER-GRID

**Autonomous Edge Infrastructure & Kubernetes Control Plane**

AETHER-GRID is a software-controlled, desired-state system for provisioning, connecting, bootstrapping, observing, and recovering distributed edge nodes and Kubernetes clusters.

---

## Architecture

```text
                    ┌───────────────────────────┐
                    │      Operator / User      │
                    └─────────────┬─────────────┘
                                  │ HTTPS / mTLS + Bearer Auth
                                  ▼
                    ┌───────────────────────────┐
                    │       Control Plane       │
                    │  REST API • Node Registry │
                    │  Reconciliation & Recovery│
                    │  SQLite • Audit • /metrics│
                    └──────┬─────────────┬──────┘
                           │             │
              ┌────────────┘             └────────────┐
              ▼                                       ▼
     ┌─────────────────┐                     ┌─────────────────┐
     │   Provisioner   │                     │   Edge Agent    │
     │ Terraform + SSH │                     │ Heartbeat/State │
     │ WireGuard + k3s │                     │ Commands • K8s  │
     └────────┬────────┘                     └────────┬────────┘
              │                                       │
              └───────────────────┬───────────────────┘
                                  ▼
                    ┌───────────────────────────┐
                    │     Kubernetes Fleet      │
                    │  k3s + AetherCluster CRD  │
                    └─────────────┬─────────────┘
                                  │
                                  ▼
                    ┌───────────────────────────┐
                    │   Prometheus (/metrics)   │
                    └───────────────────────────┘
```

---

## Components

| Component | Path | Description |
| --- | --- | --- |
| **Control Plane** | [controlPlane/](controlPlane/README.md) | Go HTTP/JSON control plane, SQLite persistence + migrations, reconciliation & Phase 9 autonomous recovery engine, Terraform/WireGuard/k3s bootstrappers, RBAC, mTLS, distributed SQLite rate limiting, remote audit webhook shipping, and `/metrics`. |
| **Edge Node Agent** | [nodeAgent/](nodeAgent/README.md) | Standalone Go daemon for edge nodes: bootstrap-token exchange, automatic background credential rotation, mTLS client support, heartbeat/state/command loops, `client-go` Kubernetes observation, and loopback `/health`, `/status`, `/metrics`. |
| **Kubernetes Operator** | [operator/](operator/README.md) | `controller-runtime` operator watching `AetherCluster` (`aether-grid.io/v1alpha1`) and reconciling owned `Deployment`s with least-privilege RBAC. |
| **Multi-Component E2E** | [tests/e2e/](tests/e2e/e2e_test.go) | End-to-end test suite compiling and running the real `control-plane` and `node-agent` binaries over HTTP + SQLite. |
| **Phase Specs** | [agent/](agent/) | Detailed phase specifications and architecture decisions (`Phase1.md`–`Phase14.md`). |

---

## Quickstart (Docker Compose)

Start the control plane and Prometheus scraper locally:

```bash
docker compose up --build
```

- Control Plane API: `http://localhost:8080`
- Prometheus UI: `http://localhost:9091` (pre-configured to scrape `control-plane:8080/metrics`)

---

## Running Locally & Testing

### Unit & Integration Tests

```bash
cd controlPlane && go vet ./... && go test -race ./...
cd nodeAgent    && go vet ./... && go test -race ./...
cd operator     && go vet ./... && go test -race ./...
```

### Multi-Component E2E Tests

Compiles the real `control-plane` and `node-agent` binaries and verifies auth, bootstrap token exchange, heartbeats, reconciliation, Prometheus `/metrics`, `RESTART_AGENT` recovery, persistence across restarts, and credential revocation:

```bash
cd tests/e2e && go test -v ./...
```

---

## Security & Observability Highlights

- **Zero-trust API**: Every route enforces RBAC (`admin`, `operator`, `viewer`, `agent` self-scoped, `bootstrap` single-use).
- **mTLS & Transport Security**: Optional mTLS (`TLS_CLIENT_CA_FILE` on `controlPlane`; `AGENT_TLS_CA_FILE`, `AGENT_TLS_CERT_FILE`, `AGENT_TLS_KEY_FILE` on `nodeAgent`). Production refuses to start without TLS and human API keys.
- **Credential Lifecycle**: SHA-256 hashed credentials at rest, automatic background credential rotation (`CREDENTIAL_ROTATE_INTERVAL`), and instant revocation (`DELETE /nodes/{id}/credentials`).
- **Distributed Rate Limiting & Audit Shipping**: SQLite-backed shared rate-limit store (`middleware.RateLimitStore`) and asynchronous remote audit webhook shipping (`AUDIT_WEBHOOK_URL`) alongside the append-only `audit_events` table.
- **Prometheus Metrics**: `GET /metrics` on `controlPlane` (`viewer`+), `nodeAgent` (`127.0.0.1:9090/metrics`), and `operator` (`:8080/metrics`).

---

## Roadmap (Next Phases)

The core platform (Phases 0–14) is complete. Future phases focus on real-world provider backends and production operations:

- **Phase 15 — Real Infrastructure & Remote Execution**:
  - Replace the `local_file` Terraform module ([main.tf](controlPlane/terraform/modules/edge-node/main.tf)) with real VM/cloud provider modules (e.g., libvirt, AWS, GCP).
  - Implement remote SSH/SCP binary transfer and `systemd` service setup in [ssh/bootstrapper.go](controlPlane/internal/bootstrapper/ssh/bootstrapper.go) (`Prepare`, `InstallAgent`).
  - Implement `ENABLE_WIREGUARD`, `DISABLE_WIREGUARD`, and `ENABLE_KUBERNETES` actions in [executor.go](controlPlane/internal/reconcile/executor.go).
- **Phase 16 — Operational Dashboards & Kubernetes Deployment**:
  - Add Grafana + pre-built dashboard JSON and a simulated `node-agent` service to [docker-compose.yml](docker-compose.yml).
  - Add Kubernetes deployment manifests (kustomize/Helm) for `controlPlane` alongside [operator/config](operator/config).

---

## License

[MIT](LICENSE)
