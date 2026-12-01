package protocol

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHMACEncodeDecodeAndBackup(t *testing.T) {
	tok, err := RandomHex(32)
	if err != nil || len(tok) != 64 {
		t.Fatalf("expected 64-char hex token, got len=%d err=%v", len(tok), err)
	}
	mac1 := ComputeHMAC(tok, "deadbeef")
	mac2 := ComputeHMAC(tok, "deadbeef")
	if mac1 != mac2 || len(mac1) != 64 {
		t.Fatalf("unexpected HMAC: %s vs %s", mac1, mac2)
	}

	orig := "你好 OrCAD\nline2 \"quotes\" \\path"
	enc := EncodeB64(orig)
	dec, err := DecodeB64(enc)
	if err != nil || dec != orig {
		t.Fatalf("base64 roundtrip mismatch: %q vs %q (err=%v)", dec, orig, err)
	}

	tmp := t.TempDir()
	src := filepath.Join(tmp, "TEST.DSN")
	if err := os.WriteFile(src, []byte("DSN-DATA-12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	bakPath, n, err := BackupFile(src, filepath.Join(tmp, "baks"))
	if err != nil || n != 14 {
		t.Fatalf("BackupFile failed: path=%s n=%d err=%v", bakPath, n, err)
	}
	got, err := os.ReadFile(bakPath)
	if err != nil || string(got) != "DSN-DATA-12345" {
		t.Fatalf("backup content mismatch: %q err=%v", string(got), err)
	}
}

func TestRegistryDiscoveryAndAuthCall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOOMFLOW_CADENCE_MCP_HOME", home)

	token, _ := RandomHex(32)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	// Mock authenticated bridge server
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				challenge := "0123456789abcdef0123456789abcdef"
				_, _ = c.Write([]byte(`{"challenge":"` + challenge + `","auth":"hmac-sha256","app":"capture","protocol":"1"}` + "\n"))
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
				if req.HMAC != ComputeHMAC(token, challenge) {
					_, _ = c.Write([]byte(`{"id":"` + req.ID + `","status":"ERROR","error":"AUTH_FAILED","message":"bad hmac"}` + "\n"))
					return
				}
				_, _ = c.Write([]byte(`{"id":"` + req.ID + `","status":"OK","result":{"pong":true,"designs":["D:\\Demo\\TEST.DSN"]}}` + "\n"))
			}(conn)
		}
	}()

	_, err = WriteInstanceFile(InstanceInfo{
		App:        "capture",
		PID:        4242,
		Port:       port,
		Host:       "127.0.0.1",
		InstanceID: "capture-4242-test",
		Token:      token,
		Auth:       "hmac-sha256",
		UpdatedAt:  time.Now().Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}

	instances, err := ListInstances(context.Background(), "capture", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(instances) != 1 || !instances[0].Alive {
		t.Fatalf("expected 1 alive capture instance, got %+v", instances)
	}
	if len(instances[0].Designs) != 1 || !strings.HasSuffix(instances[0].Designs[0], "TEST.DSN") {
		t.Fatalf("unexpected designs: %+v", instances[0].Designs)
	}

	// Verify bad token fails authentication
	badInst := instances[0]
	badInst.Token = "wrong-token"
	resp, err := Call(context.Background(), badInst, "ping", nil, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "ERROR" || resp.Error != "AUTH_FAILED" {
		t.Fatalf("expected AUTH_FAILED, got %+v", resp)
	}

	// Verify non-loopback host is rejected
	remoteInst := instances[0]
	remoteInst.Host = "192.168.1.50"
	if _, err := Call(context.Background(), remoteInst, "ping", nil, 2*time.Second); err == nil {
		t.Fatalf("expected error for non-loopback host")
	}
}
