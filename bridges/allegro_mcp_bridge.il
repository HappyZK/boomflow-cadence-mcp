; ==============================================================================
; boomflow-cadence-mcp — Universal Allegro PCB Editor SKILL Bridge
; ==============================================================================
; Auto-load via allegro.ilinit:
;   load("C:/Users/<user>/AppData/Local/boomflow-cadence-mcp/bridges/allegro_mcp_bridge.il")
;
; Architecture:
;   - Spawns `boomflow-cadence-mcp.exe relay --app allegro` via ipcBeginProcess.
;   - Zero Node.js or Python dependency (uses the same Go binary as the MCP server).
;   - Executes arbitrary SKILL expressions & multi-line scripts safely on the
;     Allegro UI timer thread with full errset protection and lockup recovery.
;   - Uses isolated `bfmcp_*` symbols so it never conflicts with other SKILL tools.
; ==============================================================================

unless(boundp('bfmcp_state)
    defvar(bfmcp_state ncons(nil))
)
unless(boundp('bfmcp_verbose)
    defvar(bfmcp_verbose nil)
)
unless(boundp('bfmcp_eval_result)
    defvar(bfmcp_eval_result nil)
)

procedure( bfmcp_log(fmt @optional a b c d)
    when(bfmcp_verbose
        if(a == nil then printf(fmt) else printf(fmt a b c d))
    )
)

procedure( bfmcp_log_always(fmt @optional a b c d)
    if(a == nil then printf(fmt) else printf(fmt a b c d))
)

procedure( bfmcp_norm_path(p)
    if(p && stringp(p) then
        axlOSSlash(p)
    else
        ""
    )
)

procedure( bfmcp_home_dir()
let((h)
    h = getShellEnvVar("BOOMFLOW_CADENCE_MCP_HOME")
    when(!h || h == ""
        h = getShellEnvVar("LOCALAPPDATA")
        when(h && h != ""
            h = strcat(bfmcp_norm_path(h) "/boomflow-cadence-mcp")
        )
    )
    when(!h || h == ""
        h = getShellEnvVar("TEMP")
        when(h && h != ""
            h = strcat(bfmcp_norm_path(h) "/boomflow-cadence-mcp")
        )
    )
    when(!h || h == ""
        h = "/tmp/boomflow-cadence-mcp"
    )
    bfmcp_norm_path(h)
)
)

procedure( bfmcp_tmp_dir()
let((d)
    d = strcat(bfmcp_home_dir() "/tmp")
    unless(isDir(d)
        createDirHier(d)
    )
    d
)
)

procedure( bfmcp_resolve_binary()
let((cand envBin homeBin)
    cand = nil
    when(boundp('bfmcp_binary_path) && stringp(bfmcp_binary_path) && isFile(bfmcp_binary_path)
        cand = bfmcp_norm_path(bfmcp_binary_path)
    )
    unless(cand
        envBin = getShellEnvVar("BOOMFLOW_CADENCE_MCP_BIN")
        when(envBin && envBin != "" && isFile(envBin)
            cand = bfmcp_norm_path(envBin)
        )
    )
    unless(cand
        homeBin = strcat(bfmcp_home_dir() "/bin/boomflow-cadence-mcp.exe")
        when(isFile(homeBin)
            cand = homeBin
        )
    )
    unless(cand
        cand = "boomflow-cadence-mcp.exe"
    )
    cand
)
)

procedure( bfmcp_current_design_path()
let((name dir full)
    name = nil
    errset(name = axlCurrentDesign() t)
    if(!name || name == "" then
        "unnamed.brd"
    else
        dir = nil
        errset(dir = getWorkingDir() t)
        if(dir && dir != "" && !rexMatchp("[/\\\\:]" name) then
            full = strcat(bfmcp_norm_path(dir) "/" name)
            unless(rexMatchp("\\.[bB][rR][dD]$" full)
                full = strcat(full ".brd")
            )
            full
        else
            bfmcp_norm_path(name)
        )
    )
)
)

procedure( bfmcp_allegro_version()
let((v)
    v = ""
    errset(v = sprintf(nil "%L" axlVersion('version)) t)
    v
)
)

procedure( bfmcp_extract_line(a b c)
let((msg)
    msg = cond(
        (stringp(b) b)
        (stringp(a) a)
        (stringp(c) c)
        (t nil)
    )
    msg
)
)

procedure( bfmcp_reset_state()
    when(boundp('bfmcp_state)
        bfmcp_state->Processing = nil
        bfmcp_state->Queue = nil
    )
)

procedure( bfmcp_send_response(cid reqId kind payload)
let((clean hasNl respFile fh line)
    clean = if(stringp(payload) then payload else sprintf(nil "%L" payload))
    hasNl = or(rexMatchp("\n" clean) rexMatchp("\r" clean))
    if(hasNl || strlen(clean) > 1500 then
        respFile = strcat(bfmcp_tmp_dir() "/resp-" reqId ".txt")
        fh = outfile(respFile "w")
        if(fh then
            fprintf(fh "%s" clean)
            close(fh)
            line = sprintf(nil "RESPONSE_FILE:%s:%s:%s\n" reqId kind respFile)
        else
            clean = buildString(parseString(clean "\r\n") " ")
            line = sprintf(nil "RESPONSE:%s:%s:%s\n" reqId kind clean)
        )
    else
        line = sprintf(nil "RESPONSE:%s:%s:%s\n" reqId kind clean)
    )
    errset(ipcWriteProcess(cid line) t)
)
)

procedure( bfmcp_format_errset()
let((e)
    e = errset.errset
    if(e then
        sprintf(nil "%L" e)
    else
        "SKILL evaluation failed"
    )
)
)

procedure( bfmcp_execute_request(req)
let((reqId mode payload cid ret valStr errMsg)
    reqId = car(req)
    mode = cadr(req)
    payload = caddr(req)
    cid = bfmcp_state->RelayCid
    when(cid
        bfmcp_eval_result = nil
        cond(
            (mode == "EVAL"
                ret = errset(evalstring(payload) t)
                if(ret then
                    valStr = sprintf(nil "%L" car(ret))
                    bfmcp_send_response(cid reqId "OK" valStr)
                else
                    errMsg = bfmcp_format_errset()
                    bfmcp_send_response(cid reqId "ERR" errMsg)
                )
            )
            (mode == "LOAD_EVAL"
                ret = errset(load(payload) t)
                if(ret then
                    valStr = sprintf(nil "%L" bfmcp_eval_result)
                    bfmcp_send_response(cid reqId "OK" valStr)
                else
                    errMsg = bfmcp_format_errset()
                    bfmcp_send_response(cid reqId "ERR" errMsg)
                )
            )
            (mode == "LOAD_FILE"
                if(isFile(payload) then
                    ret = errset(load(payload) t)
                    if(ret then
                        valStr = if(bfmcp_eval_result != nil then
                            sprintf(nil "%L" bfmcp_eval_result)
                        else
                            sprintf(nil "%L" car(ret))
                        )
                        bfmcp_send_response(cid reqId "OK" valStr)
                    else
                        errMsg = bfmcp_format_errset()
                        bfmcp_send_response(cid reqId "ERR" errMsg)
                    )
                else
                    bfmcp_send_response(cid reqId "ERR" strcat("SKILL file not found: " payload))
                )
            )
            (t
                bfmcp_send_response(cid reqId "ERR" strcat("Unknown relay request mode: " mode))
            )
        )
        bfmcp_eval_result = nil
    )
)
)

procedure( bfmcp_drain_queue()
prog((req ret)
    unless(boundp('bfmcp_state) return(nil))
    when(bfmcp_state->Processing return(nil))
    bfmcp_state->Processing = t
    ret = errset(
        while(bfmcp_state->Queue
            req = car(bfmcp_state->Queue)
            bfmcp_state->Queue = cdr(bfmcp_state->Queue)
            bfmcp_execute_request(req)
        )
    t)
    unless(ret
        bfmcp_log_always(">>BoomFlow Cadence MCP: drain loop error, resetting queue.\n")
        bfmcp_state->Queue = nil
    )
    bfmcp_state->Processing = nil
    t
)
)

procedure( bfmcp_drain_cb(@optional window timerId elapsedTime)
    when(boundp('bfmcp_state)
        bfmcp_state->DrainTimerId = nil
        bfmcp_drain_queue()
    )
)

procedure( bfmcp_schedule_drain()
    when(boundp('bfmcp_state)
        unless(bfmcp_state->DrainTimerId
            bfmcp_state->DrainTimerId = axlUIWTimerAdd(nil 10 t 'bfmcp_drain_cb)
        )
    )
)

procedure( bfmcp_push_design_cb(@optional window timerId elapsedTime)
let((cid designPath)
    when(boundp('bfmcp_state)
        cid = bfmcp_state->RelayCid
        when(cid
            designPath = bfmcp_current_design_path()
            errset(ipcWriteProcess(cid sprintf(nil "NOTIFY:design:%s\n" designPath)) t)
        )
    )
)
)

procedure( bfmcp_handle_stdout_line(line)
let((tokens reqId mode payload port)
    when(line && line != ""
        cond(
            (rexMatchp("^READY:" line)
                tokens = parseString(line ":")
                when(length(tokens) >= 2
                    port = atoi(cadr(tokens))
                    bfmcp_state->Port = port
                    bfmcp_log_always(">>BoomFlow Cadence MCP: Allegro bridge ready on 127.0.0.1:%d\n" port)
                    axlUIWTimerAdd(nil 2000 nil 'bfmcp_push_design_cb)
                )
            )
            (rexMatchp("^REQUEST:" line)
                tokens = parseString(line ":")
                when(length(tokens) >= 4
                    reqId = cadr(tokens)
                    mode = caddr(tokens)
                    payload = buildString(cdddr(tokens) ":")
                    bfmcp_state->Queue = append1(bfmcp_state->Queue list(reqId mode payload))
                    bfmcp_log(">>BoomFlow Cadence MCP: queued %s (%s)\n" reqId mode)
                    bfmcp_schedule_drain()
                )
            )
        )
    )
)
)

procedure( bfmcp_on_stdout(@optional a b c)
let((raw lines)
    raw = bfmcp_extract_line(a b c)
    when(raw && raw != ""
        ; Accumulate partial chunks until newline
        bfmcp_state->StdoutBuf = strcat(or(bfmcp_state->StdoutBuf "") raw)
        while(rexMatchp("\n" bfmcp_state->StdoutBuf)
            lines = parseString(bfmcp_state->StdoutBuf "\n")
            if(rexMatchp("\n$" bfmcp_state->StdoutBuf) then
                bfmcp_state->StdoutBuf = ""
                foreach(ln lines
                    ln = car(parseString(ln "\r"))
                    when(ln && ln != ""
                        bfmcp_handle_stdout_line(ln)
                    )
                )
            else
                bfmcp_state->StdoutBuf = car(last(lines))
                foreach(ln reverse(cdr(reverse(lines)))
                    ln = car(parseString(ln "\r"))
                    when(ln && ln != ""
                        bfmcp_handle_stdout_line(ln)
                    )
                )
            )
        )
    )
)
)

procedure( bfmcp_on_stderr(@optional a b c)
let((raw)
    raw = bfmcp_extract_line(a b c)
    when(raw && raw != ""
        when(bfmcp_verbose || rexMatchp("error|fail|fatal" lowerCase(raw))
            bfmcp_log_always(">>BoomFlow Cadence MCP relay: %s\n" raw)
        )
    )
)
)

procedure( bfmcp_restart_cb(@optional window timerId elapsedTime)
    when(boundp('bfmcp_state)
        bfmcp_state->RestartTimerId = nil
        unless(bfmcp_start()
            bfmcp_state->RestartTimerId = axlUIWTimerAdd(nil 2000 t 'bfmcp_restart_cb)
        )
    )
)

procedure( bfmcp_on_exit(@optional a b c)
    when(boundp('bfmcp_state)
        bfmcp_state->RelayCid = nil
        bfmcp_state->Port = nil
        bfmcp_state->StdoutBuf = ""
        bfmcp_reset_state()
        unless(bfmcp_state->Stopping || bfmcp_state->RestartTimerId
            bfmcp_state->RestartTimerId = axlUIWTimerAdd(nil 1000 t 'bfmcp_restart_cb)
        )
    )
    bfmcp_log_always(">>BoomFlow Cadence MCP: Allegro relay exited.\n")
)

procedure( bfmcp_is_alive()
let((cid alive)
    cid = bfmcp_state->RelayCid
    alive = nil
    when(cid && isCallable('ipcIsAliveProcess)
        errset(alive = ipcIsAliveProcess(cid) t)
    )
    alive
)
)

procedure( bfmcp_stop()
    when(boundp('bfmcp_state)
        bfmcp_state->Stopping = t
        when(bfmcp_state->RelayCid && isCallable('ipcKillProcess)
            errset(ipcKillProcess(bfmcp_state->RelayCid) t)
        )
        bfmcp_state->RelayCid = nil
        bfmcp_state->Port = nil
        bfmcp_reset_state()
        bfmcp_log_always(">>BoomFlow Cadence MCP: Allegro bridge stopped.\n")
    )
    t
)

procedure( bfmcp_start()
prog((binPath designPath ver cmdLine ret cid)
    unless(boundp('bfmcp_state)
        defvar(bfmcp_state ncons(nil))
    )
    when(bfmcp_is_alive()
        return(t)
    )
    unless(isCallable('ipcBeginProcess)
        bfmcp_log_always(">>BoomFlow Cadence MCP: ipcBeginProcess unavailable.\n")
        return(nil)
    )
    bfmcp_state->Stopping = nil
    bfmcp_state->StdoutBuf = ""
    bfmcp_reset_state()
    binPath = bfmcp_resolve_binary()
    designPath = bfmcp_current_design_path()
    ver = bfmcp_allegro_version()
    cmdLine = sprintf(nil "\"%s\" relay --app allegro --design \"%s\" --cadence-version \"%s\"" binPath designPath ver)

    ret = errset(ipcBeginProcess(cmdLine "" "bfmcp_on_stdout" "bfmcp_on_stderr" "bfmcp_on_exit") t)
    unless(ret
        ret = errset(ipcBeginProcess(cmdLine "" 'bfmcp_on_stdout 'bfmcp_on_stderr 'bfmcp_on_exit) t)
    )
    cid = if(ret then car(ret) else nil)
    bfmcp_state->RelayCid = cid
    if(cid then
        bfmcp_state->RestartTimerId = nil
        return(t)
    else
        bfmcp_log_always(">>BoomFlow Cadence MCP: failed to spawn relay: %s\n" cmdLine)
        return(nil)
    )
)
)

procedure( bfmcp_status_cmd()
    if(bfmcp_is_alive() then
        bfmcp_log_always(">>BoomFlow Cadence MCP: running on 127.0.0.1:%L (design=%s)\n" bfmcp_state->Port bfmcp_current_design_path())
    else
        bfmcp_log_always(">>BoomFlow Cadence MCP: NOT running. Run 'bfmcp_restart' to start.\n")
    )
    t
)

procedure( bfmcp_restart_cmd()
    bfmcp_stop()
    bfmcp_start()
)

axlCmdRegister("bfmcp_status" 'bfmcp_status_cmd ?cmdType "general")
axlCmdRegister("bfmcp_restart" 'bfmcp_restart_cmd ?cmdType "general")
axlCmdRegister("bfmcp_stop" 'bfmcp_stop ?cmdType "general")

bfmcp_start()
