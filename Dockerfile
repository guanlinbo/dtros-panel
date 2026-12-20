FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd cmd
COPY internal internal
COPY database database
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM alpine:3.25.1
WORKDIR /app
COPY --from=build /out/ /app/
COPY configs/ /app/configs/
# 附件卷首次挂载时继承该目录的属主，运行用户才能写入。
RUN mkdir -p /var/lib/dtros/attachments && chown 65532:65532 /var/lib/dtros/attachments && chmod 700 /var/lib/dtros/attachments
USER 65532:65532
EXPOSE 8080
CMD ["/app/api"]
