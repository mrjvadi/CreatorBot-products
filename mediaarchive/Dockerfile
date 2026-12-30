# Build from the repository root (the module replaces sibling directories):
#
#   docker build -f mediaarchive/Dockerfile -t registry/mediaarchived:<version> .
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY platform-contracts/ platform-contracts/
COPY platform-sdk-go/ platform-sdk-go/
COPY products/kit/ products/kit/
COPY mediaarchive/ mediaarchive/
WORKDIR /src/mediaarchive
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /mediaarchived ./cmd/mediaarchived

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /mediaarchived /mediaarchived
USER nonroot:nonroot
ENTRYPOINT ["/mediaarchived"]
