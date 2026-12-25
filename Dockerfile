FROM python:3.12-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /app
COPY . /app
RUN mkdir -p /app/data && adduser --disabled-password app && chown -R app /app
USER app
EXPOSE 8080
# 健康检查端口跟随 PORT（compose 内固定 8080；改端口时同步改 compose 映射）
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD python3 -c "import os,urllib.request;urllib.request.urlopen('http://127.0.0.1:%s/api/health'%os.environ.get('PORT','8080'),timeout=3)"
CMD ["python3","server.py","--host","0.0.0.0","--port","8080"]
