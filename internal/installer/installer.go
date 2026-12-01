package installer

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	assets "github.com/HappyZK/boomflow-cadence-mcp"
	"github.com/HappyZK/boomflow-cadence-mcp/internal/protocol"
)

const (
	ilinitBeginMarker = "; === BEGIN boomflow-cadence-mcp ==="
	ilinitEndMarker   = "; === END boomflow-cadence-mcp ==="
	captureStubName   = "bfmcp_autoload.tcl"
)

// DetectedEnv lists discovered Cadence SPB paths on the current machine.
type DetectedEnv struct {
	CaptureUserAutoLoadDirs []string `json:"captureUserAutoLoadDirs"`
	CaptureSysAutoLoadDirs  []string `json:"captureSysAutoLoadDirs"`
	AllegroPcbEnvDirs       []string `json:"allegroPcbEnvDirs"`
}

// InstallResult summarizes all paths written during installation.
type InstallResult struct {
	BinaryPath       string   `json:"binaryPath"`
	CaptureBridge    string   `json:"captureBridge"`
	AllegroBridge    string   `json:"allegroBridge"`
	CaptureAutoLoads []string `json:"captureAutoLoads"`
	AllegroIlInits   []string `json:"allegroIlInits"`
	Warnings         []string `json:"warnings,omitempty"`
}

// Detect searches standard environment variables and drive roots for Cadence SPB folders.
func Detect() DetectedEnv {
	var env DetectedEnv
	seenCapUser := map[string]bool{}
	seenCapSys := map[string]bool{}
	seenPcbEnv := map[string]bool{}

	addCapUser := func(p string) {
		p = filepath.Clean(p)
		k := strings.ToLower(p)
		if !seenCapUser[k] {
			seenCapUser[k] = true
			env.CaptureUserAutoLoadDirs = append(env.CaptureUserAutoLoadDirs, p)
		}
	}
	addCapSys := func(p string) {
		p = filepath.Clean(p)
		k := strings.ToLower(p)
		if !seenCapSys[k] {
			seenCapSys[k] = true
			env.CaptureSysAutoLoadDirs = append(env.CaptureSysAutoLoadDirs, p)
		}
	}
	addPcbEnv := func(p string) {
		p = filepath.Clean(p)
		k := strings.ToLower(p)
		if !seenPcbEnv[k] {
			seenPcbEnv[k] = true
			env.AllegroPcbEnvDirs = append(env.AllegroPcbEnvDirs, p)
		}
	}

	// 1. Environment variables
	for _, ev := range []string{"CDSROOT", "CAPTURE_ROOT"} {
		if v := strings.TrimSpace(os.Getenv(ev)); v != "" {
			for _, rel := range []string{
				filepath.Join("tools", "capture", "tclscripts", "capAutoLoad"),
				filepath.Join("tclscripts", "capAutoLoad"),
			} {
				cand := filepath.Join(v, rel)
				if isDir(cand) {
					addCapSys(cand)
				}
			}
		}
	}
	for _, ev := range []string{"HOME", "CDS_SITE", "ALLEGRO_SITE"} {
		if v := strings.TrimSpace(os.Getenv(ev)); v != "" {
			if isDir(filepath.Join(v, "pcbenv")) {
				addPcbEnv(filepath.Join(v, "pcbenv"))
			}
			scanOrCADUserDir(filepath.Join(v, "cdssetup", "OrCAD_Capture"), addCapUser)
		}
	}

	// 2. Common Windows Cadence installation roots
	roots := []string{`C:\Cadence`, `D:\Cadence`, `E:\Cadence`, `C:\SPB_Data`, `D:\SPB_Data`, `E:\SPB_Data`}
	for _, root := range roots {
		if !isDir(root) {
			continue
		}
		// Direct SPB_Data root
		if isDir(filepath.Join(root, "pcbenv")) {
			addPcbEnv(filepath.Join(root, "pcbenv"))
		}
		scanOrCADUserDir(filepath.Join(root, "cdssetup", "OrCAD_Capture"), addCapUser)

		// Children like SPB_17.2, SPB_17.4, SPB_22.1, SPB_23.1, SPB_24.1, SPB_Data
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			sub := filepath.Join(root, e.Name())
			if isDir(filepath.Join(sub, "pcbenv")) {
				addPcbEnv(filepath.Join(sub, "pcbenv"))
			}
			scanOrCADUserDir(filepath.Join(sub, "cdssetup", "OrCAD_Capture"), addCapUser)
			capSys := filepath.Join(sub, "tools", "capture", "tclscripts", "capAutoLoad")
			if isDir(capSys) {
				addCapSys(capSys)
			}
		}
	}

	sort.Strings(env.CaptureUserAutoLoadDirs)
	sort.Strings(env.CaptureSysAutoLoadDirs)
	sort.Strings(env.AllegroPcbEnvDirs)
	return env
}

func scanOrCADUserDir(orcadRoot string, add func(string)) {
	if !isDir(orcadRoot) {
		return
	}
	entries, err := os.ReadDir(orcadRoot)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			// e.g. SPB_Data/cdssetup/OrCAD_Capture/17.2.0/tclscripts/capAutoLoad
			add(filepath.Join(orcadRoot, e.Name(), "tclscripts", "capAutoLoad"))
		}
	}
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// Install extracts embedded bridge scripts, copies the executable into the managed bin dir,
// and wires up Capture capAutoLoad + Allegro allegro.ilinit cleanly.
func Install(includeSystemCaptureDir bool) (InstallResult, error) {
	var res InstallResult

	binDir := protocol.BinDir()
	bridgesDir := protocol.BridgesDir()
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return res, err
	}
	if err := os.MkdirAll(bridgesDir, 0o755); err != nil {
		return res, err
	}

	// 1. Copy current executable into managed bin dir (unless already running from there)
	exePath, err := os.Executable()
	if err != nil {
		return res, err
	}
	exePath, _ = filepath.Abs(exePath)
	managedBin := filepath.Join(binDir, filepath.Base(exePath))
	if !strings.EqualFold(filepath.Clean(exePath), filepath.Clean(managedBin)) {
		if err := copyFile(exePath, managedBin); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("could not copy binary to %s (using current path): %v", managedBin, err))
			managedBin = exePath
		}
	}
	res.BinaryPath = managedBin

	// 2. Write embedded universal bridge scripts
	capBridgePath := filepath.Join(bridgesDir, "capture_mcp_bridge.tcl")
	if err := os.WriteFile(capBridgePath, []byte(assets.CaptureBridgeTCL), 0o644); err != nil {
		return res, err
	}
	res.CaptureBridge = capBridgePath

	algBridgePath := filepath.Join(bridgesDir, "allegro_mcp_bridge.il")
	if err := os.WriteFile(algBridgePath, []byte(assets.AllegroBridgeSKILL), 0o644); err != nil {
		return res, err
	}
	res.AllegroBridge = algBridgePath

	// 3. Auto-detect Cadence folders and install autoload stubs
	env := Detect()
	stubContent := fmt.Sprintf("# Auto-generated by boomflow-cadence-mcp install\nif {[file exists {%s}]} {\n    source {%s}\n}\n",
		filepath.ToSlash(capBridgePath), filepath.ToSlash(capBridgePath))

	targetCapDirs := append([]string{}, env.CaptureUserAutoLoadDirs...)
	if includeSystemCaptureDir || len(targetCapDirs) == 0 {
		targetCapDirs = append(targetCapDirs, env.CaptureSysAutoLoadDirs...)
	}
	for _, dir := range targetCapDirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skip Capture autoload %s: %v", dir, err))
			continue
		}
		stubFile := filepath.Join(dir, captureStubName)
		if err := os.WriteFile(stubFile, []byte(stubContent), 0o644); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skip Capture autoload %s: %v", stubFile, err))
			continue
		}
		res.CaptureAutoLoads = append(res.CaptureAutoLoads, stubFile)
	}

	for _, pcbEnv := range env.AllegroPcbEnvDirs {
		ilinit := filepath.Join(pcbEnv, "allegro.ilinit")
		if err := PatchAllegroIlInit(ilinit, managedBin, algBridgePath); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skip Allegro ilinit %s: %v", ilinit, err))
			continue
		}
		res.AllegroIlInits = append(res.AllegroIlInits, ilinit)
	}

	return res, nil
}

// Uninstall removes installed Capture autoload stubs and the marked block in allegro.ilinit.
func Uninstall() ([]string, []string) {
	var removed []string
	var warnings []string
	env := Detect()

	allCapDirs := append(append([]string{}, env.CaptureUserAutoLoadDirs...), env.CaptureSysAutoLoadDirs...)
	for _, dir := range allCapDirs {
		stub := filepath.Join(dir, captureStubName)
		if _, err := os.Stat(stub); err == nil {
			if err := os.Remove(stub); err != nil {
				warnings = append(warnings, fmt.Sprintf("failed to remove %s: %v", stub, err))
			} else {
				removed = append(removed, stub)
			}
		}
	}

	for _, pcbEnv := range env.AllegroPcbEnvDirs {
		ilinit := filepath.Join(pcbEnv, "allegro.ilinit")
		changed, err := UnpatchAllegroIlInit(ilinit)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("failed to unpatch %s: %v", ilinit, err))
		} else if changed {
			removed = append(removed, ilinit+" (removed boomflow-cadence-mcp block)")
		}
	}

	return removed, warnings
}

// PatchAllegroIlInit idempotently inserts or updates the boomflow-cadence-mcp loader block.
func PatchAllegroIlInit(ilinitPath, binPath, bridgeSkillPath string) error {
	existing := ""
	if raw, err := os.ReadFile(ilinitPath); err == nil {
		existing = string(raw)
	}

	cleaned := stripMarkedBlock(existing)
	block := fmt.Sprintf("%s\nbfmcp_binary_path = %q\nwhen(isFile(%q) load(%q))\n%s\n",
		ilinitBeginMarker,
		filepath.ToSlash(binPath),
		filepath.ToSlash(bridgeSkillPath),
		filepath.ToSlash(bridgeSkillPath),
		ilinitEndMarker,
	)

	var next string
	if strings.TrimSpace(cleaned) == "" {
		next = block
	} else {
		next = strings.TrimRight(cleaned, "\r\n") + "\n\n" + block
	}
	return os.WriteFile(ilinitPath, []byte(next), 0o644)
}

// UnpatchAllegroIlInit removes the boomflow-cadence-mcp loader block if present.
func UnpatchAllegroIlInit(ilinitPath string) (bool, error) {
	raw, err := os.ReadFile(ilinitPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	orig := string(raw)
	cleaned := stripMarkedBlock(orig)
	if cleaned == orig {
		return false, nil
	}
	return true, os.WriteFile(ilinitPath, []byte(cleaned), 0o644)
}

func stripMarkedBlock(content string) string {
	start := strings.Index(content, ilinitBeginMarker)
	if start < 0 {
		return content
	}
	end := strings.Index(content[start:], ilinitEndMarker)
	if end < 0 {
		return content
	}
	afterIdx := start + end + len(ilinitEndMarker)
	for afterIdx < len(content) && (content[afterIdx] == '\r' || content[afterIdx] == '\n') {
		afterIdx++
	}
	before := strings.TrimRight(content[:start], "\r\n")
	after := content[afterIdx:]
	if before == "" {
		return after
	}
	if after == "" {
		return before + "\n"
	}
	return before + "\n\n" + after
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// ClientConfigJSON renders a ready-to-paste MCP server entry for Claude Desktop / Cursor / Antigravity / Codex.
func ClientConfigJSON(binaryPath string) string {
	escaped := strings.ReplaceAll(binaryPath, `\`, `\\`)
	return fmt.Sprintf(`{
  "mcpServers": {
    "boomflow-cadence": {
      "command": "%s",
      "args": ["serve"]
    }
  }
}`, escaped)
}
