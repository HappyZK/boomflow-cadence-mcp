# BoomFlow Cadence MCP Bridge Wire Protocol (v1)

This document specifies the local IPC/TCP protocol shared by the OrCAD Capture and Allegro PCB universal bridges so third-party tools and custom clients can interoperate cleanly.

## 1. Instance Discovery Registry

Each running bridge writes a JSON descriptor file to:

- Windows: `%LOCALAPPDATA%\boomflow-cadence-mcp\instances\<app>-<pid>.json`
- Override: `%BOOMFLOW_CADENCE_MCP_HOME%\instances\<app>-<pid>.json`

Example:

```json
{
  "app": "capture",
  "pid": 29088,
  "port": 18330,
  "host": "127.0.0.1",
  "instanceId": "capture-29088-1796095936000",
  "token": "<64-hex-char per-session random secret>",
  "auth": "hmac-sha256",
  "bridgeVersion": "0.2.0",
  "protocolVersion": "1",
  "cadenceVersion": "17.2",
  "designs": ["D:\\Projects\\Demo\\DEMO.DSN"],
  "updatedAt": 1796095936
}
```

## 2. Transport & Port Pools

- **Bind address**: Strictly `127.0.0.1` loopback only (never exposed to LAN).
- **OrCAD Capture default port pool**: `18330–18349` (pure Tcl `socket -server`).
- **Allegro PCB default port pool**: `18350–18369` (Go `boomflow-cadence-mcp relay` spawned via `ipcBeginProcess`).
- **Framing**: Newline-delimited UTF-8 JSON (`\n`). Arbitrary code and multiline results are Base64-encoded (`*_b64`) so quotes, backslashes, non-ASCII UTF-8 (e.g., CJK), and newlines never break line framing.

## 3. Authentication Handshake

1. Immediately after TCP accept, the bridge sends one JSON hello line:
   ```json
   {"challenge":"<32-hex>","auth":"hmac-sha256","app":"capture","protocol":"1"}
   ```
   *(If Tcllib `sha256` is unavailable in an older Capture runtime, `auth` is `"token"` and the bridge requires the exact per-session random `token` field instead of `hmac`.)*
2. Client computes `hmac = hex(HMAC-SHA256(token, challenge))` (or sets `token` when `auth == "token"`) and sends a request line:
   ```json
   {"id":"mcp-1","command":"ping","params":{},"timeout":10000,"hmac":"<hex>"}
   ```
3. Bridge verifies credentials; on mismatch it returns `AUTH_FAILED` and closes the socket immediately.
4. On success, bridge returns one JSON response line:
   ```json
   {"id":"mcp-1","status":"OK","result":{...}}
   ```

## 4. Universal Commands

### OrCAD Capture (`capture_mcp_bridge.tcl`)
- `ping` / `status`: Heartbeat + open designs list.
- `inspect`: Structured read-only query (`scope`: `designs`, `pages`, `page_summary`, `parts`, `selection`).
- `eval_tcl`: Evaluates Base64 UTF-8 Tcl script (`code_b64`) in global scope; returns `ok`, `result_b64`, `output_b64`, `error_b64`, `errorInfo_b64`.
- `run_file`: Sources local file with `source -encoding utf-8` (`path_b64`).
- `save`: Calls `SavePage` on target/modified pages, then `DboSession_SaveDesign`, and verifies `remainingModifiedPages`.

### Allegro PCB (`allegro_mcp_bridge.il` + `boomflow-cadence-mcp relay`)
- `ping` / `status`: Handled directly by the Go relay (non-blocking even when Allegro is busy).
- `inspect`: Executes safe read-only SKILL queries (`board`, `layers`, `components`, `nets`, `selection`, `drc`).
- `eval_skill`: Evaluates Base64 UTF-8 SKILL code (`code_b64`). Short single-line expressions use `EVAL`; multiline/large scripts are staged automatically into a temporary `.il` file (`LOAD_EVAL`) and cleaned up on completion.
- `load_file`: Loads a local `.il` file (`path_b64`).
- `save`: Runs `axlSaveDesign(?design axlCurrentDesign() ?noConfirm t)`.
