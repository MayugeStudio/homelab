FROM python:3.12-slim
ARG ANKI_VERSION=26.9.3
RUN pip install --no-cache-dir anki==${ANKI_VERSION}
ENV SYNC_BASE=/data SYNC_HOST=0.0.0.0 SYNC_PORT=8080
EXPOSE 8080
CMD ["python", "-m", "anki.syncserver"]
