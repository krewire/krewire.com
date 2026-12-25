# ── Stage 1: Build MCP Server binary ─────────────────────────────────────────
FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go/ ./go/
COPY krewire.com/mcp/ ./krewire.com/mcp/

RUN go work init ./krewire.com/mcp ./go/ai ./go/app ./go/async ./go/cache ./go/config ./go/core ./go/data ./go/infra ./go/mcp ./go/messaging ./go/observability ./go/runtime ./go/security ./go/testing ./go/tui ./go/ui ./go/util ./go/web
WORKDIR /src/krewire.com/mcp
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/krewire-mcp-server ./krewire-mcp-server

# ── Stage 2: Serve Nginx + MCP ───────────────────────────────────────────────
# Pin to digest to prevent unexpected image mutation on re-pull.
# To update: run `docker pull nginx:alpine` then update the digest below.
FROM nginx:alpine@sha256:df221db836e1754089190208cee7eeda94f233197056426eda74a43ab1abeac2

LABEL org.opencontainers.image.title="krewire-web" \
      org.opencontainers.image.description="Krewire documentation site and public MCP server" \
      org.opencontainers.image.source="https://github.com/krewire/krewire.com" \
      org.opencontainers.image.version="v0.2.4" \
      org.opencontainers.image.licenses="MIT"

# Remove default nginx config to avoid any default server leakage
RUN rm /etc/nginx/conf.d/default.conf

# Inject hardened nginx configuration and entrypoint
COPY krewire.com/docker/nginx.conf /etc/nginx/conf.d/krewire.conf
COPY krewire.com/docker/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

# Copy MCP server binary from builder
COPY --from=builder /bin/krewire-mcp-server /usr/local/bin/krewire-mcp-server

# Copy compiled static site artifacts and docs content from canonical krewire/ repo
ARG BUILD_ENV=production
COPY krewire.com/.krewire/build/${BUILD_ENV} /usr/share/nginx/html
COPY krewire/apps/docs/content /usr/share/nginx/html/content

RUN mkdir -p /app/data/logs
ENV KREWIRE_LOG_DIR=/app/data/logs

EXPOSE 80

# Readiness check: nginx serves the site AND the MCP documentation index is fully
# built (/mcp/ready answers 503 while the index is missing, empty, or partial).
HEALTHCHECK --interval=5s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --quiet --tries=1 --spider http://127.0.0.1/ && wget --quiet --tries=1 --spider http://127.0.0.1/mcp/ready || exit 1

CMD ["/usr/local/bin/entrypoint.sh"]
