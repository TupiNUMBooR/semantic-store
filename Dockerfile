# Dockerfile
FROM golang:1.27-alpine AS build
WORKDIR /src

RUN apk add --no-cache build-base sqlite-dev ffmpeg
ENV CGO_CFLAGS="-O2 -Du_int8_t=uint8_t -Du_int16_t=uint16_t -Du_int32_t=uint32_t -Du_int64_t=uint64_t"

COPY src/go.* ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY src/ ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go test -mod=readonly ./...

ARG VERSION
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -mod=readonly -trimpath \
    -ldflags="-s -w -linkmode external -extldflags -static -X=main.version=${VERSION:?}" -o /out/server .

COPY LICENSE /out/

FROM alpine:3.24
RUN apk add --no-cache ffmpeg
COPY --from=build /out/ /
EXPOSE 8080
ENTRYPOINT ["/server"]
