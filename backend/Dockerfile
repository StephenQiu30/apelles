FROM golang:1.26.5-alpine AS build
ARG GOPROXY="https://proxy.golang.org|https://goproxy.cn|direct"
WORKDIR /app/backend
ENV GOWORK=off
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/cmd ./cmd
COPY backend/internal ./internal
RUN go generate ./cmd/apelles
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/apelles ./cmd/apelles

FROM node:24.19.0-bookworm-slim AS runtimes
WORKDIR /opt/apelles/render
COPY backend/internal/creation/adapter/remotion/runtime/package*.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --omit=dev --ignore-scripts --no-audit --maxsockets=4 --fetch-retries=4
COPY backend/internal/creation/adapter/remotion/runtime/episode.jsx ./

FROM node:24.19.0-bookworm-slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN sed -i s,http://deb.debian.org,https://deb.debian.org,g /etc/apt/sources.list.d/debian.sources && apt-get -o Acquire::Retries=3 update && apt-get -o Acquire::Retries=3 install -y --no-install-recommends ca-certificates chromium fonts-noto-cjk && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/apelles /usr/local/bin/apelles
COPY --from=runtimes --chown=node:node /opt/apelles /opt/apelles
ENV STUDIO_RENDER_RUNTIME=/opt/apelles/render
ENV STUDIO_RENDER_BROWSER=/usr/bin/chromium
USER node
EXPOSE 3123
ENTRYPOINT ["/usr/local/bin/apelles"]
