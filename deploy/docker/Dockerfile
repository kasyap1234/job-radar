# syntax=docker/dockerfile:1
# One Dockerfile for every service:
#   docker build -f deploy/docker/Dockerfile --build-arg SERVICE=fetcher .

ARG GO_VERSION=1.27

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG SERVICE
RUN test -n "${SERVICE}" || (echo "build-arg SERVICE is required" && exit 1)
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${SERVICE}

FROM gcr.io/distroless/static-debian13:nonroot
WORKDIR /
COPY --from=build /out/app /app
COPY configs /configs
USER nonroot:nonroot
ENTRYPOINT ["/app"]
