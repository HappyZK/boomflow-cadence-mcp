; Example: Summarize placed vs unplaced components and DRC count in Allegro PCB Editor
; Run via MCP tool: allegro_load_script(path=".../examples/allegro_board_summary.il")

let((d placed unplaced)
    d = axlDBGetDesign()
    placed = 0
    unplaced = 0
    foreach(c d->components
        if(c->symbol then
            placed = placed + 1
        else
            unplaced = unplaced + 1
        )
    )
    bfmcp_eval_result = sprintf(nil "design=%s placed=%d unplaced=%d nets=%d drcs=%d"
        or(axlCurrentDesign() "unnamed.brd")
        placed
        unplaced
        length(d->nets)
        length(d->drcs)
    )
)
