# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

FROM mikefarah/yq:4.55.1@sha256:fa87b3ad7c976c0bed64906caf15d7038da29b47d70259a613aa7694de6dc71b AS yq
FROM amazon/aws-cli:2.44.10@sha256:6666d51cf623c206e4539b35bcedffa80114c2440a0322bf268921e7565b8ec9 AS aws
FROM postgres:19.0-trixie@sha256:a3b48114862b375a73475637947e96ac529f8833eb805f85e9b3c7257e5f03e8
COPY --from=yq /usr/bin/yq /usr/local/bin/yq
COPY --from=aws /usr/local/aws-cli /usr/local/aws-cli
RUN ln -s /usr/local/aws-cli/v2/current/bin/aws /usr/local/bin/aws \
    && groupadd --gid 65532 nonroot \
    && useradd --no-log-init --uid 65532 --gid 65532 -d /home/nonroot -m nonroot \
    && chown -R 65532:65532 /var/lib/postgresql /var/run/postgresql

USER 65532:65532
