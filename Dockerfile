# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/envlens ./cmd/envlens

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/envlens /envlens
WORKDIR /work
USER nonroot:nonroot
ENTRYPOINT ["/envlens"]
