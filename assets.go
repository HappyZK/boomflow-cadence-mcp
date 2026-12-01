package boomflowcadencemcp

import _ "embed"

//go:embed bridges/capture_mcp_bridge.tcl
var CaptureBridgeTCL string

//go:embed bridges/allegro_mcp_bridge.il
var AllegroBridgeSKILL string

//go:embed docs/capture-dbo-guide.md
var CaptureDBOGuide string

//go:embed docs/allegro-skill-guide.md
var AllegroSKILLGuide string

//go:embed docs/protocol.md
var ProtocolGuide string
