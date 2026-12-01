package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/HappyZK/boomflow-cadence-mcp/internal/installer"
	"github.com/HappyZK/boomflow-cadence-mcp/internal/mcp"
	"github.com/HappyZK/boomflow-cadence-mcp/internal/protocol"
	"github.com/HappyZK/boomflow-cadence-mcp/internal/relay"
)

func main() {
	args := os.Args[1:]
	cmd := "serve"
	subArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd = strings.ToLower(args[0])
		subArgs = args[1:]
	}

	switch cmd {
	case "serve":
		runServe(subArgs)
	case "relay":
		runRelay(subArgs)
	case "install":
		runInstall(subArgs)
	case "uninstall":
		runUninstall()
	case "list":
		runList(subArgs)
	case "doctor":
		runDoctor()
	case "version", "-v", "--version":
		fmt.Printf("boomflow-cadence-mcp %s (protocol v%s)\n", protocol.Version, protocol.ProtocolVersion)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown subcommand: %s\n\n", cmd)
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `boomflow-cadence-mcp %s — Universal MCP Server for Cadence OrCAD Capture & Allegro PCB

Usage:
  boomflow-cadence-mcp [serve] [--readonly]     Run the MCP stdio server (default)
  boomflow-cadence-mcp install [--system]       Auto-install Capture & Allegro universal bridges
  boomflow-cadence-mcp uninstall                Remove installed Cadence autoload hooks
  boomflow-cadence-mcp list [--json]            List running OrCAD Capture / Allegro instances
  boomflow-cadence-mcp doctor                   Check Cadence environment, bridges & MCP config
  boomflow-cadence-mcp relay [flags]            Internal IPC<->TCP relay spawned by Allegro SKILL
  boomflow-cadence-mcp version                  Print version information
`, protocol.Version)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	readOnly := fs.Bool("readonly", false, "Disable mutating tools (eval, run_script, save); allow inspect & backup only")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcp.NewServer(mcp.Options{
		ReadOnly: *readOnly,
		In:       os.Stdin,
		Out:      os.Stdout,
		ErrOut:   os.Stderr,
	})
	if err := srv.ServeStdio(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "boomflow-cadence-mcp serve error: %v\n", err)
		os.Exit(1)
	}
}

func runRelay(args []string) {
	fs := flag.NewFlagSet("relay", flag.ExitOnError)
	app := fs.String("app", "allegro", "EDA application name")
	design := fs.String("design", "unnamed.brd", "Initial open design path")
	cadVer := fs.String("cadence-version", "", "Cadence version string")
	portStart := fs.Int("port-start", 18350, "Start of local loopback port pool")
	portEnd := fs.Int("port-end", 18369, "End of local loopback port pool")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	r := relay.New(relay.Options{
		App:            *app,
		DesignPath:     *design,
		CadenceVersion: *cadVer,
		PortStart:      *portStart,
		PortEnd:        *portEnd,
		In:             os.Stdin,
		Out:            os.Stdout,
		ErrOut:         os.Stderr,
	})
	if err := r.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "boomflow-cadence-mcp relay error: %v\n", err)
		os.Exit(1)
	}
}

func runInstall(args []string) {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	includeSys := fs.Bool("system", false, "Also write autoload stub into Cadence SPB installation capAutoLoad directories")
	_ = fs.Parse(args)

	res, err := installer.Install(*includeSys)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Install failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("boomflow-cadence-mcp installed successfully!")
	fmt.Printf("  Binary        : %s\n", res.BinaryPath)
	fmt.Printf("  Capture bridge: %s\n", res.CaptureBridge)
	fmt.Printf("  Allegro bridge: %s\n", res.AllegroBridge)

	if len(res.CaptureAutoLoads) > 0 {
		fmt.Println("\nInstalled OrCAD Capture autoload hook(s):")
		for _, p := range res.CaptureAutoLoads {
			fmt.Printf("  - %s\n", p)
		}
	} else {
		fmt.Println("\nNo OrCAD Capture capAutoLoad folder detected automatically.")
		fmt.Printf("  Manual load in Capture Command Window: source {%s}\n", filepath.ToSlash(res.CaptureBridge))
	}

	if len(res.AllegroIlInits) > 0 {
		fmt.Println("\nUpdated Allegro allegro.ilinit file(s):")
		for _, p := range res.AllegroIlInits {
			fmt.Printf("  - %s\n", p)
		}
	} else {
		fmt.Println("\nNo Allegro pcbenv folder detected automatically.")
		fmt.Printf("  Manual load in Allegro Command Window: load(\"%s\")\n", filepath.ToSlash(res.AllegroBridge))
	}

	if len(res.Warnings) > 0 {
		fmt.Println("\nWarnings:")
		for _, w := range res.Warnings {
			fmt.Printf("  ! %s\n", w)
		}
	}

	fmt.Println("\nAdd this to your MCP client config (Claude Desktop / Cursor / Antigravity / Windsurf / Codex):")
	fmt.Println(installer.ClientConfigJSON(res.BinaryPath))
}

func runUninstall() {
	removed, warnings := installer.Uninstall()
	if len(removed) == 0 {
		fmt.Println("No installed boomflow-cadence-mcp autoload hooks were found.")
	} else {
		fmt.Println("Removed boomflow-cadence-mcp hooks:")
		for _, r := range removed {
			fmt.Printf("  - %s\n", r)
		}
	}
	for _, w := range warnings {
		fmt.Printf("  ! %s\n", w)
	}
}

func runList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "Output JSON")
	app := fs.String("app", "", "Filter by app: capture or allegro")
	_ = fs.Parse(args)

	instances, err := protocol.ListInstances(context.Background(), *app, true, true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error listing instances: %v\n", err)
		os.Exit(1)
	}

	pub := make([]protocol.PublicInstance, 0, len(instances))
	for _, inst := range instances {
		pub = append(pub, inst.Public())
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(pub)
		return
	}

	if len(pub) == 0 {
		fmt.Println("No live OrCAD Capture or Allegro PCB bridge instances found.")
		fmt.Printf("Registry directory: %s\n", protocol.InstancesDir())
		return
	}
	for _, inst := range pub {
		fmt.Printf("[%s] id=%s addr=%s:%d pid=%d auth=%s latency=%dms designs=%v\n",
			inst.App, inst.InstanceID, inst.Host, inst.Port, inst.PID, inst.Auth, inst.LatencyMs, inst.Designs)
	}
}

func runDoctor() {
	fmt.Printf("boomflow-cadence-mcp %s (protocol v%s)\n", protocol.Version, protocol.ProtocolVersion)
	fmt.Printf("Home dir     : %s\n", protocol.HomeDir())
	fmt.Printf("Instances dir: %s\n", protocol.InstancesDir())
	fmt.Printf("Bridges dir  : %s\n", protocol.BridgesDir())

	env := installer.Detect()
	fmt.Println("\nDetected Cadence directories:")
	fmt.Printf("  Capture user capAutoLoad : %v\n", env.CaptureUserAutoLoadDirs)
	fmt.Printf("  Capture SPB capAutoLoad  : %v\n", env.CaptureSysAutoLoadDirs)
	fmt.Printf("  Allegro pcbenv           : %v\n", env.AllegroPcbEnvDirs)

	instances, _ := protocol.ListInstances(context.Background(), "", true, false)
	fmt.Printf("\nLive bridge instances: %d\n", len(instances))
	for _, inst := range instances {
		fmt.Printf("  - [%s] %s:%d pid=%d latency=%dms designs=%v\n",
			inst.App, inst.Host, inst.Port, inst.PID, inst.LatencyMs, inst.Designs)
	}

	exePath, _ := os.Executable()
	fmt.Println("\nSample MCP client config:")
	fmt.Println(installer.ClientConfigJSON(exePath))
}
