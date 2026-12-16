# Build the AETHER-GRID control plane binary.
FROM golang:1.26 AS builder
WORKDIR /workspace

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY terraform/ terraform/

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /control-plane ./cmd/control-plane \
    && mkdir -p /data /tf-work && chown -R 65532:65532 /data /tf-work

# Minimal runtime image, runnable as a non-root user.
FROM gcr.io/distroless/static:nonroot
WORKDIR /app
COPY --from=builder /control-plane /control-plane
COPY --from=builder /workspace/terraform /app/terraform
COPY --from=builder --chown=65532:65532 /data /app/data
COPY --from=builder --chown=65532:65532 /tf-work /app/tf-work

ENV DATABASE_PATH=/app/data/aether-grid.db \
    TERRAFORM_WORK_DIR=/app/tf-work \
    TERRAFORM_MODULE_DIR=/app/terraform/modules/edge-node \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8080

EXPOSE 8080
VOLUME ["/app/data"]
USER 65532:65532
ENTRYPOINT ["/control-plane"]
