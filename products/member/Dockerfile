# Build from the repository root, because the module replaces
# platform-contracts and platform-sdk-go with sibling directories:
#
#   docker build -f products/member/Dockerfile -t registry/member:<version> .
#
# The image is what creator sells (artifact_ref) and agentmanager runs. It
# holds no secrets: the bot token arrives in PRODUCT_SETTINGS at start.
# NATS auth comes from agentd's base.env: NATS_NKEY_SEED (secret, the `product`
# role) and NATS_INBOX_PREFIX=_INBOX.product.

# ── web panel (React + TypeScript) ─────────────────────────────────────────
# The app imports the shared products/webkit, so both are copied at their
# repository paths. Without products/member/web (not written yet) the stage
# hands on the checked-in placeholder dist/ so the image still builds.
FROM node:22-alpine AS web
WORKDIR /src
COPY products/webkit/ products/webkit/
COPY products/member/ products/member/
RUN if [ -f products/member/web/package.json ]; then \
      cd products/member/web && npm ci --no-audit --no-fund && npm run build -- --outDir /dist; \
    else \
      cp -r products/member/internal/web/dist /dist; \
    fi

# ── binary ─────────────────────────────────────────────────────────────────
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY platform-contracts/ platform-contracts/
COPY platform-sdk-go/ platform-sdk-go/
COPY products/kit/ products/kit/
COPY products/webkit/ products/webkit/
COPY products/member/ products/member/
COPY --from=web /dist/ products/member/internal/web/dist/
WORKDIR /src/products/member
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /memberd ./cmd/memberd

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /memberd /memberd
# The product reads everything from PRODUCT_* (product/v1). Nothing is baked in.
USER nonroot:nonroot
ENTRYPOINT ["/memberd"]
