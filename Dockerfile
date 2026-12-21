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

# 节点程序与面板架构无关，固定编译两种 Linux 架构供一键安装脚本下载。
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    for arch in amd64 arm64; do \
      CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -o /dist/node-linux-$arch ./cmd/node || exit 1; \
    done

FROM alpine:3.25.1
WORKDIR /app
COPY --from=build /out/ /app/
COPY --from=build /dist/ /app/dist/
COPY configs/ /app/configs/
# 附件卷首次挂载时继承该目录的属主，运行用户才能写入。
RUN mkdir -p /var/lib/dtros/attachments && chown 65532:65532 /var/lib/dtros/attachments && chmod 700 /var/lib/dtros/attachments
USER 65532:65532
EXPOSE 8080
CMD ["/app/api"]
