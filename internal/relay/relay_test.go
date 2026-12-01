package relay

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HappyZK/boomflow-cadence-mcp/internal/protocol"
)

func TestRelayHandshakeEvalMultiLineAndNotify(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOOMFLOW_CADENCE_MCP_HOME", home)

	skillToRelayR, skillToRelayW := io.Pipe()
	relayToSkillR, relayToSkillW := io.Pipe()

	r := New(Options{
		App:            "allegro",
		DesignPath:     "unnamed.brd",
		CadenceVersion: "17.2",
		PortStart:      28350,
		PortEnd:        28370,
		In:             skillToRelayR,
		Out:            relayToSkillW,
		ErrOut:         io.Discard,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- r.Run(ctx)
	}()

	// Simulated Allegro SKILL side reading relay stdout
	skillScanner := bufio.NewScanner(relayToSkillR)
	if !skillScanner.Scan() {
		t.Fatalf("expected READY line from relay")
	}
	readyLine := skillScanner.Text()
	if !strings.HasPrefix(readyLine, "READY:") {
		t.Fatalf("unexpected READY line: %q", readyLine)
	}

	// Simulate SKILL responding to REQUEST lines
	go func() {
		for skillScanner.Scan() {
			line := skillScanner.Text()
			if !strings.HasPrefix(line, "REQUEST:") {
				continue
			}
			parts := strings.SplitN(line, ":", 4)
			reqID, mode, payload := parts[1], parts[2], parts[3]
			switch mode {
			case "EVAL":
				_, _ = io.WriteString(skillToRelayW, fmt.Sprintf("RESPONSE:%s:OK:\"echo:%s\"\n", reqID, payload))
			case "LOAD_EVAL":
				raw, err := os.ReadFile(payload)
				if err != nil {
					_, _ = io.WriteString(skillToRelayW, fmt.Sprintf("RESPONSE:%s:ERR:missing file\n", reqID))
					continue
				}
				respFile := filepath.Join(home, "tmp", "resp-"+reqID+".txt")
				_ = os.WriteFile(respFile, []byte("multiline-ok\nlen="+fmt.Sprint(len(raw))), 0o600)
				_, _ = io.WriteString(skillToRelayW, fmt.Sprintf("RESPONSE_FILE:%s:OK:%s\n", reqID, filepath.ToSlash(respFile)))
			}
		}
	}()

	// Notify design update
	_, _ = io.WriteString(skillToRelayW, "NOTIFY:design:D:/Boards/DEMO.brd\n")
	time.Sleep(50 * time.Millisecond)

	inst, err := protocol.ResolveInstance(ctx, "allegro", "")
	if err != nil {
		t.Fatalf("ResolveInstance failed: %v", err)
	}
	if len(inst.Designs) != 1 || inst.Designs[0] != "D:/Boards/DEMO.brd" {
		t.Fatalf("expected updated design path, got %+v", inst.Designs)
	}

	// Single-line EVAL
	resp1, err := protocol.Call(ctx, inst, "eval_skill", map[string]any{
		"code_b64": protocol.EncodeB64(`axlVersion('version)`),
	}, 5*time.Second)
	if err != nil || resp1.Status != "OK" {
		t.Fatalf("single-line eval failed: resp=%+v err=%v", resp1, err)
	}
	var eval1 struct {
		OK        bool   `json:"ok"`
		ResultB64 string `json:"result_b64"`
	}
	_ = json.Unmarshal(resp1.Result, &eval1)
	decoded1, _ := protocol.DecodeB64(eval1.ResultB64)
	if !eval1.OK || !strings.Contains(decoded1, "axlVersion") {
		t.Fatalf("unexpected eval1 result: %+v decoded=%q", eval1, decoded1)
	}

	// Multi-line LOAD_EVAL + RESPONSE_FILE
	resp2, err := protocol.Call(ctx, inst, "eval_skill", map[string]any{
		"code_b64": protocol.EncodeB64("let((x)\n  x = 42\n  x\n)"),
	}, 5*time.Second)
	if err != nil || resp2.Status != "OK" {
		t.Fatalf("multi-line eval failed: resp=%+v err=%v", resp2, err)
	}
	var eval2 struct {
		OK        bool   `json:"ok"`
		ResultB64 string `json:"result_b64"`
	}
	_ = json.Unmarshal(resp2.Result, &eval2)
	decoded2, _ := protocol.DecodeB64(eval2.ResultB64)
	if !eval2.OK || !strings.HasPrefix(decoded2, "multiline-ok\n") {
		t.Fatalf("unexpected eval2 result: %q", decoded2)
	}

	// Closing SKILL stdin cleanly shuts down relay and deletes registry file
	_ = skillToRelayW.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("relay exited with error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("relay did not exit on stdin EOF")
	}
}
