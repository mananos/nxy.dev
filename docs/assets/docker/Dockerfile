# Imagen para regenerar la portada y los diagramas de la documentacion con Chromium.
#   docker build -t nxy-docs:1 docs/assets/docker
# Nada se instala en tu maquina: node_modules vive solo dentro de la imagen (/opt/docs).
FROM node:22-bookworm-slim

# Chromium del sistema; fuentes con acentos y emojis.
RUN apt-get update \
 && apt-get install -y --no-install-recommends chromium fonts-noto-core fonts-noto-mono fonts-noto-color-emoji ca-certificates \
 && rm -rf /var/lib/apt/lists/*

ENV PUPPETEER_SKIP_DOWNLOAD=1 \
    PUPPETEER_EXECUTABLE_PATH=/usr/bin/chromium

WORKDIR /opt/docs
RUN npm install --no-save --no-audit --no-fund puppeteer-core@25.18.1

# El repo se monta en /work.
WORKDIR /work
