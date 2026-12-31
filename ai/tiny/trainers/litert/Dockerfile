# syntax=docker/dockerfile:1.29@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
#
# SPDX-License-Identifier: EUPL-1.2

ARG PYTHON_IMAGE="python:3.11.16-slim-bookworm@sha256:4b4c524dc3dce996864e030c7bd9c6b0e517597189fee48f48e05b499442444b"
FROM ghcr.io/astral-sh/uv:0.14.0@sha256:63f073253f2826c7776cfd6072c08003422c4ada0ed87c7edc734ad2358f2c7f AS uv

FROM ${PYTHON_IMAGE}

ARG VCS_REF="unknown"
LABEL org.opencontainers.image.source="https://github.com/plurano/golusoris" \
      org.opencontainers.image.revision="${VCS_REF}" \
      org.opencontainers.image.title="Golusoris LiteRT trainer"

ENV HOME=/tmp/trainer-home \
    PATH=/opt/venv/bin:${PATH} \
    PYTHONDONTWRITEBYTECODE=1 \
    PYTHONPATH=/opt/golusoris \
    PYTHONUNBUFFERED=1

COPY requirements.lock /tmp/requirements.lock
RUN --mount=from=uv,source=/uv,target=/usr/local/bin/uv \
    python -m venv --without-pip /opt/venv \
    && UV_HTTP_RETRIES=5 UV_HTTP_TIMEOUT=60 UV_PYTHON_DOWNLOADS=never \
       uv pip install --python /opt/venv/bin/python --no-cache \
       --require-hashes --link-mode copy --compile-bytecode -r /tmp/requirements.lock \
    && /usr/local/bin/python -m pip uninstall --yes pip setuptools wheel \
    && rm /tmp/requirements.lock \
    && groupadd --gid 65532 trainer \
    && useradd --no-log-init --uid 65532 --gid 65532 --home-dir /tmp/trainer-home trainer \
    && mkdir -p /opt/golusoris/trainers/common /opt/golusoris/trainers/litert /tmp/trainer-home \
    && chown -R 65532:65532 /tmp/trainer-home

COPY --from=common __init__.py contract.py /opt/golusoris/trainers/common/
COPY __init__.py trainer.py /opt/golusoris/trainers/litert/

USER 65532:65532
WORKDIR /work
ENTRYPOINT ["python", "-m", "trainers.litert.trainer"]
