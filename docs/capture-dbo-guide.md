# OrCAD Capture Tcl/DBO Engineering Guide (for AI Agents)

Battle-tested patterns verified on OrCAD Capture CIS (SPB 17.2 / 17.4 / 22.1 / 23.1+).

## 1. Standard Safe Edit Workflow

1. Call `cadence_list_instances(app="capture")` to verify the running Capture instance and open `.DSN`.
2. Call `capture_inspect` (`scope="designs"`, `"pages"`, `"page_summary"`, `"parts"`) to inspect target objects and check `isMetric` (`0` = imperial inches, `1` = metric mm).
3. Call `capture_backup_design` to create a timestamped `.DSN` backup on disk before any mutation.
4. Perform edits via `capture_eval_tcl` or `capture_run_script` (always UTF-8 safe). Wrap multi-step logic in a `proc` and **always guard DBO object handles against `"NULL"` / `""`**.
5. Re-inspect or run a read-only verification script (iterating `DboSchematic::NewNetsIter`) to confirm zero mismatches.
6. Call `capture_save_design` — **always save pages with `SavePage` before `DboSession_SaveDesign`**.

## 2. Core DBO Session & Navigation Boilerplate

```tcl
set st [DboState]
set sess $::DboSession_s_pDboSession
DboSession -this $sess

# Helper: safely read any CString output method
proc getCString {obj method} {
    if {$obj eq "" || $obj eq "NULL"} { return "" }
    set cs [DboTclHelper_sMakeCString]
    if {[catch {$obj $method $cs}]} { return "" }
    return [DboTclHelper_sGetConstCharPtr $cs]
}

# Find open design (never rely solely on GetActivePage when Command Window has focus)
set dIter [$sess NewDesignsIter $st]
set design [$dIter NextDesign $st]
delete_DboSessionDesignsIter $dIter

# Iterate schematics and pages
set sIter [$design NewViewsIter $st $::IterDefs_SCHEMATICS]
while {[set v [$sIter NextView $st]] ne "NULL"} {
    set sch [DboViewToDboSchematic $v]
    set pIter [$sch NewPagesIter $st]
    while {[set pg [$pIter NextPage $st]] ne "NULL"} {
        ::BoomFlowMCP::emit "[getCString $sch GetName] / [getCString $pg GetName]"
    }
    delete_DboSchematicPagesIter $pIter
}
delete_DboLibViewsIter $sIter
```

## 3. Common SWIG/DBO Pitfalls & Exact Signatures

| Pitfall | Correct Usage |
| :--- | :--- |
| **Passing `"NULL"` into DBO constructors crashes Capture** (`This application has quit unexpectedly`) | SWIG returns C++ `nullptr` as the Tcl string `"NULL"`. Tcl `catch` **cannot** catch native C++ access violations. Always check `if {$obj eq "" \|\| $obj eq "NULL"}` before calling `$page NewOffPageConnector`, `$page ReplaceInst`, `$page NewWireScalar`, etc. |
| `[$design GetOffPageSymbol ...]` / `[$design GetSymbol ...]` returns `"NULL"` for Design Cache symbols | Do not pass the result unguarded into `NewOffPageConnector`. For wiring/off-pages use native UI `PlaceOffPage`; if you specifically need a `DboOffPageSymbol*`, obtain it from an existing `DboOffPageConnector` (see Section 4). |
| Using raw DBO `NewWireScalar` / `NewOffPageConnector` for wiring edits | Raw DBO constructors are low-level serialization helpers: created wires/off-pages have `GetNet == NULL` (do not attach to pins or merge into `DboSchematicNet`), misaligned `Name` text, and can desync open views. Use Capture's native UI commands `OPage`, `PlaceWire`, `PlaceOffPage`, `PlaceRectangle` instead (see Section 5). |
| Passing inches to `PlaceWire` / `PlaceOffPage` / `PlaceRectangle` on a **metric** page | Check `[$pg GetIsMetric]`: imperial (`0`) uses **inches** (`dbo / 100.0`), metric (`1`) uses **millimeters** (`dbo * 0.254`). Using inches on a metric page shrinks coordinates by 25.4x into the top-left corner. |
| Treating `PlaceOffPage` `(x, y)` as the electrical hotspot | `PlaceOffPage` takes the symbol's **top-left origin**, not its hotspot. Subtract `(0, 10)` DBO units for `OFFPAGELEFT-L` and `(10, 10)` for `OFFPAGELEFT-R` (see Section 5). |
| Calling `GetActivePage` when Command Window has focus fails (`Command Requires SchematicView`) | Acquire `DboDesign` -> `DboSchematic` -> `DboPage` explicitly via session iterators, or call `OPage $schName $pageName` before UI commands. |
| Only calling `DboSession_SaveDesign` leaves modified pages with `IsModified=1` | Always call `[$sch SavePage $pg]` first, then `[DboSession_SaveDesign $sess $design]`, and check `[$st OK]` on both. |
| Calling `[$pin GetNet $st]` -> `GetName` returns `""` on connected pins | Especially on multi-part IC pins, `DboPortInst::GetNet` can return an empty name. Iterate `[$sch NewNetsIter $st]` -> `NewPortInstsIter $st` for authoritative net connectivity (see Section 6). |
| `[$pg GetWireCount $st]` / `GetOffPageConnectorCount` over-reports after deletions | Page counters can include undo-deleted objects until saved; verify live counts by iterating `NewWiresIter` / `NewOffPageConnectorsIter`. |
| Calling `$pg NewGraphicsIter` fails (`Invalid method`) | Use `$pg NewCommentGraphicsIter $st` / `NextCommentGraphic $st` / `delete_DboPageCommentGraphicsIter`. |
| Casting a graphic box with `DboGraphicInstToDboGraphicBoxInst` or calling `$bx GetLineStyle` fails | Exact SWIG cast is `DboGraphicInstanceToDboGraphicBoxInst $g`; read properties via static getter `DboGraphicBoxInst_sGetLineStyle $bx $st` (setters `$bx SetLineStyle` / `$bx SetFillStyle` are instance methods). |
| Passing plain Tcl strings to CString methods | Wrap with `[DboTclHelper_sMakeCString $str]`; extract with `[DboTclHelper_sGetConstCharPtr $cs]`. |
| Using `GetPageWidth` directly as DBO graphic coordinates | Imperial page width `15200` (mils) maps to `1520` DBO drawing units (`width / 10`). |
| Calling `GetPinCount` or `GetSize` without `$st` | Many SWIG bindings require `$st`: `[$pi GetPinCount $st]`, `[$dev GetPinCount $st]`, `[$pkg GetSize $st]`. |
| Calling `NewVectorsIter` directly on `DboLibPart` fails | Call the base-class SWIG function: `[DboGraphicObject_NewVectorsIter $lp $st $::IterDefs_ALL]` and `[DboGraphicObject_SetBoundingBox $lp $rect]`. |
| Reading `CRect` corners (`sGetCRectTopLeftX` does not exist) | Use `set tl [DboTclHelper_sGetCRectTopLeft $r]; set x [DboTclHelper_sGetCPointX $tl]`. |
| Modifying a shared Design Cache package changes **all** instances using it | Clone into distinct cache packages with `[$design CopyPackageAll $origPkg $newNameCs $st]`, edit pins/graphics, call `[$design SavePackageAll $newPkg]`, then swap each instance via `ReplaceInst`. |
| `source file.tcl` on Chinese Windows uses GBK/CP936 | Use `capture_run_script` (calls `source -encoding utf-8`) or `capture_eval_tcl` (UTF-8 Base64 safe). |

## 4. Crash Prevention: Guarding `NULL` DBO Handles & Design Cache Symbols

OrCAD Capture's Tcl DBO API is a thin SWIG C++ wrapper. When a lookup fails, SWIG returns the string `"NULL"` (and sets `[$st OK]` to `0`). Passing `"NULL"` into a C++ constructor or mutator immediately crashes Capture with a native access violation (`This application has quit unexpectedly`) — Tcl `catch` cannot intercept it.

```tcl
# ALWAYS guard handles returned by DBO lookups before passing them to C++ methods
proc assertNotNull {obj label} {
    if {$obj eq "" || $obj eq "NULL"} {
        error "DBO handle is NULL: $label"
    }
    return $obj
}

# Known SPB 17.2+ pitfall:
#   [$design GetOffPageSymbol [DboTclHelper_sMakeCString "OFFPAGELEFT-L"] $st]
# often returns "NULL" ([$st OK] == 0) for symbols stored in the Design Cache!
#
# If you ever need a valid DboOffPageSymbol* handle from Design Cache, extract it
# from an existing placed DboOffPageConnector:
proc getCachedOffPageSymbol {existingOp st} {
    set rawSym [$existingOp GetSymbol $st]
    assertNotNull $rawSym "existingOp GetSymbol"
    set netSym [DboSymbolToDboNetSymbol $rawSym]
    assertNotNull $netSym "DboSymbolToDboNetSymbol"
    set offSym [DboNetSymbolToDboOffPageSymbol $netSym]
    return [assertNotNull $offSym "DboNetSymbolToDboOffPageSymbol"]
}
```

## 5. Placing Wires, Off-Page Connectors & Highlight Boxes (Native UI Commands)

For adding wires, off-page connectors, and review highlight boxes on schematic pages, **use Capture's native User-Action UI commands** rather than raw `NewWireScalar` / `NewOffPageConnector`. Native UI commands automatically create electrical connections, merge into `DboSchematicNet`, position labels cleanly, register Undo entries, and redraw open views:

- `OPage $schName $pageName` — activate the target page
- `PlaceWire $x1 $y1 $x2 $y2`
- `PlaceOffPage $x $y $libPath $symbolName $netName`
- `PlaceRectangle $x1 $y1 $x2 $y2`
- `SelectObject $x $y 0` / `SelectObjectById $id` / `UnSelectAll` / `Delete`

### 5.1 Metric vs. Imperial UI Coordinate Conversion

DBO geometry (`GetOffsetHotSpot`, `GetStartPoint`, `GetLocation`, `GetBoundingBox`) always uses 10-unit grid increments (`1 grid = 10 DBO units`). Native UI commands expect **page display units** based on `[$pg GetIsMetric]`:

- **Imperial (`[$pg GetIsMetric] == 0`)**: inches = `dbo / 100.0` (`1 grid = 0.10 in`)
- **Metric (`[$pg GetIsMetric] == 1`)**: millimeters = `dbo * 0.254` (`1 grid = 2.54 mm`)

```tcl
proc dboToUi {isMetric dboVal} {
    if {$isMetric} {
        return [format "%.4f" [expr {$dboVal * 0.254}]]
    }
    return [format "%.4f" [expr {$dboVal / 100.0}]]
}

# Portable capsym.olb lookup
proc findCapsymLib {} {
    set candidates {}
    if {[info exists ::env(CDSROOT)] && $::env(CDSROOT) ne ""} {
        lappend candidates [file join $::env(CDSROOT) tools capture library capsym.olb]
    }
    set exeDir [file dirname [info nameofexecutable]]
    lappend candidates [file join $exeDir library capsym.olb]
    foreach p $candidates {
        if {[file exists $p]} { return [file nativename $p] }
    }
    error "capsym.olb not found"
}
```

### 5.2 `PlaceOffPage` Top-Left Origin vs. Electrical Hotspot

`PlaceOffPage $x $y ...` positions the symbol's **top-left `loc`**, NOT its electrical connection hotspot:

| Symbol (`capsym.olb`) | Orientation | Hotspot Offset (DBO) | Place Origin to Hit Wire End `(dboX, dboY)` |
| :--- | :--- | :--- | :--- |
| `OFFPAGELEFT-L` | Right-facing (right-side pins, text extends right) | `(0, 10)` | `(dboX, dboY - 10)` |
| `OFFPAGELEFT-R` | Left-facing (left-side pins, text extends left) | `(10, 10)` | `(dboX - 10, dboY - 10)` |

### 5.3 Coloring Newly Placed Objects & Dashed Highlight Boxes

Snapshot existing object IDs via `GetId $st` before calling `Place*`, then style only newly created objects:

```tcl
proc placeHighlightedOffPageAndBox {schName pageName pg st dboX1 dboY1 dboX2 dboY2 symName netName} {
    set isMetric [$pg GetIsMetric]
    set libPath [findCapsymLib]

    # 1. Snapshot existing IDs
    array set oldWires {} ; array set oldOps {} ; array set oldGfx {}
    set it [$pg NewWiresIter $st]
    while {[set o [$it NextWire $st]] ne "NULL"} { set oldWires([$o GetId $st]) 1 }
    delete_DboPageWiresIter $it
    set it [$pg NewOffPageConnectorsIter $st]
    while {[set o [$it NextOffPageConnector $st]] ne "NULL"} { set oldOps([$o GetId $st]) 1 }
    delete_DboPageOffPageConnectorsIter $it
    set it [$pg NewCommentGraphicsIter $st]
    while {[set o [$it NextCommentGraphic $st]] ne "NULL"} { set oldGfx([$o GetId $st]) 1 }
    delete_DboPageCommentGraphicsIter $it

    # 2. Place wire + off-page + highlight box via native UI commands
    OPage $schName $pageName
    PlaceWire [dboToUi $isMetric $dboX1] [dboToUi $isMetric $dboY1] \
              [dboToUi $isMetric $dboX2] [dboToUi $isMetric $dboY2]

    set opDboX [expr {$symName eq "OFFPAGELEFT-R" ? ($dboX2 - 10) : $dboX2}]
    set opDboY [expr {$dboY2 - 10}]
    PlaceOffPage [dboToUi $isMetric $opDboX] [dboToUi $isMetric $opDboY] $libPath $symName $netName

    PlaceRectangle [dboToUi $isMetric [expr {$dboX2 - 15}]] [dboToUi $isMetric [expr {$dboY2 - 15}]] \
                   [dboToUi $isMetric [expr {$dboX2 + 120}]] [dboToUi $isMetric [expr {$dboY2 + 15}]]

    # 3. Color newly created objects bright red ($::DboValue_COLOR8; blue is $::DboValue_COLOR5)
    set it [$pg NewWiresIter $st]
    while {[set o [$it NextWire $st]] ne "NULL"} {
        if {![info exists oldWires([$o GetId $st])]} { $o SetColor $::DboValue_COLOR8 }
    }
    delete_DboPageWiresIter $it

    set it [$pg NewOffPageConnectorsIter $st]
    while {[set o [$it NextOffPageConnector $st]] ne "NULL"} {
        if {![info exists oldOps([$o GetId $st])]} { $o SetColor $::DboValue_COLOR8 }
    }
    delete_DboPageOffPageConnectorsIter $it

    set it [$pg NewCommentGraphicsIter $st]
    while {[set g [$it NextCommentGraphic $st]] ne "NULL"} {
        if {![info exists oldGfx([$g GetId $st])] && [$g GetObjectType] == $::DboBaseObject_GRAPHIC_BOX_INST} {
            set bx [DboGraphicInstanceToDboGraphicBoxInst $g]
            if {$bx ne "NULL" && $bx ne ""} {
                $bx SetColor $::DboValue_COLOR8
                $bx SetLineStyle $::DboValue_DASH_LINE
                $bx SetFillStyle $::DboValue_HOLLOW_FILL
                # Note: read back with static getter: DboGraphicBoxInst_sGetLineStyle $bx $st
            }
        }
    }
    delete_DboPageCommentGraphicsIter $it
    $pg MarkModified
}
```

## 6. Reliable Net Connectivity Inspection & Verification

Do not rely solely on `[$pin GetNet $st]` -> `GetName` when verifying electrical connectivity — on multi-part components it often returns `""`. Instead, traverse the schematic-level `DboSchematicNet` table:

```tcl
proc collectSchematicPinNets {sch st} {
    array set pinToNet {}
    set nIter [$sch NewNetsIter $st]
    while {[set net [$nIter NextNet $st]] ne "NULL"} {
        set netName [getCString $net GetName]
        # Connected component pins
        set pIter [$net NewPortInstsIter $st]
        while {[set pi [$pIter NextPortInst $st]] ne "NULL"} {
            set owner [$pi GetOwner]
            if {$owner eq "NULL" || $owner eq ""} { continue }
            set ref [getCString $owner GetReferenceDesignator]
            set pnum [getCString $pi GetPinNumber]
            set pinToNet(${ref}.${pnum}) $netName
        }
        delete_DboSchematicNetPortInstsIter $pIter

        # Also available on DboSchematicNet:
        #   $net NewOffPageConnectorsIter $st -> NextOffPageConnector $st
        #   $net NewGlobalsIter $st           -> NextGlobal $st
    }
    delete_DboSchematicNetsIter $nIter
    return [array get pinToNet]
}
```

## 7. Cloning a Design Cache Package, Editing Pins & Replacing an Instance

```tcl
# 1. Clone package in Design Cache (keeps DSN 100% self-contained)
set newPkg [$design CopyPackageAll $origPkg [DboTclHelper_sMakeCString "MY_PKG_J1"] $st]

# 2. Read Device pin-position -> pin-number map
set dIter [$newPkg NewDevicesIter $st]
set dev [$dIter NextDevice $st]
delete_DboPackageDevicesIter $dIter

set lpIter [$newPkg NewPartsIter $st]
set lp [$lpIter NextPart $st]
delete_DboPackagePartsIter $lpIter

# 3. Resize rectangle box inside LibPart if pin names became wider
set vIter [DboGraphicObject_NewVectorsIter $lp $st $::IterDefs_ALL]
while {[set v [$vIter NextVector $st]] ne "NULL"} {
    if {![catch {set bx [DboVectorToDboBox $v]}] && $bx ne "NULL"} {
        $bx SetLowerRight [DboTclHelper_sMakeCPoint 1200 550]
    }
}
catch {delete_DboGraphicObjectVectorsIter $vIter}
DboGraphicObject_SetBoundingBox $lp [DboTclHelper_sMakeCRect 0 0 1200 550]

# 4. Rename pins (and shift right-side pins to new box width)
set spIter [$lp NewPinsIter $st]
while {[set sp [$spIter NextPin $st]] ne "NULL"} {
    set pos [$sp GetPinPosition $st]
    set cs [DboTclHelper_sMakeCString]
    $dev GetPinNumber $pos $cs
    set pinNum [DboTclHelper_sGetConstCharPtr $cs]
    # $sp SetPinName [DboTclHelper_sMakeCString $newName]
}
catch {delete_DboSymbolPinsIter $spIter}

# 5. Save package in Design Cache
$lp MarkModified; $dev MarkModified; $newPkg MarkModified
set saveSt [$design SavePackageAll $newPkg]

# 6. Replace placed instance while preserving RefDes & user properties
set oldPlaced [DboPartInstToDboPlacedInst $oldPi]
set newInst [$page ReplaceInst $oldPlaced [DboTclHelper_sMakeCString "MY_PKG_J1"] $lp $dev $st 1 1 1 1]
$page MarkModified
```

## 8. Logging & Tcl Execution Hygiene

Inside `capture_eval_tcl` or `capture_run_script`:
- Both the last expression value and top-level `return $val` are returned as `result` (bridge v0.1.1+).
- Call `::BoomFlowMCP::emit "message"` to append progress lines returned in `output`.
- **Wrap multi-step scripts in a `proc`**: `capture_eval_tcl` runs in global scope (`uplevel #0`), so top-level variables/arrays persist across calls and can cause stale-state bugs if not isolated.
- **No quotes inside Tcl array keys**: write `set map(${ref}.${pin}) $val`, **not** `set map("${ref}.${pin}") $val` (Tcl treats quotes inside `(...)` as literal key characters).
- **Brace variables before literal parentheses**: write `${obj}(${name})`, **not** `$obj($name)` (Tcl parses `$obj(...)` as an array element lookup).
