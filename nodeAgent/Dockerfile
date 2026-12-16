# Build the AETHER-GRID edge node agent binary.
FROM golang:1.26 AS builder
WORKDIR /workspace

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /node-agent ./cmd/node-agent \
    && mkdir -p /data && chown -R 65532:65532 /data

# Minimal runtime image, runnable as a non-root user.
FROM gcr.io/distroless/static:nonroot
WORKDIR /app
COPY --from=builder /node-agent /node-agent
COPY --from=builder --chown=65532:65532 /data /app/data

ENV AGENT_DATA_DIR=/app/data \
    AGENT_LISTEN_ADDR=127.0.0.1:9090

EXPOSE 9090
VOLUME ["/app/data"]
USER 65532:65532
ENTRYPOINT ["/node-agent"]
