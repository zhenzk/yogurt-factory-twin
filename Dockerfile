FROM python:3.12-slim
WORKDIR /app
COPY . /app
RUN mkdir -p /app/data && adduser --disabled-password app && chown -R app /app
USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD python3 -c "import urllib.request;urllib.request.urlopen('http://127.0.0.1:8080/api/health',timeout=3)"
CMD ["python3","server.py","--host","0.0.0.0","--port","8080"]
