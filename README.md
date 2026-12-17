# MC-Launcher

Minecraft Java 版离线单机启动器，目标设备是 macOS 12.4 / Intel MacBook Pro（2015）。项目不接入任何在线账号体系，版本、Java 运行时和存档都由启动器自己管理。

## 🚨 重要警告：macOS 12 用户必须自行构建应用

> **GitHub 已退役 `macos-14` runner（2026-11-02），当前 CI 使用 `macos-15-intel`，无法在 macOS 12 环境构建或验证。**
>
> **因此，macOS 12 用户不要直接依赖 GitHub Release 的预编译包；必须在本机独立构建应用后再使用。**
>
> 参考：[GitHub Actions: macOS 14 runner image retirement](https://github.blog/changelog/2026-10-01-github-actions-macos-14-runner-image-retirement/)

本机构建（macOS 12）：

```bash
# Intel Mac
make package-amd64
open bin/MC-Launcher.app

# Apple Silicon Mac
make package-arm64
open bin/MC-Launcher.app
```

构建前需要 Go 1.26.10、Node.js 24、Xcode Command Line Tools 和 Wails v3 CLI；详见下方「构建」。构建完成后请用 `vtool -show-build` 确认 minos 为 12.0。

## 界面预览

<p align="center">
  <img src="assets/screenshots/main.png" alt="MC-Launcher 主界面：实例列表、启动状态、Java 运行时、存档备份、完整性校验与日志" width="960">
</p>

主界面集中展示实例列表、启动状态、Java 运行时、存档备份、完整性校验和最近日志；右侧为实例信息与删除入口。

## 技术栈

- **桌面壳**：Wails v3.1.0（系统 WKWebView，不打包 Chromium）
- **后端**：Go 1.26.10（`GOTOOLCHAIN` 固化）+ Wails darwin Taskfile 的 12.0 构建参数，产物 minos 12.0
- **前端**：Vue 3 + TypeScript + Vite，构建目标固定为 `safari15`
- **目标机**：macOS 12.4 / Intel x86_64；开发机为 Apple Silicon，交叉编译验证

选择 Vue 而不是 Svelte，是为了在 macOS 12 的 WKWebView（Safari 15.x）上留出更大的兼容余量；Vite 的 `build.target` 和 `cssTarget` 都显式设为 `safari15`，不依赖 Vite 默认的较新基线。

## 当前进度（M0 + M1/M2 起步）

已实现：

- `internal/meta`：版本清单获取/缓存、版本 JSON、`inheritsFrom` 合并、`rules` 匹配、natives 选择与去重
- `internal/launch`：现代/旧版命令行、占位变量、classpath、logging 参数、native jar 解压
- `internal/identity`：离线角色名校验与 `OfflinePlayer:` 派生 UUID（v3）
- `internal/store`：配置/缓存 JSON 的原子写入
- `cmd/mcl-probe`：M0 命令行原型，打印指定版本最终 argv
- `internal/download`：并发下载、重试、`.part`、SHA-1、资源清单、assets 索引/对象规划、在途字节/速度/ETA；1.16.5（2615/2596）与 26.4（5404）全量实下通过
- `internal/runtime`：内置 Temurin 直链源/OSS index、tar.gz 安装/符号链接、三级回退、系统 Java 探测、并发去重的按需预取
- `internal/instance`：实例 CRUD、目录布局、`instance.json` 校验、安全删除（归档+废纸篓）与彻底删除
- `internal/proc`：独立进程组、stdout/stderr 直写 latest.log、日志轮转/保留、tailer、停止/退出
- `internal/save`：level.dat NBT 读写、世界列表/重命名/删除、自动/手动备份、恢复、zip 导入导出与 zip-slip 防护
- `tools/jrepackage`：从 Mojang JRE 清单生成 tar.gz + index.json，并支持本地 HTTP 源
- `cmd/mcl-download`：打印/执行指定版本的下载计划
- `uiapp/wails`：Wails 服务（1 service / 30 methods）、任务事件、实例 CRUD、设置/身份/运行时源管理、准备/预取/启动/停止/日志/打开目录
- `frontend`：Vue 主界面接线（实例栏、Hero、新建/设置/首次启动弹窗、准备进度、启动/停止、日志、存档/备份、后台预取、打开目录）
- 菜单栏托盘：关闭窗口后隐藏 Dock 图标并常驻菜单栏，点击托盘恢复主界面；Dock 图标右键菜单/托盘菜单可退出应用；托盘图标支持彩色/黑白；应用图标使用新版草方块冒险家 logo
- 自动更新：Wails v3 Updater + GitHub Releases（`blackhilloldmonster/MC-Launcher`），应用菜单/托盘菜单「检查更新…」，每 12 小时检查一次
- 发布：GitHub Actions 在 `macos-15-intel` 构建 arm64/amd64 的 `MC-Launcher.app`，生成 ZIP、DMG 和 `SHA256SUMS` 并发布 `v*` Release；当前首版 `v0.0.1`。macOS 12 用户请按顶部警告在本机构建。

尚未实现：目标机验收（三版本启动、性能、Safari/Gatekeeper）；M4-03 打开 hs_err 按钮与更细崩溃分类。

## 版本与发布

- 当前版本：`0.0.1`（`internal/version/version.go`）
- 版本同步：`bash scripts/set-version.sh 0.0.2`
- 本地打包：`make package-both`
- 发布：推送 `v0.0.1` tag 或手动运行 `Release` workflow
- 已发布：[MC-Launcher v0.0.1](https://github.com/blackhilloldmonster/MC-Launcher/releases/tag/v0.0.1)

## 文档

内部需求、开发计划、设计稿与测试协议仅保存在本地，不随仓库发布。

## 构建

依赖：

- Go 1.26.10（通过 `GOTOOLCHAIN=go1.26.10` 自动获取）
- Wails v3.1.0 CLI（项目内 `.tools/bin/wails3`，未加入系统 PATH）
- Node.js 24 / npm
- Xcode Command Line Tools

```bash
make test                 # Go 单元测试
make probe                # 打印 1.16.5 的 argv
make build-arm64          # Apple Silicon 构建，校验 arm64 + minos 12.0
make build-amd64          # 目标机 Intel 构建，校验 x86_64 + minos 12.0
make package-arm64        # 生成 arm64 .app（ad-hoc 签名）
make package-amd64        # 生成 Intel .app（ad-hoc 签名）
make package-both         # 生成 bin/package-arm64/MC-Launcher.app 与 bin/package-amd64/MC-Launcher.app
```

Intel x86_64 是最低支持，arm64 同样支持；两种构建都会执行 `vtool` 与 `file` 断言。Wails 的 darwin Taskfile 已经设置 `CGO_CFLAGS` / `CGO_LDFLAGS` / `MACOSX_DEPLOYMENT_TARGET` 为 12.0，不要手动覆盖。

前端单独构建：

```bash
cd frontend
npm install
npm run build
```

## 目录

```text
cmd/mcl-probe/          M0 命令行原型
cmd/mcl-download/       下载计划/执行 CLI
internal/meta/          版本清单、版本 JSON、继承、rules、natives
internal/launch/        Java argv 构造
internal/download/      并发下载、资源清单、assets
internal/runtime/       OSS index、tar.gz 安装、三级回退
internal/identity/      离线身份
internal/store/         原子 JSON 读写
tools/jrepackage/       JRE 分发包生成 + 本地 HTTP 源
frontend/               Vue 3 前端
docs/                   需求、设计、计划、目标机协议
build/                  Wails 构建配置与 macOS 打包资源
testdata/versions/      1.12.2 / 1.16.5 / 1.21.11 真实版本 JSON 夹具
```

## 已知边界

- 设置页不再配置 OSS 地址；运行时使用内置 Temurin 直链源、托管本地包或系统 Java。旧 `settings.json` 的 `ossBaseUrl` 会被忽略，下次保存后移除。
- 当前开发机是 arm64、未安装 Rosetta，无法在本机运行 x86_64 启动器或游戏；D-02 目标机测试在全部实现完成后执行，步骤见 `docs/目标机测试协议.md`。
- 1.12.2 的 `-XstartOnFirstThread` 是否需要由启动器补，需在目标机用 Java 8 实测确认。
