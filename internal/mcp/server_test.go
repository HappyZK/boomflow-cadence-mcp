package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	assets "github.com/HappyZK/boomflow-cadence-mcp"
	"github.com/HappyZK/boomflow-cadence-mcp/internal/protocol"
	"github.com/HappyZK/boomflow-cadence-mcp/internal/updater"
)

func TestMCPServerInitializeToolsResourcesAndReadOnlyGuard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOOMFLOW_CADENCE_MCP_HOME", home)

	// Start a mock Capture bridge
	token, _ := protocol.RandomHex(32)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				ch := "abcdef0123456789abcdef0123456789"
				_, _ = c.Write([]byte(`{"challenge":"` + ch + `","auth":"hmac-sha256","app":"capture","protocol":"1"}` + "\n"))
				r := bufio.NewReader(c)
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				var req struct {
					ID      string `json:"id"`
					Command string `json:"command"`
					HMAC    string `json:"hmac"`
				}
				_ = json.Unmarshal([]byte(line), &req)
				if req.HMAC != protocol.ComputeHMAC(token, ch) {
					_, _ = c.Write([]byte(`{"id":"` + req.ID + `","status":"ERROR","error":"AUTH_FAILED","message":"denied"}` + "\n"))
					return
				}
				switch req.Command {
				case "ping":
					_, _ = c.Write([]byte(`{"id":"` + req.ID + `","status":"OK","result":{"pong":true,"bridgeVersion":"0.1.0","designs":["D:\\Mock\\DEMO.DSN"]}}` + "\n"))
				case "inspect":
					_, _ = c.Write([]byte(`{"id":"` + req.ID + `","status":"OK","result":{"scope":"designs","designs":[{"name":"D:\\Mock\\DEMO.DSN","isModified":false}]}}` + "\n"))
				}
			}(conn)
		}
	}()

	_, err = protocol.WriteInstanceFile(protocol.InstanceInfo{
		App:        "capture",
		PID:        9999,
		Port:       port,
		Host:       "127.0.0.1",
		InstanceID: "capture-9999-mock",
		Token:      token,
		Auth:       "hmac-sha256",
		UpdatedAt:  time.Now().Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"cadence://docs/capture-dbo-guide"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"cadence_list_instances","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"capture_eval_tcl","arguments":{"code":"puts hi"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"capture_inspect","arguments":{"scope":"designs"}}}`,
	}, "\n") + "\n"

	// Seed a fresh update cache so cadence_list_instances surfaces updateAvailable without hitting the internet
	t.Setenv(updater.EnvNoUpdateCheck, "")
	cacheData, _ := json.Marshal(updater.CheckResult{
		CurrentVersion:  "0.1.0",
		LatestVersion:   "9.9.9",
		UpdateAvailable: true,
		ReleaseURL:      "https://github.com/HappyZK/boomflow-cadence-mcp/releases/tag/v9.9.9",
		CheckedAt:       time.Now().Unix(),
	})
	if err := os.WriteFile(updater.CacheFilePath(), cacheData, 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	srv := NewServer(Options{
		ReadOnly: true,
		In:       strings.NewReader(input),
		Out:      &out,
		ErrOut:   &bytes.Buffer{},
	})
	if err := srv.ServeStdio(context.Background()); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 JSON-RPC responses (notification produces none), got %d:\n%s", len(lines), out.String())
	}

	// Verify initialize
	if !strings.Contains(lines[0], `"boomflow-cadence-mcp"`) {
		t.Fatalf("unexpected initialize response: %s", lines[0])
	}
	// Verify tools/list has all 11 tools
	var toolsResp struct {
		Result struct {
			Tools []any `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(lines[1]), &toolsResp)
	if len(toolsResp.Result.Tools) != 11 {
		t.Fatalf("expected 11 tools, got %d", len(toolsResp.Result.Tools))
	}
	// Verify embedded DBO resource returned
	if !strings.Contains(lines[2], "SavePage") {
		t.Fatalf("expected embedded Capture DBO guide content: %s", lines[2])
	}
	// Verify list_instances redacted token and found mock capture
	if strings.Contains(lines[3], token) {
		t.Fatalf("SECURITY BUG: session token leaked in cadence_list_instances output!")
	}
	if !strings.Contains(lines[3], "capture-9999-mock") {
		t.Fatalf("expected mock capture instance in response: %s", lines[3])
	}
	// Verify updateAvailable and outdated bridge version drift warning are both surfaced
	if !strings.Contains(lines[3], `updateAvailable`) || !strings.Contains(lines[3], "9.9.9") {
		t.Fatalf("expected updateAvailable notification in cadence_list_instances: %s", lines[3])
	}
	if !strings.Contains(lines[3], "Capture bridge") || !strings.Contains(lines[3], "0.1.0") {
		t.Fatalf("expected outdated bridge warning in cadence_list_instances: %s", lines[3])
	}
	// Verify --readonly blocked capture_eval_tcl
	if !strings.Contains(lines[4], `"isError":true`) || !strings.Contains(lines[4], "--readonly") {
		t.Fatalf("expected readonly rejection on capture_eval_tcl, got: %s", lines[4])
	}
	// Verify capture_inspect worked
	if !strings.Contains(lines[5], "DEMO.DSN") || strings.Contains(lines[5], `"isError":true`) {
		t.Fatalf("expected capture_inspect success, got: %s", lines[5])
	}
}

func TestVersionSyncAndEmbeddedCaptureKnowledge(t *testing.T) {
	if ServerVersion != protocol.Version {
		t.Fatalf("version mismatch: ServerVersion=%q protocol.Version=%q", ServerVersion, protocol.Version)
	}
	if !strings.Contains(assets.CaptureBridgeTCL, `variable version "`+protocol.Version+`"`) {
		t.Fatalf("CaptureBridgeTCL version is not synced to %s", protocol.Version)
	}
	// Verify bridge runtime fixes
	for _, want := range []string{
		`if {$rc != 0 && $rc != 2}`,
		`NewNetsIter`,
		`pinNetById`,
		`\"isMetric\":%d`,
	} {
		if !strings.Contains(assets.CaptureBridgeTCL, want) {
			t.Fatalf("CaptureBridgeTCL missing expected fix %q", want)
		}
	}
	if strings.Count(assets.CaptureBridgeTCL, `\"isMetric\":%d`) < 2 {
		t.Fatalf("expected isMetric in both pages and page_summary/parts inspect scopes")
	}
	// Verify embedded Capture DBO engineering guide contains key crash-prevention & UI placement rules
	for _, want := range []string{
		"GetOffPageSymbol",
		"DboNetSymbolToDboOffPageSymbol",
		"PlaceOffPage",
		"GetIsMetric",
		"0.254",
		"OFFPAGELEFT-L",
		"OFFPAGELEFT-R",
		"DboGraphicInstanceToDboGraphicBoxInst",
		"DboGraphicBoxInst_sGetLineStyle",
		"NewCommentGraphicsIter",
		"NewNetsIter",
	} {
		if !strings.Contains(assets.CaptureDBOGuide, want) {
			t.Fatalf("CaptureDBOGuide missing expected guidance %q", want)
		}
	}
}
