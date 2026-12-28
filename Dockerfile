# Go 多阶段构建：编译单二进制，运行镜像只带二进制+前端静态文件
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /twin ./cmd/twin \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /studio-blender-mcp ./cmd/studio-blender-mcp

FROM alpine:3.20
WORKDIR /app
COPY --from=build /twin /app/twin
COPY --from=build /studio-blender-mcp /app/studio-blender-mcp
COPY . /app
RUN rm -rf /app/cmd /app/internal /app/python /app/app /app/server.py /app/go.mod /app/go.sum \
    && mkdir -p /app/data && adduser -D app && chown -R app /app
USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT:-8080}/api/health" >/dev/null || exit 1
CMD ["/app/twin","--host","0.0.0.0","--port","8080"]
