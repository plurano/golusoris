# Changelog

## [0.15.0](https://github.com/plurano/golusoris/compare/core/v0.14.2...core/v0.15.0) (2027-01-02)


### Features

* **core/capabilities:** add wraps list for retained libraries ([#1826](https://github.com/plurano/golusoris/issues/1826)) ([9b3f865](https://github.com/plurano/golusoris/commit/9b3f865d616919d064e26d48b6ea3b65d4112e8f))
* **core:** describe builder modules in the capability index ([#1793](https://github.com/plurano/golusoris/issues/1793)) ([306e0a3](https://github.com/plurano/golusoris/commit/306e0a37dec825ec2cd1c2af1f29ae408b6403d0))

## [0.14.2](https://github.com/plurano/golusoris/compare/core/v0.14.1...core/v0.14.2) (2026-12-29)


### Bug Fixes

* **deps:** point the old module paths at their new home ([#1787](https://github.com/plurano/golusoris/issues/1787)) ([97964c8](https://github.com/plurano/golusoris/commit/97964c83181c5698f1dc2ad8969f954a96772ddf))

## [0.14.1](https://github.com/plurano/golusoris/compare/core/v0.14.0...core/v0.14.1) (2026-12-27)


### Bug Fixes

* **deps:** update the Go modules of all packages ([#1772](https://github.com/plurano/golusoris/issues/1772)) ([55217ba](https://github.com/plurano/golusoris/commit/55217baebcf7d221250ac8323910f7005fbd0998))

## [0.14.0](https://github.com/plurano/golusoris/compare/core/v0.13.0...core/v0.14.0) (2026-12-26)


### ⚠ BREAKING CHANGES

* **core:** core/codec/yaml follows yaml v4.

### Features

* **core:** let retry callers set the delay and observe retries ([#1746](https://github.com/plurano/golusoris/issues/1746)) ([92a2f98](https://github.com/plurano/golusoris/commit/92a2f98b3c062c682f426332a5bb7f672217f7f2))


### Bug Fixes

* **core:** move the YAML codec to go.yaml.in/yaml/v4 ([f85ecd6](https://github.com/plurano/golusoris/commit/f85ecd68e29bdec9bdff88e104d7167672e91fa7)), closes [#1698](https://github.com/plurano/golusoris/issues/1698)
* **deps:** update the open Go module updates in one branch ([#1691](https://github.com/plurano/golusoris/issues/1691)) ([3e9b8f2](https://github.com/plurano/golusoris/commit/3e9b8f265c8efb5cbf6acc49cf9420cc797c808a))

## [0.13.0](https://github.com/plurano/golusoris/compare/core/v0.12.5...core/v0.13.0) (2026-12-17)


### Features

* **config:** let callers supply file bytes and require files ([#1682](https://github.com/plurano/golusoris/issues/1682)) ([12b095d](https://github.com/plurano/golusoris/commit/12b095d7580a2cd9aa67b52e8f23c2ca53cb534b))

## [0.12.5](https://github.com/plurano/golusoris/compare/core/v0.12.4...core/v0.12.5) (2026-12-13)


### Bug Fixes

* **deps:** move to Go 1.27.5 and x/net v0.64.0, renew the pact apicompat exception ([#1637](https://github.com/plurano/golusoris/issues/1637)) ([69d844f](https://github.com/plurano/golusoris/commit/69d844f9e1677ef00b7ebcb96527af20bf941942))

## [0.12.4](https://github.com/plurano/golusoris/compare/core/v0.12.3...core/v0.12.4) (2026-11-30)


### Bug Fixes

* **deps:** update module go.yaml.in/yaml/v3 to v3.0.6 ([#1502](https://github.com/plurano/golusoris/issues/1502)) ([3beccb1](https://github.com/plurano/golusoris/commit/3beccb12858227f2dff8548012540c547094aa83))

## [0.12.3](https://github.com/golusoris/golusoris/compare/core/v0.12.2...core/v0.12.3) (2026-11-15)


### Bug Fixes

* **deps:** move to Go 1.27.4 for the net/http advisory GO-2026-6859 ([#1410](https://github.com/golusoris/golusoris/issues/1410)) ([c297e2a](https://github.com/golusoris/golusoris/commit/c297e2a6941fc7432206e60a3c0c25d49668c725))
* **deps:** update module github.com/go-playground/validator/v10 to v10.30.6 ([#1322](https://github.com/golusoris/golusoris/issues/1322)) ([5131202](https://github.com/golusoris/golusoris/commit/513120216d405651e6968aa2051150ff53101e09))
* **deps:** update module golang.org/x/crypto to v0.59.0 [security] ([#1414](https://github.com/golusoris/golusoris/issues/1414)) ([e2cf7b7](https://github.com/golusoris/golusoris/commit/e2cf7b742699f214753d5b605e8c7a4edfd62f5a))

## [0.12.2](https://github.com/golusoris/golusoris/compare/core/v0.12.1...core/v0.12.2) (2026-11-06)


### Bug Fixes

* **deps:** update module golang.org/x/net to v0.62.0 [security] ([#1158](https://github.com/golusoris/golusoris/issues/1158)) ([f8fe1d3](https://github.com/golusoris/golusoris/commit/f8fe1d3ee58e4a1662899f368cb7efab8ba969eb))

## [0.12.1](https://github.com/golusoris/golusoris/compare/core/v0.12.0...core/v0.12.1) (2026-10-22)


### Bug Fixes

* **deps:** move to Go 1.27.3 for the crypto/x509 advisory GO-2026-6809 ([#1053](https://github.com/golusoris/golusoris/issues/1053)) ([4068f44](https://github.com/golusoris/golusoris/commit/4068f44158562512abea169348060486e7b076ab))

## [0.12.0](https://github.com/golusoris/golusoris/compare/core/v0.11.0...core/v0.12.0) (2026-10-19)


### Features

* **core/capabilities:** add a validated builder_kits field to the index ([#1014](https://github.com/golusoris/golusoris/issues/1014)) ([f717cbf](https://github.com/golusoris/golusoris/commit/f717cbff8619084544c9a9e693e39a71e4031de2))
* **core/validate:** add a stdlib-only nilcheck package ([#945](https://github.com/golusoris/golusoris/issues/945)) ([830d6e3](https://github.com/golusoris/golusoris/commit/830d6e37af1a00f9b6660ae3eda9364c4428eaa6))


### Bug Fixes

* **config:** map env names onto underscore struct keys in Unmarshal ([#937](https://github.com/golusoris/golusoris/issues/937)) ([456c435](https://github.com/golusoris/golusoris/commit/456c43581b12f8d451203f7c358ba3b5e266bd2b))
* **deps:** move off the retracted mimetype v1.4.15 ([#1004](https://github.com/golusoris/golusoris/issues/1004)) ([9761bf6](https://github.com/golusoris/golusoris/commit/9761bf6848588a0a375a437f2036fa65cb46d7b8))

## [0.11.0](https://github.com/golusoris/golusoris/compare/core/v0.10.2...core/v0.11.0) (2026-10-16)


### Features

* **core/config:** add Options.DisableEnv to skip the environment ([#873](https://github.com/golusoris/golusoris/issues/873)) ([93e46dd](https://github.com/golusoris/golusoris/commit/93e46dd0ae96cb3876de847e61365dd7d1666713)), closes [#727](https://github.com/golusoris/golusoris/issues/727)
* **core/storage:** add the backend-neutral storage API ([#919](https://github.com/golusoris/golusoris/issues/919)) ([06a7313](https://github.com/golusoris/golusoris/commit/06a7313ad880bd0c11bd5b467f0709d982253f08))

## [0.10.2](https://github.com/golusoris/golusoris/compare/core/v0.10.1...core/v0.10.2) (2026-10-10)


### Bug Fixes

* **deps:** update the golang.org/x modules as one train ([#789](https://github.com/golusoris/golusoris/issues/789)) ([610e4ab](https://github.com/golusoris/golusoris/commit/610e4ab476d3aaea166681d995c3fb70007b20bb))

## [0.10.1](https://github.com/golusoris/golusoris/compare/core/v0.10.0...core/v0.10.1) (2026-10-09)


### Bug Fixes

* **deps:** update module github.com/go-playground/validator/v10 to v10.30.5 ([#576](https://github.com/golusoris/golusoris/issues/576)) ([c21aacc](https://github.com/golusoris/golusoris/commit/c21aacc81d53b4080f1df862c9a1634e28a74bc8))
* **deps:** update module github.com/knadh/koanf/providers/env/v2 to v2.0.2 ([#587](https://github.com/golusoris/golusoris/issues/587)) ([9f8415b](https://github.com/golusoris/golusoris/commit/9f8415bf618aab305d7dd7d67d5e3163126755fc))
* **deps:** update module github.com/knadh/koanf/v2 to v2.3.8 ([#581](https://github.com/golusoris/golusoris/issues/581)) ([d2fb83f](https://github.com/golusoris/golusoris/commit/d2fb83f234b323cc5eba7be75f6b42c0d5456d03))


### Code Refactoring

* **tlsx:** merge internal/tlsfiles into core/tlsx ([#707](https://github.com/golusoris/golusoris/issues/707)) ([aa20169](https://github.com/golusoris/golusoris/commit/aa201696bda9244c664c57be2b0fad3249ac6eb2))

## [0.10.0](https://github.com/golusoris/golusoris/compare/core/v0.9.2...core/v0.10.0) (2026-10-09)


### ⚠ BREAKING CHANGES

* catch up with current Praetor and close the bug-ledger findings ([#633](https://github.com/golusoris/golusoris/issues/633))

### Features

* **clikit:** generate shell completions and man pages from the command tree ([b364430](https://github.com/golusoris/golusoris/commit/b364430dcf7bab6e9c0383a84946d9bcb1bd2d8c))
* **codec/jcs:** add RFC 8785 JSON canonicalisation ([b364430](https://github.com/golusoris/golusoris/commit/b364430dcf7bab6e9c0383a84946d9bcb1bd2d8c))
* **core/config:** load Kubernetes secret directories and *_FILE env ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **core/config:** load Kubernetes secret directories and *_FILE env indirection ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **core/retry:** shared retry with capped exponential backoff and ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **core/retry:** shared retry with capped exponential backoff and jitter ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **core/tlsx:** reload TLS certificates from files on handshake ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **db/pgx:** CloudNativePG password and certificate files, read-only ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **db/pgx:** CloudNativePG password and certificate files, read-only pool ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **db/timescale:** detect the edition and degrade TSL-only features ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **db/timescale:** detect the edition and degrade TSL-only features ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **db:** Timescale edition detection, CloudNativePG credentials, secret-file config and Helm value schemas ([#696](https://github.com/golusoris/golusoris/issues/696)) ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **deploy/helm:** add preStop drain and validated termination grace ([cfa22ae](https://github.com/golusoris/golusoris/commit/cfa22ae176f4dc366b97cc851eb1787a013ff194))
* **grpc:** client TLS, keepalive, and retry policy from config ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **grpc:** configurable keepalive, reloading mTLS, and readiness health ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **httpx:** file-based mTLS for the server, custom TLS for the client ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **jsonschema:** generate Helm values schemas from koanf config structs ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **jsonschema:** generate Helm values schemas from koanf config structs ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **junit:** write JUnit XML reports for CI gates ([b364430](https://github.com/golusoris/golusoris/commit/b364430dcf7bab6e9c0383a84946d9bcb1bd2d8c))
* **k8s/health:** add opt-in readiness checks for Postgres, Redis and NATS ([cfa22ae](https://github.com/golusoris/golusoris/commit/cfa22ae176f4dc366b97cc851eb1787a013ff194))
* **k8s/health:** fail readiness and drain before servers stop ([cfa22ae](https://github.com/golusoris/golusoris/commit/cfa22ae176f4dc366b97cc851eb1787a013ff194))
* **observability:** add metricdef, one metric catalog for services and generators ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **observability:** build PrometheusRules with mandatory runbooks and SLO burn-rate alerts ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **observability:** generate Grafana dashboards from metricdef in Go ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **observability:** let metricdef describe external and summary metrics ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **otel:** serve OTel metrics on /metrics with trace exemplars ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **otel:** stamp trace IDs on slog records and bridge the injected logger ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **testutil:** add promcheck, failing tests when queries name unemitted metrics ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))


### Bug Fixes

* catch up with current Praetor and close the bug-ledger findings ([#633](https://github.com/golusoris/golusoris/issues/633)) ([511c84d](https://github.com/golusoris/golusoris/commit/511c84df54d27ef5cb8e3ca1e8a0e67417d7ff70))
* **deploy:** filter shipped HTTP rules on the label otelhttp emits ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **deps:** move to Go 1.27.2 and golang.org/x/net v0.60.0 for the October security release ([#706](https://github.com/golusoris/golusoris/issues/706)) ([7077742](https://github.com/golusoris/golusoris/commit/7077742860f7943e836d283651f7cb350be01c6f))
* **deps:** update module github.com/lmittmann/tint to v1.2.1 ([#582](https://github.com/golusoris/golusoris/issues/582)) ([2cc0269](https://github.com/golusoris/golusoris/commit/2cc0269c16f980a858aa7daa2de9df2d6b64363c))
* **httpx:** keep http.route on OTel metrics behind request-replacing middleware ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **mcp:** stop the streamable-HTTP server cleanly while clients are connected ([#651](https://github.com/golusoris/golusoris/issues/651)) ([25fcf42](https://github.com/golusoris/golusoris/commit/25fcf427944f6acb0efff69243447332291c6526))

## [0.9.2](https://github.com/golusoris/golusoris/compare/core/v0.9.1...core/v0.9.2) (2026-09-15)


### Code Refactoring

* **otel,selfupdate,sockmap,astx:** reduce complexity below HISS-04 caps ([#536](https://github.com/golusoris/golusoris/issues/536)) ([9a6c96b](https://github.com/golusoris/golusoris/commit/9a6c96b736fca021e5ee66d3cda6d7a3e94bc217))

## [0.9.1](https://github.com/golusoris/golusoris/compare/core/v0.9.0...core/v0.9.1) (2026-09-14)


### Bug Fixes

* **governance:** make the praetor audit pass (devcontainer, HISS-01 recursion) ([#493](https://github.com/golusoris/golusoris/issues/493)) ([dfb3356](https://github.com/golusoris/golusoris/commit/dfb3356206b8d7eb93dafae3e49526fa355b7a6a))


### Code Refactoring

* **governance:** move lint and gosec configs to praetor's canonical paths ([#494](https://github.com/golusoris/golusoris/issues/494)) ([8dad6ef](https://github.com/golusoris/golusoris/commit/8dad6ef7d3770e3bb02857506449ae22be6a7ea6))

## [0.9.0](https://github.com/golusoris/golusoris/compare/core/v0.8.0...core/v0.9.0) (2026-09-14)


### ⚠ BREAKING CHANGES

* **core:** HISS-07/02 burn-down for codec/yaml, config, id, mcp ([#474](https://github.com/golusoris/golusoris/issues/474))
* **core:** the ten core packages move to github.com/golusoris/golusoris/core/...; the Go toolchain floor rises to 1.27.0; the licence changes from MIT to EUPL-1.2 from this release on.

### Features

* **core:** lean core sub-module, capability contract, EUPL-1.2, praetor governance ([#447](https://github.com/golusoris/golusoris/issues/447)) ([f81b1d9](https://github.com/golusoris/golusoris/commit/f81b1d988662dd055cd69836fd319da04f36e21f))


### Code Refactoring

* clear the five HISS-19 duplicate blocks on main and pin the storage path guard ([#476](https://github.com/golusoris/golusoris/issues/476)) ([16db9b0](https://github.com/golusoris/golusoris/commit/16db9b08d3c67b5c4d41dcb8bfff39ef77eb6a24))
* **core:** HISS-07/02 burn-down for codec/yaml, config, id, mcp ([#474](https://github.com/golusoris/golusoris/issues/474)) ([c0fd1c3](https://github.com/golusoris/golusoris/commit/c0fd1c3d8f3da29e11a7195d04301fbc35c02042))
