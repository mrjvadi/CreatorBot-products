# Build from the repository root, because the module replaces
# platform-contracts and platform-sdk-go with sibling directories:
#
#   docker build -f memberbot/Dockerfile -t registry/memberbotd:<version> .
#
# NATS auth: NATS_NKEY_SEED (secret) or NATS_NKEY_SEED_FILE, and
#             NATS_INBOX_PREFIX (e.g. _INBOX.<role>); see platform-nats/README.md

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY platform-contracts/ platform-contracts/
COPY platform-sdk-go/ platform-sdk-go/
COPY products/kit/ products/kit/
COPY memberbot/ memberbot/
WORKDIR /src/memberbot
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /memberbotd ./cmd/memberbotd

# The :nonroot variant, unlike agentmanager's image: memberbotd writes only to
# PUBLISHER_STATE_DIR (a volume owned by 65532)
# and opens no sockets below 1024, so it needs no privilege at all.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /memberbotd /memberbotd
USER nonroot:nonroot
ENTRYPOINT ["/memberbotd"]
