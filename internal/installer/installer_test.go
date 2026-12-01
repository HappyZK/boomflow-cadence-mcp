package installer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPatchAndUnpatchAllegroIlInitIdempotent(t *testing.T) {
	tmp := t.TempDir()
	ilinit := filepath.Join(tmp, "allegro.ilinit")
	initial := "; existing user script\nload(\"C:/mytools/custom.il\")\n"
	if err := os.WriteFile(ilinit, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := PatchAllegroIlInit(ilinit, `C:\Users\demo\boomflow-cadence-mcp.exe`, `C:\Users\demo\allegro_mcp_bridge.il`); err != nil {
		t.Fatal(err)
	}
	// Patch twice to verify idempotency (only one marked block)
	if err := PatchAllegroIlInit(ilinit, `C:\Users\demo\boomflow-cadence-mcp.exe`, `C:\Users\demo\allegro_mcp_bridge.il`); err != nil {
		t.Fatal(err)
	}
	patched, _ := os.ReadFile(ilinit)
	s := string(patched)
	if strings.Count(s, ilinitBeginMarker) != 1 || strings.Count(s, ilinitEndMarker) != 1 {
		t.Fatalf("expected exactly 1 marker block, got:\n%s", s)
	}
	if !strings.Contains(s, `load("C:/mytools/custom.il")`) {
		t.Fatalf("existing user script was lost:\n%s", s)
	}

	changed, err := UnpatchAllegroIlInit(ilinit)
	if err != nil || !changed {
		t.Fatalf("UnpatchAllegroIlInit failed: changed=%v err=%v", changed, err)
	}
	restored, _ := os.ReadFile(ilinit)
	if strings.Contains(string(restored), ilinitBeginMarker) {
		t.Fatalf("marker block still present:\n%s", string(restored))
	}
	if !strings.Contains(string(restored), `load("C:/mytools/custom.il")`) {
		t.Fatalf("existing user script lost after unpatch:\n%s", string(restored))
	}
}
