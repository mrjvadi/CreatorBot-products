# Build from the repository root, because the module replaces
# platform-contracts, platform-sdk-go and products/kit with sibling
# directories:
#
#   docker build -f platformbots/Dockerfile -t creatorbot/platformbotsd:<version> .
#
# The page is built beforehand (`npm run build` in platformbots/web) and
# embedded. No secrets are baked in; everything comes from the environment
# (platformbots/README.md). The migrations are in the binary:
# `platformbotsd migrate`.

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY platform-contracts/ platform-contracts/
COPY platform-sdk-go/ platform-sdk-go/
COPY products/kit/ products/kit/
COPY platformbots/ platformbots/
WORKDIR /src/platformbots
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /platformbotsd ./cmd/platformbotsd

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /platformbotsd /platformbotsd
USER nonroot:nonroot
ENTRYPOINT ["/platformbotsd"]
