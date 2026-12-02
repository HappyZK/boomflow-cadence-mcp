# boomflow-cadence-mcp

**Universal Model Context Protocol (MCP) Server for Cadence OrCAD Capture CIS & Allegro PCB Editor**

[English](README.md) | [简体中文](README.zh-CN.md)

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg)](go.mod)
[![MCP](https://img.shields.io/badge/MCP-2024--11--05%20%7C%202025--03--26-purple.svg)](docs/protocol.md)
[![Platform](https://img.shields.io/badge/Platform-Windows%20(Cadence%20SPB)-lightgrey.svg)](#supported-cadence-versions)

`boomflow-cadence-mcp` is a **zero-dependency, single-binary MCP server** that lets AI coding and hardware agents (**Claude Desktop, Claude Code, Cursor, Antigravity, Codex, Windsurf, Cline**) inspect and automate live **Cadence OrCAD Capture** schematics (via Tcl/DBO) and **Cadence Allegro PCB Editor** layouts (via SKILL) over a secure, generic local bridge.

> **Why generic bridges?**  
> Instead of hardcoding a new bridge command every time you need a new schematic or PCB automation feature, `boomflow-cadence-mcp` installs one tiny universal script in OrCAD Capture (`capture_mcp_bridge.tcl`) and one in Allegro (`allegro_mcp_bridge.il`). Your AI assistant gets structured read-only inspection, safe pre-edit backups, arbitrary UTF-8 Tcl/DBO and SKILL execution, verified saves, and built-in Cadence API guides out of the box.

---

## Key Features

- **Zero Runtime Dependencies**: Compiled as a single static Go binary (`boomflow-cadence-mcp.exe`) using the Go standard library only — **no Node.js, no Python, no npm, no MSVC required** on hardware engineers' Windows workstations.
- **OrCAD Capture Universal Bridge (Pure Tcl)**: Works directly inside Capture's built-in Tcl 8.6 interpreter (`capAutoLoad`) with zero external processes, UTF-8 Base64 framing (no Chinese/GBK mojibake), and explicit `SavePage` + `DboSession_SaveDesign` verification.
- **Allegro PCB Universal Bridge (SKILL + Built-in Go Relay)**: Spawns `boomflow-cadence-mcp.exe relay` via `ipcBeginProcess`, replacing Node.js relays completely. Automatically stages multi-line SKILL scripts and large return payloads through temporary files to avoid IPC line-length truncation, with UI-timer dispatch and deadlock recovery.
- **Automatic Multi-Instance Discovery**: Open multiple Capture or Allegro windows simultaneously — each bridge binds the next free loopback port (`18330–18349` for Capture, `18350–18369` for Allegro) and registers itself under `%LOCALAPPDATA%\boomflow-cadence-mcp\instances\`.
- **Secure by Default**:
  - Binds **strictly to `127.0.0.1`** loopback only.
  - Generates a **random 256-bit per-session secret token** (no hardcoded credentials!) with Challenge + HMAC-SHA256 authentication.
  - Supports `--readonly` mode for safe auditing/review sessions.
  - Built-in `.DSN` and `.brd` timestamped backup tools.
- **Built-in OTA Update Check & One-Command Self-Update**: Automatically notifies about newer releases (24h cached, offline-safe, zero GitHub API rate limit) and bridge version drift in `cadence_list_instances` / `doctor`. Upgrade anytime via `boomflow-cadence-mcp.exe update` with strict `SHA256SUMS.txt` verification, Windows locked-`.exe` atomic swap, and automatic live Capture bridge hot-reload.
- **Built-in Cadence Engineering Knowledge (MCP Resources)**: Ships embedded OrCAD Capture DBO and Allegro SKILL cheat sheets (`cadence://docs/capture-dbo-guide`, `cadence://docs/allegro-skill-guide`) so AI models avoid common SWIG/DBO and SKILL pitfalls on the first try.

---

## Architecture

```text
Any MCP Client (Claude Desktop / Claude Code / Cursor / Antigravity / Codex / Windsurf)
        │  MCP (JSON-RPC 2.0 over stdio)
        ▼
┌────────────────────────────────────────────────────────────────────┐
│  boomflow-cadence-mcp.exe (Single Go Binary — Zero Dependencies)   │
│  • Auto-discovers running Capture & Allegro instances              │
│  • Per-session random 256-bit token + HMAC-SHA256 auth             │
│  • 11 MCP Tools + 3 Embedded Docs Resources + 2 Workflow Prompts   │
│  • Optional --readonly mode & pre-edit .DSN/.brd backups           │
└───────────────┬──────────────────────────────────┬─────────────────┘
                │ 127.0.0.1:18330-18349            │ 127.0.0.1:18350-18369
                │ (Challenge + HMAC / Token)       │ (Challenge + HMAC-SHA256)
                ▼                                  ▼
┌──────────────────────────────┐   ┌─────────────────────────────────┐
│ OrCAD Capture CIS            │   │ boomflow-cadence-mcp.exe relay  │
│ bridges/capture_mcp_bridge   │   │  (IPC stdio <-> loopback TCP)   │
│ .tcl (Pure Tcl, capAutoLoad) │   └────────────────┬────────────────┘
│ • ping / inspect / save      │                    │ ipcBeginProcess
│ • eval_tcl / run_file (UTF-8)│                    ▼
└──────────────────────────────┘   ┌─────────────────────────────────┐
                                   │ Cadence Allegro PCB Editor      │
                                   │ bridges/allegro_mcp_bridge.il   │
                                   │ (allegro.ilinit, bfmcp_* cmd)   │
                                   │ • EVAL / LOAD_EVAL / LOAD_FILE  │
                                   └─────────────────────────────────┘
```

---

## Supported Cadence Versions

- **Cadence OrCAD Capture / Capture CIS**: SPB 17.2, 17.4, 22.1, 23.1, 24.1 (Windows)
- **Cadence Allegro PCB Editor / OrCAD PCB Designer**: SPB 16.6, 17.2, 17.4, 22.1, 23.1, 24.1 (Windows)

---

## Quick Start

### 1. Download or Build

**Option A — Download prebuilt binary** from [GitHub Releases](../../releases):  
Download `boomflow-cadence-mcp-windows-amd64.exe` (rename to `boomflow-cadence-mcp.exe`).

**Option B — Build from source** (Go 1.24+, zero external dependencies):
```powershell
git clone https://github.com/HappyZK/boomflow-cadence-mcp.git
cd boomflow-cadence-mcp
go build -trimpath -ldflags "-s -w" -o bin/boomflow-cadence-mcp.exe ./cmd/boomflow-cadence-mcp
```

### 2. One-Command Cadence Bridge Installation

Run:
```powershell
.\bin\boomflow-cadence-mcp.exe install
```
This automatically:
1. Copies `boomflow-cadence-mcp.exe` and the embedded universal bridge scripts into `%LOCALAPPDATA%\boomflow-cadence-mcp\`.
2. Detects your Cadence `SPB_Data` / `OrCAD_Capture` and `pcbenv` directories.
3. Installs the Capture autoload hook (`bfmcp_autoload.tcl`) and patches `allegro.ilinit` cleanly (reversible anytime via `boomflow-cadence-mcp.exe uninstall`).
4. Prints the ready-to-paste MCP client JSON configuration.

> **Using an already-open OrCAD Capture or Allegro window without restarting?**  
> - In **OrCAD Capture** (`View -> Command Window`):
>   ```tcl
>   source {C:/Users/<YourUser>/AppData/Local/boomflow-cadence-mcp/bridges/capture_mcp_bridge.tcl}
>   ```
> - In **Allegro PCB Editor** (Command Window):
>   ```skill
>   skill load("C:/Users/<YourUser>/AppData/Local/boomflow-cadence-mcp/bridges/allegro_mcp_bridge.il")
>   ```

Verify live connectivity or upgrade to the latest release at any time:
```powershell
%LOCALAPPDATA%\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe doctor
%LOCALAPPDATA%\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe list
%LOCALAPPDATA%\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe update --check
%LOCALAPPDATA%\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe update
```

> **Air-gapped / custom mirror options**:
> - Set `BOOMFLOW_MCP_NO_UPDATE_CHECK=1` to disable automatic background update checks completely.
> - Set `BOOMFLOW_MCP_RELEASE_BASE_URL=https://<your-mirror>/HappyZK/boomflow-cadence-mcp` to use a custom GitHub mirror or proxy.

### 3. Configure Your AI / MCP Client

Add `boomflow-cadence` to your MCP client configuration (replace `<YourUser>` with your Windows username):

#### Claude Desktop / Antigravity / Cursor / Windsurf (`mcpServers`)
```json
{
  "mcpServers": {
    "boomflow-cadence": {
      "command": "C:\\Users\\<YourUser>\\AppData\\Local\\boomflow-cadence-mcp\\bin\\boomflow-cadence-mcp.exe",
      "args": ["serve"]
    }
  }
}
```

#### Read-Only Audit Mode (Safe Review Only)
```json
{
  "mcpServers": {
    "boomflow-cadence": {
      "command": "C:\\Users\\<YourUser>\\AppData\\Local\\boomflow-cadence-mcp\\bin\\boomflow-cadence-mcp.exe",
      "args": ["serve", "--readonly"]
    }
  }
}
```

#### Claude Code CLI
```powershell
claude mcp add boomflow-cadence -- "$env:LOCALAPPDATA\boomflow-cadence-mcp\bin\boomflow-cadence-mcp.exe" serve
```

---

## MCP Tools Reference

| Tool | Target | Mode | Description |
| :--- | :--- | :--- | :--- |
| `cadence_list_instances` | Both | Read-only | Discover all running Capture & Allegro bridge instances with live ping latency and open design paths |
| `capture_inspect` | OrCAD Capture | Read-only | Inspect open designs, schematic pages, page summary, placed parts (with optional full pin tables), or UI selection |
| `capture_eval_tcl` | OrCAD Capture | Read/Write | Execute arbitrary UTF-8 Tcl/DBO code in Capture's main thread and return result + `::BoomFlowMCP::emit` log + full `::errorInfo` |
| `capture_run_script` | OrCAD Capture | Read/Write | Execute a local `.tcl` file via `source -encoding utf-8` |
| `capture_backup_design` | OrCAD Capture | Read-only | Create a timestamped backup copy of the open `.DSN` file on disk before modifying |
| `capture_save_design` | OrCAD Capture | Read/Write | Explicitly run `SavePage` + `DboSession_SaveDesign` and verify `remainingModifiedPages == 0` |
| `allegro_inspect` | Allegro PCB | Read-only | Inspect board metadata, etch layers, components, nets, selection, or DRC markers |
| `allegro_eval_skill` | Allegro PCB | Read/Write | Execute single-line or multi-line SKILL scripts (auto-staged for large code & large return payloads) |
| `allegro_load_script` | Allegro PCB | Read/Write | Load and execute a local `.il` SKILL file |
| `allegro_backup_board` | Allegro PCB | Read-only | Create a timestamped backup copy of the open `.brd` file on disk |
| `allegro_save_board` | Allegro PCB | Read/Write | Save the active Allegro `.brd` design via `axlSaveDesign` |

## Embedded MCP Resources & Prompts

| Resource / Prompt | Description |
| :--- | :--- |
| `cadence://docs/capture-dbo-guide` | OrCAD Capture Tcl/DBO & UI placement cheat sheet (NULL-handle crash prevention, `PlaceWire`/`PlaceOffPage` metric & imperial coordinates, highlight boxes, `DboSchematicNet` verification, Design Cache cloning, `ReplaceInst`, `SavePage`, UTF-8) |
| `cadence://docs/allegro-skill-guide` | Allegro PCB SKILL `axl*` cheat sheet and safe mutation guidelines |
| `cadence://docs/protocol` | Open wire protocol & security specification |
| `capture_safe_edit_workflow` | Prompt template guiding AI through inspect -> backup -> edit -> verify -> save in OrCAD Capture |
| `allegro_safe_edit_workflow` | Prompt template guiding AI through inspect -> backup -> edit -> verify -> save in Allegro PCB |

---

## Real-World AI Workflow Examples

Once connected, you can ask your AI assistant directly:

- **Batch update schematic symbols from a PDF datasheet**:  
  *"Inspect page `90.BTB` in my open OrCAD DSN, back up the DSN, split the two shared 100-pin BTB connectors into separate Design Cache packages, fill all 200 pin names from this datasheet PDF (`PinDef/Ball/Voltage/Pull`), widen the symbol boxes so text doesn't overlap, verify 0 mismatches, and save."*
- **Schematic power-domain & pin-mux audit**:  
  *"Inspect all `GPIO0_*` pins across the open schematic and flag any 1.8V vs 3.3V IO power domain mismatches."*
- **Vector PDF block diagram redraw**:  
  *"Create a new schematic page and draw this datasheet block diagram as native editable OrCAD Capture graphics and labels."*
- **Allegro PCB inspection & automation**:  
  *"Summarize all DRC errors and unplaced components in my open Allegro board, and list every connector's coordinates and rotation."*

---

## Security Model

Because executing Tcl/DBO or SKILL allows full automation inside your CAD session, `boomflow-cadence-mcp` enforces defense-in-depth by default:

1. **Loopback-Only Binding**: Bridges bind exclusively to `127.0.0.1` and the MCP client refuses any non-loopback host.
2. **Per-Session Random Secrets**: Every bridge startup generates a fresh 256-bit random token stored in `%LOCALAPPDATA%\boomflow-cadence-mcp\instances\` (user-private directory) — never hardcoded in source code.
3. **Challenge-Response Auth**: Every TCP connection is authenticated via random challenge + HMAC-SHA256 (with strict per-session token fallback on Capture installs lacking Tcllib `sha256`).
4. **Redacted Discovery**: `cadence_list_instances` never exposes session tokens to the LLM/MCP output.
5. **Read-Only Mode & Pre-Edit Backups**: Pass `--readonly` for review-only agents, and use `capture_backup_design` / `allegro_backup_board` before mutating designs.

---

## Troubleshooting

- **Capture bridge doesn't auto-start on launch**: Run `boomflow-cadence-mcp.exe install --system` to also register in `<CDSROOT>\tools\capture\tclscripts\capAutoLoad`, or run `source {.../capture_mcp_bridge.tcl}` in Capture's `View -> Command Window`.
- **Allegro doesn't start the relay**: Run `bfmcp_status` in Allegro's Command Window, verify `allegro.ilinit` contains the `boomflow-cadence-mcp` block, and confirm `cdsServIpc` is in PATH (standard in Cadence SPB).
- **UI tab still shows `*` after `capture_save_design`**: DBO saved the `.DSN` cleanly to disk (`remainingModifiedPages == []`); press `Ctrl+S` once inside Capture's schematic canvas to refresh the UI tab indicator.

---

## Recommended GitHub Repository Topics

For easy discovery by developers and AI search engines, add these topics to your GitHub repository:

`mcp` `mcp-server` `model-context-protocol` `cadence` `orcad` `orcad-capture` `allegro` `allegro-pcb` `eda` `pcb-design` `schematic` `tcl` `skill` `hardware-engineering` `ai-agent`

---

## License

[MIT](LICENSE)
