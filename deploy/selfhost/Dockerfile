# syntax=docker/dockerfile:1
#
# Immagine unica di Cadenza 2.0 self-hosted: API Go, worker e interfaccia web
# in un'unica immagine, con pg_dump/psql 18 per i backup.
#
#   docker build -f deploy/selfhost/Dockerfile \
#     --build-arg VERSION=2.0.0 --build-arg COMMIT=$(git rev-parse --short HEAD) \
#     -t cadenza:2.0.0 .
#
# Multi-architettura (linux/amd64 e linux/arm64): il frontend e i binari Go
# si compilano sulla piattaforma di build (BUILDPLATFORM, niente emulazione),
# i binari Go per la piattaforma di destinazione con CGO_ENABLED=0:
#
#   docker buildx build --platform linux/amd64,linux/arm64 -f deploy/selfhost/Dockerfile .
#
# Contesto: la radice del repository; i file ammessi sono in
# Dockerfile.dockerignore (accanto a questo file).

ARG GO_VERSION=1.27
ARG NODE_VERSION=22
ARG ALPINE_VERSION=3.24
ARG POSTGRES_MAJOR=18

# --- 1. Interfaccia web: npm ci + build (typecheck compreso) -------------
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build && test -f dist/index.html

# --- 2. Binari Go statici --------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=2.0.0-dev
ARG COMMIT=
# -tags timetzdata: i fusi orari (Europe/Rome, …) dentro i binari, senza
# dipendere da tzdata nell'immagine. config.defaultMode=selfhost: la build
# self-hosted parte a istituto singolo anche senza CADENZA_MODE.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    set -eux; \
    mod=github.com/danilorussosax/Cadenza-Booking-Rooms; \
    ldflags="-s -w -X $mod/internal/version.Version=${VERSION} -X $mod/internal/version.Commit=${COMMIT} -X $mod/internal/config.defaultMode=selfhost"; \
    for cmd in cadenza core worker processor; do \
      out=/out/cadenza-$cmd; [ "$cmd" = cadenza ] && out=/out/cadenza; \
      CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
        go build -trimpath -tags timetzdata -ldflags "$ldflags" -o "$out" ./cmd/$cmd; \
    done

# --- 3. Immagine finale ------------------------------------------------------
FROM alpine:${ALPINE_VERSION}
ARG POSTGRES_MAJOR
ARG VERSION=2.0.0-dev
ARG COMMIT=
ARG BUILD_DATE=
LABEL org.opencontainers.image.title="Cadenza" \
      org.opencontainers.image.description="Cadenza 2.0 self-hosted: prenotazione aule e strumenti per i conservatori" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.source="https://github.com/danilorussosax/Cadenza-Booking-Rooms" \
      org.opencontainers.image.licenses="LicenseRef-Proprietary" \
      org.opencontainers.image.vendor="Danilo Russo"

# Client PostgreSQL della stessa major del server (pg_dump per i backup,
# psql per i ripristini). Alpine li installa in /usr/libexec/postgresqlNN.
RUN set -eux; \
    apk add --no-cache ca-certificates "postgresql${POSTGRES_MAJOR}-client"; \
    addgroup -S -g 10001 cadenza; \
    adduser -S -D -H -u 10001 -G cadenza -h /app -s /sbin/nologin cadenza; \
    mkdir -p /data/uploads /data/backups /data/exports /data/audit /app; \
    chown -R cadenza:cadenza /data
ENV PATH="/usr/libexec/postgresql${POSTGRES_MAJOR}:${PATH}"
RUN pg_dump --version | grep -q " ${POSTGRES_MAJOR}\." && psql --version | grep -q " ${POSTGRES_MAJOR}\."

COPY --from=go /out/ /usr/local/bin/
COPY --from=web /src/frontend/dist /app/web
COPY docs/MANUALE_ADMIN.md docs/MANUALE_DOCENTE.md docs/MANUALE_STUDENTE.md /app/docs/
COPY docs/screenshots/ /app/docs/screenshots/

# Default della modalità self-hosted; tutto si può cambiare da .env.
ENV CADENZA_MODE=selfhost \
    CADENZA_ENV=production \
    CORE_ADDR=:3100 \
    WEB_DIR=/app/web \
    DOCS_DIR=/app/docs \
    APP_ICONS_DIR=/app/web/logo-app \
    UPLOADS_DIR=/data/uploads \
    BACKUP_DIR=/data/backups \
    EXCEL_EXPORT_DIR=/data/exports \
    AUDIT_ARCHIVE_DIR=/data/audit

USER cadenza
WORKDIR /app
EXPOSE 3100
VOLUME ["/data/uploads", "/data/backups"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --start-interval=3s --retries=3 CMD ["cadenza", "healthcheck"]
ENTRYPOINT ["cadenza"]
CMD ["core"]
