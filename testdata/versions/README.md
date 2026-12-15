# 版本 JSON 夹具

这些文件是 2026-12-14 从 Mojang 官方 `version_manifest_v2.json` 中按条目 `url` 直接下载的快照，用于离线单元测试：

- `1.12.2.json`：旧版 `minecraftArguments` 模板
- `1.16.5.json`：现代 `arguments` 数组、Java 8
- `1.21.11.json`：现代 `arguments` 数组、Java 21、按架构区分的 natives

重新生成时不要手工拼接版本 JSON 地址，必须从清单条目的 `url` 字段获取。
