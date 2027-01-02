#!/usr/bin/env python3

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Check that Renovate extracts every repository-owned nonstandard pin."""

from __future__ import annotations

import contextlib
import fnmatch
import io
import json
import os
import re
import sys
import tempfile
from collections import Counter
from collections.abc import Generator
from pathlib import Path

import composite_expand
import renovate_vulnerability
import repo_git

ROOT = Path(__file__).resolve().parents[2]
BINFMT_PATHS = (
    ".github/actions/publish-tiny-image/action.yml",
    ".github/workflows/rebuild-on-base.yml",
    ".github/workflows/tiny-litert-sidecar-image.yml",
    ".github/workflows/tiny-trainer-images.yml",
)
INPUTS = (
    ".devcontainer/devcontainer.json",
    ".gitea/workflows/ci.yml",
    ".gitea/workflows/publish-github.yml",
    ".gitea/workflows/security-scan.yml",
    ".github/workflows/ci-go.yml",
    *BINFMT_PATHS,
    ".github/testcontainers-images.txt",
    ".github/testcontainers-split-images.txt",
    "container/registry/credentials/ecr/internal/motodev/images.go",
    "container/registry/sign/kms/aws/internal/localstackdev/images.go",
    "container/registry/sign/kms/azure/internal/lowkeydev/images.go",
    "container/registry/sign/kms/vault/internal/vaultdev/images.go",
    "internal/testimages/images.go",
    "scripts/ci/tiny-trainer-locks.sh",
    "template/.devcontainer/devcontainer.json",
    "template/.devcontainer/docker-compose.yml",
    "tools/tool-versions.env",
)

PRIVATE_JOB_IMAGE = "harbor.infra.cauda.dev/library/gitea-actions-job"
PRIVATE_JOB_WORKFLOWS = (
    ".gitea/workflows/ci.yml",
    ".gitea/workflows/publish-github.yml",
    ".gitea/workflows/security-scan.yml",
)

EXPECTED = {
    *((path, "tonistiigi/binfmt", "docker") for path in BINFMT_PATHS),
    (".github/workflows/rebuild-on-base.yml", "docker/buildx", "github-releases"),
    (".github/workflows/rebuild-on-base.yml", "sigstore/cosign", "github-releases"),
    (".github/workflows/rebuild-on-base.yml", "anchore/syft", "github-releases"),
    (".github/workflows/ci-go.yml", "mvdan.cc/gofumpt", "go"),
    (".github/workflows/ci-go.yml", "github.com/golangci/golangci-lint/v2", "go"),
    (".github/workflows/ci-go.yml", "github.com/securego/gosec/v2", "go"),
    (".github/workflows/ci-go.yml", "golang.org/x/tools", "go"),
    (".github/workflows/ci-go.yml", "golang.org/x/vuln", "go"),
    (".github/workflows/ci-go.yml", "github.com/joelanford/go-apidiff", "go"),
    ("tools/tool-versions.env", "mvdan.cc/gofumpt", "go"),
    ("tools/tool-versions.env", "github.com/golangci/golangci-lint/v2", "go"),
    ("tools/tool-versions.env", "github.com/securego/gosec/v2", "go"),
    ("tools/tool-versions.env", "golang.org/x/tools", "go"),
    ("tools/tool-versions.env", "golang.org/x/vuln", "go"),
    ("tools/tool-versions.env", "github.com/joelanford/go-apidiff", "go"),
    ("tools/tool-versions.env", "github.com/evilmartians/lefthook/v2", "go"),
    ("tools/tool-versions.env", "github.com/vektra/mockery/v3", "go"),
    ("tools/tool-versions.env", "github.com/air-verse/air", "go"),
    ("tools/tool-versions.env", "github.com/sqlc-dev/sqlc", "go"),
    ("tools/tool-versions.env", "github.com/ogen-go/ogen", "go"),
    ("tools/tool-versions.env", "github.com/golang-migrate/migrate/v4", "go"),
    ("tools/tool-versions.env", "sigs.k8s.io/controller-tools", "go"),
    ("tools/tool-versions.env", "sigs.k8s.io/controller-runtime/tools/setup-envtest", "go"),
    ("tools/tool-versions.env", "github.com/avito-tech/go-mutesting", "go"),
    ("tools/tool-versions.env", "helm.sh/helm/v4", "go"),
    ("tools/tool-versions.env", "github.com/bufbuild/buf", "go"),
    ("tools/tool-versions.env", "koalaman/shellcheck", "github-releases"),
    ("tools/tool-versions.env", "mstorsjo/llvm-mingw", "github-release-attachments"),
    ("tools/tool-versions.env", "github.com/rhysd/actionlint", "go"),
    ("tools/tool-versions.env", "mvdan.cc/sh/v3", "go"),
    ("tools/tool-versions.env", "github.com/mikefarah/yq/v4", "go"),
    ("tools/tool-versions.env", "github.com/daveshanley/vacuum", "go"),
    ("tools/tool-versions.env", "docker/buildx", "github-releases"),
    ("tools/tool-versions.env", "goreleaser/goreleaser", "github-releases"),
    ("tools/tool-versions.env", "anchore/syft", "github-releases"),
    ("tools/tool-versions.env", "sigstore/cosign", "github-releases"),
    ("tools/tool-versions.env", "gitleaks/gitleaks", "github-releases"),
    ("tools/tool-versions.env", "ghcr.io/astral-sh/ruff", "docker"),
    ("tools/tool-versions.env", "silkeh/clang", "docker"),
    ("internal/testimages/images.go", "postgres", "docker"),
    ("internal/testimages/images.go", "postgis/postgis", "docker"),
    ("internal/testimages/images.go", "pgvector/pgvector", "docker"),
    ("internal/testimages/images.go", "timescale/timescaledb", "docker"),
    ("internal/testimages/images.go", "redis", "docker"),
    ("internal/testimages/images.go", "ghcr.io/dragonflydb/dragonfly", "docker"),
    ("internal/testimages/images.go", "nats", "docker"),
    ("internal/testimages/images.go", "clickhouse/clickhouse-server", "docker"),
    ("internal/testimages/images.go", "redpandadata/redpanda", "docker"),
    ("internal/testimages/images.go", "versity/versitygw", "docker"),
    ("internal/testimages/images.go", "testcontainers/ryuk", "docker"),
    ("internal/testimages/images.go", "clamav/clamav", "docker"),
    ("internal/testimages/images.go", "gcr.io/google.com/cloudsdktool/google-cloud-cli", "docker"),
    ("internal/testimages/images.go", "axllent/mailpit", "docker"),
    ("internal/testimages/images.go", "stripe/stripe-mock", "docker"),
    ("internal/testimages/images.go", "bugsink/bugsink", "docker"),
    ("internal/testimages/images.go", "fsouza/fake-gcs-server", "docker"),
    ("internal/testimages/images.go", "mcr.microsoft.com/azure-storage/azurite", "docker"),
    ("container/registry/credentials/ecr/internal/motodev/images.go", "motoserver/moto", "docker"),
    ("container/registry/credentials/ecr/internal/motodev/images.go", "testcontainers/ryuk", "docker"),
    ("container/registry/sign/kms/vault/internal/vaultdev/images.go", "hashicorp/vault", "docker"),
    ("container/registry/sign/kms/vault/internal/vaultdev/images.go", "openbao/openbao", "docker"),
    ("container/registry/sign/kms/vault/internal/vaultdev/images.go", "testcontainers/ryuk", "docker"),
    ("container/registry/sign/kms/aws/internal/localstackdev/images.go", "localstack/localstack", "docker"),
    ("container/registry/sign/kms/aws/internal/localstackdev/images.go", "testcontainers/ryuk", "docker"),
    ("container/registry/sign/kms/azure/internal/lowkeydev/images.go", "nagyesta/lowkey-vault", "docker"),
    ("container/registry/sign/kms/azure/internal/lowkeydev/images.go", "testcontainers/ryuk", "docker"),
    ("scripts/ci/tiny-trainer-locks.sh", "ghcr.io/astral-sh/uv", "docker"),
    ("scripts/ci/tiny-trainer-locks.sh", "pip-audit", "pypi"),
    (".github/testcontainers-images.txt", "postgres", "docker"),
    (".github/testcontainers-images.txt", "postgis/postgis", "docker"),
    (".github/testcontainers-images.txt", "pgvector/pgvector", "docker"),
    (".github/testcontainers-images.txt", "timescale/timescaledb", "docker"),
    (".github/testcontainers-images.txt", "redis", "docker"),
    (".github/testcontainers-images.txt", "ghcr.io/dragonflydb/dragonfly", "docker"),
    (".github/testcontainers-images.txt", "nats", "docker"),
    (".github/testcontainers-images.txt", "clickhouse/clickhouse-server", "docker"),
    (".github/testcontainers-images.txt", "redpandadata/redpanda", "docker"),
    (".github/testcontainers-images.txt", "versity/versitygw", "docker"),
    (".github/testcontainers-images.txt", "testcontainers/ryuk", "docker"),
    (".github/testcontainers-images.txt", "clamav/clamav", "docker"),
    (".github/testcontainers-images.txt", "gcr.io/google.com/cloudsdktool/google-cloud-cli", "docker"),
    (".github/testcontainers-images.txt", "axllent/mailpit", "docker"),
    (".github/testcontainers-images.txt", "stripe/stripe-mock", "docker"),
    (".github/testcontainers-images.txt", "bugsink/bugsink", "docker"),
    (".github/testcontainers-split-images.txt", "motoserver/moto", "docker"),
    (".github/testcontainers-split-images.txt", "localstack/localstack", "docker"),
    (".github/testcontainers-split-images.txt", "hashicorp/vault", "docker"),
    (".github/testcontainers-split-images.txt", "openbao/openbao", "docker"),
    (".github/testcontainers-split-images.txt", "testcontainers/ryuk", "docker"),
    (".github/testcontainers-split-images.txt", "fsouza/fake-gcs-server", "docker"),
    (".github/testcontainers-split-images.txt", "mcr.microsoft.com/azure-storage/azurite", "docker"),
    (".github/testcontainers-split-images.txt", "nagyesta/lowkey-vault", "docker"),
    ("tools/tool-versions.env", "fsfe/reuse", "docker"),
    ("tools/tool-versions.env", "ghcr.io/yannh/kubeconform", "docker"),
    (
        "tools/tool-versions.env",
        "https://github.com/yannh/kubernetes-json-schema.git",
        "git-refs",
    ),
    (
        "tools/tool-versions.env",
        "https://github.com/datreeio/CRDs-catalog.git",
        "git-refs",
    ),
    ("tools/tool-versions.env", "https://github.com/semgrep/semgrep-rules.git", "git-refs"),
    ("tools/tool-versions.env", "kubernetes/kubernetes", "github-releases"),
    ("tools/tool-versions.env", "kubernetes-sigs/kind", "github-releases"),
    ("tools/tool-versions.env", "cloudnative-pg/cloudnative-pg", "github-releases"),
    ("tools/tool-versions.env", "squidfunk/mkdocs-material", "docker"),
    ("tools/tool-versions.env", "hashicorp/terraform", "docker"),
    ("tools/tool-versions.env", "semgrep/semgrep", "docker"),
    ("tools/tool-versions.env", "aquasec/trivy", "docker"),
    (".devcontainer/devcontainer.json", "go", "golang-version"),
    ("template/.devcontainer/devcontainer.json", "docker/cli", "github-releases"),
    ("template/.devcontainer/devcontainer.json", "docker/buildx", "github-releases"),
    ("template/.devcontainer/devcontainer.json", "node", "node-version"),
    ("template/.devcontainer/devcontainer.json", "npm", "npm"),
    ("template/.devcontainer/devcontainer.json", "pnpm", "npm"),
    ("template/.devcontainer/devcontainer.json", "nvm-sh/nvm", "github-releases"),
    ("template/.devcontainer/devcontainer.json", "github.com/air-verse/air", "go"),
    (
        "template/.devcontainer/devcontainer.json",
        "github.com/golangci/golangci-lint/v2",
        "go",
    ),
    ("template/.devcontainer/devcontainer.json", "golang.org/x/vuln", "go"),
    ("template/.devcontainer/devcontainer.json", "github.com/sqlc-dev/sqlc", "go"),
    (
        "template/.devcontainer/docker-compose.yml",
        "mcr.microsoft.com/devcontainers/go",
        "docker",
    ),
}

# Identities pinned more than once per file: TimescaleDB ships TSL and Apache-only (-oss) tags.
EXPECTED_MULTIPLICITY = {
    ("internal/testimages/images.go", "timescale/timescaledb", "docker"): 2,
    (".github/testcontainers-images.txt", "timescale/timescaledb", "docker"): 2,
    (".github/testcontainers-split-images.txt", "testcontainers/ryuk", "docker"): 6,
    ("tools/tool-versions.env", "kubernetes/kubernetes", "github-releases"): 2,
}

EXPECTED_DIGESTS = {
    "mstorsjo/llvm-mingw",
    "tonistiigi/binfmt",
    "fsfe/reuse",
    "ghcr.io/yannh/kubeconform",
    "https://github.com/yannh/kubernetes-json-schema.git",
    "https://github.com/datreeio/CRDs-catalog.git",
    "https://github.com/semgrep/semgrep-rules.git",
    "squidfunk/mkdocs-material",
    "hashicorp/terraform",
    "semgrep/semgrep",
    "aquasec/trivy",
    "ghcr.io/astral-sh/ruff",
    "ghcr.io/astral-sh/uv",
    "silkeh/clang",
    "postgres",
    "postgis/postgis",
    "pgvector/pgvector",
    "timescale/timescaledb",
    "redis",
    "ghcr.io/dragonflydb/dragonfly",
    "nats",
    "clickhouse/clickhouse-server",
    "redpandadata/redpanda",
    "versity/versitygw",
    "testcontainers/ryuk",
    "clamav/clamav",
    "gcr.io/google.com/cloudsdktool/google-cloud-cli",
    "axllent/mailpit",
    "stripe/stripe-mock",
    "bugsink/bugsink",
    "motoserver/moto",
    "fsouza/fake-gcs-server",
    "mcr.microsoft.com/azure-storage/azurite",
    "hashicorp/vault",
    "openbao/openbao",
    "localstack/localstack",
    "nagyesta/lowkey-vault",
    "mcr.microsoft.com/devcontainers/go",
}


def compile_js_regex(pattern: str) -> re.Pattern[str]:
    """Compile the RE2 subset used by the checked managers with Python."""
    return re.compile(re.sub(r"\(\?<([A-Za-z][A-Za-z0-9_]*)>", r"(?P<\1>", pattern))


def matches_file(pattern: str, path: str) -> bool:
    if len(pattern) < 2 or pattern[0] != "/" or pattern[-1] != "/":
        raise ValueError(f"managerFilePatterns entry is not a slash regex: {pattern!r}")
    return compile_js_regex(pattern[1:-1]).search(path) is not None


def extract(config: dict[str, object], contents: dict[str, str]) -> list[dict[str, str]]:
    found: list[dict[str, str]] = []
    managers = config.get("customManagers")
    if not isinstance(managers, list):
        raise ValueError("customManagers must be a list")
    for manager in managers:
        if not isinstance(manager, dict) or manager.get("customType") != "regex":
            continue
        file_patterns = manager.get("managerFilePatterns")
        match_strings = manager.get("matchStrings")
        if not isinstance(file_patterns, list) or not isinstance(match_strings, list):
            raise ValueError("regex manager lacks file or match patterns")
        for path, content in contents.items():
            if not any(matches_file(str(pattern), path) for pattern in file_patterns):
                continue
            for match_string in match_strings:
                for match in compile_js_regex(str(match_string)).finditer(content):
                    captures = {key: value for key, value in match.groupdict().items() if value}
                    dep_name = captures.get("depName") or manager.get("depNameTemplate")
                    datasource = captures.get("datasource") or manager.get("datasourceTemplate")
                    current_value = captures.get("currentValue") or manager.get("currentValueTemplate")
                    if not all(isinstance(value, str) and value for value in (dep_name, datasource, current_value)):
                        raise ValueError(f"incomplete extraction in {path}: {manager.get('description')}")
                    found.append(
                        {
                            "path": path,
                            "dep_name": str(dep_name),
                            "datasource": str(datasource),
                            "current_value": str(current_value),
                            "current_digest": captures.get("currentDigest", ""),
                            "versioning": str(captures.get("versioning") or manager.get("versioningTemplate") or ""),
                        }
                    )
    return found


def identities(found: list[dict[str, str]]) -> set[tuple[str, str, str]]:
    return {(item["path"], item["dep_name"], item["datasource"]) for item in found}


# Split-module emulators use the shard pre-pull manifest instead of the primary cache.
CACHE_EXEMPT_IMAGES = frozenset(
    {"fsouza/fake-gcs-server", "mcr.microsoft.com/azure-storage/azurite"}
)


def test_image_authorities_match(found: list[dict[str, str]]) -> bool:
    """Require duplicated CI cache pins to match the Go authority exactly."""
    paths = ("internal/testimages/images.go", ".github/testcontainers-images.txt")
    image_pins = {
        path: {
            (item["dep_name"], item["current_value"], item["current_digest"])
            for item in found
            if item["path"] == path
        }
        for path in paths
    }
    go_images = image_pins[paths[0]]
    cache_images = image_pins[paths[1]]
    go_only = {name for name, _, _ in go_images - cache_images}
    if go_only != CACHE_EXEMPT_IMAGES or cache_images - go_images:
        drift = sorted(map(str, cache_images - go_images)) + sorted(go_only ^ CACHE_EXEMPT_IMAGES)
        print(f"test-image authorities differ beyond the declared cache exemptions: {drift[0]}", file=sys.stderr)
        return False
    return True


SPLIT_IMAGES_PATH = ".github/testcontainers-split-images.txt"
SPLIT_IMAGE_AUTHORITIES = {
    "container/registry": (
        "container/registry/credentials/ecr/internal/motodev/images.go", None,
    ),
    "container/registry/sign/kms/aws": (
        "container/registry/sign/kms/aws/internal/localstackdev/images.go", None,
    ),
    "container/registry/sign/kms/azure": (
        "container/registry/sign/kms/azure/internal/lowkeydev/images.go", None,
    ),
    "container/registry/sign/kms/vault": (
        "container/registry/sign/kms/vault/internal/vaultdev/images.go", None,
    ),
    "storage/gcs": (
        "internal/testimages/images.go", {"fsouza/fake-gcs-server", "testcontainers/ryuk"},
    ),
    "storage/azblob": (
        "internal/testimages/images.go", {"mcr.microsoft.com/azure-storage/azurite", "testcontainers/ryuk"},
    ),
}


def split_image_authorities_valid(found: list[dict[str, str]], content: str) -> bool:
    """Require exact module, name, tag and digest parity with Go authorities."""
    expected = Counter(
        (module, item["dep_name"], item["current_value"], item["current_digest"])
        for module, (path, names) in SPLIT_IMAGE_AUTHORITIES.items()
        for item in found
        if item["path"] == path and (names is None or item["dep_name"] in names)
    )
    actual: Counter[tuple[str, ...]] = Counter()
    for line in content.splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        match = re.fullmatch(
            r"([a-z0-9_./-]+) ([a-z0-9][a-z0-9._/-]*):([^@\s]+)@(sha256:[a-f0-9]{64})",
            line,
        )
        if match is None:
            return False
        actual[match.groups()] += 1
    return actual == expected


def test_split_image_authorities(found: list[dict[str, str]], content: str) -> bool:
    """Report split-module pre-pull drift before tests reach Docker."""
    if split_image_authorities_valid(found, content):
        return True
    print("split test-image manifest differs from Go authorities (module/name/tag/digest)", file=sys.stderr)
    return False


TRAINER_DOCKERFILES = (
    "ai/tiny/trainers/gemma/Dockerfile",
    "ai/tiny/trainers/litert/Dockerfile",
)
SIDECAR_FILES = ["ai/tiny/serve/tflite/sidecar/Dockerfile"]
TINY_DOCKERFILES = (*TRAINER_DOCKERFILES, *SIDECAR_FILES)


COPIER_REQUIREMENTS = "internal/scaffold/copier/requirements.in"
PIP_REQUIREMENT_TARGETS = (
    "ai/tiny/trainers/gemma/requirements.in",
    "ai/tiny/trainers/litert/requirements.in",
    COPIER_REQUIREMENTS,
)
PIP_REQUIREMENT_DECOYS = (
    "ai/tiny/serve/tflite/sidecar/requirements.in",
    "internal/scaffold/copier/requirements.lock",
    "internal/scaffold/copier/requirementsXin",
    f"x/{COPIER_REQUIREMENTS}",
    f"{COPIER_REQUIREMENTS}.bak",
    "internal/scaffold/other/requirements.in",
    "requirements.in",
)


def worktree_relative_paths(root: Path = ROOT) -> tuple[str, ...]:
    """Return every non-ignored repository path relative to root."""
    local_vars = repo_git.local_env_names()
    env = {key: value for key, value in os.environ.items() if key not in local_vars}
    raw = repo_git.run_git(
        ["ls-files", "-z", "--cached", "--others", "--exclude-standard"],
        root,
        env=env,
    )
    return tuple(sorted({token for token in raw.split("\0") if token}))


def pip_requirements_patterns_valid(
    config: dict[str, object], candidates: tuple[str, ...]
) -> bool:
    """Require pip_requirements patterns to match the exact pinned files and no other."""
    manager = config.get("pip_requirements")
    if not isinstance(manager, dict):
        return False
    patterns = manager.get("managerFilePatterns")
    if not isinstance(patterns, list) or not all(isinstance(p, str) for p in patterns):
        return False
    matched = tuple(
        path
        for path in sorted({*candidates, *PIP_REQUIREMENT_TARGETS, *PIP_REQUIREMENT_DECOYS})
        if any(matches_file(pat, path) for pat in patterns)
    )
    return matched == tuple(sorted(PIP_REQUIREMENT_TARGETS))


def pip_requirements_negative_controls(
    config: dict[str, object], candidates: tuple[str, ...]
) -> bool:
    """Refuse removed, unanchored, unescaped, or widened pip_requirements patterns."""
    trainer_pattern = "/^ai/tiny/trainers/(?:gemma|litert)/requirements\\.in$/"
    mutants = (
        ("copier missing", [trainer_pattern]),
        (
            "unescaped dot",
            [trainer_pattern, "/^internal/scaffold/copier/requirements.in$/"],
        ),
        (
            "unanchored",
            [trainer_pattern, "/internal/scaffold/copier/requirements\\.in/"],
        ),
        (
            "widened directory",
            [trainer_pattern, "/^internal/scaffold/[^/]+/requirements\\.in$/"],
        ),
        ("all requirements.in", ["/requirements\\.in$/"]),
    )
    for label, patterns in mutants:
        mutated = {**config, "pip_requirements": {"managerFilePatterns": patterns}}
        if pip_requirements_patterns_valid(mutated, candidates):
            print(
                f"pip_requirements negative control ({label}) was accepted",
                file=sys.stderr,
            )
            return False
    return True


def test_direct_python_pins(config: dict[str, object]) -> bool:
    """Require exact == pins and exclusive pip_requirements pattern matching."""
    candidates = worktree_relative_paths(ROOT)
    if not pip_requirements_patterns_valid(config, candidates):
        print("Renovate pip_requirements matched unexpected file paths", file=sys.stderr)
        return False
    if not pip_requirements_negative_controls(config, candidates):
        return False
    for relative in PIP_REQUIREMENT_TARGETS:
        content = (ROOT / relative).read_text(encoding="utf-8")
        pins = [line for line in content.splitlines() if line and not line.startswith("#")]
        if not pins or any("==" not in line for line in pins):
            print(f"direct Python requirement is not exactly pinned: {relative}", file=sys.stderr)
            return False
    return True


def test_trainer_manager_coverage(config: dict[str, object]) -> bool:
    """Require Renovate ownership for trainer and sidecar images and exact direct Python pins."""
    expected = {
        "dockerfile": TINY_DOCKERFILES,
        "pip_requirements": PIP_REQUIREMENT_TARGETS,
    }
    for manager_name, paths in expected.items():
        manager = config.get(manager_name)
        if not isinstance(manager, dict):
            print(f"Renovate lacks {manager_name} trainer manager", file=sys.stderr)
            return False
        patterns = manager.get("managerFilePatterns")
        if not isinstance(patterns, list):
            print(f"Renovate {manager_name} lacks file patterns", file=sys.stderr)
            return False
        for path in paths:
            if not any(matches_file(str(pattern), path) for pattern in patterns):
                print(f"Renovate {manager_name} does not own {path}", file=sys.stderr)
                return False
    return test_direct_python_pins(config) and test_trainer_frontend_pins(TRAINER_DOCKERFILES)


def test_trainer_frontend_pins(paths: tuple[str, ...]) -> bool:
    """Require one digest-pinned Dockerfile frontend across trainers."""
    frontends: set[tuple[str, str]] = set()
    for relative in paths:
        first_line = (ROOT / relative).read_text(encoding="utf-8").splitlines()[0]
        match = re.fullmatch(
            r"# syntax=docker/dockerfile:([^@]+)@(sha256:[a-f0-9]{64})", first_line
        )
        if match is None:
            print(f"trainer Dockerfile frontend is not digest-pinned: {relative}", file=sys.stderr)
            return False
        frontends.add((match.group(1), match.group(2)))
    if len(frontends) != 1:
        print("trainer Dockerfile frontend pins differ", file=sys.stderr)
        return False
    return True


TINY_LOCKED_INSTALL = re.escape(
    "RUN --mount=from=uv,source=/uv,target=/usr/local/bin/uv "
    "python -m venv --without-pip /opt/venv && "
    "UV_HTTP_RETRIES=5 UV_HTTP_TIMEOUT=60 UV_PYTHON_DOWNLOADS=never "
    "uv pip install --python /opt/venv/bin/python --no-cache "
    "--require-hashes --link-mode copy --compile-bytecode -r /tmp/requirements.lock"
)
TINY_SETUP_COMMAND = (
    r"(?:/usr/local/bin/python -m pip uninstall --yes pip setuptools wheel"
    r"|(?:rm|groupadd|useradd|mkdir|chown) [\w./: -]+)"
)
# Each entry is one instruction in file order with the least and most times it may occur.
TINY_DOCKERFILE_SHAPES = (
    (r'ARG PYTHON_IMAGE="python:[\w.-]+@sha256:[a-f0-9]{64}"', 1, 1),
    (r"FROM ghcr\.io/astral-sh/uv:\d+\.\d+\.\d+@sha256:[a-f0-9]{64} AS uv", 1, 1),
    (r"FROM \$\{PYTHON_IMAGE\}", 1, 1),
    (r'ARG VCS_REF="unknown"', 1, 1),
    (r"LABEL .+", 1, 1),
    (r"ENV(?: (?:HOME|PATH|PYTHONDONTWRITEBYTECODE|PYTHONPATH|PYTHONUNBUFFERED)=\S+)+", 1, 1),
    (r"COPY requirements\.lock /tmp/requirements\.lock", 1, 1),
    (rf"{TINY_LOCKED_INSTALL}(?: && {TINY_SETUP_COMMAND})+", 1, 1),
    (r"COPY (?:--from=common )?(?:\w+\.py )+/opt/golusoris/[\w/]+/", 1, 9),
    (r"USER 65532:65532", 1, 1),
    (r"WORKDIR [\w/]+", 1, 1),
    (r"EXPOSE \d+", 0, 1),
    (r'ENTRYPOINT \["python", "-m", "[\w.]+"\]', 1, 1),
)


def tiny_dockerfile_problem(content: str) -> str:
    """Return the first instruction outside the ordered allow-list, or an empty string."""
    if re.search(r"(?im)^\s*#\s*escape\s*=", content):
        return "# escape directive"
    source = "\n".join(line for line in content.splitlines() if not line.lstrip().startswith("#"))
    lines = [" ".join(line.split()) for line in source.replace("\\\n", " ").splitlines()]
    lines = [line for line in lines if line]
    for shape, least, most in TINY_DOCKERFILE_SHAPES:
        taken = 0
        while taken < most and lines and re.fullmatch(shape, lines[0]):
            lines.pop(0)
            taken += 1
        if taken < least:
            return lines[0] if lines else f"end of file, expected {shape}"
    return lines[0] if lines else ""


TINY_VALUE_REPLACEMENTS = {
    "FROM ${PYTHON_IMAGE}": "FROM alpine:latest",
    'ARG VCS_REF="unknown"': "ARG UV_INDEX_URL=https://example.org/simple",
    "USER ": "USER 0",
    "WORKDIR ": "WORKDIR /work-dir",
    "EXPOSE ": "EXPOSE 8501/tcp",
}


def tiny_instruction_mutations(content: str) -> dict[str, str]:
    """Vary each complete instruction independently of the allow-list under test."""
    instructions = list(re.finditer(r"(?m)^[A-Z]+ (?:.*\\\n)*.*$", content))
    python_copies = [m for m in instructions if m[0].startswith("COPY ") and ".py " in m[0]]
    cases = {}
    for found in instructions:
        before, after = content[: found.start()], content[found.end() :]
        instruction = found[0]
        keyword = instruction.split()[0]
        location = f"{keyword} at {found.start()}"
        cases[f"install in place of {location}"] = before + "RUN pip install extra" + after
        for prefix, replacement in TINY_VALUE_REPLACEMENTS.items():
            if instruction.startswith(prefix):
                cases[replacement] = before + replacement + after
        if found not in python_copies:
            cases[f"repeat {location}"] = before + instruction + "\n" + instruction + after
        elif found is python_copies[0]:
            extra = (instruction + "\n") * (10 - len(python_copies))
            cases["ten Python copies"] = before + extra + instruction + after
        if keyword != "EXPOSE" and (found not in python_copies or len(python_copies) == 1):
            cases[f"remove {location}"] = before + after
    return cases


def tiny_dockerfile_mutations(content: str) -> dict[str, str]:
    """Return broken variants of a valid tiny image Dockerfile, keyed by what is wrong."""
    lock = "COPY requirements.lock /tmp/requirements.lock"
    return tiny_instruction_mutations(content) | {
        "plain pip": content.replace("uv pip install", "python -m pip install"),
        "extra pip": content + "\nRUN pip install extra\n",
        "exec pip": content + '\nRUN ["python", "-m", "pip", "install", "extra"]\n',
        "pip option": content + "\nRUN python -m pip --no-cache-dir install extra\n",
        "uv sync": content + "\nRUN uv pip sync --python /opt/venv/bin/python /tmp/x\n",
        "uv tool": content + "\nRUN uv tool install extra\n",
        "lowercase run": content + "\nrun pip install extra\n",
        "heredoc": content + "\nRUN <<EOF\npip install extra\nEOF\n",
        "comment in run": content + "\nRUN true \\\n# note\n && pip install extra\n",
        "same run": content.replace("&& rm /tmp", "&& pip install extra && rm /tmp"),
        "same run, other joiner": content.replace("&& rm /tmp", "&& rm /tmp/x; pip install extra && rm /tmp"),
        "kept uv": content + "\nCOPY --from=uv /uv /usr/local/bin/uv\n",
        "uv setting": content.replace("ENV HOME=", "ENV UV_NO_VERIFY_HASHES=1 HOME="),
        "third stage": content + "\nFROM ${PYTHON_IMAGE}\n",
        "no digest": re.sub(r"@sha256:[a-f0-9]{64} AS uv", " AS uv", content),
        "no mount": content.replace("--mount=from=uv", "--mount=from=other"),
        "seed pip": content.replace("--without-pip", ""),
        "wrong interpreter": content.replace("--python /opt/venv/bin/python", "--python python"),
        "cache": content.replace("--no-cache", ""),
        "no hashes": content.replace("--require-hashes", ""),
        "link mode": content.replace("--link-mode copy", "--link-mode symlink"),
        "no bytecode": content.replace("--compile-bytecode", ""),
        "wrong lock": content.replace("-r /tmp/requirements.lock", "-r /tmp/other.lock"),
        "no retries": content.replace("UV_HTTP_RETRIES=5", ""),
        "no timeout": content.replace("UV_HTTP_TIMEOUT=60", ""),
        "Python download": content.replace("UV_PYTHON_DOWNLOADS=never", ""),
        "other lock": content.replace("COPY requirements.lock", "COPY extra.lock"),
        "unlocked input": content.replace("COPY requirements.lock", "COPY requirements.in"),
        "second lock": content.replace(lock, lock + "\nCOPY extra.lock /tmp/requirements.lock"),
        "no lock": content.replace(lock + "\n", ""),
        "copied packages": content.replace("\nUSER ", "\nCOPY vendor/ /opt/venv/lib/\nUSER "),
        "copied common packages": content.replace("\nUSER ", "\nCOPY --from=common v/ /opt/venv/lib/\nUSER "),
        "path escape": content.replace("\nUSER ", "\nCOPY a.py /opt/golusoris/../venv/\nUSER "),
        "install at start": re.sub(r"ENTRYPOINT .*", 'ENTRYPOINT ["sh", "-c", "pip install extra"]', content),
        "command": content + '\nCMD ["pip", "install", "extra"]\n',
        "shell": content.replace("\nCOPY requirements", '\nSHELL ["/tmp/sh", "-c"]\nCOPY requirements'),
        "base without digest": re.sub(r"(ARG PYTHON_IMAGE=.*)@sha256:[a-f0-9]{64}", r"\1", content),
        "other base": content.replace('PYTHON_IMAGE="python:', 'PYTHON_IMAGE="example.org/python:'),
        "quoted uv setting": content.replace("ENV HOME=", 'ENV "UV_INDEX_URL"=https://example.org HOME='),
        "escape directive": "# escape=`\n" + content,
    }


def test_tiny_uv_installs(config: dict[str, object]) -> bool:
    """Check all three real images and reject regressions even beside a valid install."""
    trainer_only = {**config, "dockerfile": {"managerFilePatterns": ["/^ai/tiny/trainers/"]}}
    with contextlib.redirect_stderr(io.StringIO()):
        accepted = test_trainer_manager_coverage(trainer_only)
    if accepted:
        print("Renovate accepted missing sidecar coverage", file=sys.stderr)
        return False
    missing = set(TINY_VALUE_REPLACEMENTS.values())
    for relative in TINY_DOCKERFILES:
        content = (ROOT / relative).read_text(encoding="utf-8")
        if problem := tiny_dockerfile_problem(content):
            print(f"{relative}: not in the allowed Dockerfile form: {problem}", file=sys.stderr)
            return False
        mutations = tiny_dockerfile_mutations(content)
        missing.difference_update(mutations)
        for name, mutated in mutations.items():
            if mutated == content:
                print(f"{relative}: uv negative control {name} left content unchanged", file=sys.stderr)
                return False
            if not tiny_dockerfile_problem(mutated):
                print(f"{relative}: accepted uv negative control {name}", file=sys.stderr)
                return False
    if missing:
        print(f"No tiny Dockerfile exercised uv negative controls {sorted(missing)}", file=sys.stderr)
        return False
    return True


def template_compose_authority_valid(content: str) -> bool:
    """Accept only the one dependency the template compose file declares."""
    dependencies = re.findall(r"# renovate: datasource=\S+ depName=(\S+)", content)
    return dependencies == ["mcr.microsoft.com/devcontainers/go"]


def private_job_image_authority_valid(
    config: dict[str, object], contents: dict[str, str]
) -> bool:
    """Require one external owner and one identical private job-image pin."""
    pattern = re.compile(
        rf"image: ({re.escape(PRIVATE_JOB_IMAGE)}:[^@\s]+@sha256:[a-f0-9]{{64}})"
    )
    references = [pattern.findall(contents[path]) for path in PRIVATE_JOB_WORKFLOWS]
    if any(len(items) != 1 for items in references):
        return False
    if len({items[0] for items in references}) != 1:
        return False
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    matches = [
        rule
        for rule in rules
        if isinstance(rule, dict)
        and rule.get("matchManagers") == ["github-actions"]
        and rule.get("matchDatasources") == ["docker"]
        and rule.get("matchPackageNames") == [PRIVATE_JOB_IMAGE]
        and rule.get("enabled") is False
        and "lusoris/k8s" in str(rule.get("description", ""))
        and "job-image" in str(rule.get("description", ""))
    ]
    return len(matches) == 1


def test_private_job_image_authority(
    config: dict[str, object], contents: dict[str, str]
) -> bool:
    """Report missing or drifting private image ownership."""
    if private_job_image_authority_valid(config, contents):
        return True
    print("private Gitea job-image authority or workflow pins differ", file=sys.stderr)
    return False


def localstack_hold_valid(config: dict[str, object]) -> bool:
    """Require the rule that keeps LocalStack below the token-gated 2026 line."""
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    holds = [
        rule
        for rule in rules
        if isinstance(rule, dict)
        and rule.get("matchDatasources") == ["docker"]
        and rule.get("matchPackageNames") == ["localstack/localstack"]
        and rule.get("allowedVersions") == "<2026"
    ]
    return len(holds) == 1


def test_localstack_hold(config: dict[str, object]) -> bool:
    """Report a missing LocalStack hold and prove the check refuses its removal."""
    if not localstack_hold_valid(config):
        print("renovate.json must hold localstack/localstack below 2026 (auth token)", file=sys.stderr)
        return False
    mutated = json.loads(json.dumps(config))
    mutated["packageRules"] = [
        rule
        for rule in mutated["packageRules"]
        if rule.get("matchPackageNames") != ["localstack/localstack"]
    ]
    if localstack_hold_valid(mutated):
        print("LocalStack hold negative control was accepted", file=sys.stderr)
        return False
    return True


ENGINE_PIN_RULE = {
    "matchDepNames": ["praetor-workflow-engine-pin"],
    "addLabels": ["hold"],
    "automerge": False,
}


def engine_pin_hold_valid(config: dict[str, object]) -> bool:
    """Require one rule that keeps an engine pin bump waiting for its adoption, with no later automerge."""
    rules = config.get("packageRules")
    if not isinstance(rules, list) or not all(isinstance(rule, dict) for rule in rules):
        return False
    own = [
        index
        for index, rule in enumerate(rules)
        if {key: value for key, value in rule.items() if key != "description"} == ENGINE_PIN_RULE
    ]
    return len(own) == 1 and not any(rule.get("automerge") for rule in rules[own[0] :])


def test_engine_pin_hold(config: dict[str, object]) -> bool:
    """Report an engine pin that can land alone and prove the check refuses each way to allow it."""
    if not engine_pin_hold_valid(config):
        print("renovate.json must hold praetor-workflow-engine-pin for the adoption pull request", file=sys.stderr)
        return False
    rules = config["packageRules"]
    others = [rule for rule in rules if rule.get("matchDepNames") != ENGINE_PIN_RULE["matchDepNames"]]
    weakened = {
        "rule removed": others,
        "automerge on": [*others, {**ENGINE_PIN_RULE, "automerge": True}],
        "label missing": [*others, {**ENGINE_PIN_RULE, "addLabels": []}],
        "narrowed": [*others, {**ENGINE_PIN_RULE, "matchUpdateTypes": ["major"]}],
        "later automerge": [*rules, {"matchUpdateTypes": ["digest"], "automerge": True}],
        "duplicate": [*rules, ENGINE_PIN_RULE],
    }
    accepted = [
        label for label, mutated in weakened.items() if engine_pin_hold_valid({**config, "packageRules": mutated})
    ]
    if accepted:
        print(f"engine pin hold negative control was accepted: {accepted}", file=sys.stderr)
    return not accepted


K8S_HOLD_MODULES = [
    "k8s.io/api",
    "k8s.io/apiextensions-apiserver",
    "k8s.io/apimachinery",
    "k8s.io/client-go",
    "k8s.io/dynamic-resource-allocation",
]


def k8s_hold_valid(config: dict[str, object], gomod: str) -> bool:
    """Require the k8s.io limit that belongs to the controller-runtime line in the root go.mod."""
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    holds = [
        rule
        for rule in rules
        if isinstance(rule, dict)
        and {key: value for key, value in rule.items() if key != "description"}
        == {"matchDatasources": ["go"], "matchPackageNames": K8S_HOLD_MODULES, "allowedVersions": "<0.38"}
    ]
    return len(holds) == 1 and "\tsigs.k8s.io/controller-runtime v0.25." in gomod


def test_k8s_hold(config: dict[str, object], gomod: str) -> bool:
    """Report a k8s.io limit that is missing or outlived its controller-runtime line."""
    if not k8s_hold_valid(config, gomod):
        print(
            "renovate.json must hold k8s.io below v0.38 while go.mod requires controller-runtime v0.25; "
            "raise both together",
            file=sys.stderr,
        )
        return False
    others = [rule for rule in config["packageRules"] if rule.get("matchPackageNames") != K8S_HOLD_MODULES]
    hold = next(rule for rule in config["packageRules"] if rule.get("matchPackageNames") == K8S_HOLD_MODULES)
    # A further key can switch the hold off or limit it to some updates.
    weakened = [[], [{**hold, "enabled": False}], [{**hold, "matchUpdateTypes": ["major"]}]]
    newer = gomod.replace("sigs.k8s.io/controller-runtime v0.25.", "sigs.k8s.io/controller-runtime v0.26.")
    accepted = [rules for rules in weakened if k8s_hold_valid({**config, "packageRules": others + rules}, gomod)]
    if accepted or k8s_hold_valid(config, newer):
        print("k8s.io hold negative control was accepted", file=sys.stderr)
        return False
    return True


def own_module_names_covered(names: object) -> bool:
    """Ensure matchPackageNames covers the root module and submodules without matching external packages."""
    if not isinstance(names, list) or not all(isinstance(n, str) for n in names):
        return False
    targets = (
        "github.com/golusoris/golusoris",
        "github.com/golusoris/golusoris/core",
        "github.com/golusoris/golusoris/container/registry/sign",
    )
    for target in targets:
        if not any(target == pat or fnmatch.fnmatch(target, pat) for pat in names):
            return False
    externals = (
        "golang.org/x/mod",
        "github.com/google/uuid",
        "github.com/golusoris/otherrepo",
    )
    for ext in externals:
        if any(ext == pat or fnmatch.fnmatch(ext, pat) for pat in names):
            return False
    return True


def own_module_rule_valid(config: dict[str, object]) -> bool:
    """Require exactly one packageRule disabling gomod updates for own modules as the last entry."""
    rules = config.get("packageRules")
    if not isinstance(rules, list) or not rules:
        return False
    matching = [
        rule
        for rule in rules
        if isinstance(rule, dict)
        and rule.get("matchManagers") == ["gomod"]
        and rule.get("enabled") is False
        and own_module_names_covered(rule.get("matchPackageNames"))
    ]
    # In-repo modules are replaced by local paths; rule must be the last packageRules entry.
    return len(matching) == 1 and rules[-1] is matching[0]


def parse_go_mod_own_requires(content: str) -> set[str]:
    """Extract required in-repo module paths from go.mod text."""
    requires: set[str] = set()
    in_block = False
    for raw in content.splitlines():
        line = raw.split("//")[0].strip()
        if line == "require (":
            in_block = True
        elif in_block and line == ")":
            in_block = False
        elif (
            in_block or line.startswith("require ")
        ) and "github.com/golusoris/golusoris" in line:
            tokens = line.removeprefix("require ").strip().split()
            if tokens and (
                tokens[0] == "github.com/golusoris/golusoris"
                or tokens[0].startswith("github.com/golusoris/golusoris/")
            ):
                requires.add(tokens[0])
    return requires


def parse_go_mod_own_replaces(content: str) -> dict[str, str]:
    """Extract in-repo module replace targets from go.mod text."""
    replaces: dict[str, str] = {}
    for raw in content.splitlines():
        line = raw.split("//")[0].strip()
        if "=>" not in line or "github.com/golusoris/golusoris" not in line:
            continue
        left, right = line.removeprefix("replace ").strip().split("=>", 1)
        tokens = left.strip().split()
        if tokens and (
            tokens[0] == "github.com/golusoris/golusoris"
            or tokens[0].startswith("github.com/golusoris/golusoris/")
        ):
            replaces[tokens[0]] = right.strip()
    return replaces


def go_mod_own_requires_replaced(content: str) -> bool:
    """Verify that all golusoris module requirements in go.mod text have local replacements."""
    requires = parse_go_mod_own_requires(content)
    replaces = parse_go_mod_own_replaces(content)
    # Rule must not freeze a real pinned dependency: every in-repo require needs a local dir replace.
    for req in requires:
        target = replaces.get(req)
        if not target or not target.startswith(("./", "../")):
            return False
    return True


def own_module_replaced_valid(root: Path = ROOT) -> bool:
    """Require every repository go.mod requiring in-repo modules to replace them locally."""
    # git skips ignored paths, so linked worktrees under .claude/worktrees/ stay out.
    for path in repo_git.worktree_files(root, "go.mod"):
        if "vendor" in path.parts or "testdata" in path.parts:
            continue
        try:
            text = path.read_text(encoding="utf-8")
        except OSError as error:
            print(f"{path} is unreadable: {error}", file=sys.stderr)
            return False
        # In-repo module pins have no build effect only when replaced by a local path.
        if not go_mod_own_requires_replaced(text):
            print(
                f"{path} requires in-repo module without a local replace",
                file=sys.stderr,
            )
            return False
    return True


def own_module_negative_controls(config: dict[str, object]) -> bool:
    """Verify that negative controls for own-module package rules are refused."""
    # Negative control (a): rule removed -> refused.
    mutated_removed = json.loads(json.dumps(config))
    mutated_removed["packageRules"].pop()
    if own_module_rule_valid(mutated_removed):
        print("own module rule negative control (removed) was accepted", file=sys.stderr)
        return False
    # Negative control (b): rule with enabled true -> refused.
    mutated_enabled = json.loads(json.dumps(config))
    mutated_enabled["packageRules"][-1]["enabled"] = True
    if own_module_rule_valid(mutated_enabled):
        print("own module rule negative control (enabled: true) was accepted", file=sys.stderr)
        return False
    # Negative control (c): rule moved before the automerge rule -> refused.
    mutated_moved = json.loads(json.dumps(config))
    rules = mutated_moved["packageRules"]
    automerge_idx = next(
        (i for i, r in enumerate(rules) if isinstance(r, dict) and r.get("automerge") is True),
        None,
    )
    if automerge_idx is None:
        print("automerge rule not found for negative control", file=sys.stderr)
        return False
    rule = rules.pop()
    rules.insert(automerge_idx, rule)
    if own_module_rule_valid(mutated_moved):
        print("own module rule negative control (moved before automerge) was accepted", file=sys.stderr)
        return False
    # Negative control (d): synthetic go.mod text requiring a golusoris module without replace -> refused.
    synthetic_unreplaced = (
        "module example.com/synthetic\n\n"
        "go 1.27\n\n"
        "require github.com/golusoris/golusoris/core v0.12.1\n"
    )
    if go_mod_own_requires_replaced(synthetic_unreplaced):
        print("synthetic go.mod without replace negative control was accepted", file=sys.stderr)
        return False
    return True


@contextlib.contextmanager
def fixture_repo(prefix: str) -> Generator[Path, None, None]:
    """Yield a scratch git repository with a root go.mod, isolated from the caller's git."""
    with tempfile.TemporaryDirectory(prefix=prefix) as tmp_dir, repo_git.scratch_environ():
        tmp = Path(tmp_dir)
        repo_git.run_git(["init", "-q"], tmp)
        (tmp / "go.mod").write_text("module example.com/fixture\n\ngo 1.22\n", encoding="utf-8")
        yield tmp


def test_own_module_worktree_ignored() -> bool:
    """Prove a git-ignored go.mod is skipped and the same file at a tracked path is refused."""
    unreplaced = (
        "module example.com/unreplaced\n\ngo 1.22\n\n"
        "require github.com/golusoris/golusoris/core v0.12.1\n"
    )
    with fixture_repo("golusoris-renovate-worktree-") as tmp:
        (tmp / ".gitignore").write_text("/ignored/\n", encoding="utf-8")
        (tmp / "ignored").mkdir()
        (tmp / "ignored" / "go.mod").write_text(unreplaced, encoding="utf-8")
        if not own_module_replaced_valid(tmp):
            print("own-module replace check read a git-ignored go.mod", file=sys.stderr)
            return False
        (tmp / "tracked").mkdir()
        (tmp / "tracked" / "go.mod").write_text(unreplaced, encoding="utf-8")
        repo_git.run_git(["add", "."], tmp)
        # The refusal message is expected here; keep it out of the gate output.
        with contextlib.redirect_stderr(io.StringIO()):
            accepted = own_module_replaced_valid(tmp)
    if accepted:
        print("own-module replace check accepted an unreplaced tracked go.mod", file=sys.stderr)
        return False
    return True


def test_own_module_dangling_symlink() -> bool:
    """Prove a not-ignored dangling go.mod symlink is refused, not skipped."""
    with fixture_repo("golusoris-renovate-symlink-") as tmp:
        (tmp / "linked").mkdir()
        try:
            (tmp / "linked" / "go.mod").symlink_to(tmp / "missing" / "go.mod")
        except OSError as error:
            print(f"SKIP: dangling go.mod symlink test needs symlink support: {error}", file=sys.stderr)
            return True
        # The refusal message is expected here; keep it out of the gate output.
        with contextlib.redirect_stderr(io.StringIO()):
            accepted = own_module_replaced_valid(tmp)
    if accepted:
        print("own-module replace check skipped a dangling go.mod symlink", file=sys.stderr)
        return False
    return True


def test_own_module_rule(config: dict[str, object]) -> bool:
    """Report an invalid own-module package rule and prove negative controls are refused."""
    if not own_module_rule_valid(config):
        print(
            "renovate.json must end with a gomod disable rule for own modules",
            file=sys.stderr,
        )
        return False
    if not own_module_replaced_valid(ROOT):
        return False
    return own_module_negative_controls(config)


def python_cap_valid(config: dict[str, object], files: list[str], cap: str) -> bool:
    """Require exactly one docker Python cap rule for files at cap."""
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    caps = [
        rule
        for rule in rules
        if isinstance(rule, dict)
        and rule.get("matchDatasources") == ["docker"]
        and rule.get("matchFileNames") == files
        and rule.get("matchPackageNames") == ["python"]
        and rule.get("allowedVersions") == cap
    ]
    return len(caps) == 1


TRAINER_FILES = ["ai/tiny/trainers/gemma/**", "ai/tiny/trainers/litert/**"]


def trainer_python_cap_valid(config: dict[str, object]) -> bool:
    """Require the Python cap for both TensorFlow trainer base images."""
    return python_cap_valid(config, TRAINER_FILES, "<3.14")


def sidecar_python_cap_valid(config: dict[str, object]) -> bool:
    """Require the Python cap for the ai-edge-litert sidecar base image."""
    return python_cap_valid(config, SIDECAR_FILES, "<3.15")


def without_python_rules(config: dict[str, object]) -> dict[str, object]:
    """Return a copy of config with every Python package rule removed."""
    mutated = json.loads(json.dumps(config))
    mutated["packageRules"] = [
        rule for rule in mutated["packageRules"] if rule.get("matchPackageNames") != ["python"]
    ]
    return mutated


def test_trainer_python_cap(config: dict[str, object]) -> bool:
    """Report a missing trainer Python cap and prove its removal is refused."""
    if not trainer_python_cap_valid(config):
        print("renovate.json must hold both trainer Python bases below 3.14", file=sys.stderr)
        return False
    if trainer_python_cap_valid(without_python_rules(config)):
        print("trainer Python cap negative control was accepted", file=sys.stderr)
        return False
    return True


def test_sidecar_python_cap(config: dict[str, object]) -> bool:
    """Report a missing sidecar Python cap and prove its removal is refused."""
    if not sidecar_python_cap_valid(config):
        print("renovate.json must hold the TFLite sidecar Python base below 3.15", file=sys.stderr)
        return False
    if sidecar_python_cap_valid(without_python_rules(config)):
        print("sidecar Python cap negative control was accepted", file=sys.stderr)
        return False
    return True


def chromedp_group_valid(config: dict[str, object]) -> bool:
    """Require chromedp and cdproto in one reviewed update group."""
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    groups = [
        rule
        for rule in rules
        if isinstance(rule, dict)
        and rule.get("matchDatasources") == ["go"]
        and rule.get("matchPackageNames") == [
            "github.com/chromedp/chromedp",
            "github.com/chromedp/cdproto",
        ]
        and rule.get("groupName") == "chromedp"
        and rule.get("automerge") is False
    ]
    return len(groups) == 1


def test_chromedp_group(config: dict[str, object]) -> bool:
    """Report a missing chromedp group and prove its removal is refused."""
    if not chromedp_group_valid(config):
        print("renovate.json must group chromedp and cdproto with automerge off", file=sys.stderr)
        return False
    mutated = json.loads(json.dumps(config))
    mutated["packageRules"] = [
        rule for rule in mutated["packageRules"] if rule.get("groupName") != "chromedp"
    ]
    if chromedp_group_valid(mutated):
        print("chromedp group negative control was accepted", file=sys.stderr)
        return False
    return True


def goenvoy_group_valid(config: dict[str, object]) -> bool:
    """Require one active goenvoy package rule with the canonical goenvoy pattern."""
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    matching = 0
    for rule in rules:
        if not isinstance(rule, dict) or rule.get("enabled") is False:
            continue
        if rule.get("matchDatasources") != ["go"] or rule.get("groupName") != "goenvoy modules":
            continue
        if rule.get("matchPackageNames") != ["github.com/plurano/goenvoy/**"]:
            return False
        matching += 1
    return matching == 1


def test_goenvoy_group(config: dict[str, object]) -> bool:
    """Report a missing goenvoy group; refuse removed, widened, renamed, external-added and single-star rules."""
    if not goenvoy_group_valid(config):
        print(
            'renovate.json must group goenvoy module updates in one "goenvoy modules" branch',
            file=sys.stderr,
        )
        return False
    patches: tuple[tuple[str, dict[str, object] | None], ...] = (
        ("removed", None),
        ("widened", {"matchPackageNames": ["github.com/golusoris/**"]}),
        ("renamed", {"groupName": "goenvoy"}),
        (
            "external added",
            {"matchPackageNames": ["github.com/plurano/goenvoy/**", "github.com/google/uuid"]},
        ),
        ("single star", {"matchPackageNames": ["github.com/plurano/goenvoy/*"]}),
    )
    for name, patch in patches:
        mutated = json.loads(json.dumps(config))
        if patch is None:
            mutated["packageRules"] = [
                rule
                for rule in mutated["packageRules"]
                if rule.get("groupName") != "goenvoy modules"
            ]
        else:
            for rule in mutated["packageRules"]:
                if rule.get("groupName") == "goenvoy modules":
                    rule.update(patch)
        if goenvoy_group_valid(mutated):
            print(f"goenvoy group negative control ({name}) was accepted", file=sys.stderr)
            return False
    return True


GO_MODULES_GROUP = "go modules (non-major)"
MAX_PACKAGE_RULES = 256
GO_MODULES_RULE_SPEC: dict[str, object] = {
    "groupName": GO_MODULES_GROUP,
    "matchManagers": ["gomod"],
    "matchDepTypes": ["require", "indirect"],
    "matchUpdateTypes": ["minor", "patch", "digest"],
}
GO_MODULES_ALLOWED_KEYS = frozenset({*GO_MODULES_RULE_SPEC, "description", "enabled"})


def _package_rules_list(config: dict[str, object]) -> list[dict[str, object]] | None:
    """Return validated packageRules entries when bounded and well-typed, else None."""
    rules = config.get("packageRules")
    if not isinstance(rules, list) or len(rules) > MAX_PACKAGE_RULES:
        return None
    for rule in rules[:MAX_PACKAGE_RULES]:
        if not isinstance(rule, dict) or not isinstance(rule.get("enabled", True), bool):
            return None
    return rules


def _is_go_modules_group_rule(rule: dict[str, object]) -> bool:
    """Return True when rule is enabled and matches the Go modules group allow-list."""
    if rule.get("enabled", True) is not True:
        return False
    if len(rule) > len(GO_MODULES_ALLOWED_KEYS) or not set(rule).issubset(GO_MODULES_ALLOWED_KEYS):
        return False
    return all(rule.get(key) == value for key, value in GO_MODULES_RULE_SPEC.items())


def go_modules_group_valid(config: dict[str, object]) -> bool:
    """Require one enabled non-major Go modules group rule before every other groupName rule."""
    rules = _package_rules_list(config)
    if rules is None:
        return False
    group_rules = [rule for rule in rules[:MAX_PACKAGE_RULES] if "groupName" in rule]
    if not group_rules or not _is_go_modules_group_rule(group_rules[0]):
        return False
    return not any(
        rule.get("enabled", True) is True and rule.get("groupName") == GO_MODULES_GROUP
        for rule in group_rules[1:MAX_PACKAGE_RULES]
    )


def _patch_go_modules_rule(
    config: dict[str, object], patch: dict[str, object]
) -> dict[str, object]:
    """Return a copy of config with patch applied to the Go modules group rule."""
    mutated = json.loads(json.dumps(config))
    for rule in mutated["packageRules"][:MAX_PACKAGE_RULES]:
        if isinstance(rule, dict) and rule.get("groupName") == GO_MODULES_GROUP:
            rule.update(patch)
    return mutated


def _move_go_modules_rule_after(
    config: dict[str, object], after_group: str
) -> dict[str, object] | None:
    """Return a copy of config with the Go modules group rule moved after after_group."""
    mutated = json.loads(json.dumps(config))
    rules = mutated["packageRules"]
    source_idx = next(
        (
            idx
            for idx, rule in enumerate(rules[:MAX_PACKAGE_RULES])
            if isinstance(rule, dict) and rule.get("groupName") == GO_MODULES_GROUP
        ),
        None,
    )
    if source_idx is None:
        return None
    moved = rules.pop(source_idx)
    after_idx = next(
        (
            idx
            for idx, rule in enumerate(rules[:MAX_PACKAGE_RULES])
            if isinstance(rule, dict) and rule.get("groupName") == after_group
        ),
        None,
    )
    if after_idx is None:
        return None
    rules.insert(after_idx + 1, moved)
    return mutated


def _duplicate_go_modules_rule(config: dict[str, object]) -> dict[str, object] | None:
    """Return a copy of config with a second copy of the Go modules group rule appended."""
    mutated = json.loads(json.dumps(config))
    rules = mutated["packageRules"]
    source = next(
        (
            rule
            for rule in rules[:MAX_PACKAGE_RULES]
            if isinstance(rule, dict) and rule.get("groupName") == GO_MODULES_GROUP
        ),
        None,
    )
    if source is None:
        return None
    rules.append(dict(source))
    return mutated


def _non_group_rule_first(config: dict[str, object]) -> dict[str, object] | None:
    """Return a copy of config with its first rule without groupName moved to the front."""
    mutated = json.loads(json.dumps(config))
    rules = mutated["packageRules"]
    index = next(
        (
            idx
            for idx, rule in enumerate(rules[:MAX_PACKAGE_RULES])
            if isinstance(rule, dict) and "groupName" not in rule
        ),
        None,
    )
    if index is None:
        return None
    rules.insert(0, rules.pop(index))
    return mutated


def _go_modules_mutants(
    config: dict[str, object],
) -> tuple[tuple[str, dict[str, object] | None], ...]:
    """Return named weakening mutations of config that the Go modules check must refuse."""
    removed = json.loads(json.dumps(config))
    removed["packageRules"] = [
        rule
        for rule in removed["packageRules"][:MAX_PACKAGE_RULES]
        if not isinstance(rule, dict) or rule.get("groupName") != GO_MODULES_GROUP
    ]
    return (
        ("removed", removed),
        (
            "major added",
            _patch_go_modules_rule(
                config, {"matchUpdateTypes": ["minor", "patch", "digest", "major"]}
            ),
        ),
        (
            "golang added",
            _patch_go_modules_rule(config, {"matchDepTypes": ["require", "indirect", "golang"]}),
        ),
        ("moved after goenvoy", _move_go_modules_rule_after(config, "goenvoy modules")),
        ("moved after chromedp", _move_go_modules_rule_after(config, "chromedp")),
        ("renamed", _patch_go_modules_rule(config, {"groupName": "go modules"})),
        ("disabled", _patch_go_modules_rule(config, {"enabled": False})),
        ("duplicated", _duplicate_go_modules_rule(config)),
        (
            "narrowed to package",
            _patch_go_modules_rule(config, {"matchPackageNames": ["github.com/google/uuid"]}),
        ),
    )


def test_go_modules_group(config: dict[str, object]) -> bool:
    """Require the leading non-major Go modules group rule and refuse weakening mutations."""
    if not go_modules_group_valid(config):
        print(
            'renovate.json must group non-major gomod updates in "go modules (non-major)" '
            "before every other groupName rule",
            file=sys.stderr,
        )
        return False
    variant = _non_group_rule_first(config)
    if variant is None or not go_modules_group_valid(variant):
        print(
            "go modules group positive control (non-group rule first) was refused",
            file=sys.stderr,
        )
        return False
    for base, label in ((config, ""), (variant, ", non-group rule first")):
        for name, mutated in _go_modules_mutants(base):
            if mutated is None:
                print(
                    f"go modules group negative control ({name}{label}) could not be built",
                    file=sys.stderr,
                )
                return False
            if go_modules_group_valid(mutated):
                print(
                    f"go modules group negative control ({name}{label}) was accepted",
                    file=sys.stderr,
                )
                return False
    return True


def test_pin_inventory(found: list[dict[str, str]]) -> bool:
    """Require the exact declared nonstandard dependency inventory."""
    actual = identities(found)
    counts = Counter((item["path"], item["dep_name"], item["datasource"]) for item in found)
    expected_counts = {identity: EXPECTED_MULTIPLICITY.get(identity, 1) for identity in EXPECTED}
    if actual != EXPECTED or counts != expected_counts:
        expected_total = sum(expected_counts.values())
        print(f"missing Renovate pins: {sorted(EXPECTED - actual)}", file=sys.stderr)
        print(f"unexpected Renovate pins: {sorted(actual - EXPECTED)}", file=sys.stderr)
        print(f"extracted {len(found)} pins; expected {expected_total}", file=sys.stderr)
        return False
    return True


def test_binfmt_manager(config: dict, contents: dict[str, str]) -> bool:
    """Keep tag and digest together under the same manager in every build."""
    managers = [m for m in config["customManagers"] if m.get("depNameTemplate") == "tonistiigi/binfmt"]
    if len(managers) != 1:
        return False
    sources = {path: contents[path] for path in BINFMT_PATHS}
    manager = {"customManagers": managers}
    pins = extract(manager, sources)
    if Counter(pin["path"] for pin in pins if pin["current_digest"]) != Counter(BINFMT_PATHS):
        print("binfmt manager must capture one digest per build", file=sys.stderr)
        return False
    action = BINFMT_PATHS[0]
    broken = {action: sources[action].replace("@sha256:", "@missing:")}
    return not extract(manager, broken)


def test_digest_inventory(found: list[dict[str, str]]) -> bool:
    """Require every digest-coupled dependency and no undeclared additions."""
    digest_names = {item["dep_name"] for item in found if item["current_digest"]}
    if digest_names != EXPECTED_DIGESTS:
        print(f"digest-coupled pins differ: {sorted(digest_names)}", file=sys.stderr)
        return False
    return True


def has_final_automerge_veto(config: dict[str, object], package: str) -> bool:
    """Require a package-specific veto after the automerge enabling rules."""
    rules = config["packageRules"]
    last_enabled = max((index for index, rule in enumerate(rules) if rule.get("automerge") is True), default=-1)
    return any(
        index > last_enabled
        and rule.get("matchPackageNames") == [package]
        and rule.get("automerge") is False
        for index, rule in enumerate(rules)
    )


def test_semgrep_rule_review(config: dict[str, object]) -> bool:
    """Require review for a new Semgrep rules commit and reject an overriding rule."""
    package = "https://github.com/semgrep/semgrep-rules.git"
    if not has_final_automerge_veto(config, package):
        print("semgrep-rules requires a final automerge veto", file=sys.stderr)
        return False
    override = {"packageRules": [*config["packageRules"], {"automerge": True}]}
    if has_final_automerge_veto(override, package):
        print("semgrep-rules negative control accepted a later automerge rule", file=sys.stderr)
        return False
    return True


def llvm_mingw_pair_valid(
    config: dict[str, object], found: list[dict[str, str]], contents: dict[str, str],
) -> bool:
    """Require one archive pair and an automerge veto after every enabling rule."""
    content = contents["tools/tool-versions.env"]
    versions = re.findall(r"(?m)^LLVM_MINGW_VERSION=([0-9]{8})$", content)
    digests = re.findall(r"(?m)^LLVM_MINGW_UCRT_AARCH64_SHA256=([a-f0-9]{64})$", content)
    if len(versions) != 1 or len(digests) != 1:
        return False
    pins = [item for item in found if item["dep_name"] == "mstorsjo/llvm-mingw"]
    expected = {
        "path": "tools/tool-versions.env", "dep_name": "mstorsjo/llvm-mingw",
        "datasource": "github-release-attachments", "versioning": "loose",
        "current_value": versions[0], "current_digest": digests[0],
    }
    return pins == [expected] and has_final_automerge_veto(config, "mstorsjo/llvm-mingw")


def test_llvm_mingw_pair(
    config: dict[str, object], found: list[dict[str, str]], contents: dict[str, str],
) -> bool:
    """Prove uncoupled digests, duplicate tracking and missing or early vetoes fail."""
    if not llvm_mingw_pair_valid(config, found, contents):
        print("llvm-mingw requires one release-attachment pair and a final automerge veto", file=sys.stderr)
        return False
    missing_digest = json.loads(json.dumps(config))
    for manager in missing_digest["customManagers"]:
        if manager.get("depNameTemplate") == "mstorsjo/llvm-mingw":
            manager["matchStrings"] = [
                pattern.replace("(?<currentDigest>", "(?:") for pattern in manager["matchStrings"]
            ]
    missing_veto = json.loads(json.dumps(config))
    missing_veto["packageRules"] = [
        rule for rule in missing_veto["packageRules"]
        if rule.get("matchPackageNames") != ["mstorsjo/llvm-mingw"]
    ]
    early_veto = json.loads(json.dumps(config))
    early_veto["packageRules"].append({"automerge": True})
    duplicate = dict(contents)
    duplicate["tools/tool-versions.env"] = duplicate["tools/tool-versions.env"].replace(
        "LLVM_MINGW_VERSION=",
        "# renovate: datasource=github-releases depName=mstorsjo/llvm-mingw versioning=loose\nLLVM_MINGW_VERSION=",
        1,
    )
    mutations = [
        ("missing digest capture", missing_digest, contents),
        ("missing automerge veto", missing_veto, contents),
        ("later automerge rule", early_veto, contents),
        ("generic double tracking", config, duplicate),
    ]
    for name, mutated_config, mutated_contents in mutations:
        if llvm_mingw_pair_valid(mutated_config, extract(mutated_config, mutated_contents), mutated_contents):
            print(f"llvm-mingw negative control accepted {name}", file=sys.stderr)
            return False
    for field in ("datasource", "versioning", "current_value", "current_digest"):
        mutated_found = [dict(item) for item in found]
        for item in mutated_found:
            if item["dep_name"] == "mstorsjo/llvm-mingw":
                item[field] = "wrong"
        if llvm_mingw_pair_valid(config, mutated_found, contents):
            print(f"llvm-mingw negative control accepted drifting {field}", file=sys.stderr)
            return False
    return True


def test_negative_controls(config: dict[str, object], contents: dict[str, str]) -> bool:
    """Prove stale template and missing tool metadata are rejected."""
    template_path = "template/.devcontainer/docker-compose.yml"
    if not template_compose_authority_valid(contents[template_path]):
        print("template compose Renovate authority differs from its one declared image", file=sys.stderr)
        return False

    extra_template_dependency = (
        contents[template_path]
        + "\n# renovate: datasource=docker depName=ghcr.io/astral-sh/uv\n"
    )
    if template_compose_authority_valid(extra_template_dependency):
        print("template compose negative control accepted a stale uv dependency", file=sys.stderr)
        return False

    mutated = dict(contents)
    mutated["tools/tool-versions.env"] = mutated["tools/tool-versions.env"].replace(
        "# renovate: datasource=go depName=mvdan.cc/gofumpt versioning=semver",
        "# missing Renovate metadata",
        1,
    )
    if identities(extract(config, mutated)) == EXPECTED:
        print("negative control did not detect missing tool metadata", file=sys.stderr)
        return False

    mutated_config = json.loads(json.dumps(config))
    for rule in mutated_config["packageRules"]:
        if rule.get("matchPackageNames") == [PRIVATE_JOB_IMAGE]:
            rule["enabled"] = True
    if private_job_image_authority_valid(mutated_config, contents):
        print("negative control accepted Renovate ownership of the private image", file=sys.stderr)
        return False

    drifted = dict(contents)
    drifted[PRIVATE_JOB_WORKFLOWS[0]] = drifted[PRIVATE_JOB_WORKFLOWS[0]].replace(
        "sha256:ca08d1bee54628ae8713133ae4bf2fe7f06a20a6db6ffd1d184f6ac63660297b",
        "sha256:" + "0" * 64,
        1,
    )
    if private_job_image_authority_valid(config, drifted):
        print("negative control accepted a drifting private job-image digest", file=sys.stderr)
        return False
    split_drift = dict(contents)
    split_drift[SPLIT_IMAGES_PATH] = re.sub(
        r"@sha256:[a-f0-9]{64}", "@sha256:" + "0" * 64, contents[SPLIT_IMAGES_PATH], count=1,
    )
    if split_image_authorities_valid(extract(config, split_drift), split_drift[SPLIT_IMAGES_PATH]):
        print("negative control accepted a drifting split test-image digest", file=sys.stderr)
        return False
    return True


def core_direct_requires(gomod: str) -> list[str]:
    """Return the module paths core/go.mod requires directly, in file order."""
    names: list[str] = []
    in_block = False
    for raw in gomod.splitlines():
        line = raw.strip()
        if line.startswith("require ("):
            in_block = True
            continue
        if in_block and line == ")":
            in_block = False
            continue
        if line.startswith("require ") and not line.endswith("("):
            line = line.removeprefix("require ").strip()
        elif not in_block:
            continue
        if line and not line.startswith("//") and "// indirect" not in line:
            names.append(line.split()[0])
    return names


def core_indirect_rule_valid(config: dict[str, object], core_gomod: str) -> bool:
    """Require the rule that bumps core's direct deps where other modules list them indirect."""
    rules = [
        rule
        for rule in config.get("packageRules", [])
        if rule.get("matchDepTypes") == ["indirect"] and "core/" in rule.get("description", "")
    ]
    if len(rules) != 1 or rules[0].get("enabled") is not True:
        return False
    if "gomodTidyAll" not in config.get("postUpdateOptions", []):
        return False
    return sorted(rules[0].get("matchPackageNames", [])) == sorted(core_direct_requires(core_gomod))


def test_core_indirect_rule(config: dict[str, object], core_gomod: str) -> bool:
    """Report drift between the core-indirect rule and core/go.mod, with negative controls."""
    if not core_indirect_rule_valid(config, core_gomod):
        print("renovate core-indirect rule differs from core/go.mod direct requirements "
              "or gomodTidyAll is missing", file=sys.stderr)
        return False
    added_dependency = core_gomod.replace("require (\n", "require (\n\texample.com/new v1.0.0\n", 1)
    if core_indirect_rule_valid(config, added_dependency):
        print("negative control accepted a core dependency the rule does not name", file=sys.stderr)
        return False
    without_tidy = json.loads(json.dumps(config))
    without_tidy["postUpdateOptions"] = []
    if core_indirect_rule_valid(without_tidy, core_gomod):
        print("negative control accepted the rule without gomodTidyAll", file=sys.stderr)
        return False
    gomod_tidy_only = json.loads(json.dumps(config))
    gomod_tidy_only["postUpdateOptions"] = ["gomodTidy"]
    if core_indirect_rule_valid(gomod_tidy_only, core_gomod):
        print("negative control accepted the rule with gomodTidy only", file=sys.stderr)
        return False
    return True


PRESET = "github>plurano/horistes"
# The preset holds minimumReleaseAge "3 days" and switches github-runner proposals off.
MINIMUM_RELEASE_AGE = "3 days"
ENGINE_RULE_DESCRIPTION = "praetor-managed engine: updates arrive in one coordinated adoption pull request"
ENGINE_PACKAGE_NAMES = [
    "github.com/cordanaLLM/praetor",
    "github.com/cordanaLLM/praetor/**",
    "github.com/cordanaLLM/praetor/cmd/standardsctl",
    "cordanaLLM/praetor",
    "cordanaLLM/praetor/**",
    "tekmora/praetor",
    "tekmora/praetor/**",
]


def extends_preset(config: dict[str, object]) -> bool:
    """Require the family preset in extends."""
    extends = config.get("extends")
    return isinstance(extends, list) and PRESET in extends


def disabled_engine_age(rule: dict[str, object]) -> bool:
    """Allow the linter-required age only on the disabled adoption rule."""
    return (
        rule.get("enabled") is False
        and rule.get("description") == ENGINE_RULE_DESCRIPTION
        and rule.get("matchPackageNames") == ENGINE_PACKAGE_NAMES
        and rule.get("minimumReleaseAge") == "7 days"
    )


def minimum_age_valid(config: dict[str, object]) -> bool:
    """Require the preset's three-day release age and refuse any setting that weakens it."""
    if not extends_preset(config):
        return False
    if config.get("minimumReleaseAge", MINIMUM_RELEASE_AGE) != MINIMUM_RELEASE_AGE:
        return False
    if config.get("internalChecksFilter", "strict") != "strict":
        return False
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    return all(
        disabled_engine_age(rule)
        for rule in rules
        if isinstance(rule, dict) and "minimumReleaseAge" in rule
    )


def without_preset(config: dict[str, object]) -> dict[str, object]:
    """Copy the configuration with the family preset dropped from extends."""
    mutated = json.loads(json.dumps(config))
    mutated["extends"] = [entry for entry in mutated["extends"] if entry != PRESET]
    return mutated


def minimum_age_mutants(config: dict[str, object]) -> dict[str, dict[str, object]]:
    """Build the configurations the age check must refuse."""
    shortened = json.loads(json.dumps(config))
    shortened["minimumReleaseAge"] = "1 day"
    unfiltered = json.loads(json.dumps(config))
    unfiltered["internalChecksFilter"] = "none"
    overridden = json.loads(json.dumps(config))
    overridden["packageRules"].append({"matchManagers": ["gomod"], "minimumReleaseAge": "0 days"})
    without_packages = {"description": ENGINE_RULE_DESCRIPTION, "minimumReleaseAge": "7 days"}
    engine = {**without_packages, "matchPackageNames": ENGINE_PACKAGE_NAMES}
    disabled = {**engine, "enabled": False}
    variants = {
        "engine rule enabled": {**engine, "enabled": True},
        "engine rule missing enabled": engine,
        "engine rule with numeric enabled": {**engine, "enabled": 0},
        "engine age changed": {**disabled, "minimumReleaseAge": "0 days"},
        "other disabled rule": {**disabled, "description": ENGINE_RULE_DESCRIPTION + " extra"},
        "engine rule with wrong package": {
            **disabled,
            "matchPackageNames": ["github.com/google/uuid", *ENGINE_PACKAGE_NAMES[1:]],
        },
        "engine rule missing matchPackageNames": {**without_packages, "enabled": False},
        "engine rule with extra package": {
            **disabled,
            "matchPackageNames": [*ENGINE_PACKAGE_NAMES, "github.com/google/uuid"],
        },
    }
    mutants = {
        "preset removed": without_preset(config),
        "age shortened": shortened,
        "pending versions not filtered": unfiltered,
        "package rule overrides the age": overridden,
    }
    for label, rule in variants.items():
        mutants[label] = {**config, "packageRules": [*config["packageRules"], rule]}
    return mutants


def test_minimum_age(config: dict[str, object]) -> bool:
    """Report a missing age rule and prove the check refuses each way to weaken it."""
    if not minimum_age_valid(config):
        print(
            f"renovate.json must extend {PRESET} (3-day release age), keep the strict filter "
            "and allow a package age only on the disabled 7-day engine rule, whose packages "
            "must equal ENGINE_PACKAGE_NAMES in this file",
            file=sys.stderr,
        )
        return False
    accepted = [
        label for label, mutated in minimum_age_mutants(config).items() if minimum_age_valid(mutated)
    ]
    for label in accepted:
        print(f"minimum release age negative control was accepted: {label}", file=sys.stderr)
    return not accepted


def runner_rules_off(config: dict[str, object]) -> bool:
    """Require the preset that switches runner proposals off and refuse any local runner rule."""
    if not extends_preset(config):
        return False
    rules = config.get("packageRules")
    if not isinstance(rules, list):
        return False
    return not any(
        isinstance(rule, dict) and "github-runner" in rule.get("matchDepTypes", []) for rule in rules
    )


def test_runner_hold(config: dict[str, object]) -> bool:
    """Keep the hosted runner label out of proposals (golusoris#815) and prove the check refuses."""
    if not runner_rules_off(config):
        print(
            f"renovate.json must extend {PRESET}, which switches runner proposals off, "
            "and carry no rule of its own for github-runner",
            file=sys.stderr,
        )
        return False
    reenabled = json.loads(json.dumps(config))
    reenabled["packageRules"].append(
        {"matchManagers": ["github-actions"], "matchDepTypes": ["github-runner"], "enabled": True}
    )
    for label, mutated in {"preset removed": without_preset(config), "runner re-enabled": reenabled}.items():
        if runner_rules_off(mutated):
            print(f"runner hold negative control was accepted: {label}", file=sys.stderr)
            return False
    return True


# Each Renovate push starts about nine workflows on the shared organisation runner pool, so
# pushes, not open PRs, set the queue depth; commitHourlyLimit is the knob that paces them.
RATE_LIMIT_CAPS = {
    "prConcurrentLimit": 5,
    "branchConcurrentLimit": 5,
    "prHourlyLimit": 2,
    "commitHourlyLimit": 4,
}
LIMIT_PRESETS: dict[str, dict[str, int]] = {
    ":disableRateLimiting": {
        "commitHourlyLimit": 0,
        "prConcurrentLimit": 0,
        "prHourlyLimit": 0,
    },
    ":prConcurrentLimit10": {"prConcurrentLimit": 10},
    ":prConcurrentLimit20": {"prConcurrentLimit": 20},
    ":prConcurrentLimitNone": {"prConcurrentLimit": 0},
    ":prHourlyLimit1": {"prHourlyLimit": 1},
    ":prHourlyLimit2": {"prHourlyLimit": 2},
    ":prHourlyLimit4": {"prHourlyLimit": 4},
    ":prHourlyLimitNone": {"prHourlyLimit": 0},
}
LIFTING_PRESETS = frozenset(
    preset
    for preset, limits in LIMIT_PRESETS.items()
    if any(value == 0 or value > RATE_LIMIT_CAPS[key] for key, value in limits.items())
)


MAX_CONFIG_NODES = 65536


def preset_key(name: str) -> str:
    """Normalize default-prefixed presets to Renovate's colon shorthand."""
    return ":" + name.removeprefix("default:") if name.startswith("default:") else name


def extends_entries(value: object) -> list[str]:
    """Return preset strings from either scalar or list extends values."""
    if isinstance(value, str):
        return [value]
    if isinstance(value, list):
        return [entry for entry in value if isinstance(entry, str)]
    return []


def limit_overrides(config: dict[str, object]) -> list[str]:
    """Return every limit key or limit preset below the top level to preserve repository pacing."""
    found: list[str] = []
    pending: list[object] = list(config.values())
    for _ in range(MAX_CONFIG_NODES):
        if not pending:
            return found
        node = pending.pop()
        if isinstance(node, dict):
            found.extend(key for key in RATE_LIMIT_CAPS if key in node)
            # Package rules can override repository pacing through presets as well as explicit limits.
            nested = extends_entries(node.get("extends"))
            found.extend(p for p in nested if preset_key(p) in LIMIT_PRESETS)
            pending.extend(node.values())
        elif isinstance(node, list):
            pending.extend(node)
    return [f"more than {MAX_CONFIG_NODES} config nodes"]


def rate_limits_valid(config: dict[str, object]) -> bool:
    """Require explicit, bounded, non-zero run pacing that no rule or preset lifts."""
    for key, cap in RATE_LIMIT_CAPS.items():
        value = config.get(key)
        if isinstance(value, bool) or not isinstance(value, int) or not 0 < value <= cap:
            return False
    extends = config.get("extends")
    if not isinstance(extends, list) or LIFTING_PRESETS.intersection(
        {preset_key(p) for p in extends if isinstance(p, str)}
    ):
        return False
    return not limit_overrides(config)


def rate_limit_mutants(config: dict[str, object]) -> dict[str, dict[str, object]]:
    """Build the configurations the pacing check must refuse."""
    mutants: dict[str, dict[str, object]] = {}
    for key in RATE_LIMIT_CAPS:
        dropped = json.loads(json.dumps(config))
        del dropped[key]
        mutants[f"{key} dropped"] = dropped
    unlimited = json.loads(json.dumps(config))
    unlimited["commitHourlyLimit"] = 0
    raised = json.loads(json.dumps(config))
    raised["prHourlyLimit"] = 10
    preset = json.loads(json.dumps(config))
    preset["extends"].append(":disableRateLimiting")
    rule = json.loads(json.dumps(config))
    rule["packageRules"].append({"matchManagers": ["gomod"], "prHourlyLimit": 0})
    manager = json.loads(json.dumps(config))
    manager["gomod"]["branchConcurrentLimit"] = 0
    rule_preset = json.loads(json.dumps(config))
    rule_preset["packageRules"].append({"matchManagers": ["gomod"], "extends": [":disableRateLimiting"]})
    rule_hourly_preset = json.loads(json.dumps(config))
    rule_hourly_preset["packageRules"].append(
        {"matchManagers": ["gomod"], "extends": [":prHourlyLimit4"]}
    )
    concurrent_preset = json.loads(json.dumps(config))
    concurrent_preset["extends"].append(":prConcurrentLimit20")
    scalar_rule_preset = json.loads(json.dumps(config))
    scalar_rule_preset["packageRules"].append(
        {"matchManagers": ["gomod"], "extends": ":prHourlyLimit4"}
    )
    default_rule_preset = json.loads(json.dumps(config))
    default_rule_preset["packageRules"].append(
        {"matchManagers": ["gomod"], "extends": ["default:prHourlyLimit4"]}
    )
    default_concurrent_preset = json.loads(json.dumps(config))
    default_concurrent_preset["extends"].append("default:prConcurrentLimit20")
    mutants.update(
        {
            "commit limit zero means unlimited": unlimited,
            "hourly limit raised": raised,
            "unlimiting preset": preset,
            "package rule lifts a limit": rule,
            "manager block lifts a limit": manager,
            "package rule extends an unlimiting preset": rule_preset,
            "package rule extends a preset above the hourly cap": rule_hourly_preset,
            "preset above the concurrent cap": concurrent_preset,
            "package rule extends a scalar preset above the hourly cap": scalar_rule_preset,
            "package rule extends a default-prefixed preset": default_rule_preset,
            "default-prefixed preset above the concurrent cap": default_concurrent_preset,
        }
    )
    return mutants


def rate_limit_accepted(config: dict[str, object]) -> dict[str, dict[str, object]]:
    """Build the configurations the pacing check must accept."""
    default_hourly_preset = json.loads(json.dumps(config))
    default_hourly_preset["extends"].append("default:prHourlyLimit2")
    unrelated_rule_preset = json.loads(json.dumps(config))
    unrelated_rule_preset["packageRules"].append(
        {"matchManagers": ["gomod"], "extends": "default:semanticCommits"}
    )
    return {
        "default-prefixed preset at the hourly cap": default_hourly_preset,
        "package rule extends an unrelated preset": unrelated_rule_preset,
    }


def test_rate_limits(config: dict[str, object]) -> bool:
    """Keep Renovate's push rate under the runner pool and prove the check refuses each weakening."""
    if not rate_limits_valid(config):
        caps = ", ".join(f"{key} 1..{cap}" for key, cap in RATE_LIMIT_CAPS.items())
        print(
            f"renovate.json must set {caps} at top level, extend no preset that lifts a cap "
            "and neither override a limit nor extend a limit preset in a rule or manager block",
            file=sys.stderr,
        )
        return False
    for label, mutated in rate_limit_mutants(config).items():
        if rate_limits_valid(mutated):
            print(f"rate limit negative control was accepted: {label}", file=sys.stderr)
            return False
    for label, accepted in rate_limit_accepted(config).items():
        if not rate_limits_valid(accepted):
            print(f"rate limit positive control was refused: {label}", file=sys.stderr)
            return False
    return True


def test_vulnerability_gomod_range(config: dict[str, object]) -> bool:
    """Report errors from the Go vulnerability range policy."""
    errors = renovate_vulnerability.gomod_range_errors(config)
    for error in errors:
        print(error, file=sys.stderr)
    return not errors


def test_backup_restore_dockerfile(config: dict[str, object]) -> bool:
    """Require Renovate ownership and digest pins for the backup-restore Dockerfile."""
    manager = config.get("dockerfile")
    if not isinstance(manager, dict):
        print("Renovate lacks dockerfile manager", file=sys.stderr)
        return False
    patterns = manager.get("managerFilePatterns")
    if not isinstance(patterns, list):
        print("Renovate dockerfile manager lacks managerFilePatterns", file=sys.stderr)
        return False
    target = "scripts/ci/backup-restore.Dockerfile"
    if not any(matches_file(str(pattern), target) for pattern in patterns):
        print(f"Renovate dockerfile manager does not own {target}", file=sys.stderr)
        return False

    dockerfile = ROOT / target
    if not dockerfile.is_file():
        print(f"missing Dockerfile: {target}", file=sys.stderr)
        return False

    from_pattern = re.compile(
        r"^FROM\s+[a-zA-Z0-9_./-]+:[a-zA-Z0-9_.-]+@sha256:[a-f0-9]{64}(?:\s+[Aa][Ss]\s+\S+)?$"
    )
    from_lines = [
        line.strip()
        for line in dockerfile.read_text(encoding="utf-8").splitlines()
        if re.match(r"\s*FROM\b", line, re.IGNORECASE)
    ]
    if not from_lines:
        print(f"{target} contains no FROM instructions", file=sys.stderr)
        return False
    for line in from_lines:
        if not from_pattern.fullmatch(line):
            print(
                f"{target} line does not match name:tag@sha256:<64 hex>: {line}",
                file=sys.stderr,
            )
            return False
    return True


def test_current_value_template() -> bool:
    """A currentValueTemplate stands in for a missing capture; with neither, extraction fails."""
    manager = {
        "customType": "regex",
        "managerFilePatterns": ["/^pin\\.txt$/"],
        "matchStrings": ["ref: (?<currentDigest>[0-9a-f]{40})"],
        "datasourceTemplate": "git-refs",
        "depNameTemplate": "https://example.invalid/engine",
        "currentValueTemplate": "HEAD",
    }
    contents = {"pin.txt": "ref: " + "a" * 40 + "\n"}
    found = extract({"customManagers": [manager]}, contents)
    if [item["current_value"] for item in found] != ["HEAD"]:
        print(f"currentValueTemplate was not used: {found}", file=sys.stderr)
        return False
    bare = {key: value for key, value in manager.items() if key != "currentValueTemplate"}
    try:
        extract({"customManagers": [bare]}, contents)
    except ValueError:
        return True
    print("extraction without currentValue or currentValueTemplate was accepted", file=sys.stderr)
    return False


SYFT_USE = "uses: anchore/sbom-action/download-syft@"
SYFT_EXPRESSION = "v${{ env.SYFT_VERSION }}"


def syft_version_inputs(content: str) -> list[str]:
    """Return the syft-version input of every download-syft step, read independently of Renovate."""
    values = []
    lines = content.splitlines()
    for index, line in enumerate(lines):
        if SYFT_USE not in line:
            continue
        indent = len(line) - len(line.lstrip())
        for follow in lines[index + 1 :]:
            stripped = follow.strip()
            if stripped and (len(follow) - len(follow.lstrip()) < indent or stripped.startswith("- ")):
                break
            if stripped.startswith("syft-version:"):
                values.append(stripped.removeprefix("syft-version:").strip())
                break
    return values


def find_syft_literal_inputs(workflows: dict[str, str]) -> list[str]:
    """Return failures for any download-syft step whose syft-version is not the expression form."""
    problems = []
    for path, content in workflows.items():
        problems.extend(
            f"{path}: download-syft input {val!r} is not expression {SYFT_EXPRESSION!r}"
            for val in syft_version_inputs(content)
            if val != SYFT_EXPRESSION
        )
    return problems


def test_syft_workflow_pins(config: dict[str, object]) -> bool:
    """Every workflow download-syft step must read the pinned environment variable."""
    workflows = {
        path.relative_to(ROOT).as_posix(): composite_expand.expand_workflow(path)
        for path in sorted((ROOT / ".github/workflows").glob("*.y*ml"))
    }
    if not any(SYFT_USE in content for content in workflows.values()):
        print("no download-syft workflow found; syft coverage check has nothing to prove", file=sys.stderr)
        return False
    problems = find_syft_literal_inputs(workflows)
    if problems:
        for p in problems:
            print(p, file=sys.stderr)
        return False
    sample = (
        "      - uses: anchore/sbom-action/download-syft@0123abc # v0.24.3\n"
        "        with:\n"
        "          syft-version: v1.56.0\n"
    )
    if not find_syft_literal_inputs({".github/workflows/sample.yml": sample}):
        print("syft expression negative control was not rejected", file=sys.stderr)
        return False
    return True


def main() -> int:
    """Run Renovate policy checks; return 0 on pass, 1 on policy violation."""
    config = json.loads((ROOT / "renovate.json").read_text(encoding="utf-8"))
    contents = {path: (ROOT / path).read_text(encoding="utf-8") for path in INPUTS}
    core_gomod = (ROOT / "core/go.mod").read_text(encoding="utf-8")
    found = extract(config, contents)
    checks = (
        test_pin_inventory(found),
        test_digest_inventory(found),
        test_binfmt_manager(config, contents),
        test_semgrep_rule_review(config),
        test_llvm_mingw_pair(config, found, contents),
        test_image_authorities_match(found),
        test_split_image_authorities(found, contents[SPLIT_IMAGES_PATH]),
        test_trainer_manager_coverage(config),
        test_tiny_uv_installs(config),
        test_private_job_image_authority(config, contents),
        test_negative_controls(config, contents),
        test_core_indirect_rule(config, core_gomod),
        test_localstack_hold(config),
        test_engine_pin_hold(config),
        test_k8s_hold(config, (ROOT / "go.mod").read_text(encoding="utf-8")),
        test_own_module_rule(config),
        test_own_module_worktree_ignored(),
        test_own_module_dangling_symlink(),
        test_trainer_python_cap(config),
        test_sidecar_python_cap(config),
        test_chromedp_group(config),
        test_goenvoy_group(config),
        test_go_modules_group(config),
        test_minimum_age(config),
        test_runner_hold(config),
        test_rate_limits(config),
        test_vulnerability_gomod_range(config),
        test_backup_restore_dockerfile(config),
        test_syft_workflow_pins(config),
        test_current_value_template(),
    )
    if not all(checks):
        return 1

    print(f"Renovate policy extracted {len(found)} nonstandard pins; negative control passed")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except repo_git.GitError as git_error:
        # scripts/ci convention: 3 means the check could not run, distinct from a policy failure.
        print(f"ERROR: {git_error}", file=sys.stderr)
        raise SystemExit(3) from git_error
