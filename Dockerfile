# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:lts-alpine AS frontend-builder

WORKDIR /web

COPY web/frontend/package.json web/frontend/package-lock.json ./
RUN npm ci

COPY web/frontend/index.html web/frontend/tsconfig.json web/frontend/vite.config.ts ./
COPY web/frontend/src ./src
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

COPY cmd ./cmd
COPY internal ./internal
COPY web/frontend/embed.go ./web/frontend/embed.go
COPY --from=frontend-builder /web/dist ./web/frontend/dist

RUN CGO_ENABLED=0 GOWORK=off GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X 'main.version=${VERSION}' -X 'main.commit=${COMMIT}' -X 'main.buildDate=${BUILD_DATE}'" \
    -o /out/qkmj ./cmd/qkmj

FROM gcr.io/distroless/static-debian12:nonroot

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

LABEL org.opencontainers.image.title="go-qkmj" \
    org.opencontainers.image.description="Taiwan 16-Tile Mahjong Server (QKMJ remake in Go)" \
    org.opencontainers.image.source="https://github.com/gjchentw/go-qkmj" \
    org.opencontainers.image.licenses="AGPL-3.0-only" \
    org.opencontainers.image.version="${VERSION}" \
    org.opencontainers.image.revision="${COMMIT}" \
    org.opencontainers.image.created="${BUILD_DATE}"

COPY --from=builder /out/qkmj /qkmj
COPY motd.txt /motd.txt

EXPOSE 2222 8443 8081

USER nonroot:nonroot

ENTRYPOINT ["/qkmj"]
