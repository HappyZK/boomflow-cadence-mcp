# Example: List all parts with >= 20 pins across all schematic pages in OrCAD Capture
# Run via MCP tool: capture_run_script(path=".../examples/capture_list_parts.tcl")

set st [DboState]
set sess $::DboSession_s_pDboSession
DboSession -this $sess

proc _cs {obj method} {
    set cs [DboTclHelper_sMakeCString]
    if {[catch {$obj $method $cs}]} { return "" }
    return [DboTclHelper_sGetConstCharPtr $cs]
}

set dIter [$sess NewDesignsIter $st]
set design [$dIter NextDesign $st]
delete_DboSessionDesignsIter $dIter
if {$design eq "NULL"} { error "No open design" }

set count 0
set sIter [$design NewViewsIter $st $::IterDefs_SCHEMATICS]
while {[set v [$sIter NextView $st]] ne "NULL"} {
    set sch [DboViewToDboSchematic $v]
    set pIter [$sch NewPagesIter $st]
    while {[set pg [$pIter NextPage $st]] ne "NULL"} {
        set pName [_cs $pg GetName]
        set piIter [$pg NewPartInstsIter $st]
        while {[set pi [$piIter NextPartInst $st]] ne "NULL"} {
            set pins [$pi GetPinCount $st]
            if {$pins >= 20} {
                incr count
                ::BoomFlowMCP::emit "$pName | [_cs $pi GetReferenceDesignator] | [_cs $pi GetPartValue] | pins=$pins"
            }
        }
        delete_DboPagePartInstsIter $piIter
    }
    delete_DboSchematicPagesIter $pIter
}
delete_DboLibViewsIter $sIter

set result "Found $count IC/connector parts (>= 20 pins)"
set result
