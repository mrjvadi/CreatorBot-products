# Build from the repository root, because the module replaces
# platform-contracts and platform-sdk-go with sibling directories:
#
#   docker build -f products/guardian/Dockerfile -t registry/guardian:<version> .
#
# The image is what creator sells (artifact_ref) and agentmanager runs. It
# holds no secrets: the bot token arrives in PRODUCT_SETTINGS at start.
# NATS auth comes from agentd's base.env: NATS_NKEY_SEED (secret, the `product`
# role) and NATS_INBOX_PREFIX=_INBOX.product.

# ── web panel (React + TypeScript) ─────────────────────────────────────────
# Built here, embedded into the Go binary below. A checked-in dist/ lets
# `go build` work without node; this stage makes sure the image never ships
# a stale one.
FROM node:22-alpine AS web
# The panel imports the shared kit from ../../webkit, so the repository
# layout is kept.
WORKDIR /repo/products/guardian/web
COPY products/guardian/web/package.json products/guardian/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY products/webkit/ /repo/products/webkit/
COPY products/guardian/web/ ./
RUN npm run build -- --outDir /dist

# ── binary ─────────────────────────────────────────────────────────────────
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY platform-contracts/ platform-contracts/
COPY platform-sdk-go/ platform-sdk-go/
COPY products/kit/ products/kit/
COPY products/guardian/ products/guardian/
COPY --from=web /dist/ products/guardian/internal/web/dist/
WORKDIR /src/products/guardian
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /guardiand ./cmd/guardiand

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /guardiand /guardiand
# The product reads everything from PRODUCT_* (product/v1). Nothing is baked in.
USER nonroot:nonroot
ENTRYPOINT ["/guardiand"]
