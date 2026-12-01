package relay

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HappyZK/boomflow-cadence-mcp/internal/protocol"
)

// Options configures the Allegro IPC<->TCP relay process.
type Options struct {
	App            string
	DesignPath     string
	CadenceVersion string
	PortStart      int
	PortEnd        int
	In             io.Reader
	Out            io.Writer
	ErrOut         io.Writer
}

type pendingReq struct {
	id         string
	command    string
	wireMode   string
	wireArg    string
	tempFile   string
	respCh     chan relayReply
	timeout    time.Duration
	enqueuedAt time.Time
}

type relayReply struct {
	ok      bool
	payload string
	errMsg  string
}

type Relay struct {
	opts           Options
	listener       net.Listener
	port           int
	instanceID     string
	token          string
	registryPath   string
	mu             sync.Mutex
	designPath     string
	active         *pendingReq
	queue          []*pendingReq
	pendingByID    map[string]*pendingReq
	closed         bool
	stdoutMu       sync.Mutex
	dispatchSignal chan struct{}
}

func New(opts Options) *Relay {
	if opts.App == "" {
		opts.App = "allegro"
	}
	if opts.PortStart <= 0 {
		opts.PortStart = 18350
	}
	if opts.PortEnd < opts.PortStart {
		opts.PortEnd = opts.PortStart + 19
	}
	if opts.In == nil {
		opts.In = os.Stdin
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.ErrOut == nil {
		opts.ErrOut = os.Stderr
	}
	return &Relay{
		opts:           opts,
		designPath:     strings.TrimSpace(opts.DesignPath),
		pendingByID:    make(map[string]*pendingReq),
		dispatchSignal: make(chan struct{}, 64),
	}
}

func (r *Relay) Port() int          { return r.port }
func (r *Relay) Token() string      { return r.token }
func (r *Relay) InstanceID() string { return r.instanceID }

// Start binds a loopback port, writes the instance registry, and emits READY:<port>:<id>.
func (r *Relay) Start() error {
	tok, err := protocol.RandomHex(32)
	if err != nil {
		return fmt.Errorf("generate token: %w", err)
	}
	r.token = tok
	r.instanceID = fmt.Sprintf("%s-%d-%d", r.opts.App, os.Getpid(), time.Now().UnixMilli())

	var ln net.Listener
	for p := r.opts.PortStart; p <= r.opts.PortEnd; p++ {
		cand, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			ln = cand
			r.port = p
			break
		}
	}
	if ln == nil {
		return fmt.Errorf("no free TCP port in 127.0.0.1:%d-%d", r.opts.PortStart, r.opts.PortEnd)
	}
	r.listener = ln

	if err := r.writeRegistry(); err != nil {
		fmt.Fprintf(r.opts.ErrOut, "[relay] warning: failed to write registry: %v\n", err)
	}

	r.writeStdout(fmt.Sprintf("READY:%d:%s\n", r.port, r.instanceID))
	return nil
}

// Run serves TCP clients and SKILL stdio until ctx is canceled or stdin reaches EOF.
func (r *Relay) Run(ctx context.Context) error {
	if r.listener == nil {
		if err := r.Start(); err != nil {
			return err
		}
	}
	defer r.Close()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	go r.dispatchLoop(runCtx)
	go r.acceptLoop(runCtx)

	// Read SKILL responses & notifications from stdin; EOF means Allegro exited
	r.readStdinLoop(runCtx)
	cancel()
	return nil
}

func (r *Relay) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	ln := r.listener
	reg := r.registryPath
	for id, req := range r.pendingByID {
		select {
		case req.respCh <- relayReply{ok: false, errMsg: "relay shutting down"}:
		default:
		}
		r.cleanupTemp(req.tempFile)
		delete(r.pendingByID, id)
	}
	r.queue = nil
	r.active = nil
	r.mu.Unlock()

	if ln != nil {
		_ = ln.Close()
	}
	if reg != "" {
		_ = os.Remove(reg)
	}
}

func (r *Relay) writeStdout(line string) {
	r.stdoutMu.Lock()
	defer r.stdoutMu.Unlock()
	_, _ = io.WriteString(r.opts.Out, line)
}

func (r *Relay) writeRegistry() error {
	r.mu.Lock()
	design := r.designPath
	r.mu.Unlock()

	var designs []string
	if design != "" && !strings.EqualFold(design, "unnamed.brd") {
		designs = []string{design}
	}
	path, err := protocol.WriteInstanceFile(protocol.InstanceInfo{
		App:             r.opts.App,
		PID:             os.Getpid(),
		Port:            r.port,
		Host:            "127.0.0.1",
		InstanceID:      r.instanceID,
		Token:           r.token,
		Auth:            "hmac-sha256",
		BridgeVersion:   protocol.Version,
		ProtocolVersion: protocol.ProtocolVersion,
		CadenceVersion:  r.opts.CadenceVersion,
		Designs:         designs,
		UpdatedAt:       time.Now().Unix(),
	})
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.registryPath = path
	r.mu.Unlock()
	return nil
}

func (r *Relay) acceptLoop(ctx context.Context) {
	for {
		conn, err := r.listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go r.handleConn(ctx, conn)
	}
}

type incomingRequest struct {
	ID      string          `json:"id"`
	Command string          `json:"command"`
	Params  json.RawMessage `json:"params"`
	Timeout int64           `json:"timeout"`
	HMAC    string          `json:"hmac"`
}

func (r *Relay) handleConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()

	challenge, err := protocol.RandomHex(16)
	if err != nil {
		return
	}
	hello, _ := json.Marshal(protocol.HelloMessage{
		Challenge: challenge,
		Auth:      "hmac-sha256",
		App:       r.opts.App,
		Protocol:  protocol.ProtocolVersion,
	})
	hello = append(hello, '\n')
	if _, err := conn.Write(hello); err != nil {
		return
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	authenticated := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req incomingRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			r.writeConnResp(conn, protocol.Response{
				ID:      "unknown",
				Status:  "ERROR",
				Error:   "INVALID_JSON",
				Message: err.Error(),
			})
			continue
		}
		if req.ID == "" {
			req.ID = fmt.Sprintf("req-%d", time.Now().UnixNano())
		}

		if !authenticated {
			expected := protocol.ComputeHMAC(r.token, challenge)
			if subtle.ConstantTimeCompare([]byte(strings.ToLower(req.HMAC)), []byte(expected)) != 1 {
				r.writeConnResp(conn, protocol.Response{
					ID:      req.ID,
					Status:  "ERROR",
					Error:   "AUTH_FAILED",
					Message: "HMAC authentication failed",
				})
				return
			}
			authenticated = true
		}

		timeout := time.Duration(req.Timeout) * time.Millisecond
		if timeout <= 0 {
			timeout = 60 * time.Second
		}

		resp := r.handleCommand(ctx, req, timeout)
		r.writeConnResp(conn, resp)
	}
}

func (r *Relay) writeConnResp(conn net.Conn, resp protocol.Response) {
	b, _ := json.Marshal(resp)
	b = append(b, '\n')
	_, _ = conn.Write(b)
}

func (r *Relay) handleCommand(ctx context.Context, req incomingRequest, timeout time.Duration) protocol.Response {
	switch req.Command {
	case "ping", "status":
		r.mu.Lock()
		design := r.designPath
		busy := r.active != nil
		queued := len(r.queue)
		r.mu.Unlock()
		var designs []string
		if design != "" && !strings.EqualFold(design, "unnamed.brd") {
			designs = []string{design}
		} else {
			designs = []string{}
		}
		resBytes, _ := json.Marshal(map[string]any{
			"pong":            true,
			"app":             r.opts.App,
			"bridgeVersion":   protocol.Version,
			"protocolVersion": protocol.ProtocolVersion,
			"cadenceVersion":  r.opts.CadenceVersion,
			"pid":             os.Getpid(),
			"port":            r.port,
			"instanceId":      r.instanceID,
			"designs":         designs,
			"busy":            busy,
			"queued":          queued,
		})
		return protocol.Response{ID: req.ID, Status: "OK", Result: resBytes}

	case "eval_skill":
		var p struct {
			CodeB64 string `json:"code_b64"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.CodeB64 == "" {
			return protocol.Response{ID: req.ID, Status: "ERROR", Error: "INVALID_PARAMS", Message: "Missing code_b64"}
		}
		code, err := protocol.DecodeB64(p.CodeB64)
		if err != nil {
			return protocol.Response{ID: req.ID, Status: "ERROR", Error: "INVALID_PARAMS", Message: err.Error()}
		}
		return r.forwardSkillEval(ctx, req.ID, code, timeout)

	case "load_file":
		var p struct {
			PathB64 string `json:"path_b64"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.PathB64 == "" {
			return protocol.Response{ID: req.ID, Status: "ERROR", Error: "INVALID_PARAMS", Message: "Missing path_b64"}
		}
		filePath, err := protocol.DecodeB64(p.PathB64)
		if err != nil {
			return protocol.Response{ID: req.ID, Status: "ERROR", Error: "INVALID_PARAMS", Message: err.Error()}
		}
		norm := filepath.ToSlash(filePath)
		return r.enqueueAndWait(ctx, req.ID, "load_file", "LOAD_FILE", norm, "", timeout)

	case "inspect":
		var p struct {
			Scope string `json:"scope"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.Scope == "" {
			p.Scope = "board"
		}
		if p.Limit <= 0 {
			p.Limit = 200
		}
		code, err := buildAllegroInspectSkill(p.Scope, p.Limit)
		if err != nil {
			return protocol.Response{ID: req.ID, Status: "ERROR", Error: "INVALID_PARAMS", Message: err.Error()}
		}
		return r.forwardSkillEval(ctx, req.ID, code, timeout)

	case "save":
		code := `let((d ok) d = axlCurrentDesign() ok = axlSaveDesign(?design d ?noConfirm t) sprintf(nil "saved=%L design=%s" ok or(d "")))`
		return r.forwardSkillEval(ctx, req.ID, code, timeout)

	default:
		return protocol.Response{ID: req.ID, Status: "ERROR", Error: "UNKNOWN_COMMAND", Message: "Unknown command: " + req.Command}
	}
}

func (r *Relay) forwardSkillEval(ctx context.Context, reqID string, code string, timeout time.Duration) protocol.Response {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return protocol.Response{ID: reqID, Status: "ERROR", Error: "INVALID_PARAMS", Message: "Empty SKILL code"}
	}
	if !strings.ContainsAny(trimmed, "\r\n") && len(trimmed) < 1800 {
		return r.enqueueAndWait(ctx, reqID, "eval_skill", "EVAL", trimmed, "", timeout)
	}
	// Multi-line or long SKILL: stage into a temporary .il file wrapped in bfmcp_eval_result = progn(...)
	tmpDir := protocol.TmpDir()
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return protocol.Response{ID: reqID, Status: "ERROR", Error: "TEMP_ERROR", Message: err.Error()}
	}
	safeID := strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			return c
		}
		return '_'
	}, reqID)
	tmpFile := filepath.Join(tmpDir, fmt.Sprintf("eval-%s.il", safeID))
	wrapped := fmt.Sprintf("bfmcp_eval_result = progn(\n%s\n)\n", code)
	if err := os.WriteFile(tmpFile, []byte(wrapped), 0o600); err != nil {
		return protocol.Response{ID: reqID, Status: "ERROR", Error: "TEMP_ERROR", Message: err.Error()}
	}
	return r.enqueueAndWait(ctx, reqID, "eval_skill", "LOAD_EVAL", filepath.ToSlash(tmpFile), tmpFile, timeout)
}

func (r *Relay) enqueueAndWait(ctx context.Context, reqID, cmd, wireMode, wireArg, tempFile string, timeout time.Duration) protocol.Response {
	p := &pendingReq{
		id:         reqID,
		command:    cmd,
		wireMode:   wireMode,
		wireArg:    wireArg,
		tempFile:   tempFile,
		respCh:     make(chan relayReply, 1),
		timeout:    timeout,
		enqueuedAt: time.Now(),
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		r.cleanupTemp(tempFile)
		return protocol.Response{ID: reqID, Status: "ERROR", Error: "RELAY_CLOSED", Message: "Allegro relay is closed"}
	}
	r.pendingByID[reqID] = p
	r.queue = append(r.queue, p)
	r.mu.Unlock()

	select {
	case r.dispatchSignal <- struct{}{}:
	default:
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case rep := <-p.respCh:
		r.cleanupTemp(tempFile)
		if !rep.ok {
			resBytes, _ := json.Marshal(map[string]any{
				"ok":        false,
				"error_b64": protocol.EncodeB64(rep.errMsg),
			})
			return protocol.Response{ID: reqID, Status: "OK", Result: resBytes}
		}
		resBytes, _ := json.Marshal(map[string]any{
			"ok":         true,
			"result_b64": protocol.EncodeB64(rep.payload),
		})
		return protocol.Response{ID: reqID, Status: "OK", Result: resBytes}

	case <-timer.C:
		r.cancelPending(reqID)
		r.cleanupTemp(tempFile)
		return protocol.Response{ID: reqID, Status: "ERROR", Error: "TIMEOUT", Message: fmt.Sprintf("Allegro command timed out after %s", timeout)}

	case <-ctx.Done():
		r.cancelPending(reqID)
		r.cleanupTemp(tempFile)
		return protocol.Response{ID: reqID, Status: "ERROR", Error: "CANCELED", Message: ctx.Err().Error()}
	}
}

func (r *Relay) cancelPending(reqID string) {
	r.mu.Lock()
	delete(r.pendingByID, reqID)
	if r.active != nil && r.active.id == reqID {
		r.active = nil
	}
	for i, q := range r.queue {
		if q.id == reqID {
			r.queue = append(r.queue[:i], r.queue[i+1:]...)
			break
		}
	}
	r.mu.Unlock()
	select {
	case r.dispatchSignal <- struct{}{}:
	default:
	}
}

func (r *Relay) cleanupTemp(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}

func (r *Relay) dispatchLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.dispatchSignal:
			r.tryDispatchNext()
		}
	}
}

func (r *Relay) tryDispatchNext() {
	r.mu.Lock()
	if r.closed || r.active != nil || len(r.queue) == 0 {
		r.mu.Unlock()
		return
	}
	next := r.queue[0]
	r.queue = r.queue[1:]
	if _, stillPending := r.pendingByID[next.id]; !stillPending {
		r.mu.Unlock()
		select {
		case r.dispatchSignal <- struct{}{}:
		default:
		}
		return
	}
	r.active = next
	r.mu.Unlock()

	r.writeStdout(fmt.Sprintf("REQUEST:%s:%s:%s\n", next.id, next.wireMode, next.wireArg))
}

func (r *Relay) readStdinLoop(ctx context.Context) {
	scanner := bufio.NewScanner(r.opts.In)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "NOTIFY:design:") {
			newDesign := strings.TrimSpace(strings.TrimPrefix(line, "NOTIFY:design:"))
			r.mu.Lock()
			r.designPath = newDesign
			r.mu.Unlock()
			_ = r.writeRegistry()
			continue
		}
		if strings.HasPrefix(line, "RESPONSE:") {
			parts := strings.SplitN(line, ":", 4)
			if len(parts) < 4 {
				continue
			}
			r.resolveReply(parts[1], parts[2] == "OK", parts[3])
			continue
		}
		if strings.HasPrefix(line, "RESPONSE_FILE:") {
			parts := strings.SplitN(line, ":", 4)
			if len(parts) < 4 {
				continue
			}
			filePath := strings.TrimSpace(parts[3])
			raw, err := os.ReadFile(filePath)
			_ = os.Remove(filePath)
			if err != nil {
				r.resolveReply(parts[1], false, fmt.Sprintf("failed to read response file %s: %v", filePath, err))
			} else {
				r.resolveReply(parts[1], parts[2] == "OK", string(raw))
			}
			continue
		}
	}
}

func (r *Relay) resolveReply(reqID string, ok bool, payload string) {
	r.mu.Lock()
	p := r.pendingByID[reqID]
	delete(r.pendingByID, reqID)
	if r.active != nil && r.active.id == reqID {
		r.active = nil
	}
	r.mu.Unlock()

	if p != nil {
		rep := relayReply{ok: ok}
		if ok {
			rep.payload = payload
		} else {
			rep.errMsg = payload
		}
		select {
		case p.respCh <- rep:
		default:
		}
	}
	select {
	case r.dispatchSignal <- struct{}{}:
	default:
	}
}

func buildAllegroInspectSkill(scope string, limit int) (string, error) {
	switch scope {
	case "board":
		return `let((d units ext layers comps nets drcs)
d = axlDBGetDesign()
units = axlDBGetDesignUnits()
ext = axlDBGetExtents(d nil)
layers = axlGetParam("paramLayerGroup:ETCH")->groupMembers
comps = d->components
nets = d->nets
drcs = d->drcs
sprintf(nil "design=%s\nunits=%L\nextents=%L\netchLayers=%d\ncomponents=%d\nnets=%d\ndrcs=%d"
    or(axlCurrentDesign() "unnamed.brd") units ext length(layers) length(comps) length(nets) length(drcs))
)`, nil
	case "layers":
		return `let((layers out)
layers = axlGetParam("paramLayerGroup:ETCH")->groupMembers
out = mapcar(lambda((l) sprintf(nil "%s" l)) layers)
buildString(out "\n")
)`, nil
	case "components":
		return fmt.Sprintf(`let((d comps out n)
d = axlDBGetDesign()
comps = d->components
out = nil
n = 0
foreach(c comps
    when(n < %d
        out = cons(sprintf(nil "%%s | pkg=%%s | placed=%%L" or(c->name "") or(c->package "") (c->symbol != nil)) out)
        n = n + 1
    )
)
sprintf(nil "total=%%d shown=%%d\n%%s" length(comps) n buildString(reverse(out) "\n"))
)`, limit), nil
	case "nets":
		return fmt.Sprintf(`let((d nets out n)
d = axlDBGetDesign()
nets = d->nets
out = nil
n = 0
foreach(nt nets
    when(n < %d
        out = cons(sprintf(nil "%%s | pins=%%d" or(nt->name "") length(nt->branches)) out)
        n = n + 1
    )
)
sprintf(nil "total=%%d shown=%%d\n%%s" length(nets) n buildString(reverse(out) "\n"))
)`, limit), nil
	case "selection":
		return `let((sel out)
sel = axlGetSelSet()
out = mapcar(lambda((o) sprintf(nil "type=%s name=%L xy=%L" or(o->objType "") o->name o->xy)) sel)
sprintf(nil "count=%d\n%s" length(sel) buildString(out "\n"))
)`, nil
	case "drc":
		return fmt.Sprintf(`let((d drcs out n)
d = axlDBGetDesign()
drcs = d->drcs
out = nil
n = 0
foreach(e drcs
    when(n < %d
        out = cons(sprintf(nil "%%s | layer=%%L | xy=%%L" or(e->name "") e->layer e->xy) out)
        n = n + 1
    )
)
sprintf(nil "total=%%d shown=%%d\n%%s" length(drcs) n buildString(reverse(out) "\n"))
)`, limit), nil
	default:
		return "", fmt.Errorf("unknown allegro inspect scope %q (supported: board, layers, components, nets, selection, drc)", scope)
	}
}
