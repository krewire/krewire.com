# ── Stage 1: Build MCP Server binary, krew CLI, and static site ──────────────
FROM golang:1.27-alpine AS builder

WORKDIR /src
COPY go/ ./go/
COPY krew/ ./krew/
COPY krewire.com/ ./krewire.com/

RUN cd /src/krew && GOWORK=off CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -buildid=" -o /bin/krew ./cmd/krew
RUN rm -f /src/krewire.com/go.work /src/krewire.com/go.work.sum
RUN go work init ./krewire.com/mcp ./go/ai ./go/app ./go/async ./go/cache ./go/config ./go/core ./go/data ./go/infra ./go/mcp ./go/messaging ./go/observability ./go/runtime ./go/security ./go/testing ./go/tui ./go/ui ./go/util ./go/web
RUN cd /src/krewire.com/mcp && CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/krewire-mcp-server ./krewire-mcp-server
ARG BUILD_ENV=production
ENV APP_ENV=${BUILD_ENV} APP_URL=https://krewire.com APP_BASE_DOMAIN=krewire.com ASSET_URL=/assets
RUN cd /src/krewire.com && /bin/krew build --env ${BUILD_ENV}

# ── Stage 2: Serve Nginx + MCP ───────────────────────────────────────────────
FROM nginx:alpine@sha256:df221db836e1754089190208cee7eeda94f233197056426eda74a43ab1abeac2

LABEL org.opencontainers.image.title="krewire-web" \
      org.opencontainers.image.description="Krewire website and public MCP server" \
      org.opencontainers.image.source="https://github.com/krewire/krewire.com" \
      org.opencontainers.image.version="v0.2.5" \
      org.opencontainers.image.licenses="MIT"

RUN rm /etc/nginx/conf.d/default.conf

COPY krewire.com/docker/nginx.conf /etc/nginx/conf.d/krewire.conf
COPY krewire.com/docker/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

COPY --from=builder /bin/krewire-mcp-server /usr/local/bin/krewire-mcp-server

ARG BUILD_ENV=production
COPY --from=builder /src/krewire.com/.krewire/build/${BUILD_ENV} /usr/share/nginx/html
COPY krewire.com/public/assets/*.js /usr/share/nginx/html/assets/
COPY krewire/apps/docs/content /usr/share/nginx/html/content

RUN mkdir -p /app/data/logs
ENV KREWIRE_LOG_DIR=/app/data/logs

EXPOSE 80

HEALTHCHECK --interval=5s --timeout=3s --start-period=5s --retries=3 \
  CMD wget --quiet --tries=1 --spider http://127.0.0.1/ && wget --quiet --tries=1 --spider http://127.0.0.1/mcp/ready || exit 1

CMD ["/usr/local/bin/entrypoint.sh"]
