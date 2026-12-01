# Cadence Allegro PCB Editor SKILL Engineering Guide (for AI Agents)

Battle-tested SKILL patterns for Cadence Allegro PCB Editor (SPB 16.6 / 17.2 / 17.4 / 22.1 / 23.1+).

## 1. Standard Safe Edit Workflow

1. Call `cadence_list_instances(app="allegro")` to verify the running Allegro instance and open `.brd`.
2. Call `allegro_inspect` (`scope="board"`, `"layers"`, `"components"`, `"nets"`, `"selection"`, `"drc"`).
3. Call `allegro_backup_board` to create a timestamped `.brd` backup before modifying the layout.
4. Execute SKILL automation via `allegro_eval_skill` or `allegro_load_script`.
5. Re-inspect to verify edits, then call `allegro_save_board`.

## 2. How Multi-line SKILL & Return Values Work in `boomflow-cadence-mcp`

- Single-line expressions (`axlVersion('version)`) are evaluated directly via `evalstring`.
- Multi-line scripts are automatically wrapped in `bfmcp_eval_result = progn( ... )` and executed via a temporary `.il` file, so you can freely use `let`, `foreach`, `sprintf`, comments, and multi-line logic without escaping issues.
- Large or multi-line return values are automatically transferred via a temporary response file (zero IPC truncation).
- The value of the last expression inside your script is formatted via `sprintf(nil "%L" result)` and returned to the MCP tool caller.

## 3. Common Read-Only Inspection Snippets

### Board Metadata & Units
```skill
let((d)
    d = axlDBGetDesign()
    sprintf(nil "design=%s units=%L extents=%L"
        axlCurrentDesign()
        axlDBGetDesignUnits()
        axlDBGetExtents(d nil))
)
```

### Find Components by RefDes Pattern
```skill
let((d hits)
    d = axlDBGetDesign()
    hits = nil
    foreach(c d->components
        when(rexMatchp("^J[0-9]+" or(c->name ""))
            hits = cons(sprintf(nil "%s pkg=%s xy=%L rot=%L mirror=%L"
                c->name or(c->package "") c->symbol->xy c->symbol->rotation c->symbol->isMirrored) hits)
        )
    )
    buildString(reverse(hits) "\n")
)
```

### Inspect Selected Objects
```skill
let((sel)
    sel = axlGetSelSet()
    buildString(
        mapcar(lambda((o) sprintf(nil "type=%s name=%L layer=%L xy=%L" o->objType o->name o->layer o->xy)) sel)
        "\n"
    )
)
```

## 4. Safe Mutation Guidelines

- **Always wrap mutations cleanly** and avoid triggering modal UI dialogs (blocking modals freeze the UI thread until manually dismissed).
- Use `axlClearSelSet()` before programmatic selection changes, and `axlVisibleUpdate(t)` if changing layer visibility.
- When moving/rotating text or symbols, prefer `axlTransformObject(obj ?move list(dx dy))` or `axlDBRefreshId(nil)` after batch changes.
- Always check `axlDBGetDesignUnits()` before computing coordinates (`mils` vs `millimeters`).
- In Allegro Command Window, you can check or restart the bridge anytime with:
  - `bfmcp_status`
  - `bfmcp_restart`
  - `bfmcp_stop`
