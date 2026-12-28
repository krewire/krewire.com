# ── Stage 1: Build MCP Server binary, krew CLI, and static site ──────────────
FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go/ ./go/
COPY ui/ ./ui/
COPY krew/ ./krew/
COPY krewire.com/ ./krewire.com/

RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build cd /src/krew && GOWORK=off CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -buildid=" -o /bin/krew ./cmd/krew
RUN rm -f /src/krewire.com/go.work /src/krewire.com/go.work.sum
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build cd /src/krewire.com/apps/mcp && GOWORK=off CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/krewire-mcp-server ./cmd/krewire-mcp-server
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build cd /src/krewire.com/apps/web && /bin/krew build --env production

# ── Stage 2: Serve Nginx + MCP ───────────────────────────────────────────────
FROM nginx:alpine@sha256:df221db836e1754089190208cee7eeda94f233197056426eda74a43ab1abeac2

LABEL org.opencontainers.image.title="krewire-web" \
      org.opencontainers.image.description="Krewire website and public MCP server" \
      org.opencontainers.image.source="https://github.com/krewire/krewire.com" \
      org.opencontainers.image.version="v0.2.5" \
      org.opencontainers.image.licenses="MIT"

RUN rm /etc/nginx/conf.d/default.conf

COPY krewire.com/deploy/docker/nginx.conf /etc/nginx/conf.d/krewire.conf
COPY krewire.com/deploy/docker/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

COPY --from=builder /bin/krewire-mcp-server /usr/local/bin/krewire-mcp-server

COPY --from=builder /src/krewire.com/apps/web/.krewire/build/prod /usr/share/nginx/html
COPY krewire.com/apps/web/public/assets/*.js /usr/share/nginx/html/assets/
COPY krewire/apps/docs/content /usr/share/nginx/html/content

RUN mkdir -p /app/data/logs

EXPOSE 80

HEALTHCHECK --interval=5s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --quiet --tries=1 --spider http://127.0.0.1/ && wget --quiet --tries=1 --spider http://127.0.0.1/mcp/ready || exit 1

CMD ["/usr/local/bin/entrypoint.sh"]
