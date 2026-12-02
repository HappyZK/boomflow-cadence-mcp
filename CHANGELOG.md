# Changelog

All notable changes to `boomflow-cadence-mcp` are documented in this file.

## [v0.2.0] - 2026-12-02

### OTA Update Detection & Secure Self-Update (`boomflow-cadence-mcp update`)

- **Zero-rate-limit automatic update checks (24h cached, offline-friendly)**:
  - Discovers the latest GitHub Release via `HEAD /releases/latest` redirect (completely avoiding unauthenticated GitHub REST API 60 req/hr rate limits).
  - Caches check results in `%LOCALAPPDATA%\boomflow-cadence-mcp\update_check.json` for 24 hours, runs asynchronously with a 3-second timeout, silently skips in offline/air-gapped environments, and supports opt-out via `BOOMFLOW_MCP_NO_UPDATE_CHECK=1` as well as custom mirror/proxy URLs via `BOOMFLOW_MCP_RELEASE_BASE_URL`.
- **Automatic update & bridge-drift notifications across MCP & CLI**:
  - `cadence_list_instances` now includes `serverVersion`, surfaces `updateAvailable` (from local cache without blocking) when a newer release exists, and emits **offline bridge version drift warnings** whenever a live OrCAD Capture instance is running an older `capture_mcp_bridge.tcl` than the MCP server binary.
  - `boomflow-cadence-mcp doctor` and `version` report available updates and bridge version mismatches.
- **One-command SHA-256 verified self-update (`boomflow-cadence-mcp update`)**:
  - Downloads `SHA256SUMS.txt` and `boomflow-cadence-mcp-windows-amd64.exe`, strictly verifies SHA-256 integrity before touching any local file, and rejects corrupted/tampered downloads.
  - **Windows locked-binary safe swap**: Atomically renames running/locked `.exe` files aside to `*.old` before moving the new binary into place (with automatic `.old` cleanup on next launch) — also applied to `boomflow-cadence-mcp install`.
  - **Automatic bridge refresh & live Capture hot-reload**: Invokes the newly installed binary's `install` command to extract updated Capture/Allegro bridge scripts, then automatically hot-reloads any running OrCAD Capture bridge instances (`v0.1.1+`) without restarting Capture.
  - Supports `--check`, `--force`, `--version <tag>`, `--no-reload`, and `--json`.
- **Release checksums**: GitHub Actions release pipeline now generates and publishes `SHA256SUMS.txt` alongside every release binary and zip archive.

### 中文更新说明

- **轻量级自动更新检测（24 小时缓存、离线友好、不触发 GitHub API 限流）**：
  - 通过 `HEAD /releases/latest` 跳转头获取最新版本号，彻底绕开 GitHub 未认证 API 60 次/小时限流。
  - 结果缓存至 `%LOCALAPPDATA%\boomflow-cadence-mcp\update_check.json`（24 小时有效），后台异步检查（3 秒超时），断网或企业内网环境静默跳过；支持通过 `BOOMFLOW_MCP_NO_UPDATE_CHECK=1` 关闭检查，或通过 `BOOMFLOW_MCP_RELEASE_BASE_URL` 配置国内镜像/代理地址。
- **MCP 与 CLI 多处主动提醒（含离线桥接版本漂移检测）**：
  - `cadence_list_instances` 新增返回 `serverVersion`、无阻塞的 `updateAvailable` 新版本提醒，以及**离线桥接版本漂移告警**（当运行中的 Capture 桥接版本低于 MCP 主程序时立即提醒升级热重载）。
  - `boomflow-cadence-mcp doctor` 与 `version` 同步展示更新状态与桥接版本差异。
- **一键安全自更新命令 `boomflow-cadence-mcp update`**：
  - 每次 GitHub Release 自动生成并附带 `SHA256SUMS.txt`；`update` 下载新版二进制后**强制校验 SHA-256**，校验不通过立即中止。
  - **Windows 运行中文件锁无痛替换**：采用 `.old` 重命名原子替换策略（并同步增强 `install`），即使 MCP 客户端正占用旧版 `.exe` 也可安全替换，并在下次启动时自动清理 `.old`。
  - **自动刷新桥接并热重载运行中的 Capture**：替换完成后自动调用新版执行 `install` 释放最新 Tcl/SKILL 桥接脚本，并对已运行的 OrCAD Capture 实例自动热重载，**无需重启 Capture**（仅需重启/重载 MCP 客户端激活新版服务）。
  - 支持 `--check`（仅检查）、`--force`（强制重装）、`--version vX.Y.Z`（指定版本）、`--no-reload` 与 `--json`。

### Upgrade Notes / 升级提示

- **First-time upgrade from v0.1.0 / v0.1.1 to v0.2.0**: Download `boomflow-cadence-mcp-windows-amd64.exe` from this release and run `boomflow-cadence-mcp.exe install` once (earlier releases did not yet include `SHA256SUMS.txt` or the `update` subcommand).
- **All future releases (v0.2.0+)**: Simply run `boomflow-cadence-mcp.exe update` to check, verify SHA-256, update the binary, refresh bridges, and hot-reload Capture in one command.

- **从 v0.1.0 / v0.1.1 升级到 v0.2.0**：请先手动下载本版本 `boomflow-cadence-mcp-windows-amd64.exe` 并运行一次 `boomflow-cadence-mcp.exe install`（旧版本尚无 `update` 命令与 `SHA256SUMS.txt`）。
- **从 v0.2.0 起的所有后续版本**：直接运行 `boomflow-cadence-mcp.exe update` 即可一键完成 SHA-256 校验、二进制替换、桥接更新与 Capture 热重载。

## [v0.1.1] - 2026-12-02

### OrCAD Capture Bridge Fixes (`capture_mcp_bridge.tcl`)

- **Fixed `capture_eval_tcl` / `capture_run_script` handling of top-level `return`**: Treat Tcl `TCL_RETURN` (`rc == 2`) as success alongside `TCL_OK` (`rc == 0`), and reset `::errorInfo` before each invocation so `return $val` no longer triggers a false `script error` or leaks stale error traces.
- **Fixed `capture_inspect` pin-to-net reporting (`include_pins=true`)**: Added an authoritative `DboSchematic::NewNetsIter` -> `NewPortInstsIter` lookup fallback (by port ID and `RefDes|PinNumber`) so multi-part IC pins (where `DboPortInst::GetNet -> GetName` often returns `""` on SPB 17.2+) accurately report their connected schematic net names.
- **Added `isMetric` flag to `page_summary` / `parts` inspect responses**: Exposes `[$page GetIsMetric]` (`0` = imperial inches, `1` = metric mm) directly alongside page dimensions so agents convert DBO coordinates accurately before UI placement.
- **Fixed in-place bridge hot-reload on re-`source`**: Preserves existing `started` / `serverSock` / `port` / `sessionToken` state when re-sourcing `capture_mcp_bridge.tcl` inside an already-open Capture session instead of resetting state and binding an extra port.

### OrCAD Capture Crash Prevention & Engineering Knowledge Base (`docs/capture-dbo-guide.md`, MCP Instructions)

- **NULL-handle C++ crash prevention**: Documented why passing `"NULL"` into SWIG DBO constructors (notably `[$design GetOffPageSymbol ...]` returning `"NULL"` for Design Cache symbols and crashing Capture inside `NewOffPageConnector`) causes an uncatchable native access violation, along with mandatory non-NULL guard patterns and the verified `DboNetSymbolToDboOffPageSymbol [DboSymbolToDboNetSymbol [$op GetSymbol $st]]` cast chain.
- **Native UI wiring & off-page placement guide**: Documented why raw DBO `NewWireScalar` / `NewOffPageConnector` leave `GetNet == NULL` and misaligned text, and added complete, verified patterns using `OPage`, `PlaceWire`, `PlaceOffPage`, `PlaceRectangle`, `SelectObject`, `SelectObjectById`, `UnSelectAll`, and `Delete`.
- **Metric vs. Imperial UI coordinate conversion**: Documented exact conversion formulas (`imperial: dbo / 100.0` in; `metric: dbo * 0.254` mm) and `PlaceOffPage` top-left origin vs. electrical hotspot offsets (`OFFPAGELEFT-L`: `(x, y - 10)`; `OFFPAGELEFT-R`: `(x - 10, y - 10)`).
- **Review styling & highlight boxes**: Added ID-snapshot diffing (`GetId $st`), `SetColor $::DboValue_COLOR8`, `$pg NewCommentGraphicsIter $st`, exact SWIG cast `DboGraphicInstanceToDboGraphicBoxInst`, dashed hollow box styling, and static getter `DboGraphicBoxInst_sGetLineStyle`.
- **Reliable connectivity verification & Tcl hygiene**: Added `DboSchematic::NewNetsIter` verification patterns, `GetWireCount` undo-deleted caveats, `proc`-wrapping isolation for `uplevel #0`, and Tcl array quoting rules.
- **Upgraded MCP server instructions, tool descriptions, and workflow prompt**: Surfaced critical Capture NULL-guard and UI-placement coordinate rules immediately during MCP `initialize` and tool discovery.

### 中文更新说明

- **修复 `capture_eval_tcl` / `capture_run_script` 顶层 `return` 误报错问题**：兼容 Tcl `TCL_RETURN`（`rc == 2`）返回码，并在每次执行前清空 `::errorInfo`，避免顶层 `return $val` 被误判为脚本错误或残留历史堆栈。
- **修复 `capture_inspect`（`include_pins=true`）多单元器件引脚网络为空的问题**：当 `DboPortInst::GetNet -> GetName` 返回空串时，自动回退使用 `DboSchematic::NewNetsIter` -> `NewPortInstsIter` 构建权威引脚网络映射；同时在 `page_summary` / `parts` 响应中补充 `isMetric`（英制/公制页标志）。
- **修复重新 `source` 桥接脚本时的热重载状态保留**：保留既有 `started` / `serverSock` / `port` / `sessionToken`，避免在已打开的 Capture 窗口中升级热加载时重复占用新端口。
- **补全 OrCAD Capture 防闪退与实战工程知识库（内置 `cadence://docs/capture-dbo-guide` 与 MCP 指令）**：
  - **C++ 空指针闪退防护**：明确指出 `GetOffPageSymbol` / `GetSymbol` 对 Design Cache 符号返回 `"NULL"` 时直接传入 `NewOffPageConnector` 会触发 C++ 崩溃且无法被 Tcl `catch` 捕获，给出强校验与 Design Cache 符号转换链。
  - **原生 UI 连线与 Off-Page 放置规范**：对比底层 DBO 构造函数的断网/错位问题，给出 `OPage` / `PlaceWire` / `PlaceOffPage` / `PlaceRectangle` 的完整模板，包含**公制（`dbo * 0.254` mm）与英制（`dbo / 100.0` in）坐标换算**及 `OFFPAGELEFT-L` / `OFFPAGELEFT-R` 锚点偏移公式。
  - **高亮标红与虚线审阅框**：补充 `GetId` 增量识别、`COLOR8` 标红、`NewCommentGraphicsIter`、`DboGraphicInstanceToDboGraphicBoxInst` 精确转换、虚线空心框设置及静态读取函数。
  - **可靠电气连通性校验与 Tcl 执行规范**：补充 `DboSchematic::NewNetsIter` 校验、`GetWireCount` 撤销残留说明、`proc` 隔离与数组键引号避坑指南。

### Upgrade Notes / 升级提示

After downloading the new binary, run `boomflow-cadence-mcp.exe install` (or re-source `%LOCALAPPDATA%\boomflow-cadence-mcp\bridges\capture_mcp_bridge.tcl` in an already-open OrCAD Capture Command Window) to update the Capture bridge script to `v0.1.1`.

下载新版二进制后，请运行一次 `boomflow-cadence-mcp.exe install`（若 OrCAD Capture 已打开，可在 Command Window 中重新 `source` 一次 `capture_mcp_bridge.tcl`）以将 Capture 桥接脚本同步升级到 `v0.1.1`。

## [v0.1.0] - 2026-12-01

- Initial release of `boomflow-cadence-mcp`: zero-dependency single Go binary MCP server for Cadence OrCAD Capture CIS (pure Tcl bridge) and Allegro PCB Editor (SKILL bridge + built-in Go IPC/TCP relay), with automatic multi-instance discovery, loopback-only Challenge + HMAC-SHA256 authentication, 11 MCP tools, 3 embedded engineering guides, and 2 safe workflow prompts.
