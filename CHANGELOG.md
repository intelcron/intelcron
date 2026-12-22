# Changelog

## [0.1.9](https://github.com/intelcron/intelcron/compare/v0.1.8...v0.1.9) (2026-12-22)


### Bug Fixes

* asset matching improvements ([#44](https://github.com/intelcron/intelcron/issues/44)) ([eb8fbcc](https://github.com/intelcron/intelcron/commit/eb8fbcc2f57db6d21868ef325f3aba142063b088))
* bump censys sdk and use service accounts ([#41](https://github.com/intelcron/intelcron/issues/41)) ([9630586](https://github.com/intelcron/intelcron/commit/963058618d94b33f145ff371b62c937416872db7))
* limit censys fields ([#48](https://github.com/intelcron/intelcron/issues/48)) ([29e5a90](https://github.com/intelcron/intelcron/commit/29e5a906bb062609f08dfcf0ca4e45f3efafb287))

## [0.1.8](https://github.com/intelcron/intelcron/compare/v0.1.7...v0.1.8) (2026-12-21)


### Features

* implement asset management; alert on asset hit ([#39](https://github.com/intelcron/intelcron/issues/39)) ([d817c0b](https://github.com/intelcron/intelcron/commit/d817c0b804ffdcaf89fc066506b9f4d806f70730))

## [0.1.7](https://github.com/intelcron/intelcron/compare/v0.1.6...v0.1.7) (2026-12-18)


### Features

* INTELCRON_OIDC_TRUST_EMAIL to trust a corporate identity provider's emails ([#37](https://github.com/intelcron/intelcron/issues/37)) ([e915e35](https://github.com/intelcron/intelcron/commit/e915e351682bab9a0570a59cc0a2ed300f659965))

## [0.1.6](https://github.com/intelcron/intelcron/compare/v0.1.5...v0.1.6) (2026-12-17)


### Features

* Shared url state ([#35](https://github.com/intelcron/intelcron/issues/35)) ([e02bf8e](https://github.com/intelcron/intelcron/commit/e02bf8e6db2d6f1b622b00ef1fc2661704fca690))

## [0.1.5](https://github.com/intelcron/intelcron/compare/v0.1.4...v0.1.5) (2026-12-16)


### Bug Fixes

* ClickHouse cluster inserts with insert_quorum 'auto', without reading system.clusters ([#34](https://github.com/intelcron/intelcron/issues/34)) ([7faa10e](https://github.com/intelcron/intelcron/commit/7faa10e6ac088bf37c9504a6c63686d18c52b624))
* parallel testing ([#30](https://github.com/intelcron/intelcron/issues/30)) ([611d9c8](https://github.com/intelcron/intelcron/commit/611d9c8249bdb557f58fbd35748f135b0e9adedb))

## [0.1.4](https://github.com/intelcron/intelcron/compare/v0.1.3...v0.1.4) (2026-12-15)


### Bug Fixes

* pg 15 compatible ([#28](https://github.com/intelcron/intelcron/issues/28)) ([3f79227](https://github.com/intelcron/intelcron/commit/3f79227adc23c43422527843d1f52a2db3da0d4a))

## [0.1.3](https://github.com/intelcron/intelcron/compare/v0.1.2...v0.1.3) (2026-12-11)


### Bug Fixes

* **deps:** bump @angular/cdk ([#2](https://github.com/intelcron/intelcron/issues/2)) ([7365a6a](https://github.com/intelcron/intelcron/commit/7365a6abc94cfecfeda117e1c0f7d0cf38da829b))
* **deps:** bump github.com/pressly/goose/v3 ([#3](https://github.com/intelcron/intelcron/issues/3)) ([8eb1da7](https://github.com/intelcron/intelcron/commit/8eb1da7bf82f50b1f8e4a4fb741523b431fb749f))
* **deps:** bump the npm group across 1 directory with 6 updates ([#7](https://github.com/intelcron/intelcron/issues/7)) ([5b34572](https://github.com/intelcron/intelcron/commit/5b345721f9d31cd9a095d2fd049864a39e03d362))
* **deps:** bump the spartan group across 1 directory with 2 updates ([#6](https://github.com/intelcron/intelcron/issues/6)) ([7ab1594](https://github.com/intelcron/intelcron/commit/7ab159496613c192db27fe92bbdada50ebc134e2))
* open observable in all platforms ([#19](https://github.com/intelcron/intelcron/issues/19)) ([3b24e21](https://github.com/intelcron/intelcron/commit/3b24e2167111e2b5b19a3752ad90b251f6ec1d49))

## [0.1.2](https://github.com/intelcron/intelcron/compare/v0.1.1...v0.1.2) (2026-12-09)


### Features

* VirusTotal connector and quota ([#18](https://github.com/intelcron/intelcron/issues/18)) ([557a4e9](https://github.com/intelcron/intelcron/commit/557a4e949776354ccc48dd57475376ae8f030b96))


### Bug Fixes

* intel review: URL and mark normalization, False positives without Queries, extraction log lines ([#16](https://github.com/intelcron/intelcron/issues/16)) ([834d156](https://github.com/intelcron/intelcron/commit/834d156345595218c183a1d0c01eca58cda6fde4))

## [0.1.1](https://github.com/intelcron/intelcron/compare/v0.1.0...v0.1.1) (2026-12-09)


### Features

* remove mock data, timezones and dynamic quota check ([#15](https://github.com/intelcron/intelcron/issues/15)) ([9f4a194](https://github.com/intelcron/intelcron/commit/9f4a194b63421931012d2aaf6196262d7825b4a5))
* spread scheduled runs over their interval with H (inspired by J… ([#13](https://github.com/intelcron/intelcron/issues/13)) ([b5b4d15](https://github.com/intelcron/intelcron/commit/b5b4d156b17c347e2f19fc61ac6d563b0afcf967))
* **ui:** All date range and drag-to-select on trend charts ([#14](https://github.com/intelcron/intelcron/issues/14)) ([0ed6d56](https://github.com/intelcron/intelcron/commit/0ed6d5640deaeebccbad63f0cfc2ffb3dce5019f))


### Bug Fixes

* compose reads the INTELCRON_* database settings ([#11](https://github.com/intelcron/intelcron/issues/11)) ([8657236](https://github.com/intelcron/intelcron/commit/8657236793f6353625c5e8d8e5c20ef892ba6e13))

## 0.1.0 (2026-12-08)


### Features

* first release ([a36cc38](https://github.com/intelcron/intelcron/commit/a36cc3882bb0ab06a39a40d1d2fdeaa04c365927))
