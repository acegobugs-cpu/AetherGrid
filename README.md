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

Start the control plane, a simulated edge node agent, Prometheus, and Grafana locally:

```bash
docker compose up --build
```

- Control Plane API: `http://localhost:8080`
- Edge Node Agent Debug & Metrics: `http://localhost:9090/metrics`
- Prometheus UI: `http://localhost:9091` (scrapes `control-plane` and `node-agent`)
- Grafana UI: `http://localhost:3000` (`admin` / `admin`, pre-loaded **AETHER-GRID Control Plane & Fleet** dashboard)

To deploy the Control Plane into Kubernetes alongside the Operator:

```bash
kubectl apply -k controlPlane/config/default
```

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

## Roadmap Status

All planned phases (**Phases 0–16**) are complete, including real `edge-node-libvirt` and `edge-node-aws` Terraform modules, real SSH/SCP `Prepare`/`InstallAgent`, executable `ENABLE_WIREGUARD`/`DISABLE_WIREGUARD`/`ENABLE_KUBERNETES` reconcile actions, Grafana dashboards + Compose `node-agent`, and `controlPlane` Kubernetes kustomize manifests ([controlPlane/config](controlPlane/config/default/kustomization.yaml)).

---

## License

[MIT](LICENSE)
