# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2
#
# Framework Makefile. The shared targets (lint / sec / test / cover / build …)
# come from tools/Makefile.shared — the same fragment downstream apps include.
# This file adds all-module orchestration and the praetor governance gates so
# `make verify-all` is the one command every agent runs.
-include .config/praetor/engine.mk

include tools/Makefile.shared
include tools/tool-versions.env

# Praetor ships one binary under two names; resolve whichever is installed.
PRAETORCTL ?= $(shell command -v praetorctl 2>/dev/null || command -v standardsctl 2>/dev/null || echo praetorctl)
GOFUMPT      ?= gofumpt

# One discovery path owns the root module and every nested Go module. It also
# drives the hosted shard sweep, so adding a go.mod cannot silently miss CI.
GO_MODULES := scripts/ci/go-modules.sh

# The root module uses .gosec.json. Nested modules use the full rule set.
# scripts/ci/go-modules.sh owns that distinction for local and hosted gates.

# Dependencies with a docs/upstream/ snapshot, by the module that pins them.
UPSTREAM_ROOT_MODULES := go.uber.org/fx github.com/jackc/pgx/v5 github.com/ogen-go/ogen github.com/riverqueue/river  github.com/maypok86/otter/v2 github.com/redis/rueidis github.com/casbin/casbin/v3 github.com/go-webauthn/webauthn  go.opentelemetry.io/otel github.com/golang-migrate/migrate/v4 k8s.io/client-go github.com/go-chi/chi/v5  github.com/yuin/goldmark/v2 github.com/prometheus/client_golang github.com/testcontainers/testcontainers-go
UPSTREAM_CORE_MODULES := github.com/knadh/koanf/v2 github.com/go-playground/validator/v10 github.com/jonboulle/clockwork


.PHONY: modules-list
modules-list: ## list every discovered Go module
	@$(GO_MODULES) list

.PHONY: lint-all
lint-all: ## golangci-lint every Go module
	@$(GO_MODULES) lint

.PHONY: fmt-check-all
fmt-check-all: ## gofumpt every tracked Go file with the repository pin
	@bash scripts/ci/check-gofumpt.sh

.PHONY: gci-hook-test
gci-hook-test: ## verify the config-driven, check-only gci hook
	@bash scripts/ci/gci-hook_test.sh

.PHONY: vuln-all
vuln-all: ## govulncheck every Go module
	@$(GO_MODULES) vuln

.PHONY: gosec-all
gosec-all: ## gosec every Go module
	@$(GO_MODULES) gosec

.PHONY: test-all
test-all: ## race-test every Go module; retain primary and per-module coverage privately
	@GO_COVERAGE_DIR=.workingdir/cache/go-module-coverage $(GO_MODULES) test

.PHONY: go-modules-test
go-modules-test: ## verify module selection and coverage aggregation contracts
	@bash scripts/ci/go-modules_test.sh

.PHONY: portability-test
portability-test: ## HISS-21 build, vet, and short-test every Go module on this host
	@python3 -B scripts/ci/portability_test.py
	@python3 -B scripts/ci/portability.py

.PHONY: go-apidiff-test
go-apidiff-test: ## verify multi-module API compatibility coverage and failure policy
	@bash scripts/ci/go-apidiff_test.sh

.PHONY: ci-all
ci-all: lint-all vuln-all gosec-all test-all ## lint + security + race/coverage in every Go module

.PHONY: build-all
build-all: ## go build + vet every Go module
	@$(GO_MODULES) build

.PHONY: tidy-all
tidy-all: ## go mod tidy in root, core, and every sub-module
	@for m in $$($(GO_MODULES) list); do (cd $$m && $(GO) mod tidy) || exit 1; done

.PHONY: tidy-check-all
tidy-check-all: ## assert go mod tidy would not change any Go module
	@$(GO_MODULES) tidy

.PHONY: fix-check-all
fix-check-all: ## assert go fix would not modernize any Go module
	@$(GO_MODULES) fix

.PHONY: tools-bootstrap
tools-bootstrap: ## install repository-managed developer tools at exact versions
	bash scripts/ci/retry.sh $(GO) install mvdan.cc/gofumpt@$(GOFUMPT_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	bash scripts/ci/install-gosec.sh
	bash scripts/ci/retry.sh $(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/joelanford/go-apidiff@$(GO_COMPAT_TOOL_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/evilmartians/lefthook/v2@$(LEFTHOOK_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/vektra/mockery/v3@$(MOCKERY_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/air-verse/air@$(AIR_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/ogen-go/ogen/cmd/ogen@$(OGEN_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/golang-migrate/migrate/v4/cmd/migrate@$(MIGRATE_VERSION)
	bash scripts/ci/retry.sh $(GO) install sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/avito-tech/go-mutesting/cmd/go-mutesting@$(GO_MUTESTING_VERSION)
	bash scripts/ci/retry.sh $(GO) install helm.sh/helm/v4/cmd/helm@$(HELM_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/rhysd/actionlint/cmd/actionlint@$(ACTIONLINT_VERSION)
	bash scripts/ci/retry.sh $(GO) install mvdan.cc/sh/v3/cmd/shfmt@$(SHFMT_VERSION)
	bash scripts/ci/retry.sh $(GO) install github.com/mikefarah/yq/v4@$(YQ_VERSION)

.PHONY: lefthook-validate
lefthook-validate: ## verify lefthook.yml parses and matches the lefthook schema
	@lefthook validate

.PHONY: ci-policy-test
ci-policy-test: lefthook-validate go-apidiff-test tiny-trainer-publish-policy-test tiny-litert-sidecar-publish-policy-test tiny-trainer-locks-policy-test docs-upstream-verify skill-frontmatter ## verify required-job fail-closed and not-applicable semantics
	@bash scripts/ci/check-required-jobs_test.sh
	@bash scripts/ci/sarif-upload-policy_test.sh
	@bash scripts/ci/check-dco_test.sh
	@bash scripts/ci/check-merge-comments_test.sh
	@bash scripts/ci/sqlite-probe-load-summary_test.sh
	@bash scripts/ci/sqlite-stall-probe-policy_test.sh
	@bash scripts/ci/lefthook-validate_test.sh
	@bash scripts/ci/check-attribution_test.sh
	@bash scripts/ci/tool-versions_test.sh
	@bash scripts/ci/export-release-tool-pins_test.sh
	@bash scripts/ci/readme-badges_test.sh
	@bash scripts/ci/require-green-ci_test.sh
	@bash scripts/ci/install-shellcheck_test.sh
	@bash scripts/ci/install-vacuum_test.sh
	@bash scripts/ci/verify-system-packages_test.sh
	@bash scripts/ci/release-workflows-policy_test.sh
	@python3 -B scripts/ci/release_smoke_test.py
	@bash scripts/ci/scalar-bundle-update_test.sh
	@bash scripts/ci/release-notes-breaking_test.sh
	@bash scripts/ci/release-depth-evidence_test.sh
	@bash scripts/ci/publish-core-release_test.sh
	@bash scripts/ci/generation-policy_test.sh
	@bash scripts/ci/helm-chart_test.sh
	@bash scripts/ci/trivy-policy_test.sh
	@bash scripts/ci/govulncheck-policy_test.sh
	@bash scripts/ci/semgrep-policy_test.sh
	@bash scripts/ci/gosec-scan_test.sh
	@bash scripts/ci/install-gosec_test.sh
	@bash scripts/ci/security-gates_test.sh
	@bash scripts/ci/shellcheck-policy_test.sh
	@bash scripts/ci/shellcheck-hook_test.sh
	@bash scripts/ci/actionlint-policy_test.sh
	@bash scripts/ci/composite-actions-policy_test.sh
	@bash scripts/ci/template-workflows-policy_test.sh
	@bash scripts/ci/lib/policy-test_test.sh
	@bash scripts/ci/lib/lint-tools_test.sh
	@bash scripts/ci/stop-on-draft-policy_test.sh
	@bash scripts/ci/terraform-policy_test.sh
	@bash scripts/ci/mkdocs-build-policy_test.sh
	@bash scripts/ci/mkdocs-hook_test.sh
	@bash scripts/ci/allocation-budget-policy_test.sh
	@bash scripts/ci/core-skew-policy_test.sh
	@bash scripts/ci/fault-recovery-policy_test.sh
	@bash scripts/ci/pulumi-sizing-budget_test.sh
	@bash scripts/ci/kubeconform-policy_test.sh
	@bash scripts/ci/check-gofumpt_test.sh
	@bash scripts/ci/buf-lint-policy_test.sh
	@bash scripts/ci/reuse-lint-policy_test.sh
	@bash scripts/ci/verify-upstream-pins_test.sh
	@bash scripts/ci/python-lint-policy_test.sh
	@bash scripts/ci/python-tests-policy_test.sh
	@bash scripts/ci/python-symlink-tmpdir_test.sh
	@bash scripts/hooks/python-tests_test.sh
	@bash scripts/hooks/split-modules_test.sh
	@bash scripts/ci/semgrep-registry-policy_test.sh
	@bash scripts/ci/c-quality-policy_test.sh
	@bash scripts/ci/tiny-trainer-smoke_test.sh
	@bash scripts/ci/media-template-packages_test.sh
	@python3 -B scripts/ci/renovate-policy-test.py
	@python3 -B scripts/ci/pull_test_images_test.py
	@python3 -B scripts/ci/windows-panic-rescan_test.py
	@python3 -B scripts/ci/release-tool-pins-test.py
	@python3 -B scripts/ci/shell_flake_policy.py
	@python3 -B scripts/ci/shell_flake_policy_test.py
	@python3 -B scripts/ci/comment_proof_policy.py
	@python3 -B scripts/ci/comment_proof_policy_test.py
	@bash scripts/ci/retry_test.sh
	@python3 -B scripts/ci/workflow-concurrency-policy-test.py
	@python3 -B scripts/ci/workflow_aliases_test.py
	@bash scripts/ci/policy-tests-expanded_test.sh
	@python3 -B scripts/ci/workflow_actor_policy_test.py
	@python3 -B scripts/ci/workflow_actor_policy_uses_test.py
	@python3 -B scripts/ci/workflow_actor_policy_scan_test.py
	@python3 -B scripts/ci/workflow_actor_policy_parser_test.py
	@python3 -B scripts/ci/block_evasion_hook_test.py
	@python3 -B scripts/ci/claude-hooks-policy-test.py
	@python3 -B scripts/ci/hiss_coverage_counts_test.py
	@python3 -B scripts/ci/hiss_coverage_counts.py
	@python3 -B scripts/ci/regenerate.py selftest
	@python3 -B scripts/ci/regenerate.py check
	@python3 -B scripts/ci/osv-ignores.py selftest
	@python3 -B scripts/ci/osv-ignores.py check

.PHONY: ci-policy-test-expanded
ci-policy-test-expanded: ## run the policy tests again with every workflow alias written out
	@bash scripts/ci/policy-tests-expanded.sh

.PHONY: release-notes-check
release-notes-check: ## require a migration guide for a breaking newest CHANGELOG entry and no change an earlier tagged release shipped
	@bash scripts/ci/release-notes-breaking.sh check
	@bash scripts/ci/release-notes-breaking.sh range

.PHONY: release-depth-check
release-depth-check: ## refuse a minor/major release-please PR without depth evidence
	@bash scripts/ci/release-depth-evidence.sh pending

.PHONY: python-lint
python-lint: ## lint every repository-owned Python source with immutable Ruff
	@bash scripts/ci/python-lint.sh

.PHONY: tiny-trainer-locks-check
tiny-trainer-locks-check: ## verify hash locks for trainers, the sidecar, Copier and pip-audit
	@bash scripts/ci/tiny-trainer-locks.sh --check

.PHONY: tiny-trainer-vuln
tiny-trainer-vuln: ## audit hash locks for trainers, the sidecar, Copier and pip-audit
	@bash scripts/ci/tiny-trainer-locks.sh --audit

.PHONY: tiny-trainer-test
tiny-trainer-test: tiny-trainer-locks-check tiny-trainer-vuln tiny-trainer-publish-policy-test tiny-trainer-locks-policy-test ## execute tiny trainer contracts and vulnerability audit
	@PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=ai/tiny python3 -B -m unittest discover -s ai/tiny/trainers -p 'test_*.py' -v

.PHONY: tiny-trainer-publish-policy-test
tiny-trainer-publish-policy-test: ## verify fail-closed trainer publication and supply-chain identity
	@bash scripts/ci/tiny-trainer-publish-policy_test.sh

.PHONY: tiny-trainer-locks-policy-test
tiny-trainer-locks-policy-test: ## verify fail-closed trainer python version authority extraction
	@bash scripts/ci/tiny-trainer-locks-policy_test.sh

.PHONY: tiny-litert-sidecar-test
tiny-litert-sidecar-test: tiny-litert-sidecar-publish-policy-test ## execute tiny litert sidecar contracts and test suite
	@PYTHONPATH= uv run --python 3.14 --with-requirements ai/tiny/serve/tflite/sidecar/requirements.lock --with pytest python -B -m pytest -q -p no:cacheprovider ai/tiny/serve/tflite/sidecar/test_sidecar.py

.PHONY: tiny-litert-sidecar-publish-policy-test
tiny-litert-sidecar-publish-policy-test: ## verify fail-closed sidecar publication and supply-chain identity
	@bash scripts/ci/tiny-litert-sidecar-publish-policy_test.sh
	@python3 -B scripts/ci/tiny-litert-sidecar-docs-policy_test.py

.PHONY: python-test python-tests python-symlink-tmpdir-test
python-test: tiny-trainer-test tiny-litert-sidecar-test ## execute the required Python regression suites
	@bash scripts/ci/python-tests.sh

python-symlink-tmpdir-test: ## replay every CI Python suite with a symlinked TMPDIR
	@bash scripts/ci/python-symlink-tmpdir.sh

python-tests: python-test ## alias for the Python regression gate

.PHONY: c-quality
c-quality: ## compile and clang-tidy every repository-owned C source
	@bash scripts/ci/c-quality.sh

.PHONY: reuse-lint
reuse-lint: ## REUSE / SPDX compliance (LICENSING.md)
	@bash scripts/ci/reuse-lint.sh

.PHONY: audit
audit: ## praetor HISS-21 lattice governance audit
	$(PRAETORCTL) audit

.PHONY: compile-context
compile-context: ## regenerate vendor agent-context files from AGENTS.md
	$(PRAETORCTL) compile-context

.PHONY: compile-context-verify
compile-context-verify: ## assert vendor agent-context files match AGENTS.md
	$(PRAETORCTL) compile-context --verify

.PHONY: caveman-context
caveman-context: ## lint every canonical agent-facing context surface
	@# praetor caveman check takes at most 256 inputs and infers the message contract for nested
	@# AGENTS.md; .paperclip/harness.json is linted by praetorctl audit through register.sources.
	@git ls-files -z --cached --others --exclude-standard -- '*AGENTS.md' '.agents/agents/*.md' '.agents/skills/*/SKILL.md' '.claude/skills/*.md' ':(exclude).claude/skills/**/README.md' | xargs -0 -n 200 $(PRAETORCTL) caveman check --kind=context

.PHONY: context-size
context-size: ## fail when an AGENTS.md file or AGENTS.md path chain reaches 95% of a coding client's context cap
	@python3 -B scripts/ci/context_size.py --worktree .

.PHONY: skill-frontmatter
skill-frontmatter: ## fail when a SKILL.md name or description breaks the Agent Skills specification
	@python3 -B scripts/ci/skill_frontmatter.py --worktree .

.PHONY: text-register-policy
text-register-policy: ## verify required register skills and plugin projections
	@bash scripts/ci/text-register-policy.sh .
	@bash scripts/ci/text-register-policy_test.sh

.PHONY: semgrep-scan
semgrep-scan: ## scan every repository-owned Go source with pinned custom Semgrep rules
	@bash scripts/ci/semgrep-scan.sh

.PHONY: semgrep-registry
semgrep-registry: ## scan the repository with the pinned registry-pack Semgrep rules that CI security-scan runs
	@bash scripts/ci/semgrep-registry.sh

.PHONY: shellcheck
shellcheck: ## lint every repository-owned shell script with the pinned ShellCheck
	@bash scripts/ci/shellcheck.sh

.PHONY: actionlint
actionlint: ## lint GitHub and Gitea workflow YAML with the pinned actionlint
	@bash scripts/ci/actionlint.sh

.PHONY: template-workflows
template-workflows: ## check template workflows against their pinned reusable workflows
	@bash scripts/ci/template-workflows.sh

.PHONY: stop-on-draft-policy-test
stop-on-draft-policy-test: ## verify stop-on-draft composite action policy contracts
	@bash scripts/ci/stop-on-draft-policy_test.sh

.PHONY: terraform-validate
terraform-validate: ## format and validate every Terraform module with locked providers
	@bash scripts/ci/terraform-validate.sh

.PHONY: mkdocs-build
mkdocs-build: ## build the documentation strictly with the digest-pinned image
	@bash scripts/ci/mkdocs-build.sh

.PHONY: allocation-budget
allocation-budget: ## enforce measured hot-path allocation budgets
	@bash scripts/ci/allocation-budget.sh

.PHONY: core-skew
core-skew: ## build and test the root against the required core version, in-repo replaces dropped
	@bash scripts/ci/core-skew.sh

.PHONY: pulumi-sizing-test
pulumi-sizing-test: ## measure examples/minimal against the Pulumi Fargate task size (needs Docker; Linux)
	@bash scripts/ci/pulumi-sizing-budget.sh
	go test -tags sizing -count=1 -v -run TestSizing -p 4 ./examples/minimal

.PHONY: fault-recovery
fault-recovery: ## fail when a short test recovers a nil-dereference fault (golang/go#81238)
	@bash scripts/ci/fault-recovery.sh

.PHONY: kubeconform
kubeconform: ## validate static and rendered Kubernetes manifests against pinned schemas
	@bash scripts/ci/kubeconform.sh

.PHONY: helm-backup-restore
helm-backup-restore: ## restore a Helm chart backup into a fresh database
	@bash scripts/ci/helm-backup-restore_test.sh

.PHONY: buf-lint
buf-lint: ## lint tracked protobuf files and check the vendored KEDA contract against upstream
	@bash scripts/ci/buf-lint.sh

.PHONY: capabilities-check
capabilities-check: ## capabilities.yaml ↔ tree drift guard
	$(GO) test -count=1 -run 'TestCapabilities' .

.PHONY: needs-check
needs-check: ## verify .needs.yaml matches a fresh scan against capabilities.yaml
	@sh .config/lefthook/engine.sh needs scan --path=. --workstation-config=.config/needs/framework.yaml --check || { \
		rc=$$?; \
		printf 'repair .needs.yaml with: make needs-write\n' >&2; \
		exit "$$rc"; \
	}

.PHONY: needs-write
needs-write: ## regenerate .needs.yaml while preserving updated_at
	@python3 -B scripts/ci/regenerate.py needs

.PHONY: hiss-fixtures
hiss-fixtures: ## HISS-20 replay: .semgrep.yml vs the .config/hiss/testdata corpus
	bash scripts/hiss/semgrep-fixtures.sh

.PHONY: trivy-scan
trivy-scan: ## pinned dependency, secret, and IaC security gate
	bash scripts/ci/trivy-scan.sh

.PHONY: dedupe-scan
dedupe-scan: ## praetor HISS-19 duplicate-block gate (Reuse Before Writing)
	$(PRAETORCTL) dedupe scan .

.PHONY: hiss-coverage
hiss-coverage: ## praetor HISS-20 enforcement-coverage catalogue (.config/hiss/coverage.yaml)
	$(PRAETORCTL) hiss coverage --verify

.PHONY: docs-upstream
docs-upstream: ## print the recipe for refreshing a docs/upstream/ snapshot (see docs/upstream/README.md)
	@echo "docs/upstream refresh recipe (one dependency at a time):"
	@echo "  1. resolve the new pin: go list -m -f '{{.Version}}' <module>   (run in the module that requires it: . or core/)"
	@echo "  2. the Horistes action regenerates module pin strings in the catalogue and snapshots"
	@echo "  3. review the tagged upstream docs and edit curated Changes since prose by hand"
	@echo "  4. run make docs-upstream-verify after regeneration"
	@echo "Current pins:"
	@for m in $(UPSTREAM_ROOT_MODULES); do printf '  %-45s %s\n' "$$m" "$$($(GO) list -m -f '{{.Version}}' $$m)"; done
	@for m in $(UPSTREAM_CORE_MODULES); do printf '  %-45s %s (core/)\n' "$$m" "$$(cd core && $(GO) list -m -f '{{.Version}}' $$m)"; done

.PHONY: docs-upstream-verify
docs-upstream-verify: ## verify upstream catalogue, authorities, and snapshots
	bash scripts/verify-upstream-pins.sh

# testutil/pact links libpact_ffi; CI installs it per job, local gates use the same
# digest-pinned installer into an ignored repository directory, never a host path.
PACT_FFI_DIR := $(CURDIR)/.workingdir/cache/pact-ffi
PACT_FFI_TMPDIR := $(or $(XDG_CACHE_HOME),$(HOME)/.cache)/golusoris/tmp
PACT_FFI_TARGETS := verify-all ci-all test-all build-all lint-all gosec-all vuln-all portability-test fault-recovery

.PHONY: pact-ffi
pact-ffi: ## install the digest-pinned Pact FFI library into .workingdir/cache/pact-ffi
	@python3 -B scripts/ci/pact_ffi.py --cache-dir "$(PACT_FFI_DIR)" --lib-dir "$(PACT_FFI_DIR)"

$(PACT_FFI_TARGETS): pact-ffi
# GNU make 3.81 accepts only one modifier per line.
# 3.81 target-specific exports retain caller values; command-line origins need global export of the override.
$(PACT_FFI_TARGETS): override PACT_GO_LIB_DOWNLOAD_PATH := $(PACT_FFI_DIR)
ifeq ($(origin PACT_GO_LIB_DOWNLOAD_PATH),command line)
export PACT_GO_LIB_DOWNLOAD_PATH
else
$(PACT_FFI_TARGETS): export PACT_GO_LIB_DOWNLOAD_PATH := $(PACT_FFI_DIR)
endif
ifeq ($(OS),Windows_NT)
# MinGW has no rpath; Windows finds pact_ffi.dll through PATH, as the portability workflow does.
PACT_PATH_SEP := $(if $(findstring ;,$(PATH)),;,:)
$(PACT_FFI_TARGETS): override export CGO_LDFLAGS := $(strip $(CGO_LDFLAGS) '-L$(PACT_FFI_DIR)')
$(PACT_FFI_TARGETS): override export PATH := $(PACT_FFI_DIR)$(PACT_PATH_SEP)$(PATH)
else
# go1.27.4 scans pact-go's -L/tmp when it is os.TempDir(); use a cache directory outside the checkout.
ifeq ($(filter-out /tmp /tmp/,$(strip $(TMPDIR))),)
$(PACT_FFI_TARGETS): override TMPDIR := $(PACT_FFI_TMPDIR)
ifeq ($(origin TMPDIR),command line)
export TMPDIR
else
$(PACT_FFI_TARGETS): export TMPDIR := $(PACT_FFI_TMPDIR)
endif
ifneq ($(filter $(PACT_FFI_TARGETS),$(MAKECMDGOALS)),)
# Prerequisites inherit TMPDIR and run before pact-ffi; create it before any recipe.
$(shell mkdir -p -m 0700 "$(PACT_FFI_TMPDIR)")
ifneq ($(shell test -d "$(PACT_FFI_TMPDIR)" && echo ok),ok)
$(error Cannot create Pact temporary directory "$(PACT_FFI_TMPDIR)")
endif
endif
endif
$(PACT_FFI_TARGETS): override CGO_LDFLAGS := $(strip $(CGO_LDFLAGS) '-L$(PACT_FFI_DIR)' '-Wl,-rpath,$(PACT_FFI_DIR)')
ifeq ($(origin CGO_LDFLAGS),command line)
export CGO_LDFLAGS
else
$(PACT_FFI_TARGETS): export CGO_LDFLAGS := $(strip $(CGO_LDFLAGS) '-L$(PACT_FFI_DIR)' '-Wl,-rpath,$(PACT_FFI_DIR)')
endif
endif

.PHONY: verify-all
verify-all: fmt-check-all gci-hook-test tidy-check-all fix-check-all ci-policy-test ci-policy-test-expanded release-notes-check release-depth-check go-modules-test portability-test build-all ci-all python-lint python-test python-symlink-tmpdir-test c-quality allocation-budget core-skew fault-recovery trivy-scan capabilities-check needs-check caveman-context context-size skill-frontmatter text-register-policy mkdocs-build semgrep-scan semgrep-registry shellcheck actionlint template-workflows terraform-validate kubeconform buf-lint compile-context-verify audit dedupe-scan hiss-fixtures hiss-coverage docs-upstream-verify reuse-lint ## the universal verification gate
	@echo "All verification gates passed cleanly."

# BEGIN praetor documentation gate
.PHONY: docs-lint docs-figures
verify-all: docs-lint docs-figures
docs-lint:
	@node tools/markdownlint/verify.mjs
docs-figures:
	@node tools/figures/build.mjs check
	@node tools/figures/build.mjs sources
# END praetor documentation gate
