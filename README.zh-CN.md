# boomflow-cadence-mcp

**面向 Cadence OrCAD Capture CIS 与 Allegro PCB Editor 的通用 MCP Server**

[English](README.md) | [简体中文](README.zh-CN.md)

`boomflow-cadence-mcp` 是一个**零外部依赖、单二进制文件**的开源 **Model Context Protocol (MCP)** 服务，让任意 AI 客户端（**Claude Desktop、Claude Code、Cursor、Antigravity、Codex、Windsurf、Cline**）通过统一、安全、通用的本地桥接，直接读取和控制正在运行的 **OrCAD Capture（Tcl/DBO）** 与 **Allegro PCB Editor（SKILL）**。

> **为什么需要通用桥接？**  
> 传统做法往往每加一个功能（查 BOM、批量改引脚、画框图、导网表、改丝印）就要改一次桥接代码、重新加载脚本。`boomflow-cadence-mcp` 将通信层与业务层彻底解耦：OrCAD Capture 与 Allegro 各自只加载一个极简通用桥接脚本，提供统一的检查、执行、备份与保存原语；具体工程任务由 AI 按需生成 Tcl/DBO 或 SKILL 脚本即时完成。

---

## 核心特性

- **零外部运行时依赖**：纯 Go 标准库编译为单个 `boomflow-cadence-mcp.exe`——**不需要安装 Node.js、不需要安装 Python、不需要配环境变量**，下载即用，专为硬件工程师 Windows 工作站设计。
- **OrCAD Capture 纯 Tcl 通用桥接**：直接运行在 Capture 内置 Tcl 8.6 中（`capAutoLoad` 自动加载），支持 UTF-8 Base64 传输（彻底解决中文 Windows 下 GBK 乱码问题），内置 `SavePage` + `DboSession_SaveDesign` 强校验保存。
- **Allegro PCB 通用 SKILL 桥接 + 内置 Go 中继**：通过 `ipcBeginProcess` 启动同一个 `boomflow-cadence-mcp.exe relay`，完全取代 Node.js 中继进程；多行 SKILL 脚本与大体积返回值自动走临时文件通道，避免 IPC 截断和换行错帧，并内置 UI 定时器队列与防死锁复位机制。
- **多实例自动发现**：同时打开多个 OrCAD Capture 或 Allegro 窗口时自动分配空闲本地端口（Capture `18330–18349`、Allegro `18350–18369`），并在 `%LOCALAPPDATA%\boomflow-cadence-mcp\instances\` 注册，无需手写端口号。
- **默认安全加固**：
  - 仅监听 `127.0.0.1` 本地回环，绝不暴露到局域网。
  - 每次启动随机生成 256-bit 会话密钥（**无任何硬编码密钥**），采用 Challenge + HMAC-SHA256 双向校验。
  - 支持 `--readonly` 只读审计模式，以及修改前一键时间戳备份 `.DSN` / `.brd`。
- **内置 OTA 版本提醒与一键安全自更新**：后台异步检测新版本（24 小时本地缓存、绕开 GitHub API 限流、离线/内网静默跳过），在 `cadence_list_instances` 与 `doctor` 中提示新版及桥接版本漂移；运行 `boomflow-cadence-mcp.exe update` 即可完成 **SHA-256 强校验**、Windows 运行中 `.exe` 无锁替换与 Capture 桥接热重载。
- **内置 Cadence 避坑知识库（MCP Resources）**：随二进制内置 OrCAD Capture DBO/UI 连线与 Allegro SKILL 实战手册（含 `NULL` 句柄防闪退、公制/英制坐标换算、`PlaceWire`/`PlaceOffPage` 锚点偏移、高亮审阅框、`DboSchematicNet` 连通性校验与 `SavePage` 强保存），让 AI 首次编写复杂脚本就能避开常见坑。

---

## 系统架构

```text
任意 MCP 客户端（Claude / Cursor / Antigravity / Codex / Windsurf）
        │  MCP (JSON-RPC 2.0 over stdio)
        ▼
┌────────────────────────────────────────────────────────────────────┐
│  boomflow-cadence-mcp.exe（单个 Go 静态可执行文件，零依赖）        │
│  • 自动发现本机运行中的 Capture / Allegro 实例                     │
│  • 每次启动随机 256-bit Token + HMAC-SHA256 鉴权                   │
│  • 11 个 MCP 工具 + 3 份内置知识库 + 2 个安全工作流 Prompt         │
│  • 支持 --readonly 只读模式与修改前自动备份                        │
└───────────────┬──────────────────────────────────┬─────────────────┘
                │ 127.0.0.1:18330-18349            │ 127.0.0.1:18350-18369
                ▼                                  ▼
┌──────────────────────────────┐   ┌─────────────────────────────────┐
│ OrCAD Capture CIS            │   │ boomflow-cadence-mcp.exe relay  │
│ bridges/capture_mcp_bridge   │   │  (IPC stdio <-> 本地 TCP 中继)  │
│ .tcl（纯 Tcl，capAutoLoad）  │   └────────────────┬────────────────┘
└──────────────────────────────┘                    │ ipcBeginProcess
                                                    ▼
                                   ┌─────────────────────────────────┐
                                   │ Cadence Allegro PCB Editor      │
                                   │ bridges/allegro_mcp_bridge.il   │
                                   │ （allegro.ilinit 自动加载）     │
                                   └─────────────────────────────────┘
```

---

## 快速开始

### 1. 下载或编译

- **直接下载**：前往 [GitHub Releases](../../releases) 下载 `boomflow-cadence-mcp-windows-amd64.exe`（重命名为 `boomflow-cadence-mcp.exe`）。
- **源码编译**（Go 1.24+，零第三方依赖）：
  ```powershell
  git clone https://github.com/HappyZK/boomflow-cadence-mcp.git
  cd boomflow-cadence-mcp
  go build -trimpath -ldflags "-s -w" -o bin/boomflow-cadence-mcp.exe ./cmd/boomflow-cadence-mcp
  ```

### 2. 一键安装 Cadence 通用桥接

```powershell
.\bin\boomflow-cadence-mcp.exe install
```

程序会自动：
1. 将可执行文件与内置的 Capture / Allegro 通用桥接脚本安装到 `%LOCALAPPDATA%\boomflow-cadence-mcp\`；
2. 自动扫描本机 `SPB_Data` / `OrCAD_Capture` / `pcbenv` 目录；
3. 写入 Capture 自动加载入口 `bfmcp_autoload.tcl` 并在 `allegro.ilinit` 中幂等追加加载块（随时可通过 `uninstall` 干净移除）；
4. 输出可直接粘贴到 MCP 客户端的 JSON 配置。

如果 Capture 或 Allegro 已经打开、不想重启，可直接在命令行窗口手动加载一次：
- **OrCAD Capture**（`View -> Command Window`）：
  ```tcl
  source {C:/Users/<你的用户名>/AppData/Local/boomflow-cadence-mcp/bridges/capture_mcp_bridge.tcl}
  ```
- **Allegro PCB Editor**（Command Window）：
  ```skill
  skill load("C:/Users/<你的用户名>/AppData/Local/boomflow-cadence-mcp/bridges/allegro_mcp_bridge.il")
  ```

运行健康检查或一键升级到最新版本：
```powershell
%LOCALAPPDATA%\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe doctor
%LOCALAPPDATA%\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe update --check
%LOCALAPPDATA%\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe update
```

> **内网/镜像配置**：
> - 设置环境变量 `BOOMFLOW_MCP_NO_UPDATE_CHECK=1` 可完全关闭自动更新检测。
> - 设置环境变量 `BOOMFLOW_MCP_RELEASE_BASE_URL` 可指定自定义 GitHub 镜像或代理前缀。

### 3. 配置 MCP 客户端

将以下配置加入 Claude Desktop / Antigravity / Cursor / Windsurf 的 MCP 配置文件：

```json
{
  "mcpServers": {
    "boomflow-cadence": {
      "command": "C:\\Users\\<你的用户名>\\AppData\\Local\\boomflow-cadence-mcp\\bin\\boomflow-cadence-mcp.exe",
      "args": ["serve"]
    }
  }
}
```

如需**只读模式**（只允许查询和备份，禁止执行写操作脚本与保存），将 `args` 改为 `["serve", "--readonly"]`。

---

## MCP 工具列表

| 工具名称 | 适用软件 | 权限 | 说明 |
| :--- | :--- | :--- | :--- |
| `cadence_list_instances` | Capture / Allegro | 只读 | 自动发现本机所有运行中的桥接实例、延迟与打开的设计路径 |
| `capture_inspect` | OrCAD Capture | 只读 | 查询打开的设计、页列表、页摘要、器件与完整引脚/网络、当前选中对象 |
| `capture_eval_tcl` | OrCAD Capture | 读写 | 在 Capture 主线程执行任意 UTF-8 Tcl/DBO 代码并返回结果与完整错误栈 |
| `capture_run_script` | OrCAD Capture | 读写 | 以 `source -encoding utf-8` 执行本地 `.tcl` 文件 |
| `capture_backup_design` | OrCAD Capture | 只读 | 修改前对磁盘上的 `.DSN` 创建带时间戳的备份 |
| `capture_save_design` | OrCAD Capture | 读写 | 先对修改页执行 `SavePage` 再执行 `DboSession_SaveDesign` 并校验未保存页数为 0 |
| `allegro_inspect` | Allegro PCB | 只读 | 查询板级信息、叠层、器件、网络、当前选中对象、DRC 列表 |
| `allegro_eval_skill` | Allegro PCB | 读写 | 执行单行或多行 SKILL 代码（自动处理大脚本与多行返回值） |
| `allegro_load_script` | Allegro PCB | 读写 | 加载执行本地 `.il` SKILL 脚本文件 |
| `allegro_backup_board` | Allegro PCB | 只读 | 修改前对磁盘上的 `.brd` 创建带时间戳的备份 |
| `allegro_save_board` | Allegro PCB | 读写 | 调用 `axlSaveDesign` 保存当前 PCB 设计 |

---

## 典型使用场景

- **按 PDF 数据手册批量更新 BTB / SoC 原理图封装与引脚名**（自动拆分 Design Cache 封装、按字宽拓宽边框、批量重命名数百引脚并逐脚校验）。
- **原理图电源域与复用冲突审查**（例如自动核对 `PMUIO0` / `VCCIO` 引脚电平域一致性）。
- **将 PDF 方框图/架构图矢量重绘为 OrCAD Capture 原生可编辑图形**。
- **Allegro PCB 叠层/器件/DRC 巡检与批量丝印/坐标自动化脚本**。

---

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
