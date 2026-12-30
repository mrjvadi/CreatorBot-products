# Build from the repository root, because the module replaces
# platform-contracts and platform-sdk-go with sibling directories:
#
#   docker build -f products/vpn/Dockerfile -t registry/vpn:<version> .
#
# The image is what creator sells (artifact_ref) and agentmanager runs. It
# holds no secrets: the bot token arrives in PRODUCT_SETTINGS at start, panel
# credentials live encrypted in the product's own database.
# NATS auth comes from agentd's base.env: NATS_NKEY_SEED (secret, the `product`
# role) and NATS_INBOX_PREFIX=_INBOX.product.
#
# The web panel stage (products/webkit) is added with the panel itself.

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY platform-contracts/ platform-contracts/
COPY platform-sdk-go/ platform-sdk-go/
COPY products/kit/ products/kit/
COPY products/vpn/ products/vpn/
WORKDIR /src/products/vpn
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /vpnd ./cmd/vpnd

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /vpnd /vpnd
# The product reads everything from PRODUCT_* (product/v1). Nothing is baked in.
USER nonroot:nonroot
ENTRYPOINT ["/vpnd"]
