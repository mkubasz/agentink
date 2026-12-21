# CPU inference image for the pinned encoders (ADR 0031). Weights are never copied in: they live in the
# /models volume, filled once by `python -m encoder_server.main download`.
#   docker build -t agentink-encoder:0.1.0 deploy/encoder-inference/server
FROM python:3.12-slim-bookworm@sha256:632b142d1919e68b62ff253ce73cec78dc0ea7ae7809f096f50e36311ac3d0b2

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    HOME=/tmp \
    HF_HOME=/tmp/hf-home \
    HF_HUB_DISABLE_TELEMETRY=1 \
    ENCODER_CACHE_DIR=/models \
    ENCODER_LOCK=/app/models.lock.json \
    OMP_NUM_THREADS=4

WORKDIR /app

# torch comes from the PyTorch CPU index (no CUDA wheels); everything else from PyPI, exact pins.
COPY requirements.txt /app/requirements.txt
RUN pip install --extra-index-url https://download.pytorch.org/whl/cpu "torch==2.16.0+cpu" -r requirements.txt

COPY encoder_server /app/encoder_server
COPY models.lock.json /app/models.lock.json

# User "sandbox" (10001) is what OpenShell policies name; Kubernetes runs the same UID without this entry.
RUN useradd --uid 10001 --user-group --no-create-home --home-dir /tmp --shell /usr/sbin/nologin sandbox \
    && mkdir -p /models && chown 10001:10001 /models
USER 10001:10001
EXPOSE 8080
VOLUME ["/models"]

# The Kubernetes probes use the same endpoints; this one is for plain `docker run`.
HEALTHCHECK --interval=30s --timeout=3s --start-period=20s \
    CMD python -c "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8080/healthz/live', timeout=2).status == 200 else 1)"

CMD ["python", "-m", "uvicorn", "--factory", "encoder_server.main:create", "--host", "0.0.0.0", "--port", "8080", "--no-access-log"]
