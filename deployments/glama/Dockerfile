# Mirror of the build spec registered on Glama (glama.ai/mcp/servers/piovani/RAGscope/admin/dockerfile).
# Glama builds from its own admin form, not from this file: keep the two in sync by hand.
# CI builds this image and runs scripts/mcp-smoke.sh against it, so a change that
# would break Glama's "Deploy" test fails on the pull request instead.
FROM debian:trixie-slim

ARG GO_VERSION=1.27.3
ENV DEBIAN_FRONTEND=noninteractive

WORKDIR /app

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl postgresql-17 postgresql-17-pgvector \
 && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-$(dpkg --print-architecture).tar.gz" | tar -C /usr/local -xz

COPY . /app

RUN /usr/local/go/bin/go build -o /app/bin/ragscope ./cmd/ragscope

RUN pg_ctlcluster 17 main start \
 && su postgres -c "psql -c \"CREATE ROLE ragscope LOGIN PASSWORD 'ragscope' SUPERUSER\"" \
 && su postgres -c "createdb -O ragscope ragscope" \
 && su postgres -c "psql -d ragscope -c 'CREATE EXTENSION IF NOT EXISTS vector'" \
 && pg_ctlcluster 17 main stop

CMD ["/bin/sh", "-c", "pg_ctlcluster 17 main start 1>&2 && until su postgres -c 'pg_isready -q' 1>&2; do sleep 0.2; done && exec /app/bin/ragscope mcp -c configs/experiments/baseline.yaml --retrieval-only"]
