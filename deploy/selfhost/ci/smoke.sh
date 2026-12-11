#!/usr/bin/env bash
# Prova di fumo dell'immagine self-hosted, condivisa dai workflow:
#   - ci.yml, job «Cadenza 2.0 · immagine self-hosted» (immagine di ogni push);
#   - selfhost-image.yml (immagine di un rilascio, prima di pubblicarla).
#
# Uso, dalla radice del repository, con l'immagine già caricata nel demone
# Docker col nome cadenza:ci (quello di docker-compose.ci.yml):
#
#   deploy/selfhost/ci/smoke.sh run <versione attesa>   # contenuto, setup, avvio, contratti
#   deploy/selfhost/ci/smoke.sh stats                   # memoria dei container
#   deploy/selfhost/ci/smoke.sh logs                    # stato e log (dopo un errore)
#   deploy/selfhost/ci/smoke.sh down                    # spegne e cancella volumi e immagine
#
# run: controlla il contenuto dell'immagine (versione, pg_dump/psql 18,
# utente non root, file), avvia il compose con PostgreSQL interno, esegue
# «cadenza setup» due volte (idempotente), carica il seed dei test di
# contratto (go run ./cmd/cadenza-dev bootstrap: servono Go e Node), avvia
# core e worker e lancia i 33 contratti HTTP contro il container.
# Richiede Docker con Compose v2, sudo (per /etc/hosts), Go, Node e npm.
# Non usarlo su una macchina con un'installazione vera: «down» cancella i
# volumi del progetto «cadenza».

set -euo pipefail

root=$(cd "$(dirname "$0")/../../.." && pwd)
compose_dir="$root/deploy/selfhost"
image=cadenza:ci
tmp=${RUNNER_TEMP:-$(mktemp -d)}
base=http://cadenza.localhost:8080

# Credenziali usa e getta del solo compose di prova.
pg_password=ciselfhost0123456789
jwt_secret=ci-selfhost-0123456789abcdef0123456789abcdef

compose() {
  (cd "$compose_dir" && docker compose -f docker-compose.yml -f docker-compose.ci.yml "$@")
}

step() { printf '\n=== %s\n' "$*"; }

check_image() {
  local want=$1
  step "Contenuto dell'immagine ($image, versione attesa $want)"
  docker image ls "$image"
  docker run --rm "$image" version | tee "$tmp/version.txt"
  grep -qF "$want" "$tmp/version.txt"
  docker run --rm --entrypoint pg_dump "$image" --version | grep -q ' 18\.'
  docker run --rm --entrypoint psql "$image" --version | grep -q ' 18\.'
  test "$(docker run --rm --entrypoint id "$image" -u)" = "10001"
  docker run --rm --entrypoint ls "$image" /app/web/index.html /app/docs/MANUALE_ADMIN.md \
    /usr/local/bin/cadenza-core /usr/local/bin/cadenza-worker
  docker image inspect "$image" --format '{{json .Config.Labels}}' |
    grep -qF "\"org.opencontainers.image.version\":\"$want"
}

configure() {
  step "Configurazione del compose"
  {
    echo "COMPOSE_PROFILES=postgres"
    echo "PUBLIC_URL=$base"
    echo "CORE_PORT=8080"
    echo "INSTITUTE_NAME=Conservatorio E2E"
    echo "INSTITUTE_TIMEZONE=Europe/Rome"
    echo "ADMIN_EMAIL=admin@test.local"
    echo "ADMIN_PASSWORD=Password1!"
    echo "ADMIN_FIRST_NAME=Admin"
    echo "ADMIN_LAST_NAME=E2E"
    echo "SETUP_DEFAULT_DATA=false"
    echo "JWT_SECRET=$jwt_secret"
    echo "SETTINGS_ENCRYPTION_KEY=ci-selfhost-impostazioni-0123456789abcdef"
    echo "POSTGRES_PASSWORD=$pg_password"
  } >"$compose_dir/.env"
  compose config --quiet
  if ! grep -q 'cadenza\.localhost' /etc/hosts; then
    echo "127.0.0.1 cadenza.localhost" | sudo tee -a /etc/hosts >/dev/null
  fi
}

setup_twice() {
  step "PostgreSQL e setup (due volte, idempotente)"
  compose up -d --wait postgres
  compose run --rm -T setup
  compose run --rm -T setup | tee "$tmp/setup2.log"
  grep -q "già presente, non modificato" "$tmp/setup2.log"
}

seed() {
  # Gli stessi utenti, aule e regole del seed E2E, caricati sull'unico
  # istituto dal runner (PostgreSQL pubblicato su 127.0.0.1:55432).
  step "Seed dei test di contratto sull'istituto del setup"
  (
    cd "$root"
    CADENZA_MODE=selfhost \
      PUBLIC_URL=$base \
      PLATFORM_DATABASE_URL="postgres://cadenza:$pg_password@127.0.0.1:55432/cadenza_platform?sslmode=disable" \
      BOOTSTRAP_ADMIN_DATABASE_URL="postgres://cadenza:$pg_password@127.0.0.1:55432/postgres?sslmode=disable" \
      JWT_SECRET=$jwt_secret \
      BCRYPT_COST=4 \
      go run ./cmd/cadenza-dev bootstrap
  )
}

start() {
  # --wait solo sul core: il worker non espone HTTP e non ha un
  # healthcheck; si controlla che resti in esecuzione senza riavvii.
  step "Avvio di core e worker"
  compose up -d --wait core
  compose up -d worker
  sleep 10
  local state
  state=$(docker inspect -f '{{.State.Status}} {{.RestartCount}}' "$(compose ps -q worker)")
  echo "worker: $state"
  [ "$state" = "running 0" ]
  compose ps
}

http_checks() {
  step "Interfaccia web, API e host"
  curl -fsS "$base/api/health" | grep -q '"status":"ok"'
  curl -fsS -D "$tmp/index.h" "$base/prenotazioni" -o "$tmp/index.html"
  grep -qi '^cache-control: no-cache, no-store, must-revalidate' "$tmp/index.h"
  grep -qi "^content-security-policy: default-src 'self'" "$tmp/index.h"
  grep -qi '<div id="root">' "$tmp/index.html"
  local asset
  asset=$(grep -o '/assets/[^"]*\.js' "$tmp/index.html" | head -1)
  curl -fsS -D - -o /dev/null "$base$asset" | grep -qi '^cache-control: public, max-age=31536000, immutable'
  test "$(curl -s -o /dev/null -w '%{http_code}' "$base/api/rotta-inesistente")" = "404"
  curl -s "$base/api/rotta-inesistente" | grep -q '"code":"NOT_FOUND"'
  # Un host diverso da PUBLIC_URL non apre l'istituto.
  curl -s -H 'Host: altro.example.it' http://127.0.0.1:8080/api/structure/rooms | grep -q TENANT_NOT_FOUND
}

contracts() {
  step "Contratti HTTP (33) contro il container"
  npm --prefix "$root/e2e" ci
  CONTRACT_BASE_URL=$base CI=true npm --prefix "$root/e2e" run test:contract:go
}

case "${1:-}" in
  run)
    [ $# -eq 2 ] || { echo "uso: $0 run <versione attesa>" >&2; exit 2; }
    check_image "$2"
    configure
    setup_twice
    seed
    start
    http_checks
    contracts
    ;;
  stats)
    sleep 20
    docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}'
    ;;
  logs)
    compose ps -a || true
    compose logs --no-color --timestamps || true
    ;;
  down)
    compose down -v --remove-orphans || true
    docker image rm "$image" || true
    ;;
  *)
    echo "uso: $0 run <versione attesa> | stats | logs | down" >&2
    exit 2
    ;;
esac
