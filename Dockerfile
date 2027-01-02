# 服务器部署：Go 后端 + Blender 无头建模（AI 对话建模在服务器生成 GLB）
FROM golang:1.24-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /twin ./cmd/twin \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /studio-blender-mcp ./cmd/studio-blender-mcp

FROM debian:bookworm-slim
ARG BLENDER_VERSION=4.5.3
ARG BLENDER_SERIES=4.5
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl xz-utils wget \
      libgl1 libegl1 libx11-6 libxi6 libxrender1 libxext6 libxfixes3 libxkbcommon0 libsm6 libice6 \
    && curl -fsSL "https://mirrors.ocf.berkeley.edu/blender/release/Blender${BLENDER_SERIES}/blender-${BLENDER_VERSION}-linux-x64.tar.xz" -o /tmp/blender.tar.xz \
    && mkdir -p /opt/blender && tar -xJf /tmp/blender.tar.xz -C /opt/blender --strip-components=1 \
    && rm /tmp/blender.tar.xz \
    && /opt/blender/blender --version | head -1 \
    && apt-get purge -y curl xz-utils && apt-get autoremove -y && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /twin /app/twin
COPY --from=build /studio-blender-mcp /app/studio-blender-mcp
COPY . /app
RUN cat tools/dwg2dxf.gz.b64.* 2>/dev/null | base64 -d | gunzip > /app/dwg2dxf 2>/dev/null; chmod +x /app/dwg2dxf 2>/dev/null; \
    for f in assets/glb/*.glb.b64 assets/thumbnails/*.png.b64 assets/textures/*.jpg.b64; do [ -e "$f" ] && base64 -d "$f" > "${f%.b64}"; done; \
    rm -rf /app/cmd /app/internal /app/go.mod /app/go.sum \
    && mkdir -p /app/data && useradd -m app && chown -R app /app
USER app
ENV TWIN_BLENDER_EXECUTABLE=/opt/blender/blender \
    TWIN_BLENDER_MCP_EXECUTABLE=/app/studio-blender-mcp \
    TWIN_DWG2DXF=/app/dwg2dxf \
    HOME=/tmp
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT:-8080}/api/health" >/dev/null || exit 1
CMD ["/app/twin","--host","0.0.0.0"]
