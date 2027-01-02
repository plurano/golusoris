<!--
SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>

SPDX-License-Identifier: CC-BY-SA-4.0
-->

# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog 1.1](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning 2.0](https://semver.org/spec/v2.0.0.html).

Release Please generates this file from Conventional Commits. User-visible
changes and migration notes therefore belong in release-visible commit
messages; the release pull request remains the single changelog authority.

## [0.24.0](https://github.com/plurano/golusoris/compare/v0.23.2...v0.24.0) (2027-01-02)


### ⚠ BREAKING CHANGES

* **goenvoy:** goenvoy.Registry returns the client types of github.com/plurano/goenvoy. Code that names these types has to import them from the new path.

### Features

* **db/migrate:** add an opt-in atomic step for PostgreSQL ([#1620](https://github.com/plurano/golusoris/issues/1620)) ([f33add3](https://github.com/plurano/golusoris/commit/f33add38e657913b5c0a2907f8560817788ec8d8))
* **scaffold:** pin Copier with a full hash lock ([#1791](https://github.com/plurano/golusoris/issues/1791)) ([652b386](https://github.com/plurano/golusoris/commit/652b386a6cfd930558b4fa196816bbeacadbca0d))


### Bug Fixes

* **cache/twotier:** fill L1 before the flight releases its waiters ([#1804](https://github.com/plurano/golusoris/issues/1804)) ([8d5ea1d](https://github.com/plurano/golusoris/commit/8d5ea1dd0109408b4f70f9a67dde2a3a874f7e3b))
* **ci:** install trainer image packages with uv ([#1816](https://github.com/plurano/golusoris/issues/1816)) ([55fec96](https://github.com/plurano/golusoris/commit/55fec96055ac617d2f954dc4a6f0ad9394ccc676))
* **ci:** report setup errors of the licence check ([#1838](https://github.com/plurano/golusoris/issues/1838)) ([98db3c8](https://github.com/plurano/golusoris/commit/98db3c8380b20cf1b51f9d57a536478b90ae2420))
* **ci:** skip git-ignored files in the licence check of a worktree ([#1817](https://github.com/plurano/golusoris/issues/1817)) ([e1b8159](https://github.com/plurano/golusoris/commit/e1b8159a6887f7825a59726ebd032a6b2a63d49f))
* **ci:** stop on any failing line of the tool pin file ([#1833](https://github.com/plurano/golusoris/issues/1833)) ([b38e089](https://github.com/plurano/golusoris/commit/b38e089a877d70aec268c400be0586fb9fef8e94))
* **ci:** wait longer between module download attempts ([#1848](https://github.com/plurano/golusoris/issues/1848)) ([9cd1c78](https://github.com/plurano/golusoris/commit/9cd1c788e903a9f7af69e1a0f45c2845aa053863))
* **deps:** update go modules (non-major) ([#1798](https://github.com/plurano/golusoris/issues/1798)) ([0ca3fcf](https://github.com/plurano/golusoris/commit/0ca3fcfceed379b80581d18cce30794306763111))
* **deps:** update go modules (non-major) ([#1845](https://github.com/plurano/golusoris/issues/1845)) ([acf4dff](https://github.com/plurano/golusoris/commit/acf4dffb685c3994d84ec5f3b36a07ed24ef4d09))
* **goenvoy:** record the goenvoy versions that go.mod uses ([#1847](https://github.com/plurano/golusoris/issues/1847)) ([abcb6dd](https://github.com/plurano/golusoris/commit/abcb6ddc74a8e0a4db53ded286a7658eda0a8055))
* **grpc:** log the address the server is bound to ([#1837](https://github.com/plurano/golusoris/issues/1837)) ([5c03209](https://github.com/plurano/golusoris/commit/5c03209e493ff591593d5a3c4c48e34b6bc82cfb))


### Performance

* **cache/twotier:** read L1 again when a late flight starts ([#1823](https://github.com/plurano/golusoris/issues/1823)) ([e7ebcc8](https://github.com/plurano/golusoris/commit/e7ebcc8e789e81ba2ff0fd17d5d6a2aa0feabec3))


### Code Refactoring

* **ci:** share the repeated steps of the reusable Go workflow ([#1821](https://github.com/plurano/golusoris/issues/1821)) ([40b9064](https://github.com/plurano/golusoris/commit/40b906402d47ac979e3d7e2f5a9c679bafb21ef9))
* **ci:** share the setup code of the lint gates ([#1824](https://github.com/plurano/golusoris/issues/1824)) ([4c4b938](https://github.com/plurano/golusoris/commit/4c4b93868811c8062a27eb1c7a1264ed22aec570))
* **cli:** share the bounded command runner of bump ([#1790](https://github.com/plurano/golusoris/issues/1790)) ([b522ef7](https://github.com/plurano/golusoris/commit/b522ef7be5026bcd7aab2df5c3b6a8bd0b2b99c8))
* **goenvoy:** use the goenvoy modules under plurano ([#1841](https://github.com/plurano/golusoris/issues/1841)) ([245dd48](https://github.com/plurano/golusoris/commit/245dd48da3828b09f142d337c79b3d83c7c44f2d))
* **webhooks:** run webhook and pgx retries on core/retry ([#1786](https://github.com/plurano/golusoris/issues/1786)) ([4ba88ee](https://github.com/plurano/golusoris/commit/4ba88ee7fa8e34074137f5ada4692efdef3e6a7b))

## [0.23.2](https://github.com/plurano/golusoris/compare/v0.23.1...v0.23.2) (2026-12-29)


### Bug Fixes

* **ci:** accept padded Content-Length and link the contributor guides ([#1781](https://github.com/plurano/golusoris/issues/1781)) ([48dd61f](https://github.com/plurano/golusoris/commit/48dd61f989652204e9aeda1c87b7aeda6553b70b))
* **ci:** scope portability builds to the full merge group ([#1785](https://github.com/plurano/golusoris/issues/1785)) ([fbb5580](https://github.com/plurano/golusoris/commit/fbb5580344e241a3b66c51268e89774b4eebda9c))
* **deps:** point the old module paths at their new home ([#1787](https://github.com/plurano/golusoris/issues/1787)) ([97964c8](https://github.com/plurano/golusoris/commit/97964c83181c5698f1dc2ad8969f954a96772ddf))

## [0.23.1](https://github.com/plurano/golusoris/compare/v0.23.0...v0.23.1) (2026-12-27)


### Bug Fixes

* **deps:** update go modules (non-major) ([#1719](https://github.com/plurano/golusoris/issues/1719)) ([69e6c1f](https://github.com/plurano/golusoris/commit/69e6c1f4eb5c684518df2fc64a0f7634136ea732))
* **deps:** update module github.com/chromedp/cdproto to v0.162.6 ([#1751](https://github.com/plurano/golusoris/issues/1751)) ([fa72b80](https://github.com/plurano/golusoris/commit/fa72b8006885f2251c0232b61642bd50d8c55c64))
* **deps:** update the Go modules of all packages ([#1772](https://github.com/plurano/golusoris/issues/1772)) ([55217ba](https://github.com/plurano/golusoris/commit/55217baebcf7d221250ac8323910f7005fbd0998))
* **storage:** keep a failed tus cleanup findable and share the retry loop ([#1744](https://github.com/plurano/golusoris/issues/1744)) ([5a389c7](https://github.com/plurano/golusoris/commit/5a389c7123553b43b8584cb741e308bda1f348ae))

## [0.23.0](https://github.com/plurano/golusoris/compare/v0.22.9...v0.23.0) (2026-12-26)


### ⚠ BREAKING CHANGES

* **core:** core/codec/yaml follows yaml v4.

### Bug Fixes

* **ci:** audit only the image a sidecar or trainer release pushes ([8e52f50](https://github.com/plurano/golusoris/commit/8e52f507bb42204e05888da8cfebd0245eb60d6b))
* **ci:** guard empty array expansions for Bash 3.2 nounset ([#1711](https://github.com/plurano/golusoris/issues/1711)) ([76aecd0](https://github.com/plurano/golusoris/commit/76aecd0af9cfba887a216e24867e5898283f56e3))
* **ci:** read pip-audit ignores from the OpenVEX file ([#1726](https://github.com/plurano/golusoris/issues/1726)) ([ebaef96](https://github.com/plurano/golusoris/commit/ebaef9603ca4a12286e1c1fe00c5cb3557d24407))
* **core:** move the YAML codec to go.yaml.in/yaml/v4 ([f85ecd6](https://github.com/plurano/golusoris/commit/f85ecd68e29bdec9bdff88e104d7167672e91fa7)), closes [#1698](https://github.com/plurano/golusoris/issues/1698)
* **deps:** update goenvoy modules ([#1731](https://github.com/plurano/golusoris/issues/1731)) ([d10bd1a](https://github.com/plurano/golusoris/commit/d10bd1abb44086464bfdb85cc3243768f4be5521))
* **deps:** update module github.com/chromedp/cdproto to v0.162.4 ([#1723](https://github.com/plurano/golusoris/issues/1723)) ([453a443](https://github.com/plurano/golusoris/commit/453a443d98d80eecba59804e517d6b8935a77997))
* **deps:** update the open Go module updates in one branch ([#1691](https://github.com/plurano/golusoris/issues/1691)) ([3e9b8f2](https://github.com/plurano/golusoris/commit/3e9b8f265c8efb5cbf6acc49cf9420cc797c808a))
* **robotics:** catch early interrupts and roll back failed starts ([#1687](https://github.com/plurano/golusoris/issues/1687)) ([8670f57](https://github.com/plurano/golusoris/commit/8670f5752e72e0334c89be279e45562c7c8bd9bd))
* **udev:** drain go-udev until it goes idle ([#1727](https://github.com/plurano/golusoris/issues/1727)) ([12a068d](https://github.com/plurano/golusoris/commit/12a068d51de1bf942d6bdf4eb8fea98b6f369e00)), closes [#1636](https://github.com/plurano/golusoris/issues/1636)


### Code Refactoring

* share repeated Python test and sidecar code ([b8fe7dc](https://github.com/plurano/golusoris/commit/b8fe7dc3a955c24714dcafb8e753c64506cc24f2))

## [0.22.9](https://github.com/plurano/golusoris/compare/v0.22.8...v0.22.9) (2026-12-21)


### Bug Fixes

* **deps:** update goenvoy modules ([#1720](https://github.com/plurano/golusoris/issues/1720)) ([1f64b48](https://github.com/plurano/golusoris/commit/1f64b48360e12bf77c5de76f464f09e62129999f))
* **migrate:** bound lock waits and repair interrupted concurrent index builds ([#1705](https://github.com/plurano/golusoris/issues/1705)) ([e2c2235](https://github.com/plurano/golusoris/commit/e2c2235329bcd535caac111be1f63850538a7a38))
* **release:** tag root-only release PRs ([#1708](https://github.com/plurano/golusoris/issues/1708)) ([#1708](https://github.com/plurano/golusoris/issues/1708)) ([d62b1e9](https://github.com/plurano/golusoris/commit/d62b1e92a3fff647e919e2cb5023d66d1ebefc0c))
* **renovate:** clear the three Mend lookup warnings ([#1702](https://github.com/plurano/golusoris/issues/1702)) ([#1702](https://github.com/plurano/golusoris/issues/1702)) ([cdeaaff](https://github.com/plurano/golusoris/commit/cdeaaffec98de0c6ec606aec66ea72b759484af2))

## [0.22.8](https://github.com/plurano/golusoris/compare/v0.22.7...v0.22.8) (2026-12-17)


### Bug Fixes

* **ai:** drop the lapsed filelock override from the trainer locks ([#1692](https://github.com/plurano/golusoris/issues/1692)) ([5b328a1](https://github.com/plurano/golusoris/commit/5b328a108e17b472fb0682f0dc21295b2c33f626))
* **ci:** extend the docstring coverage policy to Go functions ([#1629](https://github.com/plurano/golusoris/issues/1629)) ([a70faaf](https://github.com/plurano/golusoris/commit/a70faaf3499fcfdf9001db28ff42c74d886c88c5))
* **ci:** fetch every gosec build module inside the retry ([#1628](https://github.com/plurano/golusoris/issues/1628)) ([28165a3](https://github.com/plurano/golusoris/commit/28165a375a84c6179a261f97ae7fa4afd0d4af8f))
* **container:** send kms test-helper requests on a private transport ([01f9bb0](https://github.com/plurano/golusoris/commit/01f9bb01e53c1dcdb7cc10a1c11f6bdd391377bd))
* **deps:** update aws-sdk-go-v2 monorepo ([#1669](https://github.com/plurano/golusoris/issues/1669)) ([5defcc9](https://github.com/plurano/golusoris/commit/5defcc981242c77ed0773b6b4d4ad39a3e6446da))
* **deps:** update chromedp ([#1670](https://github.com/plurano/golusoris/issues/1670)) ([e675e0e](https://github.com/plurano/golusoris/commit/e675e0e1a32e5e5a45cc9ebf70f240b3831ac496))
* **deps:** update golang.org/x/exp digest to 2c960c7 ([#1642](https://github.com/plurano/golusoris/issues/1642)) ([c7d5f43](https://github.com/plurano/golusoris/commit/c7d5f43b503694d3f15bb04f162a02496acfca5d))
* **deps:** update module charm.land/bubbletea/v2 to v2.3.0 ([#1671](https://github.com/plurano/golusoris/issues/1671)) ([9f1c0ca](https://github.com/plurano/golusoris/commit/9f1c0caf022c161b2f010d8c4fe42934d03fe000))
* **deps:** update module cloud.google.com/go/storage to v1.71.1 ([#1649](https://github.com/plurano/golusoris/issues/1649)) ([6bae00d](https://github.com/plurano/golusoris/commit/6bae00d0792d18e7512834e3e665048a52dd2b54))
* **deps:** update module github.com/brianvoe/gofakeit/v7 to v7.18.12 ([#1650](https://github.com/plurano/golusoris/issues/1650)) ([6f99261](https://github.com/plurano/golusoris/commit/6f99261fa4f71419ec8f7111341e9904fcf7ec51))
* **deps:** update module github.com/getkin/kin-openapi to v0.154.0 ([#1673](https://github.com/plurano/golusoris/issues/1673)) ([f8327fb](https://github.com/plurano/golusoris/commit/f8327fb72a96c8395e7b7ce6cc645ac878a6b603))
* **deps:** update module github.com/go-openapi/runtime to v0.33.6 ([#1651](https://github.com/plurano/golusoris/issues/1651)) ([5db7c67](https://github.com/plurano/golusoris/commit/5db7c673919fb1d7bb070b98ca47a67c6c7e1589))
* **deps:** update module github.com/hajimehoshi/ebiten/v2 to v2.10.7 ([#1652](https://github.com/plurano/golusoris/issues/1652)) ([1a0e6a5](https://github.com/plurano/golusoris/commit/1a0e6a5923cf09dce1d42498dd7fef1701f3b67f))
* **deps:** update module github.com/moby/moby/api to v1.57.0 ([#1535](https://github.com/plurano/golusoris/issues/1535)) ([b33a6c3](https://github.com/plurano/golusoris/commit/b33a6c360a71e3cee8edc856f1de821a3ad30827))
* **deps:** update module github.com/nats-io/nkeys to v0.5.0 ([#1674](https://github.com/plurano/golusoris/issues/1674)) ([af511a7](https://github.com/plurano/golusoris/commit/af511a796336e80aa7065c847b36ddfc04ef8671))
* **deps:** update module github.com/onsi/ginkgo/v2 to v2.36.0 ([#1539](https://github.com/plurano/golusoris/issues/1539)) ([8b8e38c](https://github.com/plurano/golusoris/commit/8b8e38c4c1b893a27930dfd9204143c15cc0fa77))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.9.1 ([#1540](https://github.com/plurano/golusoris/issues/1540)) ([8b67c23](https://github.com/plurano/golusoris/commit/8b67c233031f5e282b73fb31c9e9e58544cf77f3))
* **deps:** update module github.com/pion/webrtc/v4 to v4.2.29 ([#1653](https://github.com/plurano/golusoris/issues/1653)) ([bb4d542](https://github.com/plurano/golusoris/commit/bb4d542f15321722bcbeec06dabc5faac5b82528))
* **deps:** update module github.com/pulumi/pulumi-aws/sdk/v7 to v7.56.0 ([#1545](https://github.com/plurano/golusoris/issues/1545)) ([fe8f09a](https://github.com/plurano/golusoris/commit/fe8f09a76906ab552aa9ed865134fcda2357e4b7))
* **deps:** update module github.com/sigstore/sigstore to v1.11.4 ([#1654](https://github.com/plurano/golusoris/issues/1654)) ([0c26da8](https://github.com/plurano/golusoris/commit/0c26da8c2070927f1ca646dbfcec6297f3289e97))
* **deps:** update module github.com/twmb/franz-go to v1.22.4 ([#1655](https://github.com/plurano/golusoris/issues/1655)) ([60bdbd8](https://github.com/plurano/golusoris/commit/60bdbd85b97fa55e2bf267c0da526fe710cd03c0))
* **fssnap:** bound CLI calls and keep warnings out of lists ([#1689](https://github.com/plurano/golusoris/issues/1689)) ([582ca6c](https://github.com/plurano/golusoris/commit/582ca6c816b5b48e5cdc40a032ccbe8aae8b37e0))
* **gpio:** report failed drivers and close partial opens ([#1688](https://github.com/plurano/golusoris/issues/1688)) ([81b1c71](https://github.com/plurano/golusoris/commit/81b1c71fa1e145bfc570d100ccc674e01c61dee4))
* **notify:** keep credential URLs out of request errors ([#1679](https://github.com/plurano/golusoris/issues/1679)) ([00e6b4e](https://github.com/plurano/golusoris/commit/00e6b4edad735095f8b3a526ae334eaa577dffa9))
* **pdf:** keep the launch timeout as the only start limit ([#1701](https://github.com/plurano/golusoris/issues/1701)) ([dbca47c](https://github.com/plurano/golusoris/commit/dbca47c1835410fc085debac8bbc579d04af4d09)), closes [#1670](https://github.com/plurano/golusoris/issues/1670)
* **udev:** release go-udev under backpressure and bound cleanup ([#1686](https://github.com/plurano/golusoris/issues/1686)) ([389e689](https://github.com/plurano/golusoris/commit/389e68966fd99731a8c4cd6b96fa1cff42ec36fd))

## [0.22.7](https://github.com/plurano/golusoris/compare/v0.22.6...v0.22.7) (2026-12-13)


### Bug Fixes

* **ci:** renew the pact exception and audit tiny trainer locks ([#1624](https://github.com/plurano/golusoris/issues/1624)) ([d214a9f](https://github.com/plurano/golusoris/commit/d214a9f4bdd9a1f2c823b3774f67531f95be415c))
* **deps:** move to Go 1.27.5 and x/net v0.64.0, renew the pact apicompat exception ([#1637](https://github.com/plurano/golusoris/issues/1637)) ([69d844f](https://github.com/plurano/golusoris/commit/69d844f9e1677ef00b7ebcb96527af20bf941942))
* **storage:** sign emulator URLs with a 3072-bit key ([#1638](https://github.com/plurano/golusoris/issues/1638)) ([53f79ec](https://github.com/plurano/golusoris/commit/53f79ec3ea9771d6258ebdb0e985c9ba5cfbec4c))
* **udev:** free go-udev's sender after cancel and cover the monitor ([#1635](https://github.com/plurano/golusoris/issues/1635)) ([d71ca85](https://github.com/plurano/golusoris/commit/d71ca855b203357abc06728a7a71f861535b5bf2))

## [0.22.6](https://github.com/plurano/golusoris/compare/v0.22.5...v0.22.6) (2026-11-30)


### Bug Fixes

* **httpcache:** reuse a response published after a late cache miss ([#1615](https://github.com/plurano/golusoris/issues/1615)) ([0c9c714](https://github.com/plurano/golusoris/commit/0c9c7142e4dbf00ddf7275f9a46ba295e7857708))

## [0.22.5](https://github.com/plurano/golusoris/compare/v0.22.4...v0.22.5) (2026-11-30)


### Bug Fixes

* **cache/twotier:** run L2 calls outside the store lock ([#1607](https://github.com/plurano/golusoris/issues/1607)) ([d3587a1](https://github.com/plurano/golusoris/commit/d3587a1111813a9740c288d7dce76eb991e64cf5)), closes [#1606](https://github.com/plurano/golusoris/issues/1606)
* **ci:** move a trainer lock cutoff when Renovate bumps its pins ([#1600](https://github.com/plurano/golusoris/issues/1600)) ([8f099ee](https://github.com/plurano/golusoris/commit/8f099eeca8f1c4d473da4ac51dc6054ae2cbfd6c))
* **ci:** name failing tests in the fault-recovery scan log ([#1601](https://github.com/plurano/golusoris/issues/1601)) ([757b1e1](https://github.com/plurano/golusoris/commit/757b1e16aee667d85e811cabbb474a8ae103ba7b))
* **ci:** read module sum pins the way bash and Make do ([#1599](https://github.com/plurano/golusoris/issues/1599)) ([2c5ca33](https://github.com/plurano/golusoris/commit/2c5ca33b586cd593318c3d7db0783f1559635ea9))
* **ci:** recompute release checksum pins when Renovate bumps a version ([#1604](https://github.com/plurano/golusoris/issues/1604)) ([865cce6](https://github.com/plurano/golusoris/commit/865cce6d557f45c0c30a6a30422d0165fab55b6b))
* **ci:** regenerate Go module sums pinned in tool-versions.env ([#1596](https://github.com/plurano/golusoris/issues/1596)) ([72f560e](https://github.com/plurano/golusoris/commit/72f560ebe9a3c4405e716fbf67a2fe49814e6e49))
* **db/migrate:** leave a newer clean database alone in Up ([#1618](https://github.com/plurano/golusoris/issues/1618)) ([6bcbad3](https://github.com/plurano/golusoris/commit/6bcbad3c45569fa2dbfa3ed18597a20513e77621))
* **deps:** update chromedp ([#1523](https://github.com/plurano/golusoris/issues/1523)) ([5394d63](https://github.com/plurano/golusoris/commit/5394d63030841a44840040ab54b62015c66fb679))
* **deps:** update module charm.land/bubbletea/v2 to v2.1.2 ([#1484](https://github.com/plurano/golusoris/issues/1484)) ([84e8f30](https://github.com/plurano/golusoris/commit/84e8f30d97cbed8d82c5247bc2874d4d93468880))
* **deps:** update module cloud.google.com/go/storage to v1.71.0 ([#1524](https://github.com/plurano/golusoris/issues/1524)) ([9e73c1c](https://github.com/plurano/golusoris/commit/9e73c1ccba5a9a4fd8bd96302ca2a7b0a592362d))
* **deps:** update module github.com/bojanz/currency to v1.5.1 ([#1486](https://github.com/plurano/golusoris/issues/1486)) ([867eb0f](https://github.com/plurano/golusoris/commit/867eb0fb8303ed512c08dbd24056a31d359cfaaf))
* **deps:** update module github.com/brianvoe/gofakeit/v7 to v7.18.7 ([#1487](https://github.com/plurano/golusoris/issues/1487)) ([c7729d7](https://github.com/plurano/golusoris/commit/c7729d7609b9d6f11436c992097eae997a000b9a))
* **deps:** update module github.com/emersion/go-smtp to v0.26.0 ([#1526](https://github.com/plurano/golusoris/issues/1526)) ([fe09454](https://github.com/plurano/golusoris/commit/fe09454d84f8dfc6012793cb1ea3886d2e0630f5))
* **deps:** update module github.com/fxamacker/cbor/v2 to v2.10.0 ([#1527](https://github.com/plurano/golusoris/issues/1527)) ([78593bc](https://github.com/plurano/golusoris/commit/78593bc519aacc20c848a2d5e99e84c5b277dd06))
* **deps:** update module github.com/getkin/kin-openapi to v0.153.0 ([#1528](https://github.com/plurano/golusoris/issues/1528)) ([9fcef2f](https://github.com/plurano/golusoris/commit/9fcef2f64bf4048ee6a696e01f5a39ea25c402db))
* **deps:** update module github.com/golusoris/goenvoy/arr/sonarr to v1.6.2 ([#1529](https://github.com/plurano/golusoris/issues/1529)) ([4a57a75](https://github.com/plurano/golusoris/commit/4a57a7503ff0d1211ebb07e92972895bb4030133))
* **deps:** update module github.com/golusoris/goenvoy/arr/v2 to v2.6.3 ([#1489](https://github.com/plurano/golusoris/issues/1489)) ([1d2fe63](https://github.com/plurano/golusoris/commit/1d2fe6301b0bff66534f42347ebea16bb081d026))
* **deps:** update module github.com/golusoris/goenvoy/metadata to v1.4.5 ([#1490](https://github.com/plurano/golusoris/issues/1490)) ([e6b48c4](https://github.com/plurano/golusoris/commit/e6b48c4fcf930a49ff7a7a933fea9abff56a2279))
* **deps:** update module github.com/golusoris/goenvoy/metadata/anime/anilist to v1.3.7 ([#1491](https://github.com/plurano/golusoris/issues/1491)) ([9c958da](https://github.com/plurano/golusoris/commit/9c958dac4738b8954b6a0cf5d11bfa9c4c2aa73e))
* **deps:** update module github.com/golusoris/goenvoy/metadata/tracking/trakt to v1.3.9 ([#1492](https://github.com/plurano/golusoris/issues/1492)) ([3c94e58](https://github.com/plurano/golusoris/commit/3c94e588296602bb366fb51dd568fcc0ad8dba7f))
* **deps:** update module github.com/golusoris/goenvoy/metadata/video/tmdb to v1.3.6 ([#1493](https://github.com/plurano/golusoris/issues/1493)) ([5c9176a](https://github.com/plurano/golusoris/commit/5c9176a245f2a9dbca3d14211226a2cfd7589701))
* **deps:** update module github.com/grafana/pyroscope-go to v1.5.0 ([#1530](https://github.com/plurano/golusoris/issues/1530)) ([27a8269](https://github.com/plurano/golusoris/commit/27a82691b33d87064d8a5a2ac1f3c12f9f0689b0))
* **deps:** update module github.com/hajimehoshi/ebiten/v2 to v2.10.6 ([#1494](https://github.com/plurano/golusoris/issues/1494)) ([541f437](https://github.com/plurano/golusoris/commit/541f4375033e8784a281fa90dd274ca504178023))
* **deps:** update module github.com/hekmon/transmissionrpc/v3 to v3.1.0 ([#1531](https://github.com/plurano/golusoris/issues/1531)) ([ad7f580](https://github.com/plurano/golusoris/commit/ad7f580171c06bf021ef7d9e47b4d48b18da1582))
* **deps:** update module github.com/nats-io/nkeys to v0.4.17 ([#1495](https://github.com/plurano/golusoris/issues/1495)) ([5769216](https://github.com/plurano/golusoris/commit/5769216140fea6590f4d62e424358664557401eb))
* **deps:** update module github.com/pion/webrtc/v4 to v4.2.27 ([#1496](https://github.com/plurano/golusoris/issues/1496)) ([2d4cc39](https://github.com/plurano/golusoris/commit/2d4cc39d2d0e447a42b323191775ad90dd315b1b))
* **deps:** update module github.com/twmb/franz-go to v1.22.3 ([#1499](https://github.com/plurano/golusoris/issues/1499)) ([8b83c28](https://github.com/plurano/golusoris/commit/8b83c280035edb288123071d90f2a398cc6219e2))
* **deps:** update module github.com/wneessen/go-mail to v0.8.2 ([#1500](https://github.com/plurano/golusoris/issues/1500)) ([c816a42](https://github.com/plurano/golusoris/commit/c816a423c703d9e00ae313bc32e1abe43f371a8e))
* **deps:** update module github.com/yuin/goldmark/v2 to v2.1.16 ([#1501](https://github.com/plurano/golusoris/issues/1501)) ([2e51ad3](https://github.com/plurano/golusoris/commit/2e51ad304e1aed6b8314ff9c9fdf7e229402cb77))
* **deps:** update module go.yaml.in/yaml/v3 to v3.0.6 ([#1502](https://github.com/plurano/golusoris/issues/1502)) ([3beccb1](https://github.com/plurano/golusoris/commit/3beccb12858227f2dff8548012540c547094aa83))
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.3 ([#1503](https://github.com/plurano/golusoris/issues/1503)) ([d6397fc](https://github.com/plurano/golusoris/commit/d6397fc4b4dcb1d12a020f2553278b095396c8e5))
* **web3/evm:** move gorilla/websocket past GO-2026-6278 ([#1595](https://github.com/plurano/golusoris/issues/1595)) ([a2a17b5](https://github.com/plurano/golusoris/commit/a2a17b5e845b5b3ef68bdd1e1ab494cdc88df55c))


### Code Refactoring

* **markdown:** build goldmark extensions with their constructors ([#1603](https://github.com/plurano/golusoris/issues/1603)) ([c9e47d9](https://github.com/plurano/golusoris/commit/c9e47d9b9dd74d321e53a52dbd1443ebf51fb2d6))

## [0.22.4](https://github.com/plurano/golusoris/compare/v0.22.3...v0.22.4) (2026-11-23)


### Bug Fixes

* **agents:** add the missing blank line under the persona command heading ([#1586](https://github.com/plurano/golusoris/issues/1586)) ([aa609dc](https://github.com/plurano/golusoris/commit/aa609dc50211740800d3b32b7240734ee7f8da96))
* **cache/singleflight:** join the running callback when a canceled caller leaves ([#1591](https://github.com/plurano/golusoris/issues/1591)) ([223b791](https://github.com/plurano/golusoris/commit/223b7917c5d86f77d2ace6b946afb922070b6619)), closes [#1590](https://github.com/plurano/golusoris/issues/1590)
* **ci:** hold the pipe test's grandchild until the test releases it ([#1574](https://github.com/plurano/golusoris/issues/1574)) ([4a1a87e](https://github.com/plurano/golusoris/commit/4a1a87e7aa87daf86c1529d4e29865f3ba309657))
* **ci:** retry module downloads before the portability phases ([#1577](https://github.com/plurano/golusoris/issues/1577)) ([37261a3](https://github.com/plurano/golusoris/commit/37261a353df91a9474b1e37f583bd87c5dffa6a0))
* **ci:** scope the recovered-fault scan to the pull request diff ([#1583](https://github.com/plurano/golusoris/issues/1583)) ([b1b630d](https://github.com/plurano/golusoris/commit/b1b630d65e53836bd0962291aecae7f2257d38c1)), closes [#839](https://github.com/plurano/golusoris/issues/839)
* **deps:** update aws-sdk-go-v2 monorepo ([#1483](https://github.com/plurano/golusoris/issues/1483)) ([613ec2a](https://github.com/plurano/golusoris/commit/613ec2aa6bd891609457c0f30797c84c875154f8))
* **deps:** update azure-sdk-for-go monorepo ([#1522](https://github.com/plurano/golusoris/issues/1522)) ([7016bcc](https://github.com/plurano/golusoris/commit/7016bccb793f67cb0c239654b9807f24d60ef17b))
* **deps:** update golang.org/x/exp digest to b15d094 ([#1468](https://github.com/plurano/golusoris/issues/1468)) ([fff3dec](https://github.com/plurano/golusoris/commit/fff3decc7f08129df5c0534e03005e191aa91851))
* **deps:** update module github.com/clickhouse/clickhouse-go/v2 to v2.51.0 ([#1525](https://github.com/plurano/golusoris/issues/1525)) ([61d7390](https://github.com/plurano/golusoris/commit/61d739076346efc840538dee45f7a0be8c7686d1))
* **deps:** update module github.com/go-openapi/runtime to v0.33.5 ([#1488](https://github.com/plurano/golusoris/issues/1488)) ([5e8fd00](https://github.com/plurano/golusoris/commit/5e8fd00d1197d64272cc72620a73d5a9538faf2f))
* **deps:** update module github.com/jackc/pgx/v5 to v5.13.0 ([#1532](https://github.com/plurano/golusoris/issues/1532)) ([7dca0c4](https://github.com/plurano/golusoris/commit/7dca0c4556738d6caa0b551f251b322fc5e2cbb1))
* **deps:** update module github.com/redis/rueidis to v1.0.80 ([#1497](https://github.com/plurano/golusoris/issues/1497)) ([938cfca](https://github.com/plurano/golusoris/commit/938cfca2c61006753ca88d0ba859986a9e65d68a))
* **deps:** update module github.com/sigstore/sigstore to v1.11.3 ([#1498](https://github.com/plurano/golusoris/issues/1498)) ([7760827](https://github.com/plurano/golusoris/commit/7760827001227aaf4b69361a34095ab35f42f5a7))
* **renovate:** tidy every module that replaces the root after a Go update ([#1576](https://github.com/plurano/golusoris/issues/1576)) ([c3f998b](https://github.com/plurano/golusoris/commit/c3f998ba51a41ab4ef6d1ab592a4d1d0ad584b2a))
* **skills:** restore finishing-a-development-branch and check SKILL.md frontmatter ([6702270](https://github.com/plurano/golusoris/commit/670227076821cc1402a18f4d31e21e34e622fddf)), closes [#1578](https://github.com/plurano/golusoris/issues/1578)

## [0.22.3](https://github.com/plurano/golusoris/compare/v0.22.2...v0.22.3) (2026-11-21)


### Bug Fixes

* **ci:** ignore the parser binary and fail on new build output ([#1470](https://github.com/plurano/golusoris/issues/1470)) ([220cc46](https://github.com/plurano/golusoris/commit/220cc463e9126582c7105d57d3b18cea2088291b)), closes [#1456](https://github.com/plurano/golusoris/issues/1456)
* **ci:** let a late release pull request run pass with a notice ([#1562](https://github.com/plurano/golusoris/issues/1562)) ([604bda3](https://github.com/plurano/golusoris/commit/604bda3a2997f9347f3be7f58359109bbd7fb57f))


### Code Refactoring

* **ci:** fold seven scripts/ci clone groups ([#1567](https://github.com/plurano/golusoris/issues/1567)) ([3439985](https://github.com/plurano/golusoris/commit/343998550b3de39b0b00685723138f611495024b))

## [0.22.2](https://github.com/golusoris/golusoris/compare/v0.22.1...v0.22.2) (2026-11-17)


### Bug Fixes

* **ci:** retry transient GitHub API errors in the Windows panic rescan ([#1471](https://github.com/golusoris/golusoris/issues/1471)) ([12eeed2](https://github.com/golusoris/golusoris/commit/12eeed25ebadd4ae6faf84b448f2674cd23af34b))
* **ci:** tell release-depth tag listing and merge-base errors apart ([13300ad](https://github.com/golusoris/golusoris/commit/13300ad7c2795c38a1593e9eaad528e807a64ed4)), closes [#1454](https://github.com/golusoris/golusoris/issues/1454)
* **db/migrate:** wait for a late database before the migrator opens ([#1472](https://github.com/golusoris/golusoris/issues/1472)) ([e89635f](https://github.com/golusoris/golusoris/commit/e89635fc31182e9f4a918ed03b1ebea9d46d116e))
* **deps:** update github.com/jackc/pglogrepl digest to d50336b ([#1451](https://github.com/golusoris/golusoris/issues/1451)) ([b0e0d46](https://github.com/golusoris/golusoris/commit/b0e0d464540c9c9bbc54d6d3aa09749a66a5c333))
* **pdf:** fail fast when the launch budget is already spent ([614ace7](https://github.com/golusoris/golusoris/commit/614ace70b42e3d0fd65616123b5f35eddb62d835))

## [0.22.1](https://github.com/golusoris/golusoris/compare/v0.22.0...v0.22.1) (2026-11-15)


### Bug Fixes

* **deps:** update aws-sdk-go-v2 monorepo ([#1421](https://github.com/golusoris/golusoris/issues/1421)) ([bec5d8a](https://github.com/golusoris/golusoris/commit/bec5d8af19556e32a9fd5b42f069ea28fec7b840))
* **deps:** update module cloud.google.com/go/pubsub/v2 to v2.9.0 ([#1423](https://github.com/golusoris/golusoris/issues/1423)) ([0954f4e](https://github.com/golusoris/golusoris/commit/0954f4e6e163a21053a84d4c9d18e118ef191d04))
* **httpx/client:** redact secret query values in traced url.full ([#1445](https://github.com/golusoris/golusoris/issues/1445)) ([256777c](https://github.com/golusoris/golusoris/commit/256777ceaaf9e22e736ad7174d85e1a3e5136a2b)), closes [#1427](https://github.com/golusoris/golusoris/issues/1427)

## [0.22.0](https://github.com/golusoris/golusoris/compare/v0.21.0...v0.22.0) (2026-11-15)


### Features

* **cache/singleflight:** add DoCancelable so a caller can leave a shared flight ([665afd7](https://github.com/golusoris/golusoris/commit/665afd7f9397ec3761bfc0c93623480a5f2686b8))
* **ci:** multi-arch OCI images (amd64 + arm64) ([#1362](https://github.com/golusoris/golusoris/issues/1362)) ([2cde5c4](https://github.com/golusoris/golusoris/commit/2cde5c4c626ddf07631f5676b593852ce18247c0))
* **httpx/httpcache:** add outbound HTTP response cache transport ([665afd7](https://github.com/golusoris/golusoris/commit/665afd7f9397ec3761bfc0c93623480a5f2686b8))
* **httpx/ratelimit:** add per-host outbound rate-limit transport ([665afd7](https://github.com/golusoris/golusoris/commit/665afd7f9397ec3761bfc0c93623480a5f2686b8))


### Bug Fixes

* address review findings from merged and closed PRs ([#1361](https://github.com/golusoris/golusoris/issues/1361)) ([2127ec5](https://github.com/golusoris/golusoris/commit/2127ec5d0add1c124128a3d8e161a15cbd451b58))
* **changelog:** limit 0.21.0 to its own range and refuse re-listed releases ([#1336](https://github.com/golusoris/golusoris/issues/1336)) ([7c0d8f8](https://github.com/golusoris/golusoris/commit/7c0d8f8a74753a35c7e874505c0bdf68b30c281f))
* **ci:** cache and retry the Pact FFI download ([#1374](https://github.com/golusoris/golusoris/issues/1374)) ([fef3d2b](https://github.com/golusoris/golusoris/commit/fef3d2bdb9be7ad8724ec73bad01f65578e0e70c))
* **ci:** list policy inputs through git so nested worktrees stay out ([#1366](https://github.com/golusoris/golusoris/issues/1366)) ([c945001](https://github.com/golusoris/golusoris/commit/c945001d0bbe077b462ea8dc0422d8cf66df1238))
* **ci:** read pipe output fully and retry module downloads ([#1379](https://github.com/golusoris/golusoris/issues/1379)) ([81f98b0](https://github.com/golusoris/golusoris/commit/81f98b0cf09cd1237e8e6f3a1cfc1dd3e7546b3e))
* **ci:** read release tool versions from one source ([#1383](https://github.com/golusoris/golusoris/issues/1383)) ([52e17b4](https://github.com/golusoris/golusoris/commit/52e17b4bdaebab320fddc588195e40e9ce07d3c0))
* **ci:** refuse a Go version govulncheck cannot parse ([#1415](https://github.com/golusoris/golusoris/issues/1415)) ([91c3f26](https://github.com/golusoris/golusoris/commit/91c3f266c29785ccbacc8c7f40295810a3d065b8))
* **ci:** rerun draft-gated workflows when a PR is marked ready ([#1376](https://github.com/golusoris/golusoris/issues/1376)) ([f250f90](https://github.com/golusoris/golusoris/commit/f250f909b4637cd4c2e5d2e87d4e06a37cb3473e))
* **db/migrate:** run Up at start when auto is set, with no consumer ([#1335](https://github.com/golusoris/golusoris/issues/1335)) ([94f3ad0](https://github.com/golusoris/golusoris/commit/94f3ad097cace79cb959111648d7c27b496b6a18)), closes [#1330](https://github.com/golusoris/golusoris/issues/1330)
* **deps:** move to Go 1.27.4 for the net/http advisory GO-2026-6859 ([#1410](https://github.com/golusoris/golusoris/issues/1410)) ([c297e2a](https://github.com/golusoris/golusoris/commit/c297e2a6941fc7432206e60a3c0c25d49668c725))
* **deps:** update aws-sdk-go-v2 monorepo ([#1316](https://github.com/golusoris/golusoris/issues/1316)) ([fabbbed](https://github.com/golusoris/golusoris/commit/fabbbedcc66332b8ea8bbca3c40c3fb36df88b0a))
* **deps:** update module cloud.google.com/go/auth to v0.24.3 ([#1422](https://github.com/golusoris/golusoris/issues/1422)) ([ecac37f](https://github.com/golusoris/golusoris/commit/ecac37fdefb4d1e4ce6531152175340ac9eb15ca))
* **deps:** update module github.com/go-playground/validator/v10 to v10.30.6 ([#1322](https://github.com/golusoris/golusoris/issues/1322)) ([5131202](https://github.com/golusoris/golusoris/commit/513120216d405651e6968aa2051150ff53101e09))
* **deps:** update module github.com/xuri/excelize/v2 to v2.11.1 [security] ([#1416](https://github.com/golusoris/golusoris/issues/1416)) ([a8ea39d](https://github.com/golusoris/golusoris/commit/a8ea39d498bba5d8c57bd27a7ee966b48127b9f3))
* **deps:** update module golang.org/x/crypto to v0.59.0 [security] ([#1414](https://github.com/golusoris/golusoris/issues/1414)) ([e2cf7b7](https://github.com/golusoris/golusoris/commit/e2cf7b742699f214753d5b605e8c7a4edfd62f5a))
* **hooks:** run the pinned ShellCheck gate on changed shell scripts ([#1387](https://github.com/golusoris/golusoris/issues/1387)) ([82bf049](https://github.com/golusoris/golusoris/commit/82bf049e749d1233ff37d21f516b8aafa5942975))
* **pdf:** widen post-deadline reap margin for macOS Intel ([#1360](https://github.com/golusoris/golusoris/issues/1360)) ([97756e9](https://github.com/golusoris/golusoris/commit/97756e9ca1c5e870a7706eccb8e607be768c97d0))
* **renovate:** keep Go security fixes for pseudo-version requirements ([#1408](https://github.com/golusoris/golusoris/issues/1408)) ([66bff9c](https://github.com/golusoris/golusoris/commit/66bff9c812b2da632c6eb2b6f26a9922b5d1eef9))
* **test:** pass explicit timeouts to Python subprocess calls ([#1378](https://github.com/golusoris/golusoris/issues/1378)) ([6bfa0f2](https://github.com/golusoris/golusoris/commit/6bfa0f253bc2469cc01d1f6cdac3881f6f1cb21a))


### Code Refactoring

* **ci:** share policy-test helpers in scripts/ci/lib ([#1380](https://github.com/golusoris/golusoris/issues/1380)) ([ed0b21b](https://github.com/golusoris/golusoris/commit/ed0b21b25ef6f9800c63764b6faac3f309a586c4))
* **ci:** share the gitea security gate sequence ([#1368](https://github.com/golusoris/golusoris/issues/1368)) ([7c16109](https://github.com/golusoris/golusoris/commit/7c1610984bf8dfb7cb8199aa987a166287a26277))
* **ci:** use the shared expect_failure_matching in four policy suites ([#1385](https://github.com/golusoris/golusoris/issues/1385)) ([d2a8620](https://github.com/golusoris/golusoris/commit/d2a86203bbf27d1edcb10c7f61578a2b8f41e06f))

## [0.21.0](https://github.com/golusoris/golusoris/compare/v0.20.0...v0.21.0) (2026-11-06)


### ⚠ BREAKING CHANGES

* **ai/tiny:** gemma.DefaultImage and litert.DefaultImage are removed.

### Bug Fixes

* **ai/tiny:** prove the LiteRT label mapping and document the sidecar deployment ([#1324](https://github.com/golusoris/golusoris/issues/1324)) ([895e0ec](https://github.com/golusoris/golusoris/commit/895e0eccc0d68b5afb1860992c52388c2fcfa370))
* **ai/tiny:** remove the mutable trainer image constants ([#1258](https://github.com/golusoris/golusoris/issues/1258)) ([47359ce](https://github.com/golusoris/golusoris/commit/47359ce8e8d5157ff86b859e70e10f93b39fc2fe))
* **auth/oauth2server:** add RFC 9207 iss and client_secret_basic ([#1220](https://github.com/golusoris/golusoris/issues/1220)) ([f1e240a](https://github.com/golusoris/golusoris/commit/f1e240a5ff84340ceb332f8aceeca669ef2b19cf)), closes [#1195](https://github.com/golusoris/golusoris/issues/1195)
* **ci:** accept the engine's event-number concurrency key and drop expired exceptions ([#1115](https://github.com/golusoris/golusoris/issues/1115)) ([945a386](https://github.com/golusoris/golusoris/commit/945a38685de2b92235b39476110ae0c5583ab4b5))
* **ci:** derive tiny image repositories from the repository owner ([#1211](https://github.com/golusoris/golusoris/issues/1211)) ([2e79353](https://github.com/golusoris/golusoris/commit/2e79353aaf191fe2d55640640bc9ca4fe1c858e8))
* **ci:** derive trainer lock Python versions from the Dockerfiles ([#1208](https://github.com/golusoris/golusoris/issues/1208)) ([686e6a1](https://github.com/golusoris/golusoris/commit/686e6a1c2b200ffc9721a373a39e9c772ffd40ff))
* **ci:** keep reusable ci-go tool defaults on the repository pins ([#1199](https://github.com/golusoris/golusoris/issues/1199)) ([3463612](https://github.com/golusoris/golusoris/commit/34636121f6400d24ff87413fb2b3aa4991ac0e83)), closes [#1176](https://github.com/golusoris/golusoris/issues/1176)
* **ci:** read go.mod through the go command instead of line splitting ([#1204](https://github.com/golusoris/golusoris/issues/1204)) ([d92f8a7](https://github.com/golusoris/golusoris/commit/d92f8a73e13ce6b621a830a21713f9e401b62aef))
* **ci:** retry when release-please reports a pull request not yet listed ([#1265](https://github.com/golusoris/golusoris/issues/1265)) ([764ddca](https://github.com/golusoris/golusoris/commit/764ddca8c319f0fbccb5f774f953bee5b00ece3b))
* **deps:** update aws-sdk-go-v2 monorepo ([#1244](https://github.com/golusoris/golusoris/issues/1244)) ([7046eba](https://github.com/golusoris/golusoris/commit/7046ebaed8db5c3a51cebf9b51627a9b612d385e))
* **deps:** update aws-sdk-go-v2 monorepo ([#1268](https://github.com/golusoris/golusoris/issues/1268)) ([69f6aac](https://github.com/golusoris/golusoris/commit/69f6aac943a03ab9d0d27fcd7b813687d2b46c4f))
* **deps:** update github.com/golusoris/golusoris/container/registry digest to 35b3ad2 ([#1114](https://github.com/golusoris/golusoris/issues/1114)) ([72dafb2](https://github.com/golusoris/golusoris/commit/72dafb24b95f9847ed88cd0bedf67feb922037f9))
* **deps:** update github.com/golusoris/golusoris/container/registry digest to 72dafb2 ([#1139](https://github.com/golusoris/golusoris/issues/1139)) ([c51a961](https://github.com/golusoris/golusoris/commit/c51a961ecc54d05ad58cdc69157703884dd8a48c))
* **deps:** update github.com/golusoris/golusoris/container/registry digest to 7aa9db9 ([#1153](https://github.com/golusoris/golusoris/issues/1153)) ([b718725](https://github.com/golusoris/golusoris/commit/b718725e8bdd6c06debdae29c552e3711b49bbd4))
* **deps:** update github.com/golusoris/golusoris/container/registry digest to c51a961 ([#1149](https://github.com/golusoris/golusoris/issues/1149)) ([fc8cf7a](https://github.com/golusoris/golusoris/commit/fc8cf7affdf467c5936d30228f28acef9378da45))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 0e3083d ([#1152](https://github.com/golusoris/golusoris/issues/1152)) ([433e77b](https://github.com/golusoris/golusoris/commit/433e77bdf9000870004cec76fbf8364f057f2012))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 0ecca54 ([#1164](https://github.com/golusoris/golusoris/issues/1164)) ([2227795](https://github.com/golusoris/golusoris/commit/222779542876b90fe64c3e9f2eecde77fd165af1))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 2227795 ([#1170](https://github.com/golusoris/golusoris/issues/1170)) ([5441f9e](https://github.com/golusoris/golusoris/commit/5441f9e424e0f1d0a8ca4ad2e285e4b2e9415f84))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 26a7314 ([#1238](https://github.com/golusoris/golusoris/issues/1238)) ([97609c5](https://github.com/golusoris/golusoris/commit/97609c53807e18ae47ee348271afc8a0b70e3405))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 433e77b ([#1154](https://github.com/golusoris/golusoris/issues/1154)) ([67d8cb8](https://github.com/golusoris/golusoris/commit/67d8cb88c01c5c24e4c34b46ede073caa50e75c5))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 4b802bb ([#1159](https://github.com/golusoris/golusoris/issues/1159)) ([0ecca54](https://github.com/golusoris/golusoris/commit/0ecca54ec2ae69900320d90cbf088cd61dc0d4b7))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 7aa9db9 ([#1229](https://github.com/golusoris/golusoris/issues/1229)) ([174b3a7](https://github.com/golusoris/golusoris/commit/174b3a76345e07a30b36c6aabcc3c4a7396dcaee))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 7ef7181 ([#1237](https://github.com/golusoris/golusoris/issues/1237)) ([26a7314](https://github.com/golusoris/golusoris/commit/26a731438caba93ce340c5b003d1e1f35daab3a4))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 945a386 ([#1117](https://github.com/golusoris/golusoris/issues/1117)) ([c004a24](https://github.com/golusoris/golusoris/commit/c004a24f600786257e6b685e00d54b1b08e43edc))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to ae79d98 ([#1156](https://github.com/golusoris/golusoris/issues/1156)) ([f1a7728](https://github.com/golusoris/golusoris/commit/f1a772824b6960905ee7c606c83ff12ac82bad7b))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to c004a24 ([#1133](https://github.com/golusoris/golusoris/issues/1133)) ([45624d6](https://github.com/golusoris/golusoris/commit/45624d6a8c9ca9dfdfcfff727150beccebf823fd))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to c313814 ([#1231](https://github.com/golusoris/golusoris/issues/1231)) ([d3120d8](https://github.com/golusoris/golusoris/commit/d3120d84bd8ba9a24116143b566115a4b2b064c5))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to c54bbb6 ([#1118](https://github.com/golusoris/golusoris/issues/1118)) ([22fc429](https://github.com/golusoris/golusoris/commit/22fc429d8d50d22cb1bc1bea1e108d925bc74b7b))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to d3120d8 ([#1233](https://github.com/golusoris/golusoris/issues/1233)) ([eea92eb](https://github.com/golusoris/golusoris/commit/eea92eb90734da33a90aa064e3c13085367f4c05))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to eea92eb ([#1236](https://github.com/golusoris/golusoris/issues/1236)) ([3181ff0](https://github.com/golusoris/golusoris/commit/3181ff0b3a96d7da12539b6a3358a568abd1d4ad))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to f1e240a ([#1171](https://github.com/golusoris/golusoris/issues/1171)) ([06c18a4](https://github.com/golusoris/golusoris/commit/06c18a4631229610125223cbc2355bad68fb15bb))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to fded328 ([#1161](https://github.com/golusoris/golusoris/issues/1161)) ([5880608](https://github.com/golusoris/golusoris/commit/5880608553edd7e4684542a5c38f53a76e6c70ed))
* **deps:** update kubernetes monorepo to v0.37.2 ([#1269](https://github.com/golusoris/golusoris/issues/1269)) ([606bcab](https://github.com/golusoris/golusoris/commit/606bcab7611a6ab331aa4ecd5e1f89419bc71060))
* **deps:** update module charm.land/bubbletea/v2 to v2.1.1 ([#1271](https://github.com/golusoris/golusoris/issues/1271)) ([c9b2328](https://github.com/golusoris/golusoris/commit/c9b232810aa2fd5364d1e4c8abf180d3f3dd81d0))
* **deps:** update module cloud.google.com/go/auth to v0.24.2 ([#1272](https://github.com/golusoris/golusoris/issues/1272)) ([40d730f](https://github.com/golusoris/golusoris/commit/40d730f3020a4fd4c1817f401a2bdbecf659c900))
* **deps:** update module cloud.google.com/go/pubsub/v2 to v2.8.0 ([#1300](https://github.com/golusoris/golusoris/issues/1300)) ([b5c3271](https://github.com/golusoris/golusoris/commit/b5c3271292d14d07879ebc86e6a7aa435ff01141))
* **deps:** update module github.com/aws/smithy-go to v1.28.7 ([#1098](https://github.com/golusoris/golusoris/issues/1098)) ([35a842d](https://github.com/golusoris/golusoris/commit/35a842d38c8e1ad02dc55e218ec0f7fda17c4b29))
* **deps:** update module github.com/brianvoe/gofakeit/v7 to v7.18.1 ([#1246](https://github.com/golusoris/golusoris/issues/1246)) ([a371f37](https://github.com/golusoris/golusoris/commit/a371f37b69304af7fbe11de57b8499d0bfb5570f))
* **deps:** update module github.com/chromedp/cdproto to v0.158.4 ([#1099](https://github.com/golusoris/golusoris/issues/1099)) ([14c5777](https://github.com/golusoris/golusoris/commit/14c5777bc12c4bec69af52f97837a2b853b871ed))
* **deps:** update module github.com/chromedp/cdproto to v0.158.6 ([#1247](https://github.com/golusoris/golusoris/issues/1247)) ([de71adc](https://github.com/golusoris/golusoris/commit/de71adc6003dd6515149290689f6cedccf3bcd84))
* **deps:** update module github.com/containerd/nri to v0.12.5 ([#1147](https://github.com/golusoris/golusoris/issues/1147)) ([f11d939](https://github.com/golusoris/golusoris/commit/f11d93950e447f039383f7ab22df099524c0d2a7))
* **deps:** update module github.com/ethereum/go-ethereum to v1.17.10 ([#1150](https://github.com/golusoris/golusoris/issues/1150)) ([0e3083d](https://github.com/golusoris/golusoris/commit/0e3083d7fe1351edb719995bab9a753d49244034))
* **deps:** update module github.com/gkampitakis/go-snaps to v0.5.24 ([#1155](https://github.com/golusoris/golusoris/issues/1155)) ([c870b50](https://github.com/golusoris/golusoris/commit/c870b5042784093b59c4e68a7d22c7a87cde2bcf))
* **deps:** update module github.com/gkampitakis/go-snaps to v0.5.25 ([#1273](https://github.com/golusoris/golusoris/issues/1273)) ([805e533](https://github.com/golusoris/golusoris/commit/805e533f5fa380e75c435b602dadeae6dc765fbb))
* **deps:** update module github.com/go-openapi/runtime to v0.33.4 ([#1274](https://github.com/golusoris/golusoris/issues/1274)) ([0fab923](https://github.com/golusoris/golusoris/commit/0fab923a9fc544dae69005bbd2c5326a15464f66))
* **deps:** update module github.com/go-playground/form/v4 to v4.5.1 ([#1320](https://github.com/golusoris/golusoris/issues/1320)) ([d84d602](https://github.com/golusoris/golusoris/commit/d84d602247e26bbebe1ca00666a237be2b1a9228))
* **deps:** update module github.com/golusoris/goenvoy/arr/sonarr to v1.5.6 ([#1157](https://github.com/golusoris/golusoris/issues/1157)) ([7bfea80](https://github.com/golusoris/golusoris/commit/7bfea807834f14eb891d504de253f2d77ddefa4e))
* **deps:** update module github.com/golusoris/goenvoy/metadata/anime/anilist to v1.3.5 ([#1165](https://github.com/golusoris/golusoris/issues/1165)) ([ecb845c](https://github.com/golusoris/golusoris/commit/ecb845c7b42c442e60a58191993232cba277b0ca))
* **deps:** update module github.com/golusoris/goenvoy/metadata/tracking/trakt to v1.3.6 ([#1173](https://github.com/golusoris/golusoris/issues/1173)) ([a7ef185](https://github.com/golusoris/golusoris/commit/a7ef185b2fad7ad31d8a21d08a5c39e75597f3e1))
* **deps:** update module github.com/golusoris/goenvoy/metadata/video/tmdb to v1.3.5 ([#1198](https://github.com/golusoris/golusoris/issues/1198)) ([f0ab6f6](https://github.com/golusoris/golusoris/commit/f0ab6f6b6018f4464429d3ff563bdfa25eb0c65f))
* **deps:** update module github.com/grafana/grafana-foundation-sdk/go to v0.0.22 ([#1282](https://github.com/golusoris/golusoris/issues/1282)) ([9e1936c](https://github.com/golusoris/golusoris/commit/9e1936c3a3eacebd273cb73cbc80e0382c32fd65))
* **deps:** update module github.com/jszwec/csvutil to v1.10.1 ([#1248](https://github.com/golusoris/golusoris/issues/1248)) ([d438f2f](https://github.com/golusoris/golusoris/commit/d438f2f3c64b56c501fd33817b14996a873db01c))
* **deps:** update module github.com/pdfcpu/pdfcpu to v0.16.4 ([#1275](https://github.com/golusoris/golusoris/issues/1275)) ([ae34582](https://github.com/golusoris/golusoris/commit/ae34582473b76c8ff1074879f55ec3caae6dbaf4))
* **deps:** update module github.com/pion/webrtc/v4 to v4.2.26 ([#1279](https://github.com/golusoris/golusoris/issues/1279)) ([a033608](https://github.com/golusoris/golusoris/commit/a033608d9752a1933a5811ba4c8aaa76610d451d))
* **deps:** update module github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring to v0.94.2 ([#1111](https://github.com/golusoris/golusoris/issues/1111)) ([c54bbb6](https://github.com/golusoris/golusoris/commit/c54bbb6cf550dab1719dc2c731deda370b02aedc))
* **deps:** update module github.com/sigstore/rekor to v1.5.5 ([#1249](https://github.com/golusoris/golusoris/issues/1249)) ([79b9755](https://github.com/golusoris/golusoris/commit/79b975595d28ee03f47b6593306c54746fac2819))
* **deps:** update module github.com/yuin/goldmark/v2 to v2.1.11 ([#1284](https://github.com/golusoris/golusoris/issues/1284)) ([af915b9](https://github.com/golusoris/golusoris/commit/af915b97e9c50daa2e9acee72b1e8a54891186d2))
* **deps:** update module github.com/yuin/goldmark/v2 to v2.1.9 ([#1251](https://github.com/golusoris/golusoris/issues/1251)) ([7896e19](https://github.com/golusoris/golusoris/commit/7896e1918684e57e8b9e3b218e4052b8fd9f57b0))
* **deps:** update module golang.org/x/net to v0.62.0 [security] ([#1158](https://github.com/golusoris/golusoris/issues/1158)) ([f8fe1d3](https://github.com/golusoris/golusoris/commit/f8fe1d3ee58e4a1662899f368cb7efab8ba969eb))
* **hooks:** take gci sections from .golangci.yml ([#1217](https://github.com/golusoris/golusoris/issues/1217)) ([5374ec4](https://github.com/golusoris/golusoris/commit/5374ec4b7f9421fa3a5a9bb0fa3e1bb39c02cb2a)), closes [#1188](https://github.com/golusoris/golusoris/issues/1188)
* **money:** keep the sign of negative amounts below one major unit ([#1214](https://github.com/golusoris/golusoris/issues/1214)) ([57c2372](https://github.com/golusoris/golusoris/commit/57c23724221e82d7e9c3b97854a7bef59516f642)), closes [#1194](https://github.com/golusoris/golusoris/issues/1194)
* **money:** use ISO 4217 minor units for every currency ([#1196](https://github.com/golusoris/golusoris/issues/1196)) ([0e9f918](https://github.com/golusoris/golusoris/commit/0e9f918565b1f9d20b2650d0fd007f212b23b876)), closes [#1174](https://github.com/golusoris/golusoris/issues/1174)
* **security:** refuse dot segments in URL joins and record GO-2026-5932 ([#1263](https://github.com/golusoris/golusoris/issues/1263)) ([51f1f5d](https://github.com/golusoris/golusoris/commit/51f1f5de7a88d83487a734586812333f49ae4e77))
* **testutil/pg:** print the shared-container start error before Main exits ([#1116](https://github.com/golusoris/golusoris/issues/1116)) ([e303e6a](https://github.com/golusoris/golusoris/commit/e303e6ae43c6e94aad32fc9c42a53034451d8e43))


### Code Refactoring

* **htmltmpl:** match template globs with doublestar ([#1206](https://github.com/golusoris/golusoris/issues/1206)) ([5f294f3](https://github.com/golusoris/golusoris/commit/5f294f3c2f510e5c79ea77a454a2d1ca70f5200c)), closes [#1181](https://github.com/golusoris/golusoris/issues/1181)
* **notify/fcm:** exchange service-account tokens through x/oauth2 ([#1207](https://github.com/golusoris/golusoris/issues/1207)) ([bca6dae](https://github.com/golusoris/golusoris/commit/bca6dae47edcb812b901597e66b72b9a2cf0d9c4))
* **notify:** one default request timeout for the HTTP senders ([#1218](https://github.com/golusoris/golusoris/issues/1218)) ([4284ee0](https://github.com/golusoris/golusoris/commit/4284ee0c7d90d773d9bf4a3e9b85c4913324150f))
* **webhooks/in:** verify Stripe signatures with stripe-go ValidatePayload ([#1203](https://github.com/golusoris/golusoris/issues/1203)) ([5d7d7ea](https://github.com/golusoris/golusoris/commit/5d7d7ead771cbe8a3d98e70a91b63cfb29f89b8c)), closes [#1180](https://github.com/golusoris/golusoris/issues/1180)

## [0.20.1](https://github.com/golusoris/golusoris/compare/v0.20.0...v0.20.1) (2026-10-26)

> **Note:** 0.20.1 was never tagged or released; its changes ship in the next release.

### Bug Fixes

* **ci:** cache cgo apt archives and bound stalled mirror fetches ([#1079](https://github.com/golusoris/golusoris/issues/1079)) ([41f7e76](https://github.com/golusoris/golusoris/commit/41f7e7623e8858bd94580dea3001e74edda1834d))
* **ci:** keep require-green-ci waiting through a CI re-run ([#1073](https://github.com/golusoris/golusoris/issues/1073)) ([789b52a](https://github.com/golusoris/golusoris/commit/789b52ad920f7c8885b89203ba95f3069ffedd2f))
* **ci:** let Renovate and the merge train update the Scalar bundle ([#1081](https://github.com/golusoris/golusoris/issues/1081)) ([bec0944](https://github.com/golusoris/golusoris/commit/bec09441c87e0d9d53cce36a3efaf0c9b6dfa950))
* **ci:** wait for the CI run before failing the release gate ([#1068](https://github.com/golusoris/golusoris/issues/1068)) ([e3265a0](https://github.com/golusoris/golusoris/commit/e3265a0d5d7ec085639109e47aa262cd75eac859))
* **deps:** move the tiny trainer lock cutoff past the filelock and setuptools fixes ([#1088](https://github.com/golusoris/golusoris/issues/1088)) ([b3f0469](https://github.com/golusoris/golusoris/commit/b3f04691bde4d8f06aecafffdb7b2793755340f1))
* **deps:** update aws-sdk-go-v2 monorepo ([#1080](https://github.com/golusoris/golusoris/issues/1080)) ([ab27421](https://github.com/golusoris/golusoris/commit/ab274210e1e055f16b80ed03277bafc0e6b2924f))
* **deps:** update module github.com/99designs/gqlgen to v0.17.97 ([#1097](https://github.com/golusoris/golusoris/issues/1097)) ([f64d840](https://github.com/golusoris/golusoris/commit/f64d840c40d11a5aab46b0ee6bb6e26e2182e972))
* **deps:** update module github.com/99designs/gqlgen to v0.17.98 ([#1105](https://github.com/golusoris/golusoris/issues/1105)) ([6692184](https://github.com/golusoris/golusoris/commit/66921841a6576ec3495efd8d20ea95954eb9ded8))
* **deps:** update module github.com/chromedp/cdproto to v0.158.3 ([#1028](https://github.com/golusoris/golusoris/issues/1028)) ([6278bf2](https://github.com/golusoris/golusoris/commit/6278bf22b3e70e95569b655dcf2c9bb0fdd159b1))
* **deps:** update module github.com/containerd/nri to v0.12.4 ([#1107](https://github.com/golusoris/golusoris/issues/1107)) ([f4415e1](https://github.com/golusoris/golusoris/commit/f4415e1be1cc9f8c43625c63cb575037c1fc34ee))
* **deps:** update module github.com/ethereum/go-ethereum to v1.17.9 ([#1100](https://github.com/golusoris/golusoris/issues/1100)) ([78ebacf](https://github.com/golusoris/golusoris/commit/78ebacfbcb39397ea4d8953ad1f24ebbd2680e9f))
* **deps:** update module github.com/golusoris/goenvoy/arr/sonarr to v1.5.2 ([#1067](https://github.com/golusoris/golusoris/issues/1067)) ([d6e716c](https://github.com/golusoris/golusoris/commit/d6e716c7d9604fd39e8109932427aa6116421920))
* **deps:** update module github.com/golusoris/goenvoy/arr/sonarr to v1.5.3 ([#1102](https://github.com/golusoris/golusoris/issues/1102)) ([dd92a86](https://github.com/golusoris/golusoris/commit/dd92a867e38cceaf5cfcde75223a434b8d05378a))
* **deps:** update module github.com/golusoris/goenvoy/metadata to v1.4.1 ([#1072](https://github.com/golusoris/golusoris/issues/1072)) ([9fb50bc](https://github.com/golusoris/golusoris/commit/9fb50bc4d312d84258b8a16c4545bd727517dbf7))
* **deps:** update module github.com/golusoris/goenvoy/metadata/anime/anilist to v1.3.2 ([#1070](https://github.com/golusoris/golusoris/issues/1070)) ([47d239f](https://github.com/golusoris/golusoris/commit/47d239f79f6d700be0d9ec342b22e329b673be6d))
* **deps:** update module github.com/golusoris/goenvoy/metadata/tracking/trakt to v1.3.3 ([#1071](https://github.com/golusoris/golusoris/issues/1071)) ([308de31](https://github.com/golusoris/golusoris/commit/308de31840fa3901d7ba2f0fcd7d614703305ac1))
* **deps:** update module github.com/golusoris/golusoris to v0.18.0 ([#1075](https://github.com/golusoris/golusoris/issues/1075)) ([2f7a9b6](https://github.com/golusoris/golusoris/commit/2f7a9b68550933c3e2d5d193ce912a95dd860aff))
* **deps:** update module github.com/golusoris/golusoris/core to v0.12.1 ([#1108](https://github.com/golusoris/golusoris/issues/1108)) ([f26444c](https://github.com/golusoris/golusoris/commit/f26444cd4b7ed1bc788e95a8a37f5fbd158e61ba))
* **deps:** update module github.com/pdfcpu/pdfcpu to v0.16.3 ([#1109](https://github.com/golusoris/golusoris/issues/1109)) ([b6f26aa](https://github.com/golusoris/golusoris/commit/b6f26aaa28082a68efd4ff3971365d96b4f24212))
* **deps:** update module github.com/pion/webrtc/v4 to v4.2.25 ([#1110](https://github.com/golusoris/golusoris/issues/1110)) ([61183fe](https://github.com/golusoris/golusoris/commit/61183fed80e6a9b82c1a4878217180e6af9c779a))
* **deps:** update module github.com/prometheus/prometheus to v0.315.1 ([#1112](https://github.com/golusoris/golusoris/issues/1112)) ([c563437](https://github.com/golusoris/golusoris/commit/c5634374a7c5c852e575c164d05ec1515d85b1b7))


### Code Refactoring

* **ai:** share tiny trainer field validators and smoke flag ([#1064](https://github.com/golusoris/golusoris/issues/1064)) ([4829fd1](https://github.com/golusoris/golusoris/commit/4829fd1194bfb6673d253eb0513e448f6bf9bcac))

## [0.20.0](https://github.com/golusoris/golusoris/compare/v0.19.0...v0.20.0) (2026-10-22)


### Features

* **ogenkit:** export the problem resolver and add NewError options ([#1061](https://github.com/golusoris/golusoris/issues/1061)) ([3c25f36](https://github.com/golusoris/golusoris/commit/3c25f3635fffeb211f502987424ce9b9093bcaa7))


### Bug Fixes

* **deps:** move to Go 1.27.3 for the crypto/x509 advisory GO-2026-6809 ([#1053](https://github.com/golusoris/golusoris/issues/1053)) ([4068f44](https://github.com/golusoris/golusoris/commit/4068f44158562512abea169348060486e7b076ab))
* **deps:** update module github.com/golusoris/goenvoy/arr/sonarr to v1.4.0 ([#1051](https://github.com/golusoris/golusoris/issues/1051)) ([d0a5305](https://github.com/golusoris/golusoris/commit/d0a53050a61d2f66b0d344d45609570375c20921))
* **deps:** update module github.com/golusoris/goenvoy/arr/sonarr to v1.5.0 ([#1057](https://github.com/golusoris/golusoris/issues/1057)) ([ea1a426](https://github.com/golusoris/golusoris/commit/ea1a42680f399c15d973c967ac21fade0a0bb626))
* **deps:** update module github.com/golusoris/goenvoy/arr/sonarr to v1.5.1 ([#1058](https://github.com/golusoris/golusoris/issues/1058)) ([fdc761c](https://github.com/golusoris/golusoris/commit/fdc761cd6b0f571252a9c8f5cf19e4d223fb4b1e))
* **deps:** update module github.com/golusoris/goenvoy/arr/v2 to v2.2.0 ([#1056](https://github.com/golusoris/golusoris/issues/1056)) ([2033066](https://github.com/golusoris/golusoris/commit/2033066d5fa68185f1b7417e49dd6d7eeea4ad50))
* **deps:** update module github.com/golusoris/goenvoy/arr/v2 to v2.4.0 ([#1066](https://github.com/golusoris/golusoris/issues/1066)) ([8a0a758](https://github.com/golusoris/golusoris/commit/8a0a7582c9ad46589efb0139d8afec3e32c7c7c9))
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.270.0 ([#1044](https://github.com/golusoris/golusoris/issues/1044)) ([1046161](https://github.com/golusoris/golusoris/commit/1046161a4a57cbca34d010d8f9bcff77c4a8b40c))
* **release:** sign off the release pull request commit ([#1048](https://github.com/golusoris/golusoris/issues/1048)) ([256146f](https://github.com/golusoris/golusoris/commit/256146faf6f699bdf22cc3871fc4b25e2171f5be))

## [0.19.0](https://github.com/golusoris/golusoris/compare/v0.18.0...v0.19.0) (2026-10-20)


### Features

* **auth/oidc:** add a session-backed login and callback flow ([#1046](https://github.com/golusoris/golusoris/issues/1046)) ([647998a](https://github.com/golusoris/golusoris/commit/647998aeb7f0002b86995e6a61363b30b67e3c43))
* **capabilities:** declare builder_kits; require core v0.12.0 ([#1023](https://github.com/golusoris/golusoris/issues/1023)) ([c27fec5](https://github.com/golusoris/golusoris/commit/c27fec51b24008d549f13ae70fb5e1220e60671e))
* **ogenkit:** map sentinels to any status, path-only instance, fixed decode detail ([#1045](https://github.com/golusoris/golusoris/issues/1045)) ([88f4b1a](https://github.com/golusoris/golusoris/commit/88f4b1a34e538fa6972e72ad0e8d40124e7bf92b))


### Bug Fixes

* **deps:** update module github.com/davidbyttow/govips/v2 to v2.20.0 ([#1043](https://github.com/golusoris/golusoris/issues/1043)) ([1e5edbc](https://github.com/golusoris/golusoris/commit/1e5edbc539796ef2a09517e96fd74f46d13157a1))
* **deps:** update module github.com/golusoris/golusoris to v0.17.0 ([#1025](https://github.com/golusoris/golusoris/issues/1025)) ([e7f8c6a](https://github.com/golusoris/golusoris/commit/e7f8c6a47848880dbd3a3ec5119949cba47ac7b9))
* **deps:** update module github.com/grafana/grafana-foundation-sdk/go to v0.0.21 ([#1040](https://github.com/golusoris/golusoris/issues/1040)) ([464bb19](https://github.com/golusoris/golusoris/commit/464bb19c42fff37f78b5ed71a605e40bd0bbfabe))
* **deps:** update module github.com/pion/webrtc/v4 to v4.2.24 ([#1033](https://github.com/golusoris/golusoris/issues/1033)) ([93194d2](https://github.com/golusoris/golusoris/commit/93194d24881606204f834454918a82fe2193f95f))
* **deps:** update module github.com/pulumi/pulumi-aws/sdk/v7 to v7.51.1 ([#1041](https://github.com/golusoris/golusoris/issues/1041)) ([5b4585a](https://github.com/golusoris/golusoris/commit/5b4585a7a4b327008a9fa121e635e5f6e56f12d0))
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.269.0 ([#1034](https://github.com/golusoris/golusoris/issues/1034)) ([971d60d](https://github.com/golusoris/golusoris/commit/971d60d1e8d04301d3130ffe7ac12ea42930e64b))
* **vault:** retry host-network dev servers when the probed port is taken ([#1042](https://github.com/golusoris/golusoris/issues/1042)) ([539fc25](https://github.com/golusoris/golusoris/commit/539fc2556a4cd442a72414ed26ce22f04e8ace84))


### Code Refactoring

* **idempotency:** use core nilcheck and drop the HISS-19 exceptions ([#1027](https://github.com/golusoris/golusoris/issues/1027)) ([3dfadad](https://github.com/golusoris/golusoris/commit/3dfadadf4658d1d6664d8f31113cd679ecbe6ebc))

## [0.18.0](https://github.com/golusoris/golusoris/compare/v0.17.0...v0.18.0) (2026-10-19)


### ⚠ BREAKING CHANGES

* **storage:** alias the shared API from core/storage ([#926](https://github.com/golusoris/golusoris/issues/926))
* **ai/tiny/serve/tflite:** ship a LiteRT classifier sidecar with an attested image pipeline ([#976](https://github.com/golusoris/golusoris/issues/976))
* **deps:** update chromedp to v0.21.0 in pdf ([#949](https://github.com/golusoris/golusoris/issues/949))
* **deps:** move payments/stripe to stripe-go v87

### Features

* **ai/tiny/serve/onnx:** serve ONNX models through an external runner ([#963](https://github.com/golusoris/golusoris/issues/963)) ([dded214](https://github.com/golusoris/golusoris/commit/dded214857a25f90e195c19b4a331203e803762e))
* **ai/tiny/serve/tflite:** ship a LiteRT classifier sidecar with an attested image pipeline ([#976](https://github.com/golusoris/golusoris/issues/976)) ([142922f](https://github.com/golusoris/golusoris/commit/142922f9e38789986a93f222012239a6a10e0ec2))
* **ai/tpe:** add a Tree-structured Parzen Estimator sampler ([#962](https://github.com/golusoris/golusoris/issues/962)) ([63277a9](https://github.com/golusoris/golusoris/commit/63277a9c3b29eb79673d4666200c227baef4f657))
* **auth/oidc:** add nonce-checked Begin/Complete and lazy discovery ([#960](https://github.com/golusoris/golusoris/issues/960)) ([fb52de8](https://github.com/golusoris/golusoris/commit/fb52de898e46d803a23ae92b44a07b0608a93ff2))
* **auth/oidc:** make offline access optional and export refusal sentinels ([#992](https://github.com/golusoris/golusoris/issues/992)) ([05d3b37](https://github.com/golusoris/golusoris/commit/05d3b377ccad19323c895295045b3ef5a5fa2a76)), closes [#989](https://github.com/golusoris/golusoris/issues/989)
* **auth/session:** add Manager.Renew to rotate the session id ([#931](https://github.com/golusoris/golusoris/issues/931)) ([a00f9b2](https://github.com/golusoris/golusoris/commit/a00f9b280ecb9fa3ad28e08e96b0686d68db0e02))
* **core/capabilities:** add a validated builder_kits field to the index ([#1014](https://github.com/golusoris/golusoris/issues/1014)) ([f717cbf](https://github.com/golusoris/golusoris/commit/f717cbff8619084544c9a9e693e39a71e4031de2))
* **core/validate:** add a stdlib-only nilcheck package ([#945](https://github.com/golusoris/golusoris/issues/945)) ([830d6e3](https://github.com/golusoris/golusoris/commit/830d6e37af1a00f9b6660ae3eda9364c4428eaa6))
* **leader/gate:** add a loop gate that runs singleton loops on the leader ([#964](https://github.com/golusoris/golusoris/issues/964)) ([0eeae16](https://github.com/golusoris/golusoris/commit/0eeae169637cd1ce080fee7f16e733e78bd98c7c))
* **notify/channel:** route one channel config to its sender or webhook ([#966](https://github.com/golusoris/golusoris/issues/966)) ([4b38032](https://github.com/golusoris/golusoris/commit/4b38032b7734d9457336ce29f1d79d70ee3ce585))
* **observability/metricdef:** register a catalog on an OTel meter ([#936](https://github.com/golusoris/golusoris/issues/936)) ([3c71076](https://github.com/golusoris/golusoris/commit/3c71076f1a8a79ba10c9e58890637976e95744e0))
* **observability/metricdef:** reuse registered families, reset gauges ([#959](https://github.com/golusoris/golusoris/issues/959)) ([6127550](https://github.com/golusoris/golusoris/commit/61275506cddaa09e93527ec2cc8d7d8919583743))
* **ogenkit:** add WithPublicStatus and no-store problem responses ([#991](https://github.com/golusoris/golusoris/issues/991)) ([5e41a9c](https://github.com/golusoris/golusoris/commit/5e41a9c9cf55a9d183be0f7450ceb291d0bd5c78)), closes [#988](https://github.com/golusoris/golusoris/issues/988)
* **ogenkit:** map sentinel errors and validation fields in the error handler ([#967](https://github.com/golusoris/golusoris/issues/967)) ([70923ea](https://github.com/golusoris/golusoris/commit/70923ead68a84a443d07d4d25b21a754d25a4cb1))
* **testutil/pg:** clone per-test databases from a migrated template ([#965](https://github.com/golusoris/golusoris/issues/965)) ([e3e0898](https://github.com/golusoris/golusoris/commit/e3e08982f06444447b0779b2c7b1fbccadad849c))


### Bug Fixes

* bound the three baselined deadline-free contexts ([#1013](https://github.com/golusoris/golusoris/issues/1013)) ([2d163c4](https://github.com/golusoris/golusoris/commit/2d163c48d2fef15d1881c3d7e938dcd3e9028c42))
* **ci:** accept the containerd image id in the tiny image identity check ([#977](https://github.com/golusoris/golusoris/issues/977)) ([e5ebb47](https://github.com/golusoris/golusoris/commit/e5ebb47db408ea5099d6bcbba24ef10be176bba4)), closes [#564](https://github.com/golusoris/golusoris/issues/564)
* **ci:** lint OpenAPI specs with vacuum instead of spectral-cli ([#1009](https://github.com/golusoris/golusoris/issues/1009)) ([d1d62e8](https://github.com/golusoris/golusoris/commit/d1d62e83e508ae044c59026cb1d58eb8665be43d))
* **ci:** refuse to signal a process group that is not the child's own ([#983](https://github.com/golusoris/golusoris/issues/983)) ([a6833c3](https://github.com/golusoris/golusoris/commit/a6833c37898d5a46732dcfa60e95e0135b528c24))
* **cmd/golusoris:** scaffold the app entry point at cmd/app ([#881](https://github.com/golusoris/golusoris/issues/881)) ([63da06d](https://github.com/golusoris/golusoris/commit/63da06d5209fd8d31be86b28e51441577fb57493))
* **config:** map env names onto underscore struct keys in Unmarshal ([#937](https://github.com/golusoris/golusoris/issues/937)) ([456c435](https://github.com/golusoris/golusoris/commit/456c43581b12f8d451203f7c358ba3b5e266bd2b))
* **container/registry/sign/kms/azure:** accept EC coordinates without leading zeros ([#935](https://github.com/golusoris/golusoris/issues/935)) ([28a9b6d](https://github.com/golusoris/golusoris/commit/28a9b6d59285f24ba7551521c2e03558955e3038))
* **deps:** move off the retracted mimetype v1.4.15 ([#1004](https://github.com/golusoris/golusoris/issues/1004)) ([9761bf6](https://github.com/golusoris/golusoris/commit/9761bf6848588a0a375a437f2036fa65cb46d7b8))
* **deps:** move payments/stripe to stripe-go v87 ([ebd183b](https://github.com/golusoris/golusoris/commit/ebd183b5b3dbf47fb8d6b4ba40181b7e110bb938))
* **deps:** update chromedp to v0.21.0 in pdf ([#949](https://github.com/golusoris/golusoris/issues/949)) ([76f9f67](https://github.com/golusoris/golusoris/commit/76f9f67b5f7baacf0b08b7952a256e284685673c))
* **deps:** update github.com/cyberphone/json-canonicalization digest to 32a4819 ([#885](https://github.com/golusoris/golusoris/issues/885)) ([8fcddfa](https://github.com/golusoris/golusoris/commit/8fcddfa822d4b3eee45f1dafa4634c2cbe0987dc))
* **deps:** update github.com/golusoris/golusoris/container/registry digest to c9de8c9 ([#886](https://github.com/golusoris/golusoris/issues/886)) ([717bbfa](https://github.com/golusoris/golusoris/commit/717bbfa54f7114ee95ecdba0c2c774efb3d0b79e))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to b544145 ([#917](https://github.com/golusoris/golusoris/issues/917)) ([2de918d](https://github.com/golusoris/golusoris/commit/2de918d7c1d22b896b7525942d51d46557fd6ffc))
* **deps:** update golang.org/x/exp digest to f0251eb ([#660](https://github.com/golusoris/golusoris/issues/660)) ([d216279](https://github.com/golusoris/golusoris/commit/d21627928c72ac375fedbcaa2f7baa8e63fb4ef0))
* **deps:** update module github.com/azure/azure-sdk-for-go/sdk/azidentity to v1.15.0 ([#906](https://github.com/golusoris/golusoris/issues/906)) ([39447f4](https://github.com/golusoris/golusoris/commit/39447f4f2bc1fe6eaad58b4dc27bc9c6869e293e))
* **deps:** update module github.com/chromedp/cdproto to v0.158.0 ([#941](https://github.com/golusoris/golusoris/issues/941)) ([fd6115e](https://github.com/golusoris/golusoris/commit/fd6115e0db6422762c45c8d2230abe4acc269e19))
* **deps:** update module github.com/go-chi/chi/v5 to v5.5.0 ([#1010](https://github.com/golusoris/golusoris/issues/1010)) ([b9ecfd7](https://github.com/golusoris/golusoris/commit/b9ecfd710a1d3734903d94d72f410c7f7a6a8928))
* **deps:** update module github.com/golusoris/golusoris/core to v0.10.2 ([#896](https://github.com/golusoris/golusoris/issues/896)) ([3e16e36](https://github.com/golusoris/golusoris/commit/3e16e368a803416a03cb997c61f7d45c34791529))
* **deps:** update module github.com/pulumi/pulumi-aws/sdk/v7 to v7.51.0 ([#603](https://github.com/golusoris/golusoris/issues/603)) ([c1d1cf8](https://github.com/golusoris/golusoris/commit/c1d1cf8a68fd92121f867b89675eacc85b57add2))
* **deps:** update module github.com/redis/rueidis to v1.0.79 ([#897](https://github.com/golusoris/golusoris/issues/897)) ([8751bdc](https://github.com/golusoris/golusoris/commit/8751bdcc45203ff86ba803e4d2745937aaf1aba6))
* **deps:** update module github.com/sigstore/sigstore to v1.11.1 ([#762](https://github.com/golusoris/golusoris/issues/762)) ([46990e6](https://github.com/golusoris/golusoris/commit/46990e6a1503153b77fcb6e5e4a19aa290f74711))
* **deps:** update module github.com/twmb/franz-go to v1.22.2 ([#899](https://github.com/golusoris/golusoris/issues/899)) ([7ea0edc](https://github.com/golusoris/golusoris/commit/7ea0edc7f71afbfc1b32629b4dd7c279194c2adc))
* **deps:** update module google.golang.org/api to v0.304.0 ([#608](https://github.com/golusoris/golusoris/issues/608)) ([388f666](https://github.com/golusoris/golusoris/commit/388f666f3817156300e8a5d759c8c9ccbe113e27))
* **grpc:** stop connection rotation from cutting in-flight RPCs ([#933](https://github.com/golusoris/golusoris/issues/933)) ([0e8cb37](https://github.com/golusoris/golusoris/commit/0e8cb378fdfc705bf41b76482d7b57933e8714b4))
* **httpx/csrf:** enforce same-origin checks when no secret is set ([#986](https://github.com/golusoris/golusoris/issues/986)) ([271c20f](https://github.com/golusoris/golusoris/commit/271c20f02592ae4872e2f73ff10f26447c9837c3))
* **tools:** fail the gosec goals when gosec scanned no file ([#932](https://github.com/golusoris/golusoris/issues/932)) ([6618dc8](https://github.com/golusoris/golusoris/commit/6618dc8be48e46513fcd1f30b872776f76b0be8d))


### Code Refactoring

* **idempotency:** split stores into store, postgres, redis, sqlite ([#939](https://github.com/golusoris/golusoris/issues/939)) ([7c719aa](https://github.com/golusoris/golusoris/commit/7c719aad13f77e38350e7749fc2b93b722995bf0))
* **storage:** alias the shared API from core/storage ([#926](https://github.com/golusoris/golusoris/issues/926)) ([5962552](https://github.com/golusoris/golusoris/commit/5962552d28017cedee237701250fe0ea50e6b259))

## [0.17.0](https://github.com/golusoris/golusoris/compare/v0.16.5...v0.17.0) (2026-10-16)


### Features

* **core/config:** add Options.DisableEnv to skip the environment ([#873](https://github.com/golusoris/golusoris/issues/873)) ([93e46dd](https://github.com/golusoris/golusoris/commit/93e46dd0ae96cb3876de847e61365dd7d1666713)), closes [#727](https://github.com/golusoris/golusoris/issues/727)
* **core/storage:** add the backend-neutral storage API ([#919](https://github.com/golusoris/golusoris/issues/919)) ([06a7313](https://github.com/golusoris/golusoris/commit/06a7313ad880bd0c11bd5b467f0709d982253f08))


### Bug Fixes

* **cache/twotier:** invalidate prefixes on every Redis cluster node ([#914](https://github.com/golusoris/golusoris/issues/914)) ([ab3ff8e](https://github.com/golusoris/golusoris/commit/ab3ff8e29c686ecd474c4831f7703f73d88cc24d))
* **ci:** bump the pinned Semgrep image to 1.180.0 ([#826](https://github.com/golusoris/golusoris/issues/826)) ([638c723](https://github.com/golusoris/golusoris/commit/638c72372c6f46dd4317371509a1ed4cc47437e2))
* **ci:** refuse an openpgp subpackage in the not-affected policy check ([#823](https://github.com/golusoris/golusoris/issues/823)) ([bd04c9d](https://github.com/golusoris/golusoris/commit/bd04c9dba61a03b6eac9619484105695a2e7c178))
* **cli:** report the release version and smoke-run release binaries ([#842](https://github.com/golusoris/golusoris/issues/842)) ([c9c4008](https://github.com/golusoris/golusoris/commit/c9c40085c481f2072d405838eb143450dabf96a9))
* **db/sqlite:** name an open that outlasts the deadline ([#879](https://github.com/golusoris/golusoris/issues/879)) ([e3a0f04](https://github.com/golusoris/golusoris/commit/e3a0f04e568f3a58704448f0d073e5ea65da402f))
* **deps:** pin goenvoy anilist to tagged v1.3.1 ([#913](https://github.com/golusoris/golusoris/issues/913)) ([d83f482](https://github.com/golusoris/golusoris/commit/d83f482fec1ac194439811d1c7aacd9cdfece5dd))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to c9de8c9 ([#887](https://github.com/golusoris/golusoris/issues/887)) ([b544145](https://github.com/golusoris/golusoris/commit/b544145a689f9efced5475fd2f270a03d4e77e54))
* **deps:** update github.com/xuri/excelize/v2 digest to 402e3bd ([#888](https://github.com/golusoris/golusoris/issues/888)) ([5cdd777](https://github.com/golusoris/golusoris/commit/5cdd777a02beefb4d97931d59991561a518d6591))
* **deps:** update module charm.land/bubbletea/v2 to v2.1.0 ([#755](https://github.com/golusoris/golusoris/issues/755)) ([def54e3](https://github.com/golusoris/golusoris/commit/def54e36b269f771fcdf2421b32db9e87b47b62e))
* **deps:** update module github.com/brianvoe/gofakeit/v7 to v7.18.0 ([#907](https://github.com/golusoris/golusoris/issues/907)) ([c68c939](https://github.com/golusoris/golusoris/commit/c68c9392238cfd4d994d22b9bebf0a05bbd7a4a7))
* **deps:** update module github.com/fxamacker/cbor/v2 to v2.9.6 ([#860](https://github.com/golusoris/golusoris/issues/860)) ([d4e3c60](https://github.com/golusoris/golusoris/commit/d4e3c6078b20dcd05e36471c7968350de3c957b0))
* **deps:** update module github.com/getkin/kin-openapi to v0.151.0 ([#908](https://github.com/golusoris/golusoris/issues/908)) ([8802154](https://github.com/golusoris/golusoris/commit/88021547b0b4bdcfa4d0b510dc313a9ca289d573))
* **deps:** update module github.com/go-chi/chi/v5 to v5.4.0 ([#909](https://github.com/golusoris/golusoris/issues/909)) ([d4cba05](https://github.com/golusoris/golusoris/commit/d4cba05c1202a5bdff0a611a7ed5d95ddb684751))
* **deps:** update module github.com/golusoris/goenvoy/metadata/tracking/trakt to v1.3.2 ([#893](https://github.com/golusoris/golusoris/issues/893)) ([f2e9bc1](https://github.com/golusoris/golusoris/commit/f2e9bc1fc025e444f3057ffe601bd89ab12d8061))
* **deps:** update module github.com/golusoris/goenvoy/metadata/video/tmdb to v1.3.2 ([#894](https://github.com/golusoris/golusoris/issues/894)) ([3fcd29a](https://github.com/golusoris/golusoris/commit/3fcd29a242fe7c7de4f4bc1cbbd40a68274e5905))
* **deps:** update module github.com/golusoris/golusoris to v0.16.2 ([#852](https://github.com/golusoris/golusoris/issues/852)) ([97f6c1b](https://github.com/golusoris/golusoris/commit/97f6c1b2728564284ebf8c340477444de3a911fb))
* **deps:** update module github.com/golusoris/golusoris to v0.16.5 ([#895](https://github.com/golusoris/golusoris/issues/895)) ([aad707d](https://github.com/golusoris/golusoris/commit/aad707da0b234d4e637547e124fd75822cb37a47))
* **deps:** update module github.com/onsi/ginkgo/v2 to v2.33.1 ([#753](https://github.com/golusoris/golusoris/issues/753)) ([1af2331](https://github.com/golusoris/golusoris/commit/1af2331eccc7a15659e836adc261d9f397456226))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.8.0 ([#601](https://github.com/golusoris/golusoris/issues/601)) ([aa4bd85](https://github.com/golusoris/golusoris/commit/aa4bd853cbfc130e9cd9d76c5a04f8ef5419519e))
* **deps:** update module github.com/pdfcpu/pdfcpu to v0.16.2 ([#602](https://github.com/golusoris/golusoris/issues/602)) ([b8b3597](https://github.com/golusoris/golusoris/commit/b8b35977f25a5735b5ab7f5d37f3d1b36f7a8438))
* **deps:** update module github.com/prometheus/common to v0.72.1 ([#761](https://github.com/golusoris/golusoris/issues/761)) ([982535e](https://github.com/golusoris/golusoris/commit/982535e0e98acc113474a9994c9dae93a14a1824))
* **deps:** update module go.temporal.io/sdk to v1.50.0 ([#918](https://github.com/golusoris/golusoris/issues/918)) ([f838b50](https://github.com/golusoris/golusoris/commit/f838b506d0139f3ad0834bc17e7e823d7d9c4831))
* **jobs:** check River client settings instead of recovering panics ([#872](https://github.com/golusoris/golusoris/issues/872)) ([c9de8c9](https://github.com/golusoris/golusoris/commit/c9de8c9a6f0e5cbc2d1b0f19808fc1250bdbb4a4))
* **leader/pg:** end leadership when the lock session dies ([#867](https://github.com/golusoris/golusoris/issues/867)) ([66fd882](https://github.com/golusoris/golusoris/commit/66fd88235c15e7aa805a2c2ef8cc746bc667ed24))
* stop recovering nil-dereference faults that corrupt the heap on Windows ([#870](https://github.com/golusoris/golusoris/issues/870)) ([cd0d780](https://github.com/golusoris/golusoris/commit/cd0d780bb00643976d88acf1d11343256f191cde))
* **storage/tus:** tag upload ids with the creating replica ([#853](https://github.com/golusoris/golusoris/issues/853)) ([eb0a59a](https://github.com/golusoris/golusoris/commit/eb0a59adf23a6d13aa4546550387edfc27dbe1b7))

## [0.16.5](https://github.com/golusoris/golusoris/compare/v0.16.4...v0.16.5) (2026-10-11)


### Bug Fixes

* **testutil:** let the redis and kafka helpers boot a caller's image ([#817](https://github.com/golusoris/golusoris/issues/817)) ([6fe9ee1](https://github.com/golusoris/golusoris/commit/6fe9ee11e8d386a0f196e8d987339c0097ea05c3))

## [0.16.4](https://github.com/golusoris/golusoris/compare/v0.16.3...v0.16.4) (2026-10-11)


### Bug Fixes

* **apidocs:** update the embedded Scalar bundle to 1.73.1 ([#808](https://github.com/golusoris/golusoris/issues/808)) ([64852b2](https://github.com/golusoris/golusoris/commit/64852b2a9487a5a412054cd7d539f9eed6bf8d95))
* **db/migrate:** use an explicit migrator DSN as given ([#811](https://github.com/golusoris/golusoris/issues/811)) ([6058e81](https://github.com/golusoris/golusoris/commit/6058e81a21224f28421c57e8cce781cb18d8d4ea))

## [0.16.3](https://github.com/golusoris/golusoris/compare/v0.16.2...v0.16.3) (2026-10-11)


### Bug Fixes

* **deps:** update github.com/xuri/excelize/v2 digest to 066c84b ([#747](https://github.com/golusoris/golusoris/issues/747)) ([2c6cc52](https://github.com/golusoris/golusoris/commit/2c6cc52703602b3788f65aa51e2887057cd0ea13))
* **deps:** update media, document and protocol libraries as one train ([#802](https://github.com/golusoris/golusoris/issues/802)) ([cd27c5f](https://github.com/golusoris/golusoris/commit/cd27c5f395ee7292fe73987d132d0064567af028))


### Reverts

* update github.com/xuri/excelize/v2 digest to 066c84b ([#747](https://github.com/golusoris/golusoris/issues/747)) ([#806](https://github.com/golusoris/golusoris/issues/806)) ([61738d7](https://github.com/golusoris/golusoris/commit/61738d707e8cc9703dfda9b184d3f11b5c0c0aac))

## [0.16.2](https://github.com/golusoris/golusoris/compare/v0.16.1...v0.16.2) (2026-10-10)


### Bug Fixes

* **db/migrate:** apply db.ssl.* and db.password_file to the migrator ([#788](https://github.com/golusoris/golusoris/issues/788)) ([d7f87f2](https://github.com/golusoris/golusoris/commit/d7f87f256dc239a5ef251440e53371733dfa7b87))
* **db/sqlite:** name the failed step and the disk state when the open fails ([#796](https://github.com/golusoris/golusoris/issues/796)) ([18452a6](https://github.com/golusoris/golusoris/commit/18452a6bcd01dcd600b1005c6aebf15c6bc6aa69))
* **deps:** update cloud, observability, data and registry libraries as one train ([#792](https://github.com/golusoris/golusoris/issues/792)) ([1284fa3](https://github.com/golusoris/golusoris/commit/1284fa32ec373194605e0736447ce2349c569562))
* **deps:** update module github.com/davidbyttow/govips/v2 to v2.19.0 ([#599](https://github.com/golusoris/golusoris/issues/599)) ([bbfdec7](https://github.com/golusoris/golusoris/commit/bbfdec7caa8ed8ec44c09d5ba0dda26f362999ff))
* **deps:** update module github.com/ethereum/go-ethereum to v1.17.8 ([#749](https://github.com/golusoris/golusoris/issues/749)) ([47bd9c2](https://github.com/golusoris/golusoris/commit/47bd9c26b159967413ba60ec2f2f2eb4561cb310))
* **deps:** update module github.com/golusoris/golusoris to v0.16.1 ([#758](https://github.com/golusoris/golusoris/issues/758)) ([9020016](https://github.com/golusoris/golusoris/commit/902001658b3fe0d9e92def28e23fa50d3477bec8))
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.2 ([#594](https://github.com/golusoris/golusoris/issues/594)) ([765a7f9](https://github.com/golusoris/golusoris/commit/765a7f95e3f880c52484a63201a82cb72d39ddd5))
* **deps:** update the golang.org/x modules as one train ([#789](https://github.com/golusoris/golusoris/issues/789)) ([610e4ab](https://github.com/golusoris/golusoris/commit/610e4ab476d3aaea166681d995c3fb70007b20bb))

## [0.16.1](https://github.com/golusoris/golusoris/compare/v0.16.0...v0.16.1) (2026-10-10)


### Bug Fixes

* **ci:** compare the minimum of five runs in the allocation gate ([#783](https://github.com/golusoris/golusoris/issues/783)) ([01ac715](https://github.com/golusoris/golusoris/commit/01ac715d19ee1f84c4812de24bed919cab7991db))
* **ci:** fail the verify phase when go mod download rewrites go.mod ([#774](https://github.com/golusoris/golusoris/issues/774)) ([10c5243](https://github.com/golusoris/golusoris/commit/10c52436718c826fbb2706ca5ecf2dadce7be372))
* **deps:** update github.com/golusoris/golusoris/container/registry digest to 5e0e1ab ([#745](https://github.com/golusoris/golusoris/issues/745)) ([78ede0c](https://github.com/golusoris/golusoris/commit/78ede0c192b4a6663c869532b5126c766379ffe9))
* **deps:** update github.com/golusoris/golusoris/container/registry/sign digest to 78871be ([#746](https://github.com/golusoris/golusoris/issues/746)) ([53a0b39](https://github.com/golusoris/golusoris/commit/53a0b390aaaf4cf0969ea8548cc770e7a445758d))
* **deps:** update module github.com/golusoris/golusoris/core to v0.10.1 ([#759](https://github.com/golusoris/golusoris/issues/759)) ([633449b](https://github.com/golusoris/golusoris/commit/633449b30b9cff71a06f5608b8b37fe13e361834))
* **grpc:** wait for Serve before the stop hook returns ([#773](https://github.com/golusoris/golusoris/issues/773)) ([cd37d15](https://github.com/golusoris/golusoris/commit/cd37d15ebe03e3c47b833d7da98b7ef7cc4ed76c))
* **tus:** name the drain step when the stop deadline cuts the join short ([#776](https://github.com/golusoris/golusoris/issues/776)) ([af072ae](https://github.com/golusoris/golusoris/commit/af072ae2ecfd8d4874e19ead7a9e497f2f693440))

## [0.16.0](https://github.com/golusoris/golusoris/compare/v0.15.0...v0.16.0) (2026-10-10)


### Features

* **registry:** delete artifacts with their referrers and collect layout garbage ([#735](https://github.com/golusoris/golusoris/issues/735)) ([2e147eb](https://github.com/golusoris/golusoris/commit/2e147eb5d4073c0e2ee73e68d086941b9d21fcf6))
* **registry:** sign with AWS, GCP and Azure KMS keys ([#738](https://github.com/golusoris/golusoris/issues/738)) ([791ec0b](https://github.com/golusoris/golusoris/commit/791ec0b3ec888c96ca878b6fd3bca066f23aadeb))


### Bug Fixes

* **ci:** pull Docker Hub images through mirror.gcr.io ([#741](https://github.com/golusoris/golusoris/issues/741)) ([42b8cb6](https://github.com/golusoris/golusoris/commit/42b8cb637f43524d729a88277f07256c06e31ad7))
* **registry:** withhold a tampered blob's tail before it leaves the verifier ([#742](https://github.com/golusoris/golusoris/issues/742)) ([e44e83d](https://github.com/golusoris/golusoris/commit/e44e83d2a9d86993d575dd3c89bf99e39a22ef79))

## [0.15.0](https://github.com/golusoris/golusoris/compare/v0.14.0...v0.15.0) (2026-10-09)


### Features

* **registry:** sign OCI image layouts offline and add OIDC token sources ([#732](https://github.com/golusoris/golusoris/issues/732)) ([689ff72](https://github.com/golusoris/golusoris/commit/689ff72d45b173e80a205fffe2203d1cf1b36030))
* **registry:** sign with Vault and OpenBao transit keys ([#733](https://github.com/golusoris/golusoris/issues/733)) ([7e5be81](https://github.com/golusoris/golusoris/commit/7e5be814a61e2bd420db7df527ec684c7777a70f))

## [0.14.0](https://github.com/golusoris/golusoris/compare/v0.13.1...v0.14.0) (2026-10-09)


### Features

* **registry:** sign and verify images by digest with sigstore-go ([#726](https://github.com/golusoris/golusoris/issues/726)) ([0cd0629](https://github.com/golusoris/golusoris/commit/0cd062947c58b6741a63a2ac7c2cbf760917e650))
* **storage:** continue listings past one page with StartAfter ([#722](https://github.com/golusoris/golusoris/issues/722)) ([1da52f6](https://github.com/golusoris/golusoris/commit/1da52f67beb0c0d4716bb335b000be8af574bce3))


### Bug Fixes

* **ci:** expect the gosec x/tools pin in the Renovate policy test ([#729](https://github.com/golusoris/golusoris/issues/729)) ([fea6aa7](https://github.com/golusoris/golusoris/commit/fea6aa7ccf163c40ff97ccb8f22cdff307dcb754))
* **httpx:** forward CloseIdleConnections through the client's wrappers ([#721](https://github.com/golusoris/golusoris/issues/721)) ([7e1e769](https://github.com/golusoris/golusoris/commit/7e1e769d79a546d5dc91673b7a3251e43d7aa2f8))
* **migrate:** register the file source and build Windows drive URLs ([#725](https://github.com/golusoris/golusoris/issues/725)) ([a1a89e2](https://github.com/golusoris/golusoris/commit/a1a89e290b5537709163670486a14ce8188b905d))
* **pubsub:** resubscribe redis subscriptions and report the gap ([#723](https://github.com/golusoris/golusoris/issues/723)) ([4b7c487](https://github.com/golusoris/golusoris/commit/4b7c487cf0c593b87b77f83ca101b70e667e089d))
* **tus:** close the scratch cursor when a pass reaches directory end ([#718](https://github.com/golusoris/golusoris/issues/718)) ([7796ccc](https://github.com/golusoris/golusoris/commit/7796cccc1f78734ba29215460de8a27c20d64278))

## [0.13.1](https://github.com/golusoris/golusoris/compare/v0.13.0...v0.13.1) (2026-10-09)


### Bug Fixes

* **ci:** grant the release gate checks: read so tag runs start ([#711](https://github.com/golusoris/golusoris/issues/711)) ([f3d018e](https://github.com/golusoris/golusoris/commit/f3d018e4518affd044ac1d19fc0c8d03b22933db))
* **deps:** update module github.com/go-playground/validator/v10 to v10.30.5 ([#576](https://github.com/golusoris/golusoris/issues/576)) ([c21aacc](https://github.com/golusoris/golusoris/commit/c21aacc81d53b4080f1df862c9a1634e28a74bc8))
* **deps:** update module github.com/knadh/koanf/providers/env/v2 to v2.0.2 ([#587](https://github.com/golusoris/golusoris/issues/587)) ([9f8415b](https://github.com/golusoris/golusoris/commit/9f8415bf618aab305d7dd7d67d5e3163126755fc))
* **deps:** update module github.com/knadh/koanf/v2 to v2.3.8 ([#581](https://github.com/golusoris/golusoris/issues/581)) ([d2fb83f](https://github.com/golusoris/golusoris/commit/d2fb83f234b323cc5eba7be75f6b42c0d5456d03))
* **httpx:** stop the remaining clients from sharing http.DefaultTransport ([#708](https://github.com/golusoris/golusoris/issues/708)) ([5bf6d13](https://github.com/golusoris/golusoris/commit/5bf6d13e6cd212224ec4050f50b4fbc33b5d3b6e))
* **nfd:** retry Windows renames blocked by open readers ([#710](https://github.com/golusoris/golusoris/issues/710)) ([b03bb7a](https://github.com/golusoris/golusoris/commit/b03bb7a34409d6ad0ef4fab3cdbaf4a12aa4ed2e))
* **tus:** restart maintenance scans parked at directory end ([#715](https://github.com/golusoris/golusoris/issues/715)) ([f1c80d8](https://github.com/golusoris/golusoris/commit/f1c80d8bce9a6dd4f46b21e41551ba9588391246))


### Code Refactoring

* **tlsx:** merge internal/tlsfiles into core/tlsx ([#707](https://github.com/golusoris/golusoris/issues/707)) ([aa20169](https://github.com/golusoris/golusoris/commit/aa201696bda9244c664c57be2b0fad3249ac6eb2))

## [0.13.0](https://github.com/golusoris/golusoris/compare/v0.12.0...v0.13.0) (2026-10-09)


### ⚠ BREAKING CHANGES

* catch up with current Praetor and close the bug-ledger findings ([#633](https://github.com/golusoris/golusoris/issues/633))

### Features

* **bootstrap:** add a lean entry package for services ([d56793f](https://github.com/golusoris/golusoris/commit/d56793fd886650da7f69123de7c7d5d8d830d89f))
* **cache/twotier:** add an L1-only mode and cross-replica L1 invalidation ([772090e](https://github.com/golusoris/golusoris/commit/772090e2f21352654e62961355d5248228d16228))
* **clikit:** generate shell completions and man pages from the command tree ([b364430](https://github.com/golusoris/golusoris/commit/b364430dcf7bab6e9c0383a84946d9bcb1bd2d8c))
* **codec/jcs:** add RFC 8785 JSON canonicalisation ([b364430](https://github.com/golusoris/golusoris/commit/b364430dcf7bab6e9c0383a84946d9bcb1bd2d8c))
* **container/registry:** add credential keychain with cloud workload identity ([30acedc](https://github.com/golusoris/golusoris/commit/30acedcb37bec42feda68c75ca9478be673515c0))
* **container/registry:** push, pull and list referrers of OCI artifacts ([30acedc](https://github.com/golusoris/golusoris/commit/30acedcb37bec42feda68c75ca9478be673515c0))
* **core/config:** load Kubernetes secret directories and *_FILE env ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **core/config:** load Kubernetes secret directories and *_FILE env indirection ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **core/retry:** shared retry with capped exponential backoff and ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **core/retry:** shared retry with capped exponential backoff and jitter ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **core/tlsx:** reload TLS certificates from files on handshake ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **db/migrate:** migrate SQLite databases with golang-migrate's pure-Go driver ([bcb0891](https://github.com/golusoris/golusoris/commit/bcb08910daa0f85ac353019d9fd7567e3c3b6332))
* **db/pgx:** CloudNativePG password and certificate files, read-only ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **db/pgx:** CloudNativePG password and certificate files, read-only pool ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **db/timescale:** detect the edition and degrade TSL-only features ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **db/timescale:** detect the edition and degrade TSL-only features ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **db:** Timescale edition detection, CloudNativePG credentials, secret-file config and Helm value schemas ([#696](https://github.com/golusoris/golusoris/issues/696)) ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **deploy/helm:** add preStop drain and validated termination grace ([cfa22ae](https://github.com/golusoris/golusoris/commit/cfa22ae176f4dc366b97cc851eb1787a013ff194))
* **grpc:** client TLS, keepalive, and retry policy from config ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **grpc:** configurable keepalive, reloading mTLS, and readiness health ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **httpx:** file-based mTLS for the server, custom TLS for the client ([16f8978](https://github.com/golusoris/golusoris/commit/16f89782e6b7a0ea7fdd104d1f444f72a9b91edc))
* **idempotency:** enforce idempotency keys on gRPC unary calls ([772090e](https://github.com/golusoris/golusoris/commit/772090e2f21352654e62961355d5248228d16228))
* **idempotency:** share keys across replicas with Postgres, Redis and SQLite stores ([772090e](https://github.com/golusoris/golusoris/commit/772090e2f21352654e62961355d5248228d16228))
* **jobs/sqlite:** run the River queue on SQLite for standalone mode ([e7bb718](https://github.com/golusoris/golusoris/commit/e7bb71855de8cf3c845a4ba1eee1c91f9d612a33))
* **jobs:** add two-phase drain, backoff retry policy and job aliases ([e7bb718](https://github.com/golusoris/golusoris/commit/e7bb71855de8cf3c845a4ba1eee1c91f9d612a33))
* **jobs:** export queue depth metrics and opt-in OpenTelemetry tracing ([e7bb718](https://github.com/golusoris/golusoris/commit/e7bb71855de8cf3c845a4ba1eee1c91f9d612a33))
* **jsonschema:** generate Helm values schemas from koanf config structs ([58020a6](https://github.com/golusoris/golusoris/commit/58020a652c1e1014d6e09cf62562eb4e71386351))
* **jsonschema:** generate Helm values schemas from koanf config structs ([ea4d1a1](https://github.com/golusoris/golusoris/commit/ea4d1a1b2d6708b01217a92e18e6981c59d001f6))
* **junit:** write JUnit XML reports for CI gates ([b364430](https://github.com/golusoris/golusoris/commit/b364430dcf7bab6e9c0383a84946d9bcb1bd2d8c))
* **k8s/cnpg:** check CloudNativePG backup health ([0bd1191](https://github.com/golusoris/golusoris/commit/0bd119113d0d47fabb071b8fbe2f647474d3ea5b))
* **k8s/dra:** publish node devices as DRA ResourceSlices ([0bd1191](https://github.com/golusoris/golusoris/commit/0bd119113d0d47fabb071b8fbe2f647474d3ea5b))
* **k8s/health:** add opt-in readiness checks for Postgres, Redis and NATS ([cfa22ae](https://github.com/golusoris/golusoris/commit/cfa22ae176f4dc366b97cc851eb1787a013ff194))
* **k8s/health:** fail readiness and drain before servers stop ([cfa22ae](https://github.com/golusoris/golusoris/commit/cfa22ae176f4dc366b97cc851eb1787a013ff194))
* **k8s/keda:** serve a KEDA external scaler over jobs queue depth ([e7bb718](https://github.com/golusoris/golusoris/commit/e7bb71855de8cf3c845a4ba1eee1c91f9d612a33))
* **k8s/nfd:** write Node Feature Discovery local feature files ([0bd1191](https://github.com/golusoris/golusoris/commit/0bd119113d0d47fabb071b8fbe2f647474d3ea5b))
* **leader:** add named elections, IsLeader status and an always-leader backend ([0bd1191](https://github.com/golusoris/golusoris/commit/0bd119113d0d47fabb071b8fbe2f647474d3ea5b))
* **observability:** add metricdef, one metric catalog for services and generators ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **observability:** build PrometheusRules with mandatory runbooks and SLO burn-rate alerts ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **observability:** generate Grafana dashboards from metricdef in Go ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **observability:** let metricdef describe external and summary metrics ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **otel:** serve OTel metrics on /metrics with trace exemplars ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **otel:** stamp trace IDs on slog records and bridge the injected logger ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **outbox:** store CloudEvents attributes and publish rows as CloudEvents ([00bf61c](https://github.com/golusoris/golusoris/commit/00bf61c65e2c31d951d8803787635e71b70d13e9))
* **pubsub/cloudevents:** add a CloudEvents 1.0 envelope ([00bf61c](https://github.com/golusoris/golusoris/commit/00bf61c65e2c31d951d8803787635e71b70d13e9))
* **pubsub/kafka:** add SASL, a TLS CA file and CloudEvents records ([00bf61c](https://github.com/golusoris/golusoris/commit/00bf61c65e2c31d951d8803787635e71b70d13e9))
* **pubsub/nats:** add creds, NKey and TLS auth plus deduplicated CloudEvents publishing ([00bf61c](https://github.com/golusoris/golusoris/commit/00bf61c65e2c31d951d8803787635e71b70d13e9))
* **storage/azblob:** add an Azure Blob Storage backend with user delegation SAS ([5c0c8b5](https://github.com/golusoris/golusoris/commit/5c0c8b58dc696e538c6d5ad7cfc5f4276976eeeb))
* **storage/gcs:** add a Google Cloud Storage backend with keyless signed URLs ([5c0c8b5](https://github.com/golusoris/golusoris/commit/5c0c8b58dc696e538c6d5ad7cfc5f4276976eeeb))
* **storage:** presigned PUT, multipart upload, copy, and role credentials for S3 ([5c0c8b5](https://github.com/golusoris/golusoris/commit/5c0c8b58dc696e538c6d5ad7cfc5f4276976eeeb))
* **testutil:** add promcheck, failing tests when queries name unemitted metrics ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))


### Bug Fixes

* catch up with current Praetor and close the bug-ledger findings ([#633](https://github.com/golusoris/golusoris/issues/633)) ([511c84d](https://github.com/golusoris/golusoris/commit/511c84df54d27ef5cb8e3ca1e8a0e67417d7ff70))
* **ci:** unbreak gosec and the test pre-pull, and gate releases on green CI ([1ac7e11](https://github.com/golusoris/golusoris/commit/1ac7e112d9e24c2df441fab646b2c331ce696021))
* **deploy:** filter shipped HTTP rules on the label otelhttp emits ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **deps:** move to Go 1.27.2 and golang.org/x/net v0.60.0 for the October security release ([#706](https://github.com/golusoris/golusoris/issues/706)) ([7077742](https://github.com/golusoris/golusoris/commit/7077742860f7943e836d283651f7cb350be01c6f))
* **deps:** pin excelize to upstream master, past the fixes for all 18 published advisories ([#691](https://github.com/golusoris/golusoris/issues/691)) ([2fac284](https://github.com/golusoris/golusoris/commit/2fac2844cdd3fd196a8a0ce88b0da3b16db8272b))
* **deps:** update aws-sdk-go-v2 monorepo ([#567](https://github.com/golusoris/golusoris/issues/567)) ([e013f76](https://github.com/golusoris/golusoris/commit/e013f76935262978b64d7d0b84430fe65960b5e4))
* **deps:** update github.com/chromedp/cdproto digest to a19bff2 ([#566](https://github.com/golusoris/golusoris/issues/566)) ([f5d7e8f](https://github.com/golusoris/golusoris/commit/f5d7e8f698c5cf2b354ffcfe0c2f1365bbcf9987))
* **deps:** update github.com/jackc/pglogrepl digest to 662581b ([#579](https://github.com/golusoris/golusoris/issues/579)) ([9a28361](https://github.com/golusoris/golusoris/commit/9a2836139f6b80e7d974fc0f6dca83d07884842e))
* **deps:** update golang.org/x/exp digest to 7677206 ([#586](https://github.com/golusoris/golusoris/issues/586)) ([9dac7d0](https://github.com/golusoris/golusoris/commit/9dac7d00f15433e4cde7f6d0f328c75b3bcd482d))
* **deps:** update kubernetes monorepo to v0.37.1 ([#569](https://github.com/golusoris/golusoris/issues/569)) ([d172801](https://github.com/golusoris/golusoris/commit/d1728013e479c335efd9980d3f658f7033af7558))
* **deps:** update module charm.land/bubbletea/v2 to v2.0.10 ([#570](https://github.com/golusoris/golusoris/issues/570)) ([b4a1c07](https://github.com/golusoris/golusoris/commit/b4a1c07db50a5c8f4f68fa9b783f67cddfae5f1a))
* **deps:** update module github.com/autobrr/go-qbittorrent to v1.19.0 ([#421](https://github.com/golusoris/golusoris/issues/421)) ([0e01ea1](https://github.com/golusoris/golusoris/commit/0e01ea1e529daa9772bd61232e50e6dd8878f91f))
* **deps:** update module github.com/aws/smithy-go to v1.28.2 ([#388](https://github.com/golusoris/golusoris/issues/388)) ([2e2a1ce](https://github.com/golusoris/golusoris/commit/2e2a1cee39ca47e77f63e2dae0b281846c1a2989))
* **deps:** update module github.com/brianvoe/gofakeit/v7 to v7.17.1 ([#389](https://github.com/golusoris/golusoris/issues/389)) ([405833d](https://github.com/golusoris/golusoris/commit/405833dd1c58fe7158653785b7bd2b114fdfa03a))
* **deps:** update module github.com/caddyserver/certmagic to v0.25.6 ([#571](https://github.com/golusoris/golusoris/issues/571)) ([bcb44e4](https://github.com/golusoris/golusoris/commit/bcb44e4d6bb4a972fe5df7c54c614165564edce8))
* **deps:** update module github.com/ethereum/go-ethereum to v1.17.7 ([#572](https://github.com/golusoris/golusoris/issues/572)) ([5eb2034](https://github.com/golusoris/golusoris/commit/5eb2034233ddcd394e73eb4732f5a523ce7fb43a))
* **deps:** update module github.com/go-webauthn/webauthn to v0.18.2 ([#425](https://github.com/golusoris/golusoris/issues/425)) ([841d4f8](https://github.com/golusoris/golusoris/commit/841d4f84e3140c32d271e80a924efbc2a66dfdd6))
* **deps:** update module github.com/golusoris/golusoris to v0.12.0 ([#552](https://github.com/golusoris/golusoris/issues/552)) ([1ae691d](https://github.com/golusoris/golusoris/commit/1ae691dee88428f878d8c48ca030e441d15cdf45))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.3 ([#577](https://github.com/golusoris/golusoris/issues/577)) ([7a88afc](https://github.com/golusoris/golusoris/commit/7a88afcf14033c3cadb8ba1094e9869b79ed1926))
* **deps:** update module github.com/hajimehoshi/ebiten/v2 to v2.10.4 ([#580](https://github.com/golusoris/golusoris/issues/580)) ([3233761](https://github.com/golusoris/golusoris/commit/3233761457dae28a08ab61ef5c351600498ae564))
* **deps:** update module github.com/lmittmann/tint to v1.2.1 ([#582](https://github.com/golusoris/golusoris/issues/582)) ([2cc0269](https://github.com/golusoris/golusoris/commit/2cc0269c16f980a858aa7daa2de9df2d6b64363c))
* **deps:** update module github.com/nats-io/nats.go to v1.54.0 ([#397](https://github.com/golusoris/golusoris/issues/397)) ([14ffc8f](https://github.com/golusoris/golusoris/commit/14ffc8f44500eddcd21961477ac3cf67166ba417))
* **deps:** update module github.com/onsi/ginkgo/v2 to v2.33.0 ([#559](https://github.com/golusoris/golusoris/issues/559)) ([d8bcf45](https://github.com/golusoris/golusoris/commit/d8bcf45ea0d836c3584a5fb24febf9651844cba7))
* **deps:** update module github.com/onsi/gomega to v1.43.1 ([#557](https://github.com/golusoris/golusoris/issues/557)) ([44aec06](https://github.com/golusoris/golusoris/commit/44aec06cd03f9125855405064448f52387f86f6f))
* **deps:** update module github.com/pact-foundation/pact-go/v2 to v2.8.0 ([#399](https://github.com/golusoris/golusoris/issues/399)) ([87b9629](https://github.com/golusoris/golusoris/commit/87b962942531fa23af6c003af4b6f6227239e88d))
* **deps:** update module github.com/pulumi/pulumi-aws/sdk/v7 to v7.47.0 ([#402](https://github.com/golusoris/golusoris/issues/402)) ([ffd8532](https://github.com/golusoris/golusoris/commit/ffd85327e1640a2b23d7da5726d95d99904d820c))
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.263.0 ([#354](https://github.com/golusoris/golusoris/issues/354)) ([0ae79d4](https://github.com/golusoris/golusoris/commit/0ae79d4d20fb249f6003592bb48038c4b9838805))
* **deps:** update module github.com/solana-foundation/solana-go/v2 to v2.1.0 ([#553](https://github.com/golusoris/golusoris/issues/553)) ([9df97ae](https://github.com/golusoris/golusoris/commit/9df97ae6e729e9b9afd25102a51d6c373c04bbaf))
* **deps:** update module github.com/tus/tusd/v2 to v2.10.1 ([#558](https://github.com/golusoris/golusoris/issues/558)) ([ee1af08](https://github.com/golusoris/golusoris/commit/ee1af08dc6158b7c7b9f3bfc9358ad63ac3cca14))
* **deps:** update module github.com/twmb/franz-go to v1.22.0 ([#560](https://github.com/golusoris/golusoris/issues/560)) ([9bbac67](https://github.com/golusoris/golusoris/commit/9bbac67d6bb7663ca0eb1d577244365e005c3787))
* **httpx/client:** give clients without a transport their own clone ([#698](https://github.com/golusoris/golusoris/issues/698)) ([b9bc2ab](https://github.com/golusoris/golusoris/commit/b9bc2abc60486e8a386ec04333287f1065ca8bd3))
* **httpx:** keep http.route on OTel metrics behind request-replacing middleware ([b9d3f5c](https://github.com/golusoris/golusoris/commit/b9d3f5cbe881a2c4dce02824ae64630f77f44dff))
* **jobs:** keep River running after the fx start context ends ([e7bb718](https://github.com/golusoris/golusoris/commit/e7bb71855de8cf3c845a4ba1eee1c91f9d612a33))
* **mcp:** stop the streamable-HTTP server cleanly while clients are connected ([#651](https://github.com/golusoris/golusoris/issues/651)) ([25fcf42](https://github.com/golusoris/golusoris/commit/25fcf427944f6acb0efff69243447332291c6526))

## [0.12.0](https://github.com/golusoris/golusoris/compare/v0.11.0...v0.12.0) (2026-09-15)


### Features

* **governance:** declare HISS-20 enforcement coverage ([#545](https://github.com/golusoris/golusoris/issues/545)) ([884d23d](https://github.com/golusoris/golusoris/commit/884d23d073cda350f8678621b7fece17d29cdd89))
* **security:** enforce reference safety, static determinism and bounded concurrency ([#541](https://github.com/golusoris/golusoris/issues/541)) ([2651201](https://github.com/golusoris/golusoris/commit/26512010df28df3e2208f892ccbd3d53433e1412))


### Bug Fixes

* **deps:** update module github.com/golusoris/golusoris to v0.11.0 ([#547](https://github.com/golusoris/golusoris/issues/547)) ([233795a](https://github.com/golusoris/golusoris/commit/233795a8e0314962525a524cb65774401638782d))
* **deps:** update module github.com/golusoris/golusoris/core to v0.9.2 ([#543](https://github.com/golusoris/golusoris/issues/543)) ([02caa73](https://github.com/golusoris/golusoris/commit/02caa735db91e5cbb2ee903a22655830e6ba4168))
* **deps:** update module modernc.org/sqlite to v1.59.0 ([#548](https://github.com/golusoris/golusoris/issues/548)) ([72b39ba](https://github.com/golusoris/golusoris/commit/72b39ba4086ba30bab9d58ef171592b558dd9e2d))

## [0.11.0](https://github.com/golusoris/golusoris/compare/v0.10.2...v0.11.0) (2026-09-15)


### Features

* **archive:** add recursive directory copy via otiai10/copy ([#515](https://github.com/golusoris/golusoris/issues/515)) ([90c8555](https://github.com/golusoris/golusoris/commit/90c8555daaf2d11d87b431114a8c55e032e322c7))
* **container/registry:** add OCI/Docker registry client ([#519](https://github.com/golusoris/golusoris/issues/519)) ([0ed24c6](https://github.com/golusoris/golusoris/commit/0ed24c647af5fdf16c88b3e47ffa1a5bdb76a12c))
* **jsonschema:** add round-trip schema generation from Go types ([#511](https://github.com/golusoris/golusoris/issues/511)) ([c9b897f](https://github.com/golusoris/golusoris/commit/c9b897f4771cb8ed99baeaa6d34375db3dd7b897))
* **k8s/nri:** add containerd NRI plugin hooks scaffold ([#526](https://github.com/golusoris/golusoris/issues/526)) ([baaeb89](https://github.com/golusoris/golusoris/commit/baaeb89347e7a0aacc5c1c66ff504a617fb424cb))
* **pubsub:** add GCP Pub/Sub backend beside kafka and nats ([#520](https://github.com/golusoris/golusoris/issues/520)) ([7e6133e](https://github.com/golusoris/golusoris/commit/7e6133e86f4ba6efcf12599b8506a50a0dc7ee2f))
* **storage/safety:** add magic-byte content-type detection ([#514](https://github.com/golusoris/golusoris/issues/514)) ([0a49d36](https://github.com/golusoris/golusoris/commit/0a49d36b514e0c722bdb0d86f11954cb7f795b39))
* **testutil:** add csvutil-based fixture codec ([#512](https://github.com/golusoris/golusoris/issues/512)) ([c7473af](https://github.com/golusoris/golusoris/commit/c7473afda8ba115828f5cab14bb77c98edb458c0))
* **testutil:** add ginkgofx, an fx-aware Ginkgo BDD lifecycle wrapper ([#518](https://github.com/golusoris/golusoris/issues/518)) ([cac201c](https://github.com/golusoris/golusoris/commit/cac201c435ede54b5341e7ada1b4575277cb4cbd))


### Bug Fixes

* **deps:** update module github.com/golusoris/golusoris to v0.10.2 ([#523](https://github.com/golusoris/golusoris/issues/523)) ([1d5c4a8](https://github.com/golusoris/golusoris/commit/1d5c4a8ba2638f881a4497202d37a563ae3921a8))
* **deps:** update module github.com/golusoris/golusoris/core to v0.9.1 ([#504](https://github.com/golusoris/golusoris/issues/504)) ([b750f13](https://github.com/golusoris/golusoris/commit/b750f13238c0fcb06cfe10e500ee44a8cb12344b))
* **deps:** update module github.com/redis/rueidis to v1.0.78 ([#383](https://github.com/golusoris/golusoris/issues/383)) ([0f9a5f8](https://github.com/golusoris/golusoris/commit/0f9a5f838a824c3bc6928e2051db65e9feeb1597))
* **deps:** update module github.com/twmb/franz-go to v1.21.7 ([#505](https://github.com/golusoris/golusoris/issues/505)) ([dd96a33](https://github.com/golusoris/golusoris/commit/dd96a3395b3622813aef56966985c87ddc28a6ce))
* **deps:** update module go.temporal.io/sdk to v1.49.0 ([#405](https://github.com/golusoris/golusoris/issues/405)) ([11fed89](https://github.com/golusoris/golusoris/commit/11fed89058ef5670031a534f83f077d061323fd4))
* **deps:** update module google.golang.org/api to v0.298.0 ([#535](https://github.com/golusoris/golusoris/issues/535)) ([e83e50e](https://github.com/golusoris/golusoris/commit/e83e50e1c2c61cbbe29a669e2fef7a4c6e6e5c05))
* **hooks:** resolve Claude Code hook scripts from the project root ([#528](https://github.com/golusoris/golusoris/issues/528)) ([c0e76c7](https://github.com/golusoris/golusoris/commit/c0e76c7da18e1a38446abd4e8f9b6a551c263c19))


### Code Refactoring

* **ai:** reduce complexity of Stream, SaveModel, Run, Work, List below HISS-04 caps ([#537](https://github.com/golusoris/golusoris/issues/537)) ([0e5ce0a](https://github.com/golusoris/golusoris/commit/0e5ce0a3c5125b92eafc25bd7e5a99d400dde3ce))
* **auth:** reduce complexity of impersonate, oauth2server and scim handlers below the HISS-04 caps ([#529](https://github.com/golusoris/golusoris/issues/529)) ([5b0cc25](https://github.com/golusoris/golusoris/commit/5b0cc25b5b7428240b3bea2ede04bd1013036560))
* **hiss04:** reduce complexity of List/runLoop/Run/Search/FinishUpload below HISS-04 caps ([#534](https://github.com/golusoris/golusoris/issues/534)) ([d596d69](https://github.com/golusoris/golusoris/commit/d596d69ba7e79bf5ba2256133d8e7b4cc2562b42))
* **http-realtime:** reduce complexity of TrustProxy, Middleware, Hub.Handler, Signaler.Handler, proxyHandler below the HISS-04 caps ([#533](https://github.com/golusoris/golusoris/issues/533)) ([9391a81](https://github.com/golusoris/golusoris/commit/9391a81d9e9743803d91497e00de5f9db106cd31))
* **notify:** reduce complexity of Send/NewSender helpers below the HISS-04 caps ([#530](https://github.com/golusoris/golusoris/issues/530)) ([76ee5ca](https://github.com/golusoris/golusoris/commit/76ee5cabb7dda79e58bbbbc7d516f9e2de9ed874))
* **otel,selfupdate,sockmap,astx:** reduce complexity below HISS-04 caps ([#536](https://github.com/golusoris/golusoris/issues/536)) ([9a6c96b](https://github.com/golusoris/golusoris/commit/9a6c96b736fca021e5ee66d3cda6d7a3e94bc217))
* **storage,webhooks,archive:** reduce complexity of findAPP1, lexicalReject, verifyStripe, deliver, Extract below the HISS-04 caps ([#532](https://github.com/golusoris/golusoris/issues/532)) ([36ab074](https://github.com/golusoris/golusoris/commit/36ab074eb24307815211f0c11cdb9275f7037dc4))

## [0.10.2](https://github.com/golusoris/golusoris/compare/v0.10.1...v0.10.2) (2026-09-15)


### Bug Fixes

* **deps:** update module github.com/golusoris/golusoris to v0.10.1 ([#502](https://github.com/golusoris/golusoris/issues/502)) ([3535654](https://github.com/golusoris/golusoris/commit/3535654fa8ac0d87a886263f0b55d05f410c2d93))
* **template:** pin the reusable workflows at v0.10.1 ([#500](https://github.com/golusoris/golusoris/issues/500)) ([4438564](https://github.com/golusoris/golusoris/commit/4438564d70c4e8de3fecded515c1cb5225d38747))


### Code Refactoring

* **hiss:** fix the eight baselined invariant infractions (strict-zero-debt) ([#503](https://github.com/golusoris/golusoris/issues/503)) ([60d4d69](https://github.com/golusoris/golusoris/commit/60d4d695349f1c32a26f5931027ecc0df86f4fe4))

## [0.10.1](https://github.com/golusoris/golusoris/compare/v0.10.0...v0.10.1) (2026-09-15)


### Bug Fixes

* **ci:** make ci-go.yml safe to fan out over a module matrix ([#498](https://github.com/golusoris/golusoris/issues/498)) ([85f36d8](https://github.com/golusoris/golusoris/commit/85f36d86583630548819abc007db373b519c4859))

## [0.10.0](https://github.com/golusoris/golusoris/compare/v0.9.0...v0.10.0) (2026-09-14)


### Features

* **ci:** add runs-on and working-directory inputs to the reusable Go workflow ([#487](https://github.com/golusoris/golusoris/issues/487)) ([34ac8fb](https://github.com/golusoris/golusoris/commit/34ac8fb83ef734d697e0abbad8dead0521a9728f))


### Bug Fixes

* **deps:** refresh spectral lockfile to clear nine high npm advisories ([#486](https://github.com/golusoris/golusoris/issues/486)) ([dee1469](https://github.com/golusoris/golusoris/commit/dee1469447e489ca4ca351f2d2baaa140e732737))
* **deps:** update module github.com/golusoris/golusoris to v0.9.0 ([#491](https://github.com/golusoris/golusoris/issues/491)) ([a38cd72](https://github.com/golusoris/golusoris/commit/a38cd72e037acadd6daca5502a85adf3db944433))
* **governance:** make the praetor audit pass (devcontainer, HISS-01 recursion) ([#493](https://github.com/golusoris/golusoris/issues/493)) ([dfb3356](https://github.com/golusoris/golusoris/commit/dfb3356206b8d7eb93dafae3e49526fa355b7a6a))
* **template:** drop retired CodeQL job and make Scorecard callable again ([#484](https://github.com/golusoris/golusoris/issues/484)) ([1584ef6](https://github.com/golusoris/golusoris/commit/1584ef654e3205c64f69761f7b9ddbab2ccfdc12))


### Code Refactoring

* **governance:** move lint and gosec configs to praetor's canonical paths ([#494](https://github.com/golusoris/golusoris/issues/494)) ([8dad6ef](https://github.com/golusoris/golusoris/commit/8dad6ef7d3770e3bb02857506449ae22be6a7ea6))

## [0.9.0](https://github.com/golusoris/golusoris/compare/v0.8.0...v0.9.0) (2026-09-14)


### ⚠ BREAKING CHANGES

* **deps:** update solana-go to v2 under its new module path ([#479](https://github.com/golusoris/golusoris/issues/479))
* **runtime:** HISS-07/HISS-02 burn-down for the runtime group ([#467](https://github.com/golusoris/golusoris/issues/467))
* **core:** HISS-07/02 burn-down for codec/yaml, config, id, mcp ([#474](https://github.com/golusoris/golusoris/issues/474))
* **media:** HISS-02/07 burn-down across the media package group ([#471](https://github.com/golusoris/golusoris/issues/471))
* **httpx:** HISS-07/HISS-04 burn-down for the httpx group ([#470](https://github.com/golusoris/golusoris/issues/470))
* **auth:** error returns replace panics, rand and close discards ([#469](https://github.com/golusoris/golusoris/issues/469))
* **saas:** burn down HISS-02/07; money/plugin return errors ([#466](https://github.com/golusoris/golusoris/issues/466))
* **core:** the ten core packages move to github.com/golusoris/golusoris/core/...; the Go toolchain floor rises to 1.27.0; the licence changes from MIT to EUPL-1.2 from this release on.

### Features

* §4.16b specialty sub-modules + deploy/crossplane (step 17 §4.16b) ([713031e](https://github.com/golusoris/golusoris/commit/713031eb87dc745db0a1b4af14b8bd2f8e07bb95))
* **§4.21-23:** rebuild workflow, template files, upstream doc snapshots ([6f85e61](https://github.com/golusoris/golusoris/commit/6f85e6128f09c151f275b164a0cb550768d6aa26))
* add comprehensive integration tests for OIDC and passkeys module ([#14](https://github.com/golusoris/golusoris/issues/14)) ([19da38a](https://github.com/golusoris/golusoris/commit/19da38a038be6325f022feafbbbdebe9e911d83e))
* add pdf, ocr, media/img, media/av, media/cv sub-modules (Step 13) ([17199ed](https://github.com/golusoris/golusoris/commit/17199eddd96bd3aa521a4a7200d11e3862321334))
* **ai/tiny/gemma:** LoRA fine-tune trainer for Gemma 3 / Gemma 3n ([4cb3410](https://github.com/golusoris/golusoris/commit/4cb3410b5ee3c32d50fdfb8e9acfc76daa5f056f))
* **ai/tiny/litert:** MediaPipe Model Maker trainer → .tflite ([20a1a9c](https://github.com/golusoris/golusoris/commit/20a1a9cf8b9f80bd28b1dd8b6c740b25cb4c6089))
* **ai/tiny/serve/fleet:** distributed inference recipe over jobs/ + leader/ ([#92](https://github.com/golusoris/golusoris/issues/92)) ([#267](https://github.com/golusoris/golusoris/issues/267)) ([b4b781f](https://github.com/golusoris/golusoris/commit/b4b781ffad2666a868dc9a3dee16d9f0dd0af8a3))
* **ai/tiny/serve/ollama:** Predictor for Gemma via Ollama HTTP ([1a59fd9](https://github.com/golusoris/golusoris/commit/1a59fd9dd3033048db366bd88fe0e2969245ec25))
* **ai/tiny:** foundation — types + registry for tiny task-specific models ([c8b5dcc](https://github.com/golusoris/golusoris/commit/c8b5dcc2dbb0bf6b14760d0d11bd8dd035f512be))
* **ai/tiny:** tflite serve adapter + per-tenant PG-backed registry ([#156](https://github.com/golusoris/golusoris/issues/156)) ([#266](https://github.com/golusoris/golusoris/issues/266)) ([b65b72e](https://github.com/golusoris/golusoris/commit/b65b72e898928baabe7f0cdfc7eb29cd0e5a5438))
* **ai:** add Claude Code skills + migration guide (Step 23) ([4a760c7](https://github.com/golusoris/golusoris/commit/4a760c724ef5be23a1113dd0794bee14b571781d))
* **ai:** cherry-pick community skills + 2 more superpowers skills ([15e2c81](https://github.com/golusoris/golusoris/commit/15e2c818b31148ad9b5cac733c19b564ed976436))
* **ai:** vendor 9 obra/superpowers meta-skills + amend V0.1.0 pre-tag checklist ([cfac043](https://github.com/golusoris/golusoris/commit/cfac04305e3dfaed720ebbc88ea02e976832dccb))
* **ai:** wire actual Claude Code hooks — guard-bash, guard-go-edit, format-go-write ([3cba062](https://github.com/golusoris/golusoris/commit/3cba0620e8b86faadd2eb0f2479930443e7b0d07))
* **ai:** wire fx.Module for ai/llm + ai/vector (closes [#143](https://github.com/golusoris/golusoris/issues/143)) ([#206](https://github.com/golusoris/golusoris/issues/206)) ([c502d2c](https://github.com/golusoris/golusoris/commit/c502d2ceef230762021e09917d084718dd1cc60a))
* **auth, authz:** add jwt, apikey, oidc, session + casbin authz (Step 9) ([656b69e](https://github.com/golusoris/golusoris/commit/656b69efaa60f9a2efe333973f2f51011586f2f2))
* **auth:** add lockout/captcha/policy/recovery/magiclink/linking/impersonate/passkeys/scim/oauth2server (Step 9 cont.) ([db79694](https://github.com/golusoris/golusoris/commit/db79694ab071928a80f7c673eb5effc9385ad587))
* big-stacks completion + docs + net modules (step 17 final) ([baf08e0](https://github.com/golusoris/golusoris/commit/baf08e057aae1838225cd77e7a2743254b90c1e9))
* build the 9 remaining catalog gap-modules ([#99](https://github.com/golusoris/golusoris/issues/99)) ([#298](https://github.com/golusoris/golusoris/issues/298)) ([be0a187](https://github.com/golusoris/golusoris/commit/be0a1878aea65f49fff5b5708569b4ed5d26b1f5))
* **cache:** add memory, redis, singleflight + testutil/redis (Step 8) ([45ba52c](https://github.com/golusoris/golusoris/commit/45ba52c3aaa6df706448f44bd8267cc0a1979dc5))
* **ci:** add container + system-packages inputs to ci-go.yml ([#184](https://github.com/golusoris/golusoris/issues/184)) ([#292](https://github.com/golusoris/golusoris/issues/292)) ([00afcb6](https://github.com/golusoris/golusoris/commit/00afcb6cc88650118612ec9a3beae0c4a55a3859))
* **ci:** add reusable workflows + app template (Step 22) ([9b6d7d3](https://github.com/golusoris/golusoris/commit/9b6d7d305c7dd6874c654a8c029bbbca047e33c2))
* **clikit:** one-shot RunE variant for CLIs ([#251](https://github.com/golusoris/golusoris/issues/251)) ([#257](https://github.com/golusoris/golusoris/issues/257)) ([a080595](https://github.com/golusoris/golusoris/commit/a080595dbe4306d90bc7bb15ee108edb8f11a122))
* **cmd:** add golusoris CLI + golusoris-mcp server (Step 20) ([8308f65](https://github.com/golusoris/golusoris/commit/8308f65735d9fc2e3c155acbc2690c2547a608b4))
* **commerce:** money type + Stripe client (Step 15) ([02a2d29](https://github.com/golusoris/golusoris/commit/02a2d292f9c9b86f7de86a2644ffe170ac883da5))
* **container:** add runtime/ — unified k8s/docker/podman/systemd/bare identity (Step 6.5a) ([1d267a7](https://github.com/golusoris/golusoris/commit/1d267a71d9fad898f9097f8bd17a890c8a7a5de8))
* **core:** lean core sub-module, capability contract, EUPL-1.2, praetor governance ([#447](https://github.com/golusoris/golusoris/issues/447)) ([f81b1d9](https://github.com/golusoris/golusoris/commit/f81b1d988662dd055cd69836fd319da04f36e21f))
* **crypto:** load-shedding hasher + fx Encryptor + SecureToken ([#167](https://github.com/golusoris/golusoris/issues/167)) ([#247](https://github.com/golusoris/golusoris/issues/247)) ([57cafa7](https://github.com/golusoris/golusoris/commit/57cafa7dd0332b33a4134ec56f0873a4f36de554))
* **db/bun:** uptrace/bun ORM module over the db/pgx pool ([#158](https://github.com/golusoris/golusoris/issues/158)) ([#233](https://github.com/golusoris/golusoris/issues/233)) ([e6087a9](https://github.com/golusoris/golusoris/commit/e6087a989e30b6f765e764846b1a496881b27f78))
* **db/cdc:** add PostgreSQL logical-replication WAL consumer (step 18) ([b3d08f2](https://github.com/golusoris/golusoris/commit/b3d08f214d8a6ec3eaf58a745d522b93a8e6389e))
* **db/migrate:** expose Force(version) for dirty-state recovery ([#161](https://github.com/golusoris/golusoris/issues/161)) ([#243](https://github.com/golusoris/golusoris/issues/243)) ([ffe229e](https://github.com/golusoris/golusoris/commit/ffe229ecc40642f463dd237a9f96cb9e31177114))
* **db/pgx:** allow injecting custom pgx.QueryTracers ([#160](https://github.com/golusoris/golusoris/issues/160)) ([#242](https://github.com/golusoris/golusoris/issues/242)) ([65b6458](https://github.com/golusoris/golusoris/commit/65b6458924df61e561beb322f752a49d5497fdc4))
* **db:** add clickhouse + geo + timescale packages (Step 17 cont.) ([21e5beb](https://github.com/golusoris/golusoris/commit/21e5beb58f7ddab9dee8a99035d912445de3fb50))
* **db:** add db/pgx + db/migrate + db/sqlc + testutil/pg (Step 2) ([ace338f](https://github.com/golusoris/golusoris/commit/ace338f5001755a2b8d53a71524f0b12dabc6b09))
* **deploy:** add Helm chart + observability manifests (Step 21 partial) ([abccb7c](https://github.com/golusoris/golusoris/commit/abccb7cd6592b06d60762ba6270831ec1c440497))
* **deploy:** add Loki/Promtail + backup CronJob + Terraform + Flux + ArgoCD (Step 21 cont.) ([bf54bff](https://github.com/golusoris/golusoris/commit/bf54bffd8b08ac32f23663cca4f2012486c37302))
* **examples:** add minimal + full composition examples (Step 24) ([f3bfcca](https://github.com/golusoris/golusoris/commit/f3bfccaebc87fe29a7d450f3f21bf0a99f5f3d9b))
* **files:** storage, hash, markdown, archive, rangeserve, fs/watch (Step 13) ([90b8f5b](https://github.com/golusoris/golusoris/commit/90b8f5b5496a65497a77748bcf2ea7017d7846a5))
* **fx:** wire fx.Module + umbrella vars for 8 packages (closes [#148](https://github.com/golusoris/golusoris/issues/148)) ([#205](https://github.com/golusoris/golusoris/issues/205)) ([0d12f35](https://github.com/golusoris/golusoris/commit/0d12f359d9d10678115641332b41a296882064fe))
* **golusoris:** wire golusoris.MCP umbrella var ([#272](https://github.com/golusoris/golusoris/issues/272)) ([2f2306c](https://github.com/golusoris/golusoris/commit/2f2306c7685b837ac775dd59c75111ad1d9fc0e5))
* **graphql:** add gqlgen fx module scaffold (step 19) ([30b2d07](https://github.com/golusoris/golusoris/commit/30b2d0722e689de3dbfb2b18392e6889042c53a1))
* **grpc:** add gRPC server + ConnFactory fx module (step 17) ([6772525](https://github.com/golusoris/golusoris/commit/6772525aeae575e86746a29860341b0c3e905ddf))
* **grpc:** inject ServerOptions via fx group + bounded hard-stop ([#225](https://github.com/golusoris/golusoris/issues/225)) ([#244](https://github.com/golusoris/golusoris/issues/244)) ([35a7008](https://github.com/golusoris/golusoris/commit/35a70086a4414758682cc4784d55190b05b9196e))
* **grpc:** ProvideServerOptionFn for fx-dependent interceptors ([#269](https://github.com/golusoris/golusoris/issues/269)) ([#278](https://github.com/golusoris/golusoris/issues/278)) ([c4ba9af](https://github.com/golusoris/golusoris/commit/c4ba9af1b3aed7831cdb919562b91de5ba57681f))
* **httpx/client:** add outbound client with retry + breaker + OTel (Step 3b) ([116996c](https://github.com/golusoris/golusoris/commit/116996c220844ccfc07845bd9cffe0ceaea79930))
* **httpx:** add cors + csrf + ratelimit + geofence (Step 4b) ([215b7a1](https://github.com/golusoris/golusoris/commit/215b7a10beef8f0ea90b914951e71643fb07ead8))
* **httpx:** add form + htmx + vite + static + hashfs (Step 4a) ([1095385](https://github.com/golusoris/golusoris/commit/1095385b0a99f750ba2e759c0fbfbe89ce7f301c))
* **httpx:** add server + router + middleware (Step 3a) ([5815085](https://github.com/golusoris/golusoris/commit/58150853e7854a97ba15d7a9a07845f7e5a25668))
* **httpx:** add ws + autotls pluggable (autocert + certmagic) (Step 4c) ([2a4db2f](https://github.com/golusoris/golusoris/commit/2a4db2f3a2737d422c20121ce4f6e6a34f117b19))
* implement 5 P1 gaps — senders, two-tier cache, MultiSearch, stripe tests, S3 ([#207](https://github.com/golusoris/golusoris/issues/207)) ([18b5240](https://github.com/golusoris/golusoris/commit/18b5240ada1b7c8a0138946559b590373ce621f9))
* initial framework scaffold (Step 1 — Core) ([f2bdd15](https://github.com/golusoris/golusoris/commit/f2bdd154cc3795ba40a5d4ab282aec12ae4f2492))
* **integrations:** add geoip + secrets packages (Step 16 partial) ([0694168](https://github.com/golusoris/golusoris/commit/0694168feef18ef58a95fa32b8f06f75492129bc))
* **jobs, outbox:** add river job queue + transactional outbox (Step 7) ([f5a58e0](https://github.com/golusoris/golusoris/commit/f5a58e01475d684e7a4b11248e5877d33d234ac9))
* **jobs:** advisory-lock-guarded river schema migration helper ([#164](https://github.com/golusoris/golusoris/issues/164)) ([#258](https://github.com/golusoris/golusoris/issues/258)) ([7fd58fc](https://github.com/golusoris/golusoris/commit/7fd58fcfbe23fc6aa13c3812abd872812c8e779d))
* **jobs:** multi-queue support + river config parity ([#162](https://github.com/golusoris/golusoris/issues/162)) ([#248](https://github.com/golusoris/golusoris/issues/248)) ([694f285](https://github.com/golusoris/golusoris/commit/694f2859cebfab2f3cb98d0c968b27b32cde46bb))
* **jobs:** optional metrics/observability hook (insert + lifecycle) ([#163](https://github.com/golusoris/golusoris/issues/163)) ([#256](https://github.com/golusoris/golusoris/issues/256)) ([12c9739](https://github.com/golusoris/golusoris/commit/12c9739616128e52aa462d8d61e6f029ed0a5bb0))
* **k8s/health, statuspage:** degraded state, Details, net/http mount, startup gate ([#165](https://github.com/golusoris/golusoris/issues/165)) ([#252](https://github.com/golusoris/golusoris/issues/252)) ([e5d48ff](https://github.com/golusoris/golusoris/commit/e5d48ffe3c259a63fc924166f93c5dfe0c0019ec))
* **k8s/metrics/prom:** serve a custom Prometheus registry ([#166](https://github.com/golusoris/golusoris/issues/166)) ([#250](https://github.com/golusoris/golusoris/issues/250)) ([9809c0e](https://github.com/golusoris/golusoris/commit/9809c0e962761caccf0539eae3d61bed8d1f67aa))
* **k8s/operator:** controller-runtime manager fx module + scaffold-operator skill ([#224](https://github.com/golusoris/golusoris/issues/224)) ([3df9f1a](https://github.com/golusoris/golusoris/commit/3df9f1aecdd771e6709487fcd620e416fa0714d1))
* **k8s:** add client + golusoris.K8s umbrella (Step 6c) ([b0e1f84](https://github.com/golusoris/golusoris/commit/b0e1f84b734954fa45f00eb6fb9a8447c0daaa4d))
* **k8s:** add metrics/prom + leader election (Step 6b) ([76820c9](https://github.com/golusoris/golusoris/commit/76820c9cff78e5be833c095826251905d990788e))
* **k8s:** add podinfo + health (Step 6a) ([c3e0ec9](https://github.com/golusoris/golusoris/commit/c3e0ec9aedf22365b7c1344f480a956db3e4ba38))
* **mcp:** migrate MCP servers to the official modelcontextprotocol/go-sdk ([#139](https://github.com/golusoris/golusoris/issues/139)) ([cdf7f20](https://github.com/golusoris/golusoris/commit/cdf7f202932f0087a00bdc4b43a22bb56663ec06))
* **misc:** add clikit + clikit/tui + selfupdate (Step 18) ([7c1df22](https://github.com/golusoris/golusoris/commit/7c1df224419222657b5b781ab2d1f3a45deb26bf))
* **notify, realtime:** add notify/smtp/unsub + SSE + pubsub (Step 10) ([73ca21f](https://github.com/golusoris/golusoris/commit/73ca21f6f1d3a1bd286e30a6aa27504f3b39f3f7))
* **notify:** add fcm + apns2 senders (Step 10c — closes notify providers) ([5257a7b](https://github.com/golusoris/golusoris/commit/5257a7bb510912d8b4f8b2a5c3821b04e5d537bb))
* **notify:** add mailgun + sendgrid + telegram + teams + twilio + webpush senders (Step 10b) ([8f04544](https://github.com/golusoris/golusoris/commit/8f045441eac4a6e744d860874996a86ef26a77db))
* **notify:** add notify/resend + notify/postmark senders (Step 10a) ([a9794d2](https://github.com/golusoris/golusoris/commit/a9794d282b3d67bfee5d5b82a2a8c5bd4083ac31))
* **notify:** tracking + bounce + inbound handlers ([438757b](https://github.com/golusoris/golusoris/commit/438757bd80299ab37f0a82b858157bf8fa112149))
* **observability:** sentry + profiling + pprof + statuspage (Step 5b) ([eb7cfb9](https://github.com/golusoris/golusoris/commit/eb7cfb98ab97d10317a39bc047c6cf9f9bfebd0d))
* **ogenkit,apidocs:** error mapper + Scalar UI + MCP-from-OpenAPI (Step 3c) ([ca6ae43](https://github.com/golusoris/golusoris/commit/ca6ae43fd02b587847d391340b6ac700b96787cd))
* **otel:** default otel.service.name from build info/argv when enabled ([#254](https://github.com/golusoris/golusoris/issues/254)) ([#259](https://github.com/golusoris/golusoris/issues/259)) ([7da728e](https://github.com/golusoris/golusoris/commit/7da728e53f3888069f1ff0fcfc7a13be55ea760f))
* **otel:** wire OTel SDK — tracer + meter + logs + OTLP (Step 5a) ([7ada054](https://github.com/golusoris/golusoris/commit/7ada0541b9e282d2fa1510d7dabbefbcdac2912d))
* P2 batch — config env-keys ([#145](https://github.com/golusoris/golusoris/issues/145)), otel no-op fix ([#96](https://github.com/golusoris/golusoris/issues/96)), httpx/extclient ([#150](https://github.com/golusoris/golusoris/issues/150)), CODEOWNERS ([#187](https://github.com/golusoris/golusoris/issues/187)) ([#221](https://github.com/golusoris/golusoris/issues/221)) ([10983bd](https://github.com/golusoris/golusoris/commit/10983bd5bb557f7bb3fd1e93e52bc0375838c61d))
* **payments:** add subs state machine + meter + invoice (Step 15) ([776d9c2](https://github.com/golusoris/golusoris/commit/776d9c2261ab0fe2f4f03f1c8eaabb232ca23c4f))
* **pkg/sockmap:** eBPF SK_MSG sockmap module for colocated IPC ([#27](https://github.com/golusoris/golusoris/issues/27)) ([#268](https://github.com/golusoris/golusoris/issues/268)) ([db673ef](https://github.com/golusoris/golusoris/commit/db673ef28d9b6e59bbbd86cb663556d2238d653a))
* **pubsub:** add kafka + nats fx modules (Step 17 partial) ([12d3f41](https://github.com/golusoris/golusoris/commit/12d3f415cd979c1ed9cc8c988fdc1f98fff5cff2))
* **realtime/pubsub:** cross-replica Redis backend (closes [#146](https://github.com/golusoris/golusoris/issues/146)) ([#215](https://github.com/golusoris/golusoris/issues/215)) ([c12df4d](https://github.com/golusoris/golusoris/commit/c12df4d8aad6332321616d9e582a66f11077e6c2))
* **realtime/webrtc:** pion/webrtc v4 scaffold ([70278bf](https://github.com/golusoris/golusoris/commit/70278bf4470fdcdd7d946b4cef141800541cf8d6))
* **saas:** SaaS primitives — page, audit, tenancy, idempotency, flags (Step 12) ([acc4a4f](https://github.com/golusoris/golusoris/commit/acc4a4f8f6339969669e4e63c73e5c286def6f3a))
* **search,ai:** Search + AI interfaces — search, llm, vector (Step 14) ([b5d7cc1](https://github.com/golusoris/golusoris/commit/b5d7cc10f58b1aeab3d15c8f0daf40fa30c91ba5))
* **search,ai:** Typesense + Meilisearch + pgfts + Anthropic + Ollama backends (Step 14) ([4751374](https://github.com/golusoris/golusoris/commit/475137410bb094eede49be460a3a6cbe63f26115))
* **systemd, docker:** sd_notify + watchdog + Docker examples (Step 6.5c) ([ead7461](https://github.com/golusoris/golusoris/commit/ead7461492bbc17030bdf4e45210dbd1ff724393))
* Temporal workflow fx module + generic plugin registry (Step 17/18) ([79f94b3](https://github.com/golusoris/golusoris/commit/79f94b3357e8a1b07f6c52cc588c7abc6e9c45dc))
* **testutil:** add fuzz, load, mutation, and prop helpers (Step 19) ([92ce820](https://github.com/golusoris/golusoris/commit/92ce820bbc521dee8c922851c3d11e24a69cd3c9))
* **testutil:** add fxtest + factory + snapshot helpers (Step 19 partial) ([f340aab](https://github.com/golusoris/golusoris/commit/f340aabd371e697d0ae8ce791c18f2938d4b1cba))
* torrent + media/img/pipeline — final §4 catalog gaps ([#99](https://github.com/golusoris/golusoris/issues/99)) ([#305](https://github.com/golusoris/golusoris/issues/305)) ([f0bb818](https://github.com/golusoris/golusoris/commit/f0bb81878e2fbbcde9746f5eaea6355188d68e5d))
* twotier InvalidatePrefix + notify click/icon + storage Stat ([#208](https://github.com/golusoris/golusoris/issues/208) [#210](https://github.com/golusoris/golusoris/issues/210) [#211](https://github.com/golusoris/golusoris/issues/211)) ([#219](https://github.com/golusoris/golusoris/issues/219)) ([ba66c5c](https://github.com/golusoris/golusoris/commit/ba66c5cda8334d5d8192d9fb958628ee642b58f8))
* **version:** build-info module providing a typed Info ([#226](https://github.com/golusoris/golusoris/issues/226)) ([#241](https://github.com/golusoris/golusoris/issues/241)) ([19ab675](https://github.com/golusoris/golusoris/commit/19ab6750073d434e5adf3f49e6456e09a000f42d))
* **webhooks:** inbound verification + outbound delivery (Step 11) ([735c6d8](https://github.com/golusoris/golusoris/commit/735c6d8798aa764c47511a2c191d1a46982cc95a))


### Bug Fixes

* **ai:** clear HISS-07 discards and HISS-04 oversized funcs ([#468](https://github.com/golusoris/golusoris/issues/468)) ([d8a4592](https://github.com/golusoris/golusoris/commit/d8a45923166e14f1291e408279acc3844f180820))
* **ci:** bump golangci-lint v2.12.2 + adopt sloglint context + suppress G710 ([#217](https://github.com/golusoris/golusoris/issues/217)) ([6f6d2c6](https://github.com/golusoris/golusoris/commit/6f6d2c6ed31312e32f7f167fb72937a07bdd0d7c))
* **ci:** enforce rootless tool contracts ([8f62759](https://github.com/golusoris/golusoris/commit/8f62759f08316f6fe80626a8a78bba2eb134d128))
* **ci:** grant release-go.yml the permissions it needs from the caller ([6d0e377](https://github.com/golusoris/golusoris/commit/6d0e377771b09bc6e80a8da6f4eee256f45df207))
* **ci:** install docker CLI without root ([59a52bc](https://github.com/golusoris/golusoris/commit/59a52bcabff4529ce652c8e700ea863195ffd452))
* **ci:** invoke apidiff from installed Go path ([907a978](https://github.com/golusoris/golusoris/commit/907a978791aae062a9d6f19a664fd530eb22386f))
* **ci:** isolate validated main publication ([#27](https://github.com/golusoris/golusoris/issues/27)) ([d5a862a](https://github.com/golusoris/golusoris/commit/d5a862a77ad92addebfb1bb325c0f1707ca2f243))
* **ci:** keep mirrored releases canonical ([c3f5ec6](https://github.com/golusoris/golusoris/commit/c3f5ec6302b75e441d397595c9dddc15316074e9))
* **ci:** macOS bash-3.2 mapfile, impossible prior-Go leg, gitleaks org-license ([#228](https://github.com/golusoris/golusoris/issues/228)) ([da7f05a](https://github.com/golusoris/golusoris/commit/da7f05a983e48d8a1976d0870442c95c7edc93a9))
* **ci:** move scorecard permissions to job level ([8e8ca28](https://github.com/golusoris/golusoris/commit/8e8ca285246fd0537ab49303c53e0133a69d20f4))
* **ci:** rename wrapcheck.ignoreSigs to extra-ignore-sigs for golangci-lint v2 schema ([b0b49da](https://github.com/golusoris/golusoris/commit/b0b49dad210b7865a70b0e9a8e88e42c7afe11dc))
* **ci:** Renovate auto-merge + pin-digests; issue-template real labels ([#212](https://github.com/golusoris/golusoris/issues/212)) ([9019452](https://github.com/golusoris/golusoris/commit/90194526d42611fae2f23dc95d6dc8bc86b9d1f7))
* **ci:** repair apidiff job — correct export form + informational pre-1.0 ([#204](https://github.com/golusoris/golusoris/issues/204)) ([aed575a](https://github.com/golusoris/golusoris/commit/aed575a078e8bb64f04c72442dd5f39cc205b0aa))
* **ci:** replace amannn/action-semantic-pull-request with bash regex ([86f667a](https://github.com/golusoris/golusoris/commit/86f667ae85f0c1e0aed0c08dc1d53c67218afd35))
* **ci:** reusable ci-go.yml — macOS mapfile + prior-Go (twin of [#228](https://github.com/golusoris/golusoris/issues/228)) ([#230](https://github.com/golusoris/golusoris/issues/230)) ([b51c98b](https://github.com/golusoris/golusoris/commit/b51c98bfede35d18a6692af49a3f34a27965d10a))
* **ci:** skip public Renovate runner jobs ([6c5c1b2](https://github.com/golusoris/golusoris/commit/6c5c1b23ef2a7df507f01ef928421d6ddf64dc82))
* **ci:** tolerate missing docker daemon for testcontainer skips ([c99ddca](https://github.com/golusoris/golusoris/commit/c99ddcac27f1711311579797913ce48440bbbdb1))
* **deps:** update aws-sdk-go-v2 monorepo ([#326](https://github.com/golusoris/golusoris/issues/326)) ([55a5050](https://github.com/golusoris/golusoris/commit/55a50507e3e0578a466177c9c28021b53d8ab768))
* **deps:** update aws-sdk-go-v2 monorepo ([#331](https://github.com/golusoris/golusoris/issues/331)) ([2f0926f](https://github.com/golusoris/golusoris/commit/2f0926f03b51dd07a4487a2f064ca74b71c10add))
* **deps:** update aws-sdk-go-v2 monorepo ([#346](https://github.com/golusoris/golusoris/issues/346)) ([3a9fb10](https://github.com/golusoris/golusoris/commit/3a9fb10bc174f8370c2fc1d27567cb964bbb9003))
* **deps:** update aws-sdk-go-v2 monorepo ([#357](https://github.com/golusoris/golusoris/issues/357)) ([0ede791](https://github.com/golusoris/golusoris/commit/0ede791e5e45afeb74c71fa2c4729e7b0c799042))
* **deps:** update aws-sdk-go-v2 monorepo to v1.104.0 ([#288](https://github.com/golusoris/golusoris/issues/288)) ([79a269b](https://github.com/golusoris/golusoris/commit/79a269be935c1118a1728b73bbb4f2eae61ecf55))
* **deps:** update dependency @stoplight/spectral-cli to v6.16.0 ([#100](https://github.com/golusoris/golusoris/issues/100)) ([fd73a9b](https://github.com/golusoris/golusoris/commit/fd73a9b4c5cc1a702d1c712f898711f6bcce9656))
* **deps:** update dependency @stoplight/spectral-cli to v6.16.1 ([#327](https://github.com/golusoris/golusoris/issues/327)) ([df8dc09](https://github.com/golusoris/golusoris/commit/df8dc09c57f078866df39e31c90db8076a68f1fd))
* **deps:** update dependency @stoplight/spectral-cli to v6.16.3 ([#368](https://github.com/golusoris/golusoris/issues/368)) ([357143c](https://github.com/golusoris/golusoris/commit/357143c911ca6700b6636750660fbfe54d1eaa5d))
* **deps:** update github.com/chromedp/cdproto digest to 6ca7914 ([#1](https://github.com/golusoris/golusoris/issues/1)) ([2cfc5c4](https://github.com/golusoris/golusoris/commit/2cfc5c46835576a41f38576c1be332fa6e7ff78c))
* **deps:** update github.com/chromedp/cdproto digest to 6ca7914 ([#341](https://github.com/golusoris/golusoris/issues/341)) ([2d806fe](https://github.com/golusoris/golusoris/commit/2d806fe80e5528a822aeeb183881c476e51e758a))
* **deps:** update github.com/chromedp/cdproto digest to e85f50d ([#22](https://github.com/golusoris/golusoris/issues/22)) ([73cff4e](https://github.com/golusoris/golusoris/commit/73cff4e0a1c673a66d1dd5c1ce5066537a178326))
* **deps:** update github.com/golusoris/goenvoy/arr/sonarr digest to 53be042 ([#306](https://github.com/golusoris/golusoris/issues/306)) ([2968610](https://github.com/golusoris/golusoris/commit/296861046d9edd407a2f9a542fed3dd3c04ae7f2))
* **deps:** update github.com/golusoris/goenvoy/arr/sonarr digest to e9e2b8d ([#299](https://github.com/golusoris/golusoris/issues/299)) ([6ad054a](https://github.com/golusoris/golusoris/commit/6ad054ae885a7ce368692a9675cfc64281711463))
* **deps:** update github.com/golusoris/goenvoy/metadata/anime/anilist digest to 53be042 ([#307](https://github.com/golusoris/golusoris/issues/307)) ([c343c1a](https://github.com/golusoris/golusoris/commit/c343c1a113496ce4cde56787af6bf68fda09c5cc))
* **deps:** update github.com/golusoris/goenvoy/metadata/anime/anilist digest to 66546ea ([#366](https://github.com/golusoris/golusoris/issues/366)) ([e645f18](https://github.com/golusoris/golusoris/commit/e645f184c1415a7e59fa128db9712e52c71f418e))
* **deps:** update github.com/golusoris/goenvoy/metadata/anime/anilist digest to 7f15074 ([#23](https://github.com/golusoris/golusoris/issues/23)) ([aee4b7b](https://github.com/golusoris/golusoris/commit/aee4b7bb9071e67a93c90ed9b6779163f58a7e0d))
* **deps:** update github.com/golusoris/goenvoy/metadata/anime/anilist digest to e9e2b8d ([#301](https://github.com/golusoris/golusoris/issues/301)) ([53befc8](https://github.com/golusoris/golusoris/commit/53befc833a68a4abafe51e03eabd73c7f2cef008))
* **deps:** update github.com/golusoris/goenvoy/metadata/tracking/trakt digest to e9e2b8d ([#303](https://github.com/golusoris/golusoris/issues/303)) ([f7197ba](https://github.com/golusoris/golusoris/commit/f7197ba0839e83f5a23b18c52459f6861132c6a7))
* **deps:** update github.com/golusoris/goenvoy/metadata/video/tmdb digest to e9e2b8d ([#304](https://github.com/golusoris/golusoris/issues/304)) ([3f6a08f](https://github.com/golusoris/golusoris/commit/3f6a08f438b457d9900cb09c9946588493592ae3))
* **deps:** update github.com/jackc/pglogrepl digest to 4ae5c49 ([#24](https://github.com/golusoris/golusoris/issues/24)) ([af6fb9c](https://github.com/golusoris/golusoris/commit/af6fb9ce35d9967d49d92a9a3ba3b71f2fcd21db))
* **deps:** update module charm.land/bubbletea/v2 to v2.0.8 ([#338](https://github.com/golusoris/golusoris/issues/338)) ([1b8a9ce](https://github.com/golusoris/golusoris/commit/1b8a9ce3ee562aff182073ecaebc59aa4ac0a3c8))
* **deps:** update module charm.land/bubbletea/v2 to v2.0.9 ([#369](https://github.com/golusoris/golusoris/issues/369)) ([1d4704f](https://github.com/golusoris/golusoris/commit/1d4704f4ee5fa9efbbb6c5f3f0b037cf0de481bc))
* **deps:** update module code.dny.dev/ssrf to v0.3.0 ([#349](https://github.com/golusoris/golusoris/issues/349)) ([1e7db15](https://github.com/golusoris/golusoris/commit/1e7db15e016eded8fe9df7f70700fe6e20cdf8e7))
* **deps:** update module code.dny.dev/ssrf to v0.3.0 ([#9](https://github.com/golusoris/golusoris/issues/9)) ([72be3bd](https://github.com/golusoris/golusoris/commit/72be3bd41bee6602c942acd4249a3427d62bb52d))
* **deps:** update module github.com/99designs/gqlgen to v0.17.92 ([#311](https://github.com/golusoris/golusoris/issues/311)) ([bc308c6](https://github.com/golusoris/golusoris/commit/bc308c6a71e5677e884a82598bc9168d085f5816))
* **deps:** update module github.com/99designs/gqlgen to v0.17.93 ([#318](https://github.com/golusoris/golusoris/issues/318)) ([b15402b](https://github.com/golusoris/golusoris/commit/b15402b0aa366f9ab99cd8817cfc4e43337a6a9f))
* **deps:** update module github.com/aws/smithy-go to v1.27.2 ([#214](https://github.com/golusoris/golusoris/issues/214)) ([e204058](https://github.com/golusoris/golusoris/commit/e204058d3ca36c0bc76d55a484e6b3c3bc7874c9))
* **deps:** update module github.com/aws/smithy-go to v1.27.3 ([#322](https://github.com/golusoris/golusoris/issues/322)) ([e541929](https://github.com/golusoris/golusoris/commit/e541929c6bbd393baa8ee379b0e43b47438c1ee1))
* **deps:** update module github.com/caddyserver/certmagic to v0.25.4 ([#313](https://github.com/golusoris/golusoris/issues/313)) ([f529ec0](https://github.com/golusoris/golusoris/commit/f529ec0d65d0d0bc4304d115b565da3884eb7e5d))
* **deps:** update module github.com/cilium/ebpf to v0.22.0 ([#319](https://github.com/golusoris/golusoris/issues/319)) ([e5b3f9e](https://github.com/golusoris/golusoris/commit/e5b3f9e0af10d366bde661cffdc9f94389fd8fbe))
* **deps:** update module github.com/clickhouse/clickhouse-go/v2 to v2.47.0 ([#321](https://github.com/golusoris/golusoris/issues/321)) ([a80adf4](https://github.com/golusoris/golusoris/commit/a80adf4e7ebc22d403512cdcc7bee01074410959))
* **deps:** update module github.com/coder/websocket to v1.8.15 ([#253](https://github.com/golusoris/golusoris/issues/253)) ([6831312](https://github.com/golusoris/golusoris/commit/68313123843b34f1669c73bc96513c34f5708ccd))
* **deps:** update module github.com/coreos/go-oidc/v3 to v3.19.0 ([#289](https://github.com/golusoris/golusoris/issues/289)) ([97e9560](https://github.com/golusoris/golusoris/commit/97e9560eb0f94595453918d29f171d23feb85b23))
* **deps:** update module github.com/ethereum/go-ethereum to v1.17.4 ([#312](https://github.com/golusoris/golusoris/issues/312)) ([4bfe15c](https://github.com/golusoris/golusoris/commit/4bfe15cc783a575dc278283d7a5dfb4778887775))
* **deps:** update module github.com/ethereum/go-ethereum to v1.17.5 ([#415](https://github.com/golusoris/golusoris/issues/415)) ([8ab5669](https://github.com/golusoris/golusoris/commit/8ab56690b64e20a1b278a235a51fc022cc72cb87))
* **deps:** update module github.com/gagliardetto/solana-go to v1.22.0 ([#328](https://github.com/golusoris/golusoris/issues/328)) ([f573551](https://github.com/golusoris/golusoris/commit/f573551f94b0c421f68830615bd8f9d73e73cfc1))
* **deps:** update module github.com/gagliardetto/solana-go to v1.23.0 ([#423](https://github.com/golusoris/golusoris/issues/423)) ([6d25cee](https://github.com/golusoris/golusoris/commit/6d25cee46a2548c33f922b671cf8f212990d0f0c))
* **deps:** update module github.com/gkampitakis/go-snaps to v0.5.23 ([#348](https://github.com/golusoris/golusoris/issues/348)) ([89c9f8f](https://github.com/golusoris/golusoris/commit/89c9f8f82eb5a7b42aaf907b1af6650b3acc4547))
* **deps:** update module github.com/gkampitakis/go-snaps to v0.5.23 ([#8](https://github.com/golusoris/golusoris/issues/8)) ([f209106](https://github.com/golusoris/golusoris/commit/f20910686eff28a4ee28c65944da09059f5fc4b6))
* **deps:** update module github.com/go-chi/chi/v5 to v5.3.1 ([#344](https://github.com/golusoris/golusoris/issues/344)) ([c5055d8](https://github.com/golusoris/golusoris/commit/c5055d82a1c04c000d4e403f56d0d1b81d84cb97))
* **deps:** update module github.com/golusoris/goenvoy/metadata to v1.3.1 ([#309](https://github.com/golusoris/golusoris/issues/309)) ([30d1c9c](https://github.com/golusoris/golusoris/commit/30d1c9cbb6987ec09c479da44443701126aafc84))
* **deps:** update module github.com/golusoris/golusoris to v0.7.0 ([#310](https://github.com/golusoris/golusoris/issues/310)) ([ef746e2](https://github.com/golusoris/golusoris/commit/ef746e23a3372a81b06aade45a966263b62fb040))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.0 ([#339](https://github.com/golusoris/golusoris/issues/339)) ([abf95ba](https://github.com/golusoris/golusoris/commit/abf95bac16788d615d718afd871c0ad4eeb0e0a4))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.2 ([#417](https://github.com/golusoris/golusoris/issues/417)) ([f63c29f](https://github.com/golusoris/golusoris/commit/f63c29fbc2797f99621f1e4b9149279b470a40b0))
* **deps:** update module github.com/jackc/pgx/v5 to v5.9.2 [security] ([#68](https://github.com/golusoris/golusoris/issues/68)) ([8b01c8a](https://github.com/golusoris/golusoris/commit/8b01c8aefc41439b3628ff8c48c169f6977bc257))
* **deps:** update module github.com/miekg/dns to v1.1.73 ([#418](https://github.com/golusoris/golusoris/issues/418)) ([db7599f](https://github.com/golusoris/golusoris/commit/db7599f7754d1eb83495f9c34568c92a21a43468))
* **deps:** update module github.com/ogen-go/ogen to v1.21.0 ([#286](https://github.com/golusoris/golusoris/issues/286)) ([160748f](https://github.com/golusoris/golusoris/commit/160748f19f414256374466a7455e993f2ea6edc7))
* **deps:** update module github.com/ogen-go/ogen to v1.22.0 ([#287](https://github.com/golusoris/golusoris/issues/287)) ([9396b1b](https://github.com/golusoris/golusoris/commit/9396b1b2c0412ecd3957678d7cd67d2021207e3a))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.4.1 ([#323](https://github.com/golusoris/golusoris/issues/323)) ([60686ab](https://github.com/golusoris/golusoris/commit/60686ab4e0e3ec82c0060d2fc6d568db6519ae0d))
* **deps:** update module github.com/pgvector/pgvector-go to v0.4.1 ([#379](https://github.com/golusoris/golusoris/issues/379)) ([c6d5659](https://github.com/golusoris/golusoris/commit/c6d56590ed6ce3e78565d880096c659a1e7b1444))
* **deps:** update module github.com/pion/webrtc/v4 to v4.2.16 ([#324](https://github.com/golusoris/golusoris/issues/324)) ([695f115](https://github.com/golusoris/golusoris/commit/695f115ab55e47c8aca0a7cb85fd3c33455e2559))
* **deps:** update module github.com/pulumi/pulumi-aws/sdk/v7 to v7.35.0 ([#333](https://github.com/golusoris/golusoris/issues/333)) ([a3eef81](https://github.com/golusoris/golusoris/commit/a3eef81023708c4a38ffa9cfb7dad63d0881ffc5))
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.248.0 ([#315](https://github.com/golusoris/golusoris/issues/315)) ([be76629](https://github.com/golusoris/golusoris/commit/be76629e15c0df9059c099eee8ccc8feb1459935))
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.250.0 ([#334](https://github.com/golusoris/golusoris/issues/334)) ([1bab820](https://github.com/golusoris/golusoris/commit/1bab82053aa11d0682b79f7ecda2a30c04ee3307))
* **deps:** update module github.com/redis/rueidis to v1.0.76 ([#97](https://github.com/golusoris/golusoris/issues/97)) ([771d91b](https://github.com/golusoris/golusoris/commit/771d91b1f2daa47db4aa9680308199c2506b7457))
* **deps:** update module github.com/stripe/stripe-go/v86 to v86.1.0 ([#317](https://github.com/golusoris/golusoris/issues/317)) ([98c010f](https://github.com/golusoris/golusoris/commit/98c010f0630365f81b3a4e978b3238628dc84da3))
* **deps:** update module github.com/twmb/franz-go to v1.21.4 ([#316](https://github.com/golusoris/golusoris/issues/316)) ([921ee10](https://github.com/golusoris/golusoris/commit/921ee103f517daf42edf7359966097d3ffe52b41))
* **deps:** update module github.com/twmb/franz-go to v1.21.5 ([#332](https://github.com/golusoris/golusoris/issues/332)) ([cb2bb5a](https://github.com/golusoris/golusoris/commit/cb2bb5a5bdce1d2d7ff51f1d8932df317abfc406))
* **deps:** update module github.com/twmb/franz-go to v1.21.6 ([#419](https://github.com/golusoris/golusoris/issues/419)) ([4f0c301](https://github.com/golusoris/golusoris/commit/4f0c3013fe347cb35bb1ef4c381ae6190dd1ab16))
* **deps:** update module github.com/wneessen/go-mail to v0.8.0 ([#2](https://github.com/golusoris/golusoris/issues/2)) ([0002e58](https://github.com/golusoris/golusoris/commit/0002e586dc36e3626933fb6a8b0b88aa125095e1))
* **deps:** update module github.com/wneessen/go-mail to v0.8.0 ([#342](https://github.com/golusoris/golusoris/issues/342)) ([46b58cc](https://github.com/golusoris/golusoris/commit/46b58cca51fad72128e26d943a83e7a116361ae2))
* **deps:** update module github.com/xuri/excelize/v2 to v2.11.0 ([#345](https://github.com/golusoris/golusoris/issues/345)) ([b7ba66f](https://github.com/golusoris/golusoris/commit/b7ba66fa0621c02a84620c097fe1e372dd57cd79))
* **deps:** update module go.temporal.io/sdk to v1.45.0 ([#115](https://github.com/golusoris/golusoris/issues/115)) ([c7c2e1c](https://github.com/golusoris/golusoris/commit/c7c2e1ceef9d408910182a178090e55453ea5d79))
* **deps:** update module go.temporal.io/sdk to v1.46.0 ([#350](https://github.com/golusoris/golusoris/issues/350)) ([6d2fb2d](https://github.com/golusoris/golusoris/commit/6d2fb2d6051da8470ef58b0cd48307eaab7e2dfc))
* **deps:** update module golang.org/x/crypto to v0.57.0 ([#440](https://github.com/golusoris/golusoris/issues/440)) ([87d186c](https://github.com/golusoris/golusoris/commit/87d186c4ead0ced9cb064d0acbda4d81a6cd5f57))
* **deps:** update module golang.org/x/sync to v0.22.0 ([#352](https://github.com/golusoris/golusoris/issues/352)) ([3b77979](https://github.com/golusoris/golusoris/commit/3b77979a5c8491501489cda85ead9c21d8211cf0))
* **deps:** update module golang.org/x/text to v0.39.0 ([#347](https://github.com/golusoris/golusoris/issues/347)) ([0d58c4b](https://github.com/golusoris/golusoris/commit/0d58c4b0fe89e52f4c68800b696041aa63121c1e))
* **deps:** update module google.golang.org/grpc to v1.82.0 ([#329](https://github.com/golusoris/golusoris/issues/329)) ([7452c58](https://github.com/golusoris/golusoris/commit/7452c58922df30cbb018c8fe7386e7fea76f8846))
* **deps:** update river monorepo to v0.40.0 ([#337](https://github.com/golusoris/golusoris/issues/337)) ([ecc4cfd](https://github.com/golusoris/golusoris/commit/ecc4cfd64b1a027b4ccb3e4c509c628b8e0afea0))
* **deps:** update solana-go to v2 under its new module path ([#479](https://github.com/golusoris/golusoris/issues/479)) ([8c0f060](https://github.com/golusoris/golusoris/commit/8c0f0601ea8681e42c61e1319163b4615ebf7ae1))
* **deps:** update testcontainers-go monorepo to v0.43.0 ([#291](https://github.com/golusoris/golusoris/issues/291)) ([355a4c3](https://github.com/golusoris/golusoris/commit/355a4c3051e0208d3082b9b187f2d04a9c8458a1))
* **gosec:** annotate intentional security patterns with #nosec ([e31929d](https://github.com/golusoris/golusoris/commit/e31929da24326a43cc71e5bc46ff133e0e7743b4))
* **httpx/csrf:** migrate to filippo.io/csrf/gorilla (GHSA-82ff-hg59-8x73) ([a033394](https://github.com/golusoris/golusoris/commit/a033394ce9569dac74fe6bd54ce3ff92a344b00a))
* **httpx/htmx:** canonical MIME header names ([ef5ad00](https://github.com/golusoris/golusoris/commit/ef5ad0069d74e41bc49b455c601d9ae3bde7079c))
* **kafka:** update franz-go offset construction ([ee7fca5](https://github.com/golusoris/golusoris/commit/ee7fca59e9bee4e6a9ef06315f85f3eb04de2917))
* **lint+sec:** resolve all golangci-lint and gosec CI failures ([d2415d1](https://github.com/golusoris/golusoris/commit/d2415d145590da38461622623930e63eac386b8b))
* **lint:** close response body + fix paralleltest in new internal tests ([0a7edab](https://github.com/golusoris/golusoris/commit/0a7edab64f52b405968c9fd181e4ffefc7161a73))
* **lint:** post-pull cleanup (nolintlint + usestdlibvars) ([c182dfd](https://github.com/golusoris/golusoris/commit/c182dfd5247e9e7b6d0f044ef227173f4633cb0d))
* **lint:** resolve all 55 golangci-lint issues post golangci-lint v9 upgrade ([006340b](https://github.com/golusoris/golusoris/commit/006340b57938338f134264f95bc96741f5a522ec))
* **lint:** satisfy revive/gci/copyloopvar/usestdlibvars ([f08545d](https://github.com/golusoris/golusoris/commit/f08545d1b693b70b4e793b765c2295e54e77a50c))
* **log:** read level/format from config tree, honoring EnvPrefix ([#234](https://github.com/golusoris/golusoris/issues/234)) ([#237](https://github.com/golusoris/golusoris/issues/237)) ([bdd90ec](https://github.com/golusoris/golusoris/commit/bdd90ec1bb724baaca85cc60ec066f03079b4bee))
* **portability:** build and test green on Windows as well as Linux/macOS ([#465](https://github.com/golusoris/golusoris/issues/465)) ([f7f6538](https://github.com/golusoris/golusoris/commit/f7f65382a9e51b832bd84f898546da304e8f97bf))
* **release:** drop framework Docker image + inline release.yml ([701d4e4](https://github.com/golusoris/golusoris/commit/701d4e4509627bb26c50ec7869fd08743ae8eba1))
* **release:** drop go generate from goreleaser before-hooks ([#282](https://github.com/golusoris/golusoris/issues/282)) ([9ba5c12](https://github.com/golusoris/golusoris/commit/9ba5c12d603843cf4674e5582702088364c44084))
* **release:** drop release-please component so tags are vX.Y.Z ([#274](https://github.com/golusoris/golusoris/issues/274)) ([e096536](https://github.com/golusoris/golusoris/commit/e096536ed116b825c638d12f27c5c28eb5af13b0))
* **release:** include-component-in-tag false so tags are vX.Y.Z ([#279](https://github.com/golusoris/golusoris/issues/279)) ([31ea1b5](https://github.com/golusoris/golusoris/commit/31ea1b551be188c83184fdc20b63bbfb361ca797))
* **release:** pin cosign to 2.x — 3.x broke goreleaser signing ([#275](https://github.com/golusoris/golusoris/issues/275)) ([196998c](https://github.com/golusoris/golusoris/commit/196998c9c2892518cfdbf3dd3b8e34f11779759a))
* **release:** pin remaining runner tools ([05e19d1](https://github.com/golusoris/golusoris/commit/05e19d1e27e3f8775f10084fe338267d48ce9b13))
* **release:** pin rootless ARC toolchain ([7c88756](https://github.com/golusoris/golusoris/commit/7c88756928a18f0a7021968487cbd2627943948e))
* **release:** skip before-hooks when rebuilding an existing tag ([#284](https://github.com/golusoris/golusoris/issues/284)) ([14df2d3](https://github.com/golusoris/golusoris/commit/14df2d3fc69ef30f08d120b5045ca779fda79cef))
* **sec:** sweep semgrep http.Client Timeout / DefaultClient invariants ([#11](https://github.com/golusoris/golusoris/issues/11)) ([71c35e9](https://github.com/golusoris/golusoris/commit/71c35e996aec1ed32048a2bbc70c0b89d53cacbb))
* **security:** re-close CodeQL findings from the previous fix pass ([73950ed](https://github.com/golusoris/golusoris/commit/73950ed3ed8713c05a1f18953b0417851624ba23))
* **security:** resolve CodeQL + Scorecard pre-tag findings ([825bf95](https://github.com/golusoris/golusoris/commit/825bf9581999b3086b396c8c2d709c6d6930e63c))
* **spectral:** define operation-summary instead of overriding a rule spectral:oas does not have ([#480](https://github.com/golusoris/golusoris/issues/480)) ([b550698](https://github.com/golusoris/golusoris/commit/b550698419bad2698f53bc60f616d0051047ed5a))
* **storage/safety:** set http.Client.Timeout on the SSRF fetcher ([#300](https://github.com/golusoris/golusoris/issues/300)) ([4a8c0fb](https://github.com/golusoris/golusoris/commit/4a8c0fbcfa7666e8aa427d1bad2c9f1f3bb95039))
* **tooling:** clear HISS-07 discards in scaffold and testutil helpers ([#463](https://github.com/golusoris/golusoris/issues/463)) ([54b317f](https://github.com/golusoris/golusoris/commit/54b317fe7410296bc021d725006e822abf57b390))


### Code Refactoring

* **auth:** error returns replace panics, rand and close discards ([#469](https://github.com/golusoris/golusoris/issues/469)) ([f223fde](https://github.com/golusoris/golusoris/commit/f223fde1b95e5ffd75f87fb7459076eb54f7cd9e))
* clear the five HISS-19 duplicate blocks on main and pin the storage path guard ([#476](https://github.com/golusoris/golusoris/issues/476)) ([16db9b0](https://github.com/golusoris/golusoris/commit/16db9b08d3c67b5c4d41dcb8bfff39ef77eb6a24))
* **core:** HISS-07/02 burn-down for codec/yaml, config, id, mcp ([#474](https://github.com/golusoris/golusoris/issues/474)) ([c0fd1c3](https://github.com/golusoris/golusoris/commit/c0fd1c3d8f3da29e11a7195d04301fbc35c02042))
* **db,jobs,outbox:** clear HISS-02/07 infractions for group db ([#464](https://github.com/golusoris/golusoris/issues/464)) ([96cd99e](https://github.com/golusoris/golusoris/commit/96cd99eec5201dcb465b2d22668048dce83d474a))
* **httpx:** HISS-07/HISS-04 burn-down for the httpx group ([#470](https://github.com/golusoris/golusoris/issues/470)) ([1d835e0](https://github.com/golusoris/golusoris/commit/1d835e018e9842597598c51700992d4471c3c0f2))
* **leader:** promote to top-level with pluggable backends (Step 6.5b) ([087a27c](https://github.com/golusoris/golusoris/commit/087a27cba03fc0f6b2239cb29471cc7eec4320fd))
* **media:** HISS-02/07 burn-down across the media package group ([#471](https://github.com/golusoris/golusoris/issues/471)) ([d7051d9](https://github.com/golusoris/golusoris/commit/d7051d90b468dfaa26a32275e222d64eb51f26a9))
* **notify,realtime,webhooks:** HISS burn-down for group notify ([#472](https://github.com/golusoris/golusoris/issues/472)) ([b504540](https://github.com/golusoris/golusoris/commit/b504540df7e901139094637c6131de2bed6c2b08))
* **runtime:** HISS-07/HISS-02 burn-down for the runtime group ([#467](https://github.com/golusoris/golusoris/issues/467)) ([6cec4fb](https://github.com/golusoris/golusoris/commit/6cec4fb973a3138cdd02f40f72524d0c2621fa07))
* **saas:** burn down HISS-02/07; money/plugin return errors ([#466](https://github.com/golusoris/golusoris/issues/466)) ([a58684f](https://github.com/golusoris/golusoris/commit/a58684f7172d678258fd8de80f8a3e01bbab315c))


### Dependencies

* github.com/tsenart/vegeta/v12 v12.13.0, ([92ce820](https://github.com/golusoris/golusoris/commit/92ce820bbc521dee8c922851c3d11e24a69cd3c9))

## [0.8.0](https://github.com/golusoris/golusoris/compare/v0.7.0...v0.8.0) (2026-07-08)


### Features

* build the 9 remaining catalog gap-modules ([#99](https://github.com/golusoris/golusoris/issues/99)) ([#298](https://github.com/golusoris/golusoris/issues/298)) ([be0a187](https://github.com/golusoris/golusoris/commit/be0a1878aea65f49fff5b5708569b4ed5d26b1f5))
* torrent + media/img/pipeline — final §4 catalog gaps ([#99](https://github.com/golusoris/golusoris/issues/99)) ([#305](https://github.com/golusoris/golusoris/issues/305)) ([f0bb818](https://github.com/golusoris/golusoris/commit/f0bb81878e2fbbcde9746f5eaea6355188d68e5d))


### Bug Fixes

* **deps:** update aws-sdk-go-v2 monorepo ([#326](https://github.com/golusoris/golusoris/issues/326)) ([55a5050](https://github.com/golusoris/golusoris/commit/55a50507e3e0578a466177c9c28021b53d8ab768))
* **deps:** update aws-sdk-go-v2 monorepo ([#331](https://github.com/golusoris/golusoris/issues/331)) ([2f0926f](https://github.com/golusoris/golusoris/commit/2f0926f03b51dd07a4487a2f064ca74b71c10add))
* **deps:** update aws-sdk-go-v2 monorepo ([#346](https://github.com/golusoris/golusoris/issues/346)) ([3a9fb10](https://github.com/golusoris/golusoris/commit/3a9fb10bc174f8370c2fc1d27567cb964bbb9003))
* **deps:** update dependency @stoplight/spectral-cli to v6.16.1 ([#327](https://github.com/golusoris/golusoris/issues/327)) ([df8dc09](https://github.com/golusoris/golusoris/commit/df8dc09c57f078866df39e31c90db8076a68f1fd))
* **deps:** update github.com/chromedp/cdproto digest to 6ca7914 ([#341](https://github.com/golusoris/golusoris/issues/341)) ([2d806fe](https://github.com/golusoris/golusoris/commit/2d806fe80e5528a822aeeb183881c476e51e758a))
* **deps:** update github.com/golusoris/goenvoy/arr/sonarr digest to 53be042 ([#306](https://github.com/golusoris/golusoris/issues/306)) ([2968610](https://github.com/golusoris/golusoris/commit/296861046d9edd407a2f9a542fed3dd3c04ae7f2))
* **deps:** update github.com/golusoris/goenvoy/arr/sonarr digest to e9e2b8d ([#299](https://github.com/golusoris/golusoris/issues/299)) ([6ad054a](https://github.com/golusoris/golusoris/commit/6ad054ae885a7ce368692a9675cfc64281711463))
* **deps:** update github.com/golusoris/goenvoy/metadata/anime/anilist digest to 53be042 ([#307](https://github.com/golusoris/golusoris/issues/307)) ([c343c1a](https://github.com/golusoris/golusoris/commit/c343c1a113496ce4cde56787af6bf68fda09c5cc))
* **deps:** update github.com/golusoris/goenvoy/metadata/anime/anilist digest to e9e2b8d ([#301](https://github.com/golusoris/golusoris/issues/301)) ([53befc8](https://github.com/golusoris/golusoris/commit/53befc833a68a4abafe51e03eabd73c7f2cef008))
* **deps:** update github.com/golusoris/goenvoy/metadata/tracking/trakt digest to e9e2b8d ([#303](https://github.com/golusoris/golusoris/issues/303)) ([f7197ba](https://github.com/golusoris/golusoris/commit/f7197ba0839e83f5a23b18c52459f6861132c6a7))
* **deps:** update github.com/golusoris/goenvoy/metadata/video/tmdb digest to e9e2b8d ([#304](https://github.com/golusoris/golusoris/issues/304)) ([3f6a08f](https://github.com/golusoris/golusoris/commit/3f6a08f438b457d9900cb09c9946588493592ae3))
* **deps:** update module charm.land/bubbletea/v2 to v2.0.8 ([#338](https://github.com/golusoris/golusoris/issues/338)) ([1b8a9ce](https://github.com/golusoris/golusoris/commit/1b8a9ce3ee562aff182073ecaebc59aa4ac0a3c8))
* **deps:** update module code.dny.dev/ssrf to v0.3.0 ([#349](https://github.com/golusoris/golusoris/issues/349)) ([1e7db15](https://github.com/golusoris/golusoris/commit/1e7db15e016eded8fe9df7f70700fe6e20cdf8e7))
* **deps:** update module github.com/99designs/gqlgen to v0.17.92 ([#311](https://github.com/golusoris/golusoris/issues/311)) ([bc308c6](https://github.com/golusoris/golusoris/commit/bc308c6a71e5677e884a82598bc9168d085f5816))
* **deps:** update module github.com/99designs/gqlgen to v0.17.93 ([#318](https://github.com/golusoris/golusoris/issues/318)) ([b15402b](https://github.com/golusoris/golusoris/commit/b15402b0aa366f9ab99cd8817cfc4e43337a6a9f))
* **deps:** update module github.com/aws/smithy-go to v1.27.3 ([#322](https://github.com/golusoris/golusoris/issues/322)) ([e541929](https://github.com/golusoris/golusoris/commit/e541929c6bbd393baa8ee379b0e43b47438c1ee1))
* **deps:** update module github.com/caddyserver/certmagic to v0.25.4 ([#313](https://github.com/golusoris/golusoris/issues/313)) ([f529ec0](https://github.com/golusoris/golusoris/commit/f529ec0d65d0d0bc4304d115b565da3884eb7e5d))
* **deps:** update module github.com/cilium/ebpf to v0.22.0 ([#319](https://github.com/golusoris/golusoris/issues/319)) ([e5b3f9e](https://github.com/golusoris/golusoris/commit/e5b3f9e0af10d366bde661cffdc9f94389fd8fbe))
* **deps:** update module github.com/clickhouse/clickhouse-go/v2 to v2.47.0 ([#321](https://github.com/golusoris/golusoris/issues/321)) ([a80adf4](https://github.com/golusoris/golusoris/commit/a80adf4e7ebc22d403512cdcc7bee01074410959))
* **deps:** update module github.com/ethereum/go-ethereum to v1.17.4 ([#312](https://github.com/golusoris/golusoris/issues/312)) ([4bfe15c](https://github.com/golusoris/golusoris/commit/4bfe15cc783a575dc278283d7a5dfb4778887775))
* **deps:** update module github.com/gagliardetto/solana-go to v1.22.0 ([#328](https://github.com/golusoris/golusoris/issues/328)) ([f573551](https://github.com/golusoris/golusoris/commit/f573551f94b0c421f68830615bd8f9d73e73cfc1))
* **deps:** update module github.com/gkampitakis/go-snaps to v0.5.23 ([#348](https://github.com/golusoris/golusoris/issues/348)) ([89c9f8f](https://github.com/golusoris/golusoris/commit/89c9f8f82eb5a7b42aaf907b1af6650b3acc4547))
* **deps:** update module github.com/go-chi/chi/v5 to v5.3.1 ([#344](https://github.com/golusoris/golusoris/issues/344)) ([c5055d8](https://github.com/golusoris/golusoris/commit/c5055d82a1c04c000d4e403f56d0d1b81d84cb97))
* **deps:** update module github.com/golusoris/goenvoy/metadata to v1.3.1 ([#309](https://github.com/golusoris/golusoris/issues/309)) ([30d1c9c](https://github.com/golusoris/golusoris/commit/30d1c9cbb6987ec09c479da44443701126aafc84))
* **deps:** update module github.com/golusoris/golusoris to v0.7.0 ([#310](https://github.com/golusoris/golusoris/issues/310)) ([ef746e2](https://github.com/golusoris/golusoris/commit/ef746e23a3372a81b06aade45a966263b62fb040))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.0 ([#339](https://github.com/golusoris/golusoris/issues/339)) ([abf95ba](https://github.com/golusoris/golusoris/commit/abf95bac16788d615d718afd871c0ad4eeb0e0a4))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.4.1 ([#323](https://github.com/golusoris/golusoris/issues/323)) ([60686ab](https://github.com/golusoris/golusoris/commit/60686ab4e0e3ec82c0060d2fc6d568db6519ae0d))
* **deps:** update module github.com/pion/webrtc/v4 to v4.2.16 ([#324](https://github.com/golusoris/golusoris/issues/324)) ([695f115](https://github.com/golusoris/golusoris/commit/695f115ab55e47c8aca0a7cb85fd3c33455e2559))
* **deps:** update module github.com/pulumi/pulumi-aws/sdk/v7 to v7.35.0 ([#333](https://github.com/golusoris/golusoris/issues/333)) ([a3eef81](https://github.com/golusoris/golusoris/commit/a3eef81023708c4a38ffa9cfb7dad63d0881ffc5))
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.248.0 ([#315](https://github.com/golusoris/golusoris/issues/315)) ([be76629](https://github.com/golusoris/golusoris/commit/be76629e15c0df9059c099eee8ccc8feb1459935))
* **deps:** update module github.com/pulumi/pulumi/sdk/v3 to v3.250.0 ([#334](https://github.com/golusoris/golusoris/issues/334)) ([1bab820](https://github.com/golusoris/golusoris/commit/1bab82053aa11d0682b79f7ecda2a30c04ee3307))
* **deps:** update module github.com/redis/rueidis to v1.0.76 ([#97](https://github.com/golusoris/golusoris/issues/97)) ([771d91b](https://github.com/golusoris/golusoris/commit/771d91b1f2daa47db4aa9680308199c2506b7457))
* **deps:** update module github.com/stripe/stripe-go/v86 to v86.1.0 ([#317](https://github.com/golusoris/golusoris/issues/317)) ([98c010f](https://github.com/golusoris/golusoris/commit/98c010f0630365f81b3a4e978b3238628dc84da3))
* **deps:** update module github.com/twmb/franz-go to v1.21.4 ([#316](https://github.com/golusoris/golusoris/issues/316)) ([921ee10](https://github.com/golusoris/golusoris/commit/921ee103f517daf42edf7359966097d3ffe52b41))
* **deps:** update module github.com/twmb/franz-go to v1.21.5 ([#332](https://github.com/golusoris/golusoris/issues/332)) ([cb2bb5a](https://github.com/golusoris/golusoris/commit/cb2bb5a5bdce1d2d7ff51f1d8932df317abfc406))
* **deps:** update module github.com/wneessen/go-mail to v0.8.0 ([#342](https://github.com/golusoris/golusoris/issues/342)) ([46b58cc](https://github.com/golusoris/golusoris/commit/46b58cca51fad72128e26d943a83e7a116361ae2))
* **deps:** update module github.com/xuri/excelize/v2 to v2.11.0 ([#345](https://github.com/golusoris/golusoris/issues/345)) ([b7ba66f](https://github.com/golusoris/golusoris/commit/b7ba66fa0621c02a84620c097fe1e372dd57cd79))
* **deps:** update module go.temporal.io/sdk to v1.46.0 ([#350](https://github.com/golusoris/golusoris/issues/350)) ([6d2fb2d](https://github.com/golusoris/golusoris/commit/6d2fb2d6051da8470ef58b0cd48307eaab7e2dfc))
* **deps:** update module golang.org/x/sync to v0.22.0 ([#352](https://github.com/golusoris/golusoris/issues/352)) ([3b77979](https://github.com/golusoris/golusoris/commit/3b77979a5c8491501489cda85ead9c21d8211cf0))
* **deps:** update module golang.org/x/text to v0.39.0 ([#347](https://github.com/golusoris/golusoris/issues/347)) ([0d58c4b](https://github.com/golusoris/golusoris/commit/0d58c4b0fe89e52f4c68800b696041aa63121c1e))
* **deps:** update module google.golang.org/grpc to v1.82.0 ([#329](https://github.com/golusoris/golusoris/issues/329)) ([7452c58](https://github.com/golusoris/golusoris/commit/7452c58922df30cbb018c8fe7386e7fea76f8846))
* **deps:** update river monorepo to v0.40.0 ([#337](https://github.com/golusoris/golusoris/issues/337)) ([ecc4cfd](https://github.com/golusoris/golusoris/commit/ecc4cfd64b1a027b4ccb3e4c509c628b8e0afea0))
* **storage/safety:** set http.Client.Timeout on the SSRF fetcher ([#300](https://github.com/golusoris/golusoris/issues/300)) ([4a8c0fb](https://github.com/golusoris/golusoris/commit/4a8c0fbcfa7666e8aa427d1bad2c9f1f3bb95039))

## [0.7.0](https://github.com/golusoris/golusoris/compare/v0.6.1...v0.7.0) (2026-06-19)


### Features

* **ci:** add container + system-packages inputs to ci-go.yml ([#184](https://github.com/golusoris/golusoris/issues/184)) ([#292](https://github.com/golusoris/golusoris/issues/292)) ([00afcb6](https://github.com/golusoris/golusoris/commit/00afcb6cc88650118612ec9a3beae0c4a55a3859))

## [0.6.1](https://github.com/golusoris/golusoris/compare/v0.6.0...v0.6.1) (2026-06-19)


### Bug Fixes

* **deps:** update aws-sdk-go-v2 monorepo to v1.104.0 ([#288](https://github.com/golusoris/golusoris/issues/288)) ([79a269b](https://github.com/golusoris/golusoris/commit/79a269be935c1118a1728b73bbb4f2eae61ecf55))
* **deps:** update module github.com/coreos/go-oidc/v3 to v3.19.0 ([#289](https://github.com/golusoris/golusoris/issues/289)) ([97e9560](https://github.com/golusoris/golusoris/commit/97e9560eb0f94595453918d29f171d23feb85b23))
* **deps:** update module github.com/ogen-go/ogen to v1.21.0 ([#286](https://github.com/golusoris/golusoris/issues/286)) ([160748f](https://github.com/golusoris/golusoris/commit/160748f19f414256374466a7455e993f2ea6edc7))
* **deps:** update module github.com/ogen-go/ogen to v1.22.0 ([#287](https://github.com/golusoris/golusoris/issues/287)) ([9396b1b](https://github.com/golusoris/golusoris/commit/9396b1b2c0412ecd3957678d7cd67d2021207e3a))
* **deps:** update module go.temporal.io/sdk to v1.45.0 ([#115](https://github.com/golusoris/golusoris/issues/115)) ([c7c2e1c](https://github.com/golusoris/golusoris/commit/c7c2e1ceef9d408910182a178090e55453ea5d79))
* **deps:** update testcontainers-go monorepo to v0.43.0 ([#291](https://github.com/golusoris/golusoris/issues/291)) ([355a4c3](https://github.com/golusoris/golusoris/commit/355a4c3051e0208d3082b9b187f2d04a9c8458a1))
* **release:** drop go generate from goreleaser before-hooks ([#282](https://github.com/golusoris/golusoris/issues/282)) ([9ba5c12](https://github.com/golusoris/golusoris/commit/9ba5c12d603843cf4674e5582702088364c44084))
* **release:** skip before-hooks when rebuilding an existing tag ([#284](https://github.com/golusoris/golusoris/issues/284)) ([14df2d3](https://github.com/golusoris/golusoris/commit/14df2d3fc69ef30f08d120b5045ca779fda79cef))

## [0.6.0](https://github.com/golusoris/golusoris/compare/v0.5.0...v0.6.0) (2026-06-15)


### Features

* **ai/tiny:** tflite serve adapter + per-tenant PG-backed registry ([#156](https://github.com/golusoris/golusoris/issues/156)) ([#266](https://github.com/golusoris/golusoris/issues/266)) ([b65b72e](https://github.com/golusoris/golusoris/commit/b65b72e898928baabe7f0cdfc7eb29cd0e5a5438))
* **grpc:** ProvideServerOptionFn for fx-dependent interceptors ([#269](https://github.com/golusoris/golusoris/issues/269)) ([#278](https://github.com/golusoris/golusoris/issues/278)) ([c4ba9af](https://github.com/golusoris/golusoris/commit/c4ba9af1b3aed7831cdb919562b91de5ba57681f))
* **pkg/sockmap:** eBPF SK_MSG sockmap module for colocated IPC ([#27](https://github.com/golusoris/golusoris/issues/27)) ([#268](https://github.com/golusoris/golusoris/issues/268)) ([db673ef](https://github.com/golusoris/golusoris/commit/db673ef28d9b6e59bbbd86cb663556d2238d653a))


### Bug Fixes

* **release:** drop release-please component so tags are vX.Y.Z ([#274](https://github.com/golusoris/golusoris/issues/274)) ([e096536](https://github.com/golusoris/golusoris/commit/e096536ed116b825c638d12f27c5c28eb5af13b0))
* **release:** include-component-in-tag false so tags are vX.Y.Z ([#279](https://github.com/golusoris/golusoris/issues/279)) ([31ea1b5](https://github.com/golusoris/golusoris/commit/31ea1b551be188c83184fdc20b63bbfb361ca797))
* **release:** pin cosign to 2.x — 3.x broke goreleaser signing ([#275](https://github.com/golusoris/golusoris/issues/275)) ([196998c](https://github.com/golusoris/golusoris/commit/196998c9c2892518cfdbf3dd3b8e34f11779759a))

## [0.5.0](https://github.com/golusoris/golusoris/compare/golusoris-v0.4.0...golusoris-v0.5.0) (2026-06-15)


### Features

* §4.16b specialty sub-modules + deploy/crossplane (step 17 §4.16b) ([713031e](https://github.com/golusoris/golusoris/commit/713031eb87dc745db0a1b4af14b8bd2f8e07bb95))
* **§4.21-23:** rebuild workflow, template files, upstream doc snapshots ([6f85e61](https://github.com/golusoris/golusoris/commit/6f85e6128f09c151f275b164a0cb550768d6aa26))
* add pdf, ocr, media/img, media/av, media/cv sub-modules (Step 13) ([17199ed](https://github.com/golusoris/golusoris/commit/17199eddd96bd3aa521a4a7200d11e3862321334))
* **ai/tiny/gemma:** LoRA fine-tune trainer for Gemma 3 / Gemma 3n ([4cb3410](https://github.com/golusoris/golusoris/commit/4cb3410b5ee3c32d50fdfb8e9acfc76daa5f056f))
* **ai/tiny/litert:** MediaPipe Model Maker trainer → .tflite ([20a1a9c](https://github.com/golusoris/golusoris/commit/20a1a9cf8b9f80bd28b1dd8b6c740b25cb4c6089))
* **ai/tiny/serve/fleet:** distributed inference recipe over jobs/ + leader/ ([#92](https://github.com/golusoris/golusoris/issues/92)) ([#267](https://github.com/golusoris/golusoris/issues/267)) ([b4b781f](https://github.com/golusoris/golusoris/commit/b4b781ffad2666a868dc9a3dee16d9f0dd0af8a3))
* **ai/tiny/serve/ollama:** Predictor for Gemma via Ollama HTTP ([1a59fd9](https://github.com/golusoris/golusoris/commit/1a59fd9dd3033048db366bd88fe0e2969245ec25))
* **ai/tiny:** foundation — types + registry for tiny task-specific models ([c8b5dcc](https://github.com/golusoris/golusoris/commit/c8b5dcc2dbb0bf6b14760d0d11bd8dd035f512be))
* **ai:** add Claude Code skills + migration guide (Step 23) ([4a760c7](https://github.com/golusoris/golusoris/commit/4a760c724ef5be23a1113dd0794bee14b571781d))
* **ai:** cherry-pick community skills + 2 more superpowers skills ([15e2c81](https://github.com/golusoris/golusoris/commit/15e2c818b31148ad9b5cac733c19b564ed976436))
* **ai:** vendor 9 obra/superpowers meta-skills + amend V0.1.0 pre-tag checklist ([cfac043](https://github.com/golusoris/golusoris/commit/cfac04305e3dfaed720ebbc88ea02e976832dccb))
* **ai:** wire actual Claude Code hooks — guard-bash, guard-go-edit, format-go-write ([3cba062](https://github.com/golusoris/golusoris/commit/3cba0620e8b86faadd2eb0f2479930443e7b0d07))
* **ai:** wire fx.Module for ai/llm + ai/vector (closes [#143](https://github.com/golusoris/golusoris/issues/143)) ([#206](https://github.com/golusoris/golusoris/issues/206)) ([c502d2c](https://github.com/golusoris/golusoris/commit/c502d2ceef230762021e09917d084718dd1cc60a))
* **auth, authz:** add jwt, apikey, oidc, session + casbin authz (Step 9) ([656b69e](https://github.com/golusoris/golusoris/commit/656b69efaa60f9a2efe333973f2f51011586f2f2))
* **auth:** add lockout/captcha/policy/recovery/magiclink/linking/impersonate/passkeys/scim/oauth2server (Step 9 cont.) ([db79694](https://github.com/golusoris/golusoris/commit/db79694ab071928a80f7c673eb5effc9385ad587))
* big-stacks completion + docs + net modules (step 17 final) ([baf08e0](https://github.com/golusoris/golusoris/commit/baf08e057aae1838225cd77e7a2743254b90c1e9))
* **cache:** add memory, redis, singleflight + testutil/redis (Step 8) ([45ba52c](https://github.com/golusoris/golusoris/commit/45ba52c3aaa6df706448f44bd8267cc0a1979dc5))
* **ci:** add reusable workflows + app template (Step 22) ([9b6d7d3](https://github.com/golusoris/golusoris/commit/9b6d7d305c7dd6874c654a8c029bbbca047e33c2))
* **clikit:** one-shot RunE variant for CLIs ([#251](https://github.com/golusoris/golusoris/issues/251)) ([#257](https://github.com/golusoris/golusoris/issues/257)) ([a080595](https://github.com/golusoris/golusoris/commit/a080595dbe4306d90bc7bb15ee108edb8f11a122))
* **cmd:** add golusoris CLI + golusoris-mcp server (Step 20) ([8308f65](https://github.com/golusoris/golusoris/commit/8308f65735d9fc2e3c155acbc2690c2547a608b4))
* **commerce:** money type + Stripe client (Step 15) ([02a2d29](https://github.com/golusoris/golusoris/commit/02a2d292f9c9b86f7de86a2644ffe170ac883da5))
* **container:** add runtime/ — unified k8s/docker/podman/systemd/bare identity (Step 6.5a) ([1d267a7](https://github.com/golusoris/golusoris/commit/1d267a71d9fad898f9097f8bd17a890c8a7a5de8))
* **crypto:** load-shedding hasher + fx Encryptor + SecureToken ([#167](https://github.com/golusoris/golusoris/issues/167)) ([#247](https://github.com/golusoris/golusoris/issues/247)) ([57cafa7](https://github.com/golusoris/golusoris/commit/57cafa7dd0332b33a4134ec56f0873a4f36de554))
* **db/bun:** uptrace/bun ORM module over the db/pgx pool ([#158](https://github.com/golusoris/golusoris/issues/158)) ([#233](https://github.com/golusoris/golusoris/issues/233)) ([e6087a9](https://github.com/golusoris/golusoris/commit/e6087a989e30b6f765e764846b1a496881b27f78))
* **db/cdc:** add PostgreSQL logical-replication WAL consumer (step 18) ([b3d08f2](https://github.com/golusoris/golusoris/commit/b3d08f214d8a6ec3eaf58a745d522b93a8e6389e))
* **db/migrate:** expose Force(version) for dirty-state recovery ([#161](https://github.com/golusoris/golusoris/issues/161)) ([#243](https://github.com/golusoris/golusoris/issues/243)) ([ffe229e](https://github.com/golusoris/golusoris/commit/ffe229ecc40642f463dd237a9f96cb9e31177114))
* **db/pgx:** allow injecting custom pgx.QueryTracers ([#160](https://github.com/golusoris/golusoris/issues/160)) ([#242](https://github.com/golusoris/golusoris/issues/242)) ([65b6458](https://github.com/golusoris/golusoris/commit/65b6458924df61e561beb322f752a49d5497fdc4))
* **db:** add clickhouse + geo + timescale packages (Step 17 cont.) ([21e5beb](https://github.com/golusoris/golusoris/commit/21e5beb58f7ddab9dee8a99035d912445de3fb50))
* **db:** add db/pgx + db/migrate + db/sqlc + testutil/pg (Step 2) ([ace338f](https://github.com/golusoris/golusoris/commit/ace338f5001755a2b8d53a71524f0b12dabc6b09))
* **deploy:** add Helm chart + observability manifests (Step 21 partial) ([abccb7c](https://github.com/golusoris/golusoris/commit/abccb7cd6592b06d60762ba6270831ec1c440497))
* **deploy:** add Loki/Promtail + backup CronJob + Terraform + Flux + ArgoCD (Step 21 cont.) ([bf54bff](https://github.com/golusoris/golusoris/commit/bf54bffd8b08ac32f23663cca4f2012486c37302))
* **examples:** add minimal + full composition examples (Step 24) ([f3bfcca](https://github.com/golusoris/golusoris/commit/f3bfccaebc87fe29a7d450f3f21bf0a99f5f3d9b))
* **files:** storage, hash, markdown, archive, rangeserve, fs/watch (Step 13) ([90b8f5b](https://github.com/golusoris/golusoris/commit/90b8f5b5496a65497a77748bcf2ea7017d7846a5))
* **fx:** wire fx.Module + umbrella vars for 8 packages (closes [#148](https://github.com/golusoris/golusoris/issues/148)) ([#205](https://github.com/golusoris/golusoris/issues/205)) ([0d12f35](https://github.com/golusoris/golusoris/commit/0d12f359d9d10678115641332b41a296882064fe))
* **golusoris:** wire golusoris.MCP umbrella var ([#272](https://github.com/golusoris/golusoris/issues/272)) ([2f2306c](https://github.com/golusoris/golusoris/commit/2f2306c7685b837ac775dd59c75111ad1d9fc0e5))
* **graphql:** add gqlgen fx module scaffold (step 19) ([30b2d07](https://github.com/golusoris/golusoris/commit/30b2d0722e689de3dbfb2b18392e6889042c53a1))
* **grpc:** add gRPC server + ConnFactory fx module (step 17) ([6772525](https://github.com/golusoris/golusoris/commit/6772525aeae575e86746a29860341b0c3e905ddf))
* **grpc:** inject ServerOptions via fx group + bounded hard-stop ([#225](https://github.com/golusoris/golusoris/issues/225)) ([#244](https://github.com/golusoris/golusoris/issues/244)) ([35a7008](https://github.com/golusoris/golusoris/commit/35a70086a4414758682cc4784d55190b05b9196e))
* **httpx/client:** add outbound client with retry + breaker + OTel (Step 3b) ([116996c](https://github.com/golusoris/golusoris/commit/116996c220844ccfc07845bd9cffe0ceaea79930))
* **httpx:** add cors + csrf + ratelimit + geofence (Step 4b) ([215b7a1](https://github.com/golusoris/golusoris/commit/215b7a10beef8f0ea90b914951e71643fb07ead8))
* **httpx:** add form + htmx + vite + static + hashfs (Step 4a) ([1095385](https://github.com/golusoris/golusoris/commit/1095385b0a99f750ba2e759c0fbfbe89ce7f301c))
* **httpx:** add server + router + middleware (Step 3a) ([5815085](https://github.com/golusoris/golusoris/commit/58150853e7854a97ba15d7a9a07845f7e5a25668))
* **httpx:** add ws + autotls pluggable (autocert + certmagic) (Step 4c) ([2a4db2f](https://github.com/golusoris/golusoris/commit/2a4db2f3a2737d422c20121ce4f6e6a34f117b19))
* implement 5 P1 gaps — senders, two-tier cache, MultiSearch, stripe tests, S3 ([#207](https://github.com/golusoris/golusoris/issues/207)) ([18b5240](https://github.com/golusoris/golusoris/commit/18b5240ada1b7c8a0138946559b590373ce621f9))
* initial framework scaffold (Step 1 — Core) ([f2bdd15](https://github.com/golusoris/golusoris/commit/f2bdd154cc3795ba40a5d4ab282aec12ae4f2492))
* **integrations:** add geoip + secrets packages (Step 16 partial) ([0694168](https://github.com/golusoris/golusoris/commit/0694168feef18ef58a95fa32b8f06f75492129bc))
* **jobs, outbox:** add river job queue + transactional outbox (Step 7) ([f5a58e0](https://github.com/golusoris/golusoris/commit/f5a58e01475d684e7a4b11248e5877d33d234ac9))
* **jobs:** advisory-lock-guarded river schema migration helper ([#164](https://github.com/golusoris/golusoris/issues/164)) ([#258](https://github.com/golusoris/golusoris/issues/258)) ([7fd58fc](https://github.com/golusoris/golusoris/commit/7fd58fcfbe23fc6aa13c3812abd872812c8e779d))
* **jobs:** multi-queue support + river config parity ([#162](https://github.com/golusoris/golusoris/issues/162)) ([#248](https://github.com/golusoris/golusoris/issues/248)) ([694f285](https://github.com/golusoris/golusoris/commit/694f2859cebfab2f3cb98d0c968b27b32cde46bb))
* **jobs:** optional metrics/observability hook (insert + lifecycle) ([#163](https://github.com/golusoris/golusoris/issues/163)) ([#256](https://github.com/golusoris/golusoris/issues/256)) ([12c9739](https://github.com/golusoris/golusoris/commit/12c9739616128e52aa462d8d61e6f029ed0a5bb0))
* **k8s/health, statuspage:** degraded state, Details, net/http mount, startup gate ([#165](https://github.com/golusoris/golusoris/issues/165)) ([#252](https://github.com/golusoris/golusoris/issues/252)) ([e5d48ff](https://github.com/golusoris/golusoris/commit/e5d48ffe3c259a63fc924166f93c5dfe0c0019ec))
* **k8s/metrics/prom:** serve a custom Prometheus registry ([#166](https://github.com/golusoris/golusoris/issues/166)) ([#250](https://github.com/golusoris/golusoris/issues/250)) ([9809c0e](https://github.com/golusoris/golusoris/commit/9809c0e962761caccf0539eae3d61bed8d1f67aa))
* **k8s/operator:** controller-runtime manager fx module + scaffold-operator skill ([#224](https://github.com/golusoris/golusoris/issues/224)) ([3df9f1a](https://github.com/golusoris/golusoris/commit/3df9f1aecdd771e6709487fcd620e416fa0714d1))
* **k8s:** add client + golusoris.K8s umbrella (Step 6c) ([b0e1f84](https://github.com/golusoris/golusoris/commit/b0e1f84b734954fa45f00eb6fb9a8447c0daaa4d))
* **k8s:** add metrics/prom + leader election (Step 6b) ([76820c9](https://github.com/golusoris/golusoris/commit/76820c9cff78e5be833c095826251905d990788e))
* **k8s:** add podinfo + health (Step 6a) ([c3e0ec9](https://github.com/golusoris/golusoris/commit/c3e0ec9aedf22365b7c1344f480a956db3e4ba38))
* **mcp:** migrate MCP servers to the official modelcontextprotocol/go-sdk ([#139](https://github.com/golusoris/golusoris/issues/139)) ([cdf7f20](https://github.com/golusoris/golusoris/commit/cdf7f202932f0087a00bdc4b43a22bb56663ec06))
* **misc:** add clikit + clikit/tui + selfupdate (Step 18) ([7c1df22](https://github.com/golusoris/golusoris/commit/7c1df224419222657b5b781ab2d1f3a45deb26bf))
* **notify, realtime:** add notify/smtp/unsub + SSE + pubsub (Step 10) ([73ca21f](https://github.com/golusoris/golusoris/commit/73ca21f6f1d3a1bd286e30a6aa27504f3b39f3f7))
* **notify:** add fcm + apns2 senders (Step 10c — closes notify providers) ([5257a7b](https://github.com/golusoris/golusoris/commit/5257a7bb510912d8b4f8b2a5c3821b04e5d537bb))
* **notify:** add mailgun + sendgrid + telegram + teams + twilio + webpush senders (Step 10b) ([8f04544](https://github.com/golusoris/golusoris/commit/8f045441eac4a6e744d860874996a86ef26a77db))
* **notify:** add notify/resend + notify/postmark senders (Step 10a) ([a9794d2](https://github.com/golusoris/golusoris/commit/a9794d282b3d67bfee5d5b82a2a8c5bd4083ac31))
* **notify:** tracking + bounce + inbound handlers ([438757b](https://github.com/golusoris/golusoris/commit/438757bd80299ab37f0a82b858157bf8fa112149))
* **observability:** sentry + profiling + pprof + statuspage (Step 5b) ([eb7cfb9](https://github.com/golusoris/golusoris/commit/eb7cfb98ab97d10317a39bc047c6cf9f9bfebd0d))
* **ogenkit,apidocs:** error mapper + Scalar UI + MCP-from-OpenAPI (Step 3c) ([ca6ae43](https://github.com/golusoris/golusoris/commit/ca6ae43fd02b587847d391340b6ac700b96787cd))
* **otel:** default otel.service.name from build info/argv when enabled ([#254](https://github.com/golusoris/golusoris/issues/254)) ([#259](https://github.com/golusoris/golusoris/issues/259)) ([7da728e](https://github.com/golusoris/golusoris/commit/7da728e53f3888069f1ff0fcfc7a13be55ea760f))
* **otel:** wire OTel SDK — tracer + meter + logs + OTLP (Step 5a) ([7ada054](https://github.com/golusoris/golusoris/commit/7ada0541b9e282d2fa1510d7dabbefbcdac2912d))
* P2 batch — config env-keys ([#145](https://github.com/golusoris/golusoris/issues/145)), otel no-op fix ([#96](https://github.com/golusoris/golusoris/issues/96)), httpx/extclient ([#150](https://github.com/golusoris/golusoris/issues/150)), CODEOWNERS ([#187](https://github.com/golusoris/golusoris/issues/187)) ([#221](https://github.com/golusoris/golusoris/issues/221)) ([10983bd](https://github.com/golusoris/golusoris/commit/10983bd5bb557f7bb3fd1e93e52bc0375838c61d))
* **payments:** add subs state machine + meter + invoice (Step 15) ([776d9c2](https://github.com/golusoris/golusoris/commit/776d9c2261ab0fe2f4f03f1c8eaabb232ca23c4f))
* **pubsub:** add kafka + nats fx modules (Step 17 partial) ([12d3f41](https://github.com/golusoris/golusoris/commit/12d3f415cd979c1ed9cc8c988fdc1f98fff5cff2))
* **realtime/pubsub:** cross-replica Redis backend (closes [#146](https://github.com/golusoris/golusoris/issues/146)) ([#215](https://github.com/golusoris/golusoris/issues/215)) ([c12df4d](https://github.com/golusoris/golusoris/commit/c12df4d8aad6332321616d9e582a66f11077e6c2))
* **realtime/webrtc:** pion/webrtc v4 scaffold ([70278bf](https://github.com/golusoris/golusoris/commit/70278bf4470fdcdd7d946b4cef141800541cf8d6))
* **saas:** SaaS primitives — page, audit, tenancy, idempotency, flags (Step 12) ([acc4a4f](https://github.com/golusoris/golusoris/commit/acc4a4f8f6339969669e4e63c73e5c286def6f3a))
* **search,ai:** Search + AI interfaces — search, llm, vector (Step 14) ([b5d7cc1](https://github.com/golusoris/golusoris/commit/b5d7cc10f58b1aeab3d15c8f0daf40fa30c91ba5))
* **search,ai:** Typesense + Meilisearch + pgfts + Anthropic + Ollama backends (Step 14) ([4751374](https://github.com/golusoris/golusoris/commit/475137410bb094eede49be460a3a6cbe63f26115))
* **systemd, docker:** sd_notify + watchdog + Docker examples (Step 6.5c) ([ead7461](https://github.com/golusoris/golusoris/commit/ead7461492bbc17030bdf4e45210dbd1ff724393))
* Temporal workflow fx module + generic plugin registry (Step 17/18) ([79f94b3](https://github.com/golusoris/golusoris/commit/79f94b3357e8a1b07f6c52cc588c7abc6e9c45dc))
* **testutil:** add fuzz, load, mutation, and prop helpers (Step 19) ([92ce820](https://github.com/golusoris/golusoris/commit/92ce820bbc521dee8c922851c3d11e24a69cd3c9))
* **testutil:** add fxtest + factory + snapshot helpers (Step 19 partial) ([f340aab](https://github.com/golusoris/golusoris/commit/f340aabd371e697d0ae8ce791c18f2938d4b1cba))
* twotier InvalidatePrefix + notify click/icon + storage Stat ([#208](https://github.com/golusoris/golusoris/issues/208) [#210](https://github.com/golusoris/golusoris/issues/210) [#211](https://github.com/golusoris/golusoris/issues/211)) ([#219](https://github.com/golusoris/golusoris/issues/219)) ([ba66c5c](https://github.com/golusoris/golusoris/commit/ba66c5cda8334d5d8192d9fb958628ee642b58f8))
* **version:** build-info module providing a typed Info ([#226](https://github.com/golusoris/golusoris/issues/226)) ([#241](https://github.com/golusoris/golusoris/issues/241)) ([19ab675](https://github.com/golusoris/golusoris/commit/19ab6750073d434e5adf3f49e6456e09a000f42d))
* **webhooks:** inbound verification + outbound delivery (Step 11) ([735c6d8](https://github.com/golusoris/golusoris/commit/735c6d8798aa764c47511a2c191d1a46982cc95a))


### Bug Fixes

* **ci:** bump golangci-lint v2.12.2 + adopt sloglint context + suppress G710 ([#217](https://github.com/golusoris/golusoris/issues/217)) ([6f6d2c6](https://github.com/golusoris/golusoris/commit/6f6d2c6ed31312e32f7f167fb72937a07bdd0d7c))
* **ci:** grant release-go.yml the permissions it needs from the caller ([6d0e377](https://github.com/golusoris/golusoris/commit/6d0e377771b09bc6e80a8da6f4eee256f45df207))
* **ci:** macOS bash-3.2 mapfile, impossible prior-Go leg, gitleaks org-license ([#228](https://github.com/golusoris/golusoris/issues/228)) ([da7f05a](https://github.com/golusoris/golusoris/commit/da7f05a983e48d8a1976d0870442c95c7edc93a9))
* **ci:** move scorecard permissions to job level ([8e8ca28](https://github.com/golusoris/golusoris/commit/8e8ca285246fd0537ab49303c53e0133a69d20f4))
* **ci:** rename wrapcheck.ignoreSigs to extra-ignore-sigs for golangci-lint v2 schema ([b0b49da](https://github.com/golusoris/golusoris/commit/b0b49dad210b7865a70b0e9a8e88e42c7afe11dc))
* **ci:** Renovate auto-merge + pin-digests; issue-template real labels ([#212](https://github.com/golusoris/golusoris/issues/212)) ([9019452](https://github.com/golusoris/golusoris/commit/90194526d42611fae2f23dc95d6dc8bc86b9d1f7))
* **ci:** repair apidiff job — correct export form + informational pre-1.0 ([#204](https://github.com/golusoris/golusoris/issues/204)) ([aed575a](https://github.com/golusoris/golusoris/commit/aed575a078e8bb64f04c72442dd5f39cc205b0aa))
* **ci:** replace amannn/action-semantic-pull-request with bash regex ([86f667a](https://github.com/golusoris/golusoris/commit/86f667ae85f0c1e0aed0c08dc1d53c67218afd35))
* **ci:** reusable ci-go.yml — macOS mapfile + prior-Go (twin of [#228](https://github.com/golusoris/golusoris/issues/228)) ([#230](https://github.com/golusoris/golusoris/issues/230)) ([b51c98b](https://github.com/golusoris/golusoris/commit/b51c98bfede35d18a6692af49a3f34a27965d10a))
* **deps:** update dependency @stoplight/spectral-cli to v6.16.0 ([#100](https://github.com/golusoris/golusoris/issues/100)) ([fd73a9b](https://github.com/golusoris/golusoris/commit/fd73a9b4c5cc1a702d1c712f898711f6bcce9656))
* **deps:** update module github.com/aws/smithy-go to v1.27.2 ([#214](https://github.com/golusoris/golusoris/issues/214)) ([e204058](https://github.com/golusoris/golusoris/commit/e204058d3ca36c0bc76d55a484e6b3c3bc7874c9))
* **deps:** update module github.com/coder/websocket to v1.8.15 ([#253](https://github.com/golusoris/golusoris/issues/253)) ([6831312](https://github.com/golusoris/golusoris/commit/68313123843b34f1669c73bc96513c34f5708ccd))
* **deps:** update module github.com/jackc/pgx/v5 to v5.9.2 [security] ([#68](https://github.com/golusoris/golusoris/issues/68)) ([8b01c8a](https://github.com/golusoris/golusoris/commit/8b01c8aefc41439b3628ff8c48c169f6977bc257))
* **gosec:** annotate intentional security patterns with #nosec ([e31929d](https://github.com/golusoris/golusoris/commit/e31929da24326a43cc71e5bc46ff133e0e7743b4))
* **httpx/csrf:** migrate to filippo.io/csrf/gorilla (GHSA-82ff-hg59-8x73) ([a033394](https://github.com/golusoris/golusoris/commit/a033394ce9569dac74fe6bd54ce3ff92a344b00a))
* **httpx/htmx:** canonical MIME header names ([ef5ad00](https://github.com/golusoris/golusoris/commit/ef5ad0069d74e41bc49b455c601d9ae3bde7079c))
* **lint+sec:** resolve all golangci-lint and gosec CI failures ([d2415d1](https://github.com/golusoris/golusoris/commit/d2415d145590da38461622623930e63eac386b8b))
* **lint:** close response body + fix paralleltest in new internal tests ([0a7edab](https://github.com/golusoris/golusoris/commit/0a7edab64f52b405968c9fd181e4ffefc7161a73))
* **lint:** post-pull cleanup (nolintlint + usestdlibvars) ([c182dfd](https://github.com/golusoris/golusoris/commit/c182dfd5247e9e7b6d0f044ef227173f4633cb0d))
* **lint:** resolve all 55 golangci-lint issues post golangci-lint v9 upgrade ([006340b](https://github.com/golusoris/golusoris/commit/006340b57938338f134264f95bc96741f5a522ec))
* **lint:** satisfy revive/gci/copyloopvar/usestdlibvars ([f08545d](https://github.com/golusoris/golusoris/commit/f08545d1b693b70b4e793b765c2295e54e77a50c))
* **log:** read level/format from config tree, honoring EnvPrefix ([#234](https://github.com/golusoris/golusoris/issues/234)) ([#237](https://github.com/golusoris/golusoris/issues/237)) ([bdd90ec](https://github.com/golusoris/golusoris/commit/bdd90ec1bb724baaca85cc60ec066f03079b4bee))
* **release:** drop framework Docker image + inline release.yml ([701d4e4](https://github.com/golusoris/golusoris/commit/701d4e4509627bb26c50ec7869fd08743ae8eba1))
* **security:** re-close CodeQL findings from the previous fix pass ([73950ed](https://github.com/golusoris/golusoris/commit/73950ed3ed8713c05a1f18953b0417851624ba23))
* **security:** resolve CodeQL + Scorecard pre-tag findings ([825bf95](https://github.com/golusoris/golusoris/commit/825bf9581999b3086b396c8c2d709c6d6930e63c))


### Code Refactoring

* **leader:** promote to top-level with pluggable backends (Step 6.5b) ([087a27c](https://github.com/golusoris/golusoris/commit/087a27cba03fc0f6b2239cb29471cc7eec4320fd))


### Dependencies

* github.com/tsenart/vegeta/v12 v12.13.0, ([92ce820](https://github.com/golusoris/golusoris/commit/92ce820bbc521dee8c922851c3d11e24a69cd3c9))

## [0.3.0](https://github.com/golusoris/golusoris/compare/golusoris-v0.2.0...golusoris-v0.3.0) (2026-06-14)


### Features

* **realtime/pubsub:** cross-replica Redis backend (closes [#146](https://github.com/golusoris/golusoris/issues/146)) ([#215](https://github.com/golusoris/golusoris/issues/215)) ([c12df4d](https://github.com/golusoris/golusoris/commit/c12df4d8aad6332321616d9e582a66f11077e6c2))


### Bug Fixes

* **ci:** Renovate auto-merge + pin-digests; issue-template real labels ([#212](https://github.com/golusoris/golusoris/issues/212)) ([9019452](https://github.com/golusoris/golusoris/commit/90194526d42611fae2f23dc95d6dc8bc86b9d1f7))

## [0.2.0](https://github.com/golusoris/golusoris/compare/golusoris-v0.1.0...golusoris-v0.2.0) (2026-06-14)


### Features

* §4.16b specialty sub-modules + deploy/crossplane (step 17 §4.16b) ([713031e](https://github.com/golusoris/golusoris/commit/713031eb87dc745db0a1b4af14b8bd2f8e07bb95))
* **§4.21-23:** rebuild workflow, template files, upstream doc snapshots ([6f85e61](https://github.com/golusoris/golusoris/commit/6f85e6128f09c151f275b164a0cb550768d6aa26))
* add pdf, ocr, media/img, media/av, media/cv sub-modules (Step 13) ([17199ed](https://github.com/golusoris/golusoris/commit/17199eddd96bd3aa521a4a7200d11e3862321334))
* **ai/tiny/gemma:** LoRA fine-tune trainer for Gemma 3 / Gemma 3n ([4cb3410](https://github.com/golusoris/golusoris/commit/4cb3410b5ee3c32d50fdfb8e9acfc76daa5f056f))
* **ai/tiny/litert:** MediaPipe Model Maker trainer → .tflite ([20a1a9c](https://github.com/golusoris/golusoris/commit/20a1a9cf8b9f80bd28b1dd8b6c740b25cb4c6089))
* **ai/tiny/serve/ollama:** Predictor for Gemma via Ollama HTTP ([1a59fd9](https://github.com/golusoris/golusoris/commit/1a59fd9dd3033048db366bd88fe0e2969245ec25))
* **ai/tiny:** foundation — types + registry for tiny task-specific models ([c8b5dcc](https://github.com/golusoris/golusoris/commit/c8b5dcc2dbb0bf6b14760d0d11bd8dd035f512be))
* **ai:** add Claude Code skills + migration guide (Step 23) ([4a760c7](https://github.com/golusoris/golusoris/commit/4a760c724ef5be23a1113dd0794bee14b571781d))
* **ai:** cherry-pick community skills + 2 more superpowers skills ([15e2c81](https://github.com/golusoris/golusoris/commit/15e2c818b31148ad9b5cac733c19b564ed976436))
* **ai:** vendor 9 obra/superpowers meta-skills + amend V0.1.0 pre-tag checklist ([cfac043](https://github.com/golusoris/golusoris/commit/cfac04305e3dfaed720ebbc88ea02e976832dccb))
* **ai:** wire actual Claude Code hooks — guard-bash, guard-go-edit, format-go-write ([3cba062](https://github.com/golusoris/golusoris/commit/3cba0620e8b86faadd2eb0f2479930443e7b0d07))
* **ai:** wire fx.Module for ai/llm + ai/vector (closes [#143](https://github.com/golusoris/golusoris/issues/143)) ([#206](https://github.com/golusoris/golusoris/issues/206)) ([c502d2c](https://github.com/golusoris/golusoris/commit/c502d2ceef230762021e09917d084718dd1cc60a))
* **auth, authz:** add jwt, apikey, oidc, session + casbin authz (Step 9) ([656b69e](https://github.com/golusoris/golusoris/commit/656b69efaa60f9a2efe333973f2f51011586f2f2))
* **auth:** add lockout/captcha/policy/recovery/magiclink/linking/impersonate/passkeys/scim/oauth2server (Step 9 cont.) ([db79694](https://github.com/golusoris/golusoris/commit/db79694ab071928a80f7c673eb5effc9385ad587))
* big-stacks completion + docs + net modules (step 17 final) ([baf08e0](https://github.com/golusoris/golusoris/commit/baf08e057aae1838225cd77e7a2743254b90c1e9))
* **cache:** add memory, redis, singleflight + testutil/redis (Step 8) ([45ba52c](https://github.com/golusoris/golusoris/commit/45ba52c3aaa6df706448f44bd8267cc0a1979dc5))
* **ci:** add reusable workflows + app template (Step 22) ([9b6d7d3](https://github.com/golusoris/golusoris/commit/9b6d7d305c7dd6874c654a8c029bbbca047e33c2))
* **cmd:** add golusoris CLI + golusoris-mcp server (Step 20) ([8308f65](https://github.com/golusoris/golusoris/commit/8308f65735d9fc2e3c155acbc2690c2547a608b4))
* **commerce:** money type + Stripe client (Step 15) ([02a2d29](https://github.com/golusoris/golusoris/commit/02a2d292f9c9b86f7de86a2644ffe170ac883da5))
* **container:** add runtime/ — unified k8s/docker/podman/systemd/bare identity (Step 6.5a) ([1d267a7](https://github.com/golusoris/golusoris/commit/1d267a71d9fad898f9097f8bd17a890c8a7a5de8))
* **db/cdc:** add PostgreSQL logical-replication WAL consumer (step 18) ([b3d08f2](https://github.com/golusoris/golusoris/commit/b3d08f214d8a6ec3eaf58a745d522b93a8e6389e))
* **db:** add clickhouse + geo + timescale packages (Step 17 cont.) ([21e5beb](https://github.com/golusoris/golusoris/commit/21e5beb58f7ddab9dee8a99035d912445de3fb50))
* **db:** add db/pgx + db/migrate + db/sqlc + testutil/pg (Step 2) ([ace338f](https://github.com/golusoris/golusoris/commit/ace338f5001755a2b8d53a71524f0b12dabc6b09))
* **deploy:** add Helm chart + observability manifests (Step 21 partial) ([abccb7c](https://github.com/golusoris/golusoris/commit/abccb7cd6592b06d60762ba6270831ec1c440497))
* **deploy:** add Loki/Promtail + backup CronJob + Terraform + Flux + ArgoCD (Step 21 cont.) ([bf54bff](https://github.com/golusoris/golusoris/commit/bf54bffd8b08ac32f23663cca4f2012486c37302))
* **examples:** add minimal + full composition examples (Step 24) ([f3bfcca](https://github.com/golusoris/golusoris/commit/f3bfccaebc87fe29a7d450f3f21bf0a99f5f3d9b))
* **files:** storage, hash, markdown, archive, rangeserve, fs/watch (Step 13) ([90b8f5b](https://github.com/golusoris/golusoris/commit/90b8f5b5496a65497a77748bcf2ea7017d7846a5))
* **fx:** wire fx.Module + umbrella vars for 8 packages (closes [#148](https://github.com/golusoris/golusoris/issues/148)) ([#205](https://github.com/golusoris/golusoris/issues/205)) ([0d12f35](https://github.com/golusoris/golusoris/commit/0d12f359d9d10678115641332b41a296882064fe))
* **graphql:** add gqlgen fx module scaffold (step 19) ([30b2d07](https://github.com/golusoris/golusoris/commit/30b2d0722e689de3dbfb2b18392e6889042c53a1))
* **grpc:** add gRPC server + ConnFactory fx module (step 17) ([6772525](https://github.com/golusoris/golusoris/commit/6772525aeae575e86746a29860341b0c3e905ddf))
* **httpx/client:** add outbound client with retry + breaker + OTel (Step 3b) ([116996c](https://github.com/golusoris/golusoris/commit/116996c220844ccfc07845bd9cffe0ceaea79930))
* **httpx:** add cors + csrf + ratelimit + geofence (Step 4b) ([215b7a1](https://github.com/golusoris/golusoris/commit/215b7a10beef8f0ea90b914951e71643fb07ead8))
* **httpx:** add form + htmx + vite + static + hashfs (Step 4a) ([1095385](https://github.com/golusoris/golusoris/commit/1095385b0a99f750ba2e759c0fbfbe89ce7f301c))
* **httpx:** add server + router + middleware (Step 3a) ([5815085](https://github.com/golusoris/golusoris/commit/58150853e7854a97ba15d7a9a07845f7e5a25668))
* **httpx:** add ws + autotls pluggable (autocert + certmagic) (Step 4c) ([2a4db2f](https://github.com/golusoris/golusoris/commit/2a4db2f3a2737d422c20121ce4f6e6a34f117b19))
* initial framework scaffold (Step 1 — Core) ([f2bdd15](https://github.com/golusoris/golusoris/commit/f2bdd154cc3795ba40a5d4ab282aec12ae4f2492))
* **integrations:** add geoip + secrets packages (Step 16 partial) ([0694168](https://github.com/golusoris/golusoris/commit/0694168feef18ef58a95fa32b8f06f75492129bc))
* **jobs, outbox:** add river job queue + transactional outbox (Step 7) ([f5a58e0](https://github.com/golusoris/golusoris/commit/f5a58e01475d684e7a4b11248e5877d33d234ac9))
* **k8s:** add client + golusoris.K8s umbrella (Step 6c) ([b0e1f84](https://github.com/golusoris/golusoris/commit/b0e1f84b734954fa45f00eb6fb9a8447c0daaa4d))
* **k8s:** add metrics/prom + leader election (Step 6b) ([76820c9](https://github.com/golusoris/golusoris/commit/76820c9cff78e5be833c095826251905d990788e))
* **k8s:** add podinfo + health (Step 6a) ([c3e0ec9](https://github.com/golusoris/golusoris/commit/c3e0ec9aedf22365b7c1344f480a956db3e4ba38))
* **mcp:** migrate MCP servers to the official modelcontextprotocol/go-sdk ([#139](https://github.com/golusoris/golusoris/issues/139)) ([cdf7f20](https://github.com/golusoris/golusoris/commit/cdf7f202932f0087a00bdc4b43a22bb56663ec06))
* **misc:** add clikit + clikit/tui + selfupdate (Step 18) ([7c1df22](https://github.com/golusoris/golusoris/commit/7c1df224419222657b5b781ab2d1f3a45deb26bf))
* **notify, realtime:** add notify/smtp/unsub + SSE + pubsub (Step 10) ([73ca21f](https://github.com/golusoris/golusoris/commit/73ca21f6f1d3a1bd286e30a6aa27504f3b39f3f7))
* **notify:** add fcm + apns2 senders (Step 10c — closes notify providers) ([5257a7b](https://github.com/golusoris/golusoris/commit/5257a7bb510912d8b4f8b2a5c3821b04e5d537bb))
* **notify:** add mailgun + sendgrid + telegram + teams + twilio + webpush senders (Step 10b) ([8f04544](https://github.com/golusoris/golusoris/commit/8f045441eac4a6e744d860874996a86ef26a77db))
* **notify:** add notify/resend + notify/postmark senders (Step 10a) ([a9794d2](https://github.com/golusoris/golusoris/commit/a9794d282b3d67bfee5d5b82a2a8c5bd4083ac31))
* **notify:** tracking + bounce + inbound handlers ([438757b](https://github.com/golusoris/golusoris/commit/438757bd80299ab37f0a82b858157bf8fa112149))
* **observability:** sentry + profiling + pprof + statuspage (Step 5b) ([eb7cfb9](https://github.com/golusoris/golusoris/commit/eb7cfb98ab97d10317a39bc047c6cf9f9bfebd0d))
* **ogenkit,apidocs:** error mapper + Scalar UI + MCP-from-OpenAPI (Step 3c) ([ca6ae43](https://github.com/golusoris/golusoris/commit/ca6ae43fd02b587847d391340b6ac700b96787cd))
* **otel:** wire OTel SDK — tracer + meter + logs + OTLP (Step 5a) ([7ada054](https://github.com/golusoris/golusoris/commit/7ada0541b9e282d2fa1510d7dabbefbcdac2912d))
* **payments:** add subs state machine + meter + invoice (Step 15) ([776d9c2](https://github.com/golusoris/golusoris/commit/776d9c2261ab0fe2f4f03f1c8eaabb232ca23c4f))
* **pubsub:** add kafka + nats fx modules (Step 17 partial) ([12d3f41](https://github.com/golusoris/golusoris/commit/12d3f415cd979c1ed9cc8c988fdc1f98fff5cff2))
* **realtime/webrtc:** pion/webrtc v4 scaffold ([70278bf](https://github.com/golusoris/golusoris/commit/70278bf4470fdcdd7d946b4cef141800541cf8d6))
* **saas:** SaaS primitives — page, audit, tenancy, idempotency, flags (Step 12) ([acc4a4f](https://github.com/golusoris/golusoris/commit/acc4a4f8f6339969669e4e63c73e5c286def6f3a))
* **search,ai:** Search + AI interfaces — search, llm, vector (Step 14) ([b5d7cc1](https://github.com/golusoris/golusoris/commit/b5d7cc10f58b1aeab3d15c8f0daf40fa30c91ba5))
* **search,ai:** Typesense + Meilisearch + pgfts + Anthropic + Ollama backends (Step 14) ([4751374](https://github.com/golusoris/golusoris/commit/475137410bb094eede49be460a3a6cbe63f26115))
* **systemd, docker:** sd_notify + watchdog + Docker examples (Step 6.5c) ([ead7461](https://github.com/golusoris/golusoris/commit/ead7461492bbc17030bdf4e45210dbd1ff724393))
* Temporal workflow fx module + generic plugin registry (Step 17/18) ([79f94b3](https://github.com/golusoris/golusoris/commit/79f94b3357e8a1b07f6c52cc588c7abc6e9c45dc))
* **testutil:** add fuzz, load, mutation, and prop helpers (Step 19) ([92ce820](https://github.com/golusoris/golusoris/commit/92ce820bbc521dee8c922851c3d11e24a69cd3c9))
* **testutil:** add fxtest + factory + snapshot helpers (Step 19 partial) ([f340aab](https://github.com/golusoris/golusoris/commit/f340aabd371e697d0ae8ce791c18f2938d4b1cba))
* **webhooks:** inbound verification + outbound delivery (Step 11) ([735c6d8](https://github.com/golusoris/golusoris/commit/735c6d8798aa764c47511a2c191d1a46982cc95a))


### Bug Fixes

* **ci:** grant release-go.yml the permissions it needs from the caller ([6d0e377](https://github.com/golusoris/golusoris/commit/6d0e377771b09bc6e80a8da6f4eee256f45df207))
* **ci:** move scorecard permissions to job level ([8e8ca28](https://github.com/golusoris/golusoris/commit/8e8ca285246fd0537ab49303c53e0133a69d20f4))
* **ci:** rename wrapcheck.ignoreSigs to extra-ignore-sigs for golangci-lint v2 schema ([b0b49da](https://github.com/golusoris/golusoris/commit/b0b49dad210b7865a70b0e9a8e88e42c7afe11dc))
* **ci:** repair apidiff job — correct export form + informational pre-1.0 ([#204](https://github.com/golusoris/golusoris/issues/204)) ([aed575a](https://github.com/golusoris/golusoris/commit/aed575a078e8bb64f04c72442dd5f39cc205b0aa))
* **ci:** replace amannn/action-semantic-pull-request with bash regex ([86f667a](https://github.com/golusoris/golusoris/commit/86f667ae85f0c1e0aed0c08dc1d53c67218afd35))
* **deps:** update module github.com/jackc/pgx/v5 to v5.9.2 [security] ([#68](https://github.com/golusoris/golusoris/issues/68)) ([8b01c8a](https://github.com/golusoris/golusoris/commit/8b01c8aefc41439b3628ff8c48c169f6977bc257))
* **gosec:** annotate intentional security patterns with #nosec ([e31929d](https://github.com/golusoris/golusoris/commit/e31929da24326a43cc71e5bc46ff133e0e7743b4))
* **httpx/csrf:** migrate to filippo.io/csrf/gorilla (GHSA-82ff-hg59-8x73) ([a033394](https://github.com/golusoris/golusoris/commit/a033394ce9569dac74fe6bd54ce3ff92a344b00a))
* **httpx/htmx:** canonical MIME header names ([ef5ad00](https://github.com/golusoris/golusoris/commit/ef5ad0069d74e41bc49b455c601d9ae3bde7079c))
* **lint+sec:** resolve all golangci-lint and gosec CI failures ([d2415d1](https://github.com/golusoris/golusoris/commit/d2415d145590da38461622623930e63eac386b8b))
* **lint:** close response body + fix paralleltest in new internal tests ([0a7edab](https://github.com/golusoris/golusoris/commit/0a7edab64f52b405968c9fd181e4ffefc7161a73))
* **lint:** post-pull cleanup (nolintlint + usestdlibvars) ([c182dfd](https://github.com/golusoris/golusoris/commit/c182dfd5247e9e7b6d0f044ef227173f4633cb0d))
* **lint:** resolve all 55 golangci-lint issues post golangci-lint v9 upgrade ([006340b](https://github.com/golusoris/golusoris/commit/006340b57938338f134264f95bc96741f5a522ec))
* **lint:** satisfy revive/gci/copyloopvar/usestdlibvars ([f08545d](https://github.com/golusoris/golusoris/commit/f08545d1b693b70b4e793b765c2295e54e77a50c))
* **release:** drop framework Docker image + inline release.yml ([701d4e4](https://github.com/golusoris/golusoris/commit/701d4e4509627bb26c50ec7869fd08743ae8eba1))
* **security:** re-close CodeQL findings from the previous fix pass ([73950ed](https://github.com/golusoris/golusoris/commit/73950ed3ed8713c05a1f18953b0417851624ba23))
* **security:** resolve CodeQL + Scorecard pre-tag findings ([825bf95](https://github.com/golusoris/golusoris/commit/825bf9581999b3086b396c8c2d709c6d6930e63c))


### Code Refactoring

* **leader:** promote to top-level with pluggable backends (Step 6.5b) ([087a27c](https://github.com/golusoris/golusoris/commit/087a27cba03fc0f6b2239cb29471cc7eec4320fd))


### Dependencies

* github.com/tsenart/vegeta/v12 v12.13.0, ([92ce820](https://github.com/golusoris/golusoris/commit/92ce820bbc521dee8c922851c3d11e24a69cd3c9))

## [0.1.0] — 2026-04-14

First tagged release. Framework is usable via
`go get github.com/golusoris/golusoris@v0.1.0`.

### Added

- **Core** — `config` (koanf), `log` (slog + tint), `errors` (go-faster +
  `gerr.Code`), `clock` (clockwork), `id` (UUIDv7 + KSUID), `validate`,
  `i18n`, `crypto`.
- **DB** — `db/pgx` pool, `db/migrate` (golang-migrate), `db/sqlc` helpers,
  `testutil/pg` testcontainers harness.
- **HTTPX** — `httpx/server`, `httpx/middleware`, `httpx/router` (chi),
  `httpx/client`, plus `cors`, `csrf` (filippo.io/csrf/gorilla), `ratelimit`,
  `ws`, `form`, `static`, `htmx`, `geofence`, `autotls`, `vite`,
  `rangeserve`. OpenAPI server generation via `ogenkit` + ogen; Scalar API
  docs via `apidocs`.
- **Observability** — `otel` (tracer/meter/logs + OTLP), `observability/sentry`,
  `observability/profiling` (Pyroscope), `observability/pprof`,
  `observability/statuspage`.
- **Runtime** — `k8s/{podinfo,health,metrics,client}` with workload identity;
  `container/runtime`, `leader/{k8s,pg}` pluggable election; `systemd`
  sd_notify + watchdog; Prometheus scrape helpers in `tools/`.
- **Jobs + outbox** — `jobs` (river), `jobs/{cron,ui,workflow}`, `outbox`,
  `outbox/cdc`, `testutil/river`.
- **Cache** — `cache/{memory,redis,singleflight}` (otter + rueidis),
  `testutil/redis`.
- **Auth + authz** — `auth/{oidc,passkeys,jwt,apikey,magiclink,linking,
  impersonate,session,recovery,policy,lockout,captcha,oauth2server,scim}`,
  `authz` (casbin).
- **Notify + realtime** — 11 notify providers (Resend, Postmark, SendGrid,
  Mailgun, AWS SES, Twilio, FCM, APNs, Web Push, Telegram, Teams) behind a
  unified `notify.Sender`; `realtime/{sse,pubsub,webrtc}`.
- **Webhooks** — `webhooks/{in,out}`.
- **SaaS primitives** — `tenancy`, `idempotency`, `flags` (OpenFeature),
  `audit`, `page` (cursor + offset pagination).
- **Files + media** — `storage` (gocloud.dev), `archive`, `media/{av,img,
  cv,3d,game}`, `ocr`, `pdf` + `pdf/parse`, `markdown`, `hash`, `fs/watch`.
- **Search + AI** — `search/{meilisearch,pgfts,typesense}`,
  `ai/{llm,vector,tiny}` (Anthropic + OpenAI + Ollama + LiteRT helpers).
- **Commerce** — `payments/{stripe,subs,meter,invoice}`, `money`.
- **Integrations** — `geoip`, `secrets` (Vault + cloud SM + K8s ESO).
- **Big stacks (opt-in, own `go.mod`)** — `grpc`, `graphql` (gqlgen +
  genqlient), `db/{clickhouse,timescale,geo}`, `pubsub/{kafka,nats}`,
  `ebpf`, specialty modules (`science/{plot,bio,numerical}`, `hw/{gpio,
  robotics,fssnap,udev}`, `media/{game,3d}`, `web3/{evm,solana}`,
  `net/{smtpserver,dnsserver,wol}`, `docs/{docx,xlsx,epub}`,
  `testutil/pact`).
- **Misc** — `clikit` (cobra), `clikit/tui` (bubbletea), `selfupdate`,
  `plugin`.
- **Testing** — `testutil/{snapshot,factory,fuzz,load,mutation,prop,fxtest}`.
- **CLI + MCP** — `cmd/golusoris` (init / add / bump), `cmd/golusoris-mcp`.
- **Deploy** — `deploy/{helm,observability,logging,terraform,flux,argocd,
  crossplane}`.
- **AI layer** — `.claude/{skills,hooks}`, `docs/upstream/`,
  `docs/migrations/`, per-package `AGENTS.md` + `CLAUDE.md`.
- **CI + supply chain** — 7 GitHub workflows (CI, reusable ci-go, CodeQL
  advanced setup, OpenSSF Scorecard, reusable release-go, rebuild-on-base,
  auto-assign). goreleaser + cosign keyless + syft SBOM + SLSA-L3
  provenance on tagged releases.

### Security

- CSRF: migrated from gorilla/csrf to [filippo.io/csrf/gorilla](https://pkg.go.dev/filippo.io/csrf/gorilla)
  (same-origin enforcement, matches Go 1.25 `net/http.CrossOriginProtection`).
  Closes GHSA-82ff-hg59-8x73; no upstream patch available in gorilla/csrf.
- All CI workflow `uses:` pins to commit SHAs; gosec pinned to v2.25.0.
- CodeQL advanced setup with `security-extended` + `security-and-quality`
  query packs.
- pgx `GO-2026-4771`/`GO-2026-4772` affect `pgproto3.Backend` (server-side
  wire protocol); govulncheck confirms 0 reachable in framework code. No
  upstream fix as of release date.

### Known limitations

- `ai/tiny/serve/tflite` Python sidecar client deferred to v0.2.0.
- `integrations/goenvoy` adapter deferred to v0.2.0 (upstream library at
  `github.com/golusoris/goenvoy` itself ships in v0.1.0).

### Migration notes

First release — no prior version to migrate from. Subsequent releases
will accumulate `Migration:` footers from commits with breaking changes;
`golusoris bump <version>` applies codemods automatically.

[0.1.0]: https://github.com/golusoris/golusoris/releases/tag/v0.1.0
