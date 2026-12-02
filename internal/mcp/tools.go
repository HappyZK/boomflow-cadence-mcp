package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/HappyZK/boomflow-cadence-mcp/internal/protocol"
	"github.com/HappyZK/boomflow-cadence-mcp/internal/updater"
)

type ToolDef struct {
	Name        string
	Description string
	ReadOnly    bool
	InputSchema map[string]any
	Handler     func(ctx context.Context, args map[string]any) (any, error)
}

func (s *Server) buildTools() []ToolDef {
	return []ToolDef{
		{
			Name:        "cadence_list_instances",
			Description: "Discover all running OrCAD Capture and Allegro PCB Editor bridge instances on this machine, verify live connectivity, and return their open designs, ports, PIDs, and versions.",
			ReadOnly:    true,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"app": map[string]any{
						"type":        "string",
						"enum":        []string{"", "capture", "allegro"},
						"description": "Optional filter: 'capture', 'allegro', or empty for all.",
					},
				},
			},
			Handler: s.toolListInstances,
		},
		{
			Name:        "capture_inspect",
			Description: "Read-only inspection of an open OrCAD Capture design: list open designs, schematic pages (with isMetric unit flag), page summary, placed parts (with optional pin tables resolved via DboSchematicNet), or current UI selection.",
			ReadOnly:    true,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope": map[string]any{
						"type":        "string",
						"enum":        []string{"designs", "pages", "page_summary", "parts", "selection"},
						"description": "What to inspect. Defaults to 'designs'.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Capture instanceId, port, or PID (from cadence_list_instances).",
					},
					"design": map[string]any{
						"type":        "string",
						"description": "Optional DSN filename or path substring (required when multiple designs are open).",
					},
					"schematic": map[string]any{
						"type":        "string",
						"description": "Optional schematic folder name filter.",
					},
					"page": map[string]any{
						"type":        "string",
						"description": "Target schematic page name (required for 'page_summary' and 'parts').",
					},
					"ref_filter": map[string]any{
						"type":        "string",
						"description": "Optional glob pattern on Reference Designator (e.g. 'J*', 'U1*').",
					},
					"include_pins": map[string]any{
						"type":        "boolean",
						"description": "Include full pin number, pin name, and connected net for each matched part (default false).",
					},
				},
			},
			Handler: s.toolCaptureInspect,
		},
		{
			Name:        "capture_eval_tcl",
			Description: "Execute arbitrary Tcl/DBO code inside the running OrCAD Capture main thread (UTF-8 safe). Returns the evaluated result (including top-level return), ::BoomFlowMCP::emit output, and full ::errorInfo on error. Back up the .DSN before mutating, wrap multi-step code in a proc, guard all DBO handles against \"NULL\" (prevents C++ crash), and check cadence://docs/capture-dbo-guide for UI placement & metric/imperial unit rules.",
			ReadOnly:    false,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"code"},
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Tcl/DBO script source code to evaluate in OrCAD Capture.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Capture instanceId, port, or PID.",
					},
					"timeout_ms": map[string]any{
						"type":        "integer",
						"description": "Execution timeout in milliseconds (default 60000).",
					},
				},
			},
			Handler: s.toolCaptureEvalTcl,
		},
		{
			Name:        "capture_run_script",
			Description: "Run a local .tcl script file inside OrCAD Capture using forced UTF-8 encoding (`source -encoding utf-8`). Ideal for large multi-step DBO edits.",
			ReadOnly:    false,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Absolute path to the .tcl file on disk.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Capture instanceId, port, or PID.",
					},
					"timeout_ms": map[string]any{
						"type":        "integer",
						"description": "Execution timeout in milliseconds (default 120000).",
					},
				},
			},
			Handler: s.toolCaptureRunScript,
		},
		{
			Name:        "capture_backup_design",
			Description: "Create a timestamped disk backup of the open OrCAD Capture .DSN file before performing schematic modifications.",
			ReadOnly:    true,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"design_path": map[string]any{
						"type":        "string",
						"description": "Optional explicit path to .DSN file. If omitted, resolves the currently open design from Capture.",
					},
					"backup_dir": map[string]any{
						"type":        "string",
						"description": "Optional backup destination folder. Defaults to %LOCALAPPDATA%/boomflow-cadence-mcp/backups.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Capture instanceId, port, or PID.",
					},
				},
			},
			Handler: s.toolCaptureBackupDesign,
		},
		{
			Name:        "capture_save_design",
			Description: "Safely save modified page(s) via SavePage and then DboSession_SaveDesign, verifying pageOK, designOK, and remainingModifiedPages == 0.",
			ReadOnly:    false,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"design": map[string]any{
						"type":        "string",
						"description": "Optional DSN filename or path substring.",
					},
					"page": map[string]any{
						"type":        "string",
						"description": "Optional specific page name to SavePage; if omitted, saves all modified pages in the design.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Capture instanceId, port, or PID.",
					},
				},
			},
			Handler: s.toolCaptureSaveDesign,
		},
		{
			Name:        "allegro_inspect",
			Description: "Read-only inspection of an open Cadence Allegro PCB Editor design: board metadata, etch layers, components, nets, current selection, or DRC markers.",
			ReadOnly:    true,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope": map[string]any{
						"type":        "string",
						"enum":        []string{"board", "layers", "components", "nets", "selection", "drc"},
						"description": "What to inspect. Defaults to 'board'.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Maximum number of items returned for list scopes (default 200).",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Allegro instanceId, port, or PID.",
					},
				},
			},
			Handler: s.toolAllegroInspect,
		},
		{
			Name:        "allegro_eval_skill",
			Description: "Execute arbitrary SKILL code inside the running Cadence Allegro PCB Editor. Automatically handles single-line expressions and large multi-line scripts safely.",
			ReadOnly:    false,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"code"},
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Cadence SKILL expression or multi-line script to evaluate.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Allegro instanceId, port, or PID.",
					},
					"timeout_ms": map[string]any{
						"type":        "integer",
						"description": "Execution timeout in milliseconds (default 60000).",
					},
				},
			},
			Handler: s.toolAllegroEvalSkill,
		},
		{
			Name:        "allegro_load_script",
			Description: "Load and execute a local .il SKILL file inside Cadence Allegro PCB Editor.",
			ReadOnly:    false,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Absolute path to the .il SKILL file on disk.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Allegro instanceId, port, or PID.",
					},
					"timeout_ms": map[string]any{
						"type":        "integer",
						"description": "Execution timeout in milliseconds (default 120000).",
					},
				},
			},
			Handler: s.toolAllegroLoadScript,
		},
		{
			Name:        "allegro_backup_board",
			Description: "Create a timestamped disk backup of the open Allegro .brd file before making PCB edits.",
			ReadOnly:    true,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"board_path": map[string]any{
						"type":        "string",
						"description": "Optional explicit path to .brd file. If omitted, resolves from the running Allegro instance.",
					},
					"backup_dir": map[string]any{
						"type":        "string",
						"description": "Optional backup destination folder.",
					},
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Allegro instanceId, port, or PID.",
					},
				},
			},
			Handler: s.toolAllegroBackupBoard,
		},
		{
			Name:        "allegro_save_board",
			Description: "Save the active Allegro PCB design via axlSaveDesign.",
			ReadOnly:    false,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"instance_id": map[string]any{
						"type":        "string",
						"description": "Optional Allegro instanceId, port, or PID.",
					},
				},
			},
			Handler: s.toolAllegroSaveBoard,
		},
	}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) map[string]any {
	if args == nil {
		args = map[string]any{}
	}
	for _, t := range s.tools {
		if t.Name == name {
			if s.opts.ReadOnly && !t.ReadOnly {
				return toolErrorResult(fmt.Sprintf("Tool %q is disabled because boomflow-cadence-mcp was started with --readonly", name))
			}
			val, err := t.Handler(ctx, args)
			if err != nil {
				return toolErrorResult(err.Error())
			}
			text, _ := json.MarshalIndent(val, "", "  ")
			return map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": string(text)},
				},
				"isError": false,
			}
		}
	}
	return toolErrorResult(fmt.Sprintf("Unknown tool: %s", name))
}

func toolErrorResult(msg string) map[string]any {
	return map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": msg},
		},
		"isError": true,
	}
}

func strArg(args map[string]any, key string) string {
	if v, ok := args[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func boolArg(args map[string]any, key string) bool {
	if v, ok := args[key]; ok && v != nil {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

func intArg(args map[string]any, key string, def int) int {
	if v, ok := args[key]; ok && v != nil {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		}
	}
	return def
}

func (s *Server) toolListInstances(ctx context.Context, args map[string]any) (any, error) {
	app := strings.ToLower(strings.TrimSpace(strArg(args, "app")))
	instances, err := protocol.ListInstances(ctx, app, true, true)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.PublicInstance, 0, len(instances))
	var warnings []string
	for _, inst := range instances {
		out = append(out, inst.Public())
		if strings.EqualFold(inst.App, "capture") && inst.BridgeVersion != "" && updater.CompareVersions(protocol.Version, inst.BridgeVersion) > 0 {
			warnings = append(warnings, fmt.Sprintf(
				"Capture bridge on 127.0.0.1:%d is v%s (< MCP server v%s). Run 'boomflow-cadence-mcp install' and re-source capture_mcp_bridge.tcl to hot-reload.",
				inst.Port, inst.BridgeVersion, protocol.Version,
			))
		}
	}
	res := map[string]any{
		"serverVersion": protocol.Version,
		"count":         len(out),
		"instances":     out,
		"readOnly":      s.opts.ReadOnly,
	}
	if len(warnings) > 0 {
		res["warnings"] = warnings
	}
	if !s.opts.DisableUpdateCheck && !updater.IsDisabled() {
		if chk := updater.ReadCachedCheck(updater.CacheTTL); chk != nil && chk.UpdateAvailable {
			res["updateAvailable"] = chk
		}
	}
	return res, nil
}

func (s *Server) toolCaptureInspect(ctx context.Context, args map[string]any) (any, error) {
	inst, err := protocol.ResolveInstance(ctx, "capture", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	scope := strArg(args, "scope")
	if scope == "" {
		scope = "designs"
	}
	params := map[string]any{
		"scope":          scope,
		"design_b64":     protocol.EncodeB64(strArg(args, "design")),
		"schematic_b64":  protocol.EncodeB64(strArg(args, "schematic")),
		"page_b64":       protocol.EncodeB64(strArg(args, "page")),
		"ref_filter_b64": protocol.EncodeB64(strArg(args, "ref_filter")),
		"include_pins":   boolArg(args, "include_pins"),
	}
	resp, err := protocol.Call(ctx, inst, "inspect", params, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return decodeBridgeResponse(resp)
}

func (s *Server) toolCaptureEvalTcl(ctx context.Context, args map[string]any) (any, error) {
	code := strArg(args, "code")
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("parameter 'code' is required")
	}
	inst, err := protocol.ResolveInstance(ctx, "capture", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(intArg(args, "timeout_ms", 60000)) * time.Millisecond
	resp, err := protocol.Call(ctx, inst, "eval_tcl", map[string]any{
		"code_b64": protocol.EncodeB64(code),
	}, timeout)
	if err != nil {
		return nil, err
	}
	return decodeEvalPayload(resp)
}

func (s *Server) toolCaptureRunScript(ctx context.Context, args map[string]any) (any, error) {
	p := strArg(args, "path")
	if strings.TrimSpace(p) == "" {
		return nil, fmt.Errorf("parameter 'path' is required")
	}
	inst, err := protocol.ResolveInstance(ctx, "capture", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(intArg(args, "timeout_ms", 120000)) * time.Millisecond
	resp, err := protocol.Call(ctx, inst, "run_file", map[string]any{
		"path_b64": protocol.EncodeB64(p),
	}, timeout)
	if err != nil {
		return nil, err
	}
	return decodeEvalPayload(resp)
}

func (s *Server) toolCaptureBackupDesign(ctx context.Context, args map[string]any) (any, error) {
	designPath := strings.TrimSpace(strArg(args, "design_path"))
	if designPath == "" {
		inst, err := protocol.ResolveInstance(ctx, "capture", strArg(args, "instance_id"))
		if err != nil {
			return nil, err
		}
		if len(inst.Designs) == 0 {
			return nil, fmt.Errorf("no open design reported by Capture instance %s", inst.InstanceID)
		}
		designPath = inst.Designs[0]
	}
	backupPath, n, err := protocol.BackupFile(designPath, strArg(args, "backup_dir"))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"sourcePath": designPath,
		"backupPath": backupPath,
		"bytes":      n,
	}, nil
}

func (s *Server) toolCaptureSaveDesign(ctx context.Context, args map[string]any) (any, error) {
	inst, err := protocol.ResolveInstance(ctx, "capture", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	resp, err := protocol.Call(ctx, inst, "save", map[string]any{
		"design_b64": protocol.EncodeB64(strArg(args, "design")),
		"page_b64":   protocol.EncodeB64(strArg(args, "page")),
	}, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return decodeBridgeResponse(resp)
}

func (s *Server) toolAllegroInspect(ctx context.Context, args map[string]any) (any, error) {
	inst, err := protocol.ResolveInstance(ctx, "allegro", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	scope := strArg(args, "scope")
	if scope == "" {
		scope = "board"
	}
	resp, err := protocol.Call(ctx, inst, "inspect", map[string]any{
		"scope": scope,
		"limit": intArg(args, "limit", 200),
	}, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return decodeEvalPayload(resp)
}

func (s *Server) toolAllegroEvalSkill(ctx context.Context, args map[string]any) (any, error) {
	code := strArg(args, "code")
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("parameter 'code' is required")
	}
	inst, err := protocol.ResolveInstance(ctx, "allegro", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(intArg(args, "timeout_ms", 60000)) * time.Millisecond
	resp, err := protocol.Call(ctx, inst, "eval_skill", map[string]any{
		"code_b64": protocol.EncodeB64(code),
	}, timeout)
	if err != nil {
		return nil, err
	}
	return decodeEvalPayload(resp)
}

func (s *Server) toolAllegroLoadScript(ctx context.Context, args map[string]any) (any, error) {
	p := strArg(args, "path")
	if strings.TrimSpace(p) == "" {
		return nil, fmt.Errorf("parameter 'path' is required")
	}
	inst, err := protocol.ResolveInstance(ctx, "allegro", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(intArg(args, "timeout_ms", 120000)) * time.Millisecond
	resp, err := protocol.Call(ctx, inst, "load_file", map[string]any{
		"path_b64": protocol.EncodeB64(p),
	}, timeout)
	if err != nil {
		return nil, err
	}
	return decodeEvalPayload(resp)
}

func (s *Server) toolAllegroBackupBoard(ctx context.Context, args map[string]any) (any, error) {
	boardPath := strings.TrimSpace(strArg(args, "board_path"))
	if boardPath == "" {
		inst, err := protocol.ResolveInstance(ctx, "allegro", strArg(args, "instance_id"))
		if err != nil {
			return nil, err
		}
		if len(inst.Designs) == 0 {
			return nil, fmt.Errorf("no open board reported by Allegro instance %s", inst.InstanceID)
		}
		boardPath = inst.Designs[0]
	}
	backupPath, n, err := protocol.BackupFile(boardPath, strArg(args, "backup_dir"))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"sourcePath": boardPath,
		"backupPath": backupPath,
		"bytes":      n,
	}, nil
}

func (s *Server) toolAllegroSaveBoard(ctx context.Context, args map[string]any) (any, error) {
	inst, err := protocol.ResolveInstance(ctx, "allegro", strArg(args, "instance_id"))
	if err != nil {
		return nil, err
	}
	resp, err := protocol.Call(ctx, inst, "save", nil, 60*time.Second)
	if err != nil {
		return nil, err
	}
	return decodeEvalPayload(resp)
}

func decodeBridgeResponse(resp protocol.Response) (any, error) {
	if resp.Status != "OK" {
		detail, _ := protocol.DecodeB64(resp.DetailB64)
		if detail != "" {
			return nil, fmt.Errorf("[%s] %s\n%s", resp.Error, resp.Message, detail)
		}
		return nil, fmt.Errorf("[%s] %s", resp.Error, resp.Message)
	}
	var out any
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		return string(resp.Result), nil
	}
	return out, nil
}

func decodeEvalPayload(resp protocol.Response) (any, error) {
	if resp.Status != "OK" {
		detail, _ := protocol.DecodeB64(resp.DetailB64)
		if detail != "" {
			return nil, fmt.Errorf("[%s] %s\n%s", resp.Error, resp.Message, detail)
		}
		return nil, fmt.Errorf("[%s] %s", resp.Error, resp.Message)
	}
	var raw struct {
		OK           bool   `json:"ok"`
		Path         string `json:"path,omitempty"`
		ResultB64    string `json:"result_b64,omitempty"`
		OutputB64    string `json:"output_b64,omitempty"`
		ErrorB64     string `json:"error_b64,omitempty"`
		ErrorInfoB64 string `json:"errorInfo_b64,omitempty"`
	}
	if err := json.Unmarshal(resp.Result, &raw); err != nil {
		return string(resp.Result), nil
	}
	resText, _ := protocol.DecodeB64(raw.ResultB64)
	outText, _ := protocol.DecodeB64(raw.OutputB64)
	errText, _ := protocol.DecodeB64(raw.ErrorB64)
	errInfo, _ := protocol.DecodeB64(raw.ErrorInfoB64)

	if !raw.OK {
		if errInfo != "" {
			return nil, fmt.Errorf("script error: %s\n%s", errText, errInfo)
		}
		return nil, fmt.Errorf("script error: %s", errText)
	}
	out := map[string]any{
		"ok":     true,
		"result": resText,
	}
	if outText != "" {
		out["output"] = outText
	}
	if raw.Path != "" {
		out["path"] = raw.Path
	}
	return out, nil
}
