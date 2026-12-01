# OrCAD Capture Tcl/DBO Engineering Guide (for AI Agents)

Battle-tested patterns verified on OrCAD Capture CIS (SPB 17.2 / 17.4 / 22.1 / 23.1+).

## 1. Standard Safe Edit Workflow

1. Call `cadence_list_instances(app="capture")` to verify the running Capture instance and open `.DSN`.
2. Call `capture_inspect` (`scope="designs"`, `"pages"`, `"page_summary"`, `"parts"`) to inspect target objects.
3. Call `capture_backup_design` to create a timestamped `.DSN` backup on disk before any mutation.
4. Perform edits via `capture_eval_tcl` or `capture_run_script` (always UTF-8 safe).
5. Re-inspect or run a read-only verification script to confirm zero mismatches.
6. Call `capture_save_design` — **always save pages with `SavePage` before `DboSession_SaveDesign`**.

## 2. Core DBO Session & Navigation Boilerplate

```tcl
set st [DboState]
set sess $::DboSession_s_pDboSession
DboSession -this $sess

# Helper: safely read any CString output method
proc getCString {obj method} {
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
| Calling `GetActivePage` when Command Window has focus fails (`Command Requires SchematicView`) | Acquire `DboDesign` -> `DboSchematic` -> `DboPage` explicitly via session iterators. |
| Only calling `DboSession_SaveDesign` leaves modified pages with `IsModified=1` | Always call `[$sch SavePage $pg]` first, then `[DboSession_SaveDesign $sess $design]`, and check `[$st OK]` on both. |
| Passing plain Tcl strings to CString methods | Wrap with `[DboTclHelper_sMakeCString $str]`; extract with `[DboTclHelper_sGetConstCharPtr $cs]`. |
| Using `GetPageWidth` directly as DBO graphic coordinates | Imperial page width `15200` (mils) maps to `1520` DBO drawing units (`width / 10`). |
| Calling `GetPinCount` or `GetSize` without `$st` | Many SWIG bindings require `$st`: `[$pi GetPinCount $st]`, `[$dev GetPinCount $st]`, `[$pkg GetSize $st]`. |
| Calling `NewVectorsIter` directly on `DboLibPart` fails | Call the base-class SWIG function: `[DboGraphicObject_NewVectorsIter $lp $st $::IterDefs_ALL]` and `[DboGraphicObject_SetBoundingBox $lp $rect]`. |
| Reading `CRect` corners (`sGetCRectTopLeftX` does not exist) | Use `set tl [DboTclHelper_sGetCRectTopLeft $r]; set x [DboTclHelper_sGetCPointX $tl]`. |
| Modifying a shared Design Cache package changes **all** instances using it | Clone into distinct cache packages with `[$design CopyPackageAll $origPkg $newNameCs $st]`, edit pins/graphics, call `[$design SavePackageAll $newPkg]`, then swap each instance via `ReplaceInst`. |
| `source file.tcl` on Chinese Windows uses GBK/CP936 | Use `capture_run_script` (calls `source -encoding utf-8`) or `capture_eval_tcl` (UTF-8 Base64 safe). |

## 4. Cloning a Design Cache Package, Editing Pins & Replacing an Instance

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

## 5. Logging Output Back to MCP

Inside `capture_eval_tcl` or `capture_run_script`:
- The return value of the last expression is returned as `result`.
- Call `::BoomFlowMCP::emit "message"` to append progress lines returned in `output`.
