# syntax=docker/dockerfile:1
FROM node:22.22.2-bookworm-slim AS node
FROM python:3.12.12-slim-bookworm AS runtime
ARG TOSUB2_COMMIT=8548397e89bf80e508eda64a87e0d556d43abc84
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libstdc++6 curl \
    && rm -rf /var/lib/apt/lists/*
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN ln -s /usr/local/lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm
WORKDIR /build/tosub2
RUN curl -fsSL --retry 3 "https://codeload.github.com/poxiao33/toSub2/tar.gz/$TOSUB2_COMMIT" \
    | tar -xz --strip-components=1 -C /build/tosub2
COPY tools/reauth-runtime-z/package*.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund
COPY tools/reauth-runtime-z/requirements.txt /build/requirements.txt
RUN python -m pip install --no-cache-dir --only-binary=:all: -r /build/requirements.txt
COPY tools/reauth-runtime-z/worker.py /build/worker.py
COPY tools/reauth-runtime-z/openai_codex_oauth_adapter.py /build/openai_codex_oauth_adapter.py
COPY tools/reauth-runtime-z/openai_codex_login.mjs /build/openai_codex_login.mjs
COPY tools/reauth-runtime-z/openai_codex_diagnostics.mjs /build/openai_codex_diagnostics.mjs
COPY tools/reauth-runtime-z/package.py /build/package.py
RUN python /build/package.py /out \
    && TOSUB2_ROOT=/out/tosub2 NODE_EXECUTABLE=/out/node /out/python /out/worker.py --check

FROM scratch
COPY --from=runtime /out /
