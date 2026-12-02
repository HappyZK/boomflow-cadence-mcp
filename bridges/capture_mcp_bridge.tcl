# ==============================================================================
# boomflow-cadence-mcp — Universal OrCAD Capture Bridge (Pure Tcl, Zero Deps)
# ==============================================================================
# Drop into OrCAD Capture's capAutoLoad folder, or load manually in Capture's
# View -> Command Window:
#   source {C:/path/to/capture_mcp_bridge.tcl}
#
# Architecture:
#   - Binds strictly to 127.0.0.1 on the first free port in [18330..18349].
#   - Generates a random per-session secret token and writes an instance
#     descriptor to %LOCALAPPDATA%/boomflow-cadence-mcp/instances/capture-<pid>.json
#   - Authenticates every TCP client via Challenge + HMAC-SHA256 (or strict
#     per-session token fallback if Tcllib sha256 is not installed).
#   - Exposes universal primitives only: ping, status, inspect, eval_tcl,
#     run_file, save — never needs bridge changes for new AI workflows.
# ==============================================================================

namespace eval ::BoomFlowMCP {
    variable version "0.1.1"
    variable protocolVersion "1"
    if {![info exists started]} { variable started 0 }
    if {![info exists serverSock]} { variable serverSock "" }
    if {![info exists port]} { variable port 0 }
    if {![info exists instanceId]} { variable instanceId "" }
    if {![info exists registryFile]} { variable registryFile "" }
    if {![info exists sessionToken]} { variable sessionToken "" }
    if {![info exists authMode]} { variable authMode "token" }
    variable clientAuth
    if {![info exists clientAuth]} { set clientAuth [dict create] }
    variable outputBuffer {}
    variable portStart 18330
    variable portEnd 18349
    if {[info exists ::env(BOOMFLOW_MCP_CAPTURE_PORT_START)] && [string is integer -strict $::env(BOOMFLOW_MCP_CAPTURE_PORT_START)]} {
        set portStart $::env(BOOMFLOW_MCP_CAPTURE_PORT_START)
    }
    if {[info exists ::env(BOOMFLOW_MCP_CAPTURE_PORT_END)] && [string is integer -strict $::env(BOOMFLOW_MCP_CAPTURE_PORT_END)]} {
        set portEnd $::env(BOOMFLOW_MCP_CAPTURE_PORT_END)
    }
}

proc ::BoomFlowMCP::log {msg} {
    puts "BoomFlow Cadence MCP: $msg"
}

proc ::BoomFlowMCP::emit {msg} {
    variable outputBuffer
    lappend outputBuffer $msg
}

proc ::BoomFlowMCP::jsonEscape {val} {
    set s [string map [list "\\" "\\\\" "\"" "\\\"" "\n" "\\n" "\r" "\\r" "\t" "\\t"] $val]
    regsub -all {[\x00-\x08\x0b\x0c\x0e-\x1f]} $s "" s
    return $s
}

proc ::BoomFlowMCP::jsonStr {val} {
    return "\"[::BoomFlowMCP::jsonEscape $val]\""
}

proc ::BoomFlowMCP::b64EncodeUtf8 {text} {
    set raw [encoding convertto utf-8 $text]
    set encoded [binary encode base64 $raw]
    return [string map [list "\n" "" "\r" ""] $encoded]
}

proc ::BoomFlowMCP::b64DecodeUtf8 {b64} {
    set clean [string map [list "\n" "" "\r" "" " " "" "\t" ""] $b64]
    if {$clean eq ""} { return "" }
    set raw [binary decode base64 $clean]
    return [encoding convertfrom utf-8 $raw]
}

proc ::BoomFlowMCP::randomHex {bytes} {
    # Mix multiple entropy sources to avoid predictable PRNG seeds
    set seed [expr {([clock clicks] ^ [clock microseconds] ^ ([pid] * 2654435761)) & 0x7fffffff}]
    expr {srand($seed)}
    set hex ""
    for {set i 0} {$i < $bytes} {incr i} {
        set r1 [expr {int(rand() * 256)}]
        set r2 [expr {([clock clicks] + $i * 131) & 0xff}]
        append hex [format "%02x" [expr {($r1 ^ $r2) & 0xff}]]
    }
    return $hex
}

proc ::BoomFlowMCP::detectAuthMode {} {
    variable authMode
    if {[catch {package require sha256}] == 0 && [llength [info commands ::sha2::hmac]] > 0} {
        set authMode "hmac-sha256"
    } elseif {[llength [info commands ::sha2::hmac]] > 0} {
        set authMode "hmac-sha256"
    } else {
        set authMode "token"
    }
    return $authMode
}

proc ::BoomFlowMCP::computeHmac {key challenge} {
    if {[llength [info commands ::sha2::hmac]] > 0} {
        return [string tolower [::sha2::hmac -hex -key $key $challenge]]
    }
    return ""
}

proc ::BoomFlowMCP::getInstancesDir {} {
    if {[info exists ::env(BOOMFLOW_CADENCE_MCP_HOME)] && $::env(BOOMFLOW_CADENCE_MCP_HOME) ne ""} {
        set root $::env(BOOMFLOW_CADENCE_MCP_HOME)
    } elseif {[info exists ::env(LOCALAPPDATA)] && $::env(LOCALAPPDATA) ne ""} {
        set root [file join $::env(LOCALAPPDATA) "boomflow-cadence-mcp"]
    } elseif {[info exists ::env(HOME)] && $::env(HOME) ne ""} {
        set root [file join $::env(HOME) ".boomflow-cadence-mcp"]
    } else {
        set root [file join [::BoomFlowMCP::getTempDir] "boomflow-cadence-mcp"]
    }
    set dir [file join $root "instances"]
    catch {file mkdir $dir}
    return [string map {"\\" "/"} $dir]
}

proc ::BoomFlowMCP::getTempDir {} {
    if {[info exists ::env(TEMP)] && $::env(TEMP) ne ""} { return $::env(TEMP) }
    if {[info exists ::env(TMP)] && $::env(TMP) ne ""} { return $::env(TMP) }
    return "/tmp"
}

proc ::BoomFlowMCP::getCString {obj method} {
    if {$obj eq "" || $obj eq "NULL"} { return "" }
    set cs [DboTclHelper_sMakeCString]
    if {[catch {$obj $method $cs}]} { return "" }
    return [DboTclHelper_sGetConstCharPtr $cs]
}

proc ::BoomFlowMCP::getCaptureVersion {} {
    set ver ""
    catch {set ver [GetVersion]}
    if {$ver eq ""} {
        catch {set ver [file tail [file dirname [file dirname [file dirname [info nameofexecutable]]]]]}
    }
    return $ver
}

proc ::BoomFlowMCP::getOpenDesignList {} {
    set result {}
    if {![info exists ::DboSession_s_pDboSession]} { return $result }
    set st [DboState]
    set sess $::DboSession_s_pDboSession
    DboSession -this $sess
    if {[catch {set iter [$sess NewDesignsIter $st]}]} { return $result }
    while {1} {
        set d [$iter NextDesign $st]
        if {$d eq "NULL" || $d eq ""} { break }
        set name [::BoomFlowMCP::getCString $d GetName]
        set mod 0
        catch {set mod [$d IsModified]}
        lappend result [list $name $mod $d]
    }
    catch {delete_DboSessionDesignsIter $iter}
    return $result
}

proc ::BoomFlowMCP::findDesign {designQuery} {
    set designs [::BoomFlowMCP::getOpenDesignList]
    if {[llength $designs] == 0} {
        error "No open design found in OrCAD Capture"
    }
    if {$designQuery eq ""} {
        if {[llength $designs] == 1} {
            return [lindex $designs 0]
        }
        # Prefer active design if available, otherwise return first
        set activeName ""
        catch {
            set sess $::DboSession_s_pDboSession
            DboSession -this $sess
            set ad [$sess GetActiveDesign]
            if {$ad ne "NULL" && $ad ne ""} {
                set activeName [::BoomFlowMCP::getCString $ad GetName]
            }
        }
        if {$activeName ne ""} {
            foreach item $designs {
                if {[string equal -nocase [lindex $item 0] $activeName]} {
                    return $item
                }
            }
        }
        return [lindex $designs 0]
    }
    set normQ [string map {"\\" "/"} [string tolower $designQuery]]
    foreach item $designs {
        set dName [lindex $item 0]
        set normD [string map {"\\" "/"} [string tolower $dName]]
        if {$normD eq $normQ || [file tail $normD] eq $normQ || [string match "*$normQ*" $normD]} {
            return $item
        }
    }
    error "Open design not found matching: $designQuery"
}

proc ::BoomFlowMCP::writeRegistry {} {
    variable registryFile
    variable instanceId
    variable port
    variable sessionToken
    variable authMode
    variable version
    variable protocolVersion

    set dir [::BoomFlowMCP::getInstancesDir]
    set myPid [pid]
    set registryFile [file join $dir "capture-$myPid.json"]
    set designsJson {}
    foreach item [::BoomFlowMCP::getOpenDesignList] {
        lappend designsJson [::BoomFlowMCP::jsonStr [lindex $item 0]]
    }
    set nowSec [clock seconds]
    set json [format "{\"app\":\"capture\",\"pid\":%d,\"port\":%d,\"host\":\"127.0.0.1\",\"instanceId\":%s,\"token\":%s,\"auth\":%s,\"bridgeVersion\":%s,\"protocolVersion\":%s,\"cadenceVersion\":%s,\"designs\":\[%s\],\"updatedAt\":%d}\n" \
        $myPid $port \
        [::BoomFlowMCP::jsonStr $instanceId] \
        [::BoomFlowMCP::jsonStr $sessionToken] \
        [::BoomFlowMCP::jsonStr $authMode] \
        [::BoomFlowMCP::jsonStr $version] \
        [::BoomFlowMCP::jsonStr $protocolVersion] \
        [::BoomFlowMCP::jsonStr [::BoomFlowMCP::getCaptureVersion]] \
        [join $designsJson ","] \
        $nowSec]

    set tmpFile "${registryFile}.tmp"
    if {![catch {
        set fh [open $tmpFile w]
        fconfigure $fh -encoding utf-8 -translation lf
        puts -nonewline $fh $json
        close $fh
        file rename -force $tmpFile $registryFile
    } err]} {
        return 1
    }
    ::BoomFlowMCP::log "warning: failed to write registry $registryFile: $err"
    return 0
}

proc ::BoomFlowMCP::jsonGetString {json key {default ""}} {
    set pat "\"$key\"\[ \\t\\r\\n\]*:\[ \\t\\r\\n\]*\"((?:\[^\"\\\\\]|\\\\.)*)\""
    if {[regexp $pat $json _ raw]} {
        set unesc [string map [list "\\\"" "\"" "\\\\" "\\" "\\n" "\n" "\\r" "\r" "\\t" "\t" "\\/" "/"] $raw]
        return $unesc
    }
    return $default
}

proc ::BoomFlowMCP::jsonGetInt {json key {default 0}} {
    set pat "\"$key\"\[ \\t\\r\\n\]*:\[ \\t\\r\\n\]*(-?\[0-9\]+)"
    if {[regexp $pat $json _ val]} {
        return $val
    }
    return $default
}

proc ::BoomFlowMCP::jsonGetBool {json key {default 0}} {
    set pat "\"$key\"\[ \\t\\r\\n\]*:\[ \\t\\r\\n\]*(true|false|1|0)"
    if {[regexp $pat $json _ val]} {
        if {$val eq "true" || $val eq "1"} { return 1 }
        return 0
    }
    return $default
}

proc ::BoomFlowMCP::buildOk {id resultJson} {
    return "{\"id\":[::BoomFlowMCP::jsonStr $id],\"status\":\"OK\",\"result\":$resultJson}"
}

proc ::BoomFlowMCP::buildErr {id code message {detail ""}} {
    if {$detail ne ""} {
        return "{\"id\":[::BoomFlowMCP::jsonStr $id],\"status\":\"ERROR\",\"error\":[::BoomFlowMCP::jsonStr $code],\"message\":[::BoomFlowMCP::jsonStr $message],\"detail_b64\":[::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $detail]]}"
    }
    return "{\"id\":[::BoomFlowMCP::jsonStr $id],\"status\":\"ERROR\",\"error\":[::BoomFlowMCP::jsonStr $code],\"message\":[::BoomFlowMCP::jsonStr $message]}"
}

proc ::BoomFlowMCP::handlePing {id} {
    variable version
    variable protocolVersion
    variable port
    variable instanceId
    ::BoomFlowMCP::writeRegistry
    set designItems {}
    foreach item [::BoomFlowMCP::getOpenDesignList] {
        lappend designItems [::BoomFlowMCP::jsonStr [lindex $item 0]]
    }
    set res [format "{\"pong\":true,\"app\":\"capture\",\"bridgeVersion\":%s,\"protocolVersion\":%s,\"cadenceVersion\":%s,\"pid\":%d,\"port\":%d,\"instanceId\":%s,\"designs\":\[%s\]}" \
        [::BoomFlowMCP::jsonStr $version] \
        [::BoomFlowMCP::jsonStr $protocolVersion] \
        [::BoomFlowMCP::jsonStr [::BoomFlowMCP::getCaptureVersion]] \
        [pid] $port [::BoomFlowMCP::jsonStr $instanceId] \
        [join $designItems ","]]
    return [::BoomFlowMCP::buildOk $id $res]
}

proc ::BoomFlowMCP::handleInspect {id line} {
    set scope [::BoomFlowMCP::jsonGetString $line "scope" "designs"]
    set designQ [::BoomFlowMCP::b64DecodeUtf8 [::BoomFlowMCP::jsonGetString $line "design_b64" ""]]
    set schQ [::BoomFlowMCP::b64DecodeUtf8 [::BoomFlowMCP::jsonGetString $line "schematic_b64" ""]]
    set pageQ [::BoomFlowMCP::b64DecodeUtf8 [::BoomFlowMCP::jsonGetString $line "page_b64" ""]]
    set refFilter [::BoomFlowMCP::b64DecodeUtf8 [::BoomFlowMCP::jsonGetString $line "ref_filter_b64" ""]]
    set includePins [::BoomFlowMCP::jsonGetBool $line "include_pins" 0]

    set st [DboState]
    set sess $::DboSession_s_pDboSession
    DboSession -this $sess

    if {$scope eq "designs"} {
        set items {}
        foreach dItem [::BoomFlowMCP::getOpenDesignList] {
            lassign $dItem dName dMod dObj
            set schNames {}
            if {![catch {set sIter [$dObj NewViewsIter $st $::IterDefs_SCHEMATICS]}]} {
                while {1} {
                    set v [$sIter NextView $st]
                    if {$v eq "NULL" || $v eq ""} { break }
                    set sch [DboViewToDboSchematic $v]
                    lappend schNames [::BoomFlowMCP::jsonStr [::BoomFlowMCP::getCString $sch GetName]]
                }
                catch {delete_DboLibViewsIter $sIter}
            }
            lappend items [format "{\"name\":%s,\"isModified\":%s,\"schematics\":\[%s\]}" \
                [::BoomFlowMCP::jsonStr $dName] \
                [expr {$dMod ? "true" : "false"}] \
                [join $schNames ","]]
        }
        return [::BoomFlowMCP::buildOk $id [format "{\"scope\":\"designs\",\"designs\":\[%s\]}" [join $items ","]]]
    }

    if {$scope eq "selection"} {
        set selItems {}
        set sel {}
        catch {set sel [GetSelectedObjects]}
        foreach obj $sel {
            set oType "" ; catch {set oType [$obj GetObjectType]}
            set oName [::BoomFlowMCP::getCString $obj GetName]
            set oRef [::BoomFlowMCP::getCString $obj GetReferenceDesignator]
            set oVal [::BoomFlowMCP::getCString $obj GetPartValue]
            lappend selItems [format "{\"handle\":%s,\"type\":%s,\"name\":%s,\"ref\":%s,\"value\":%s}" \
                [::BoomFlowMCP::jsonStr $obj] \
                [::BoomFlowMCP::jsonStr $oType] \
                [::BoomFlowMCP::jsonStr $oName] \
                [::BoomFlowMCP::jsonStr $oRef] \
                [::BoomFlowMCP::jsonStr $oVal]]
        }
        return [::BoomFlowMCP::buildOk $id [format "{\"scope\":\"selection\",\"count\":%d,\"objects\":\[%s\]}" [llength $selItems] [join $selItems ","]]]
    }

    lassign [::BoomFlowMCP::findDesign $designQ] dName dMod dObj

    # Resolve target schematic(s)
    set schList {}
    set sIter [$dObj NewViewsIter $st $::IterDefs_SCHEMATICS]
    while {1} {
        set v [$sIter NextView $st]
        if {$v eq "NULL" || $v eq ""} { break }
        set sch [DboViewToDboSchematic $v]
        set sName [::BoomFlowMCP::getCString $sch GetName]
        if {$schQ eq "" || [string equal -nocase $sName $schQ]} {
            lappend schList [list $sName $sch]
        }
    }
    catch {delete_DboLibViewsIter $sIter}
    if {[llength $schList] == 0} {
        error "Schematic not found: $schQ"
    }

    if {$scope eq "pages"} {
        set pageItems {}
        foreach sItem $schList {
            lassign $sItem sName sch
            set pIter [$sch NewPagesIter $st]
            while {1} {
                set pg [$pIter NextPage $st]
                if {$pg eq "NULL" || $pg eq ""} { break }
                set pName [::BoomFlowMCP::getCString $pg GetName]
                set pMod 0 ; catch {set pMod [$pg IsModified $st]}
                set pW 0 ; catch {set pW [$pg GetPageWidth]}
                set pH 0 ; catch {set pH [$pg GetPageHeight]}
                set pMetric 0 ; catch {set pMetric [$pg GetIsMetric]}
                set pParts 0 ; catch {set pParts [$pg GetPartInstCount $st]}
                set pWires 0 ; catch {set pWires [$pg GetWireCount $st]}
                lappend pageItems [format "{\"schematic\":%s,\"page\":%s,\"isModified\":%s,\"width\":%d,\"height\":%d,\"isMetric\":%d,\"partCount\":%d,\"wireCount\":%d}" \
                    [::BoomFlowMCP::jsonStr $sName] [::BoomFlowMCP::jsonStr $pName] \
                    [expr {$pMod ? "true" : "false"}] $pW $pH $pMetric $pParts $pWires]
            }
            catch {delete_DboSchematicPagesIter $pIter}
        }
        return [::BoomFlowMCP::buildOk $id [format "{\"scope\":\"pages\",\"design\":%s,\"count\":%d,\"pages\":\[%s\]}" \
            [::BoomFlowMCP::jsonStr $dName] [llength $pageItems] [join $pageItems ","]]]
    }

    if {$scope eq "page_summary" || $scope eq "parts"} {
        if {$pageQ eq ""} {
            error "Parameter 'page' is required for scope '$scope'"
        }
        set targetSch "" ; set targetSchName "" ; set targetPage "NULL" ; set targetPageName ""
        foreach sItem $schList {
            lassign $sItem sName sch
            set pIter [$sch NewPagesIter $st]
            while {1} {
                set pg [$pIter NextPage $st]
                if {$pg eq "NULL" || $pg eq ""} { break }
                set pName [::BoomFlowMCP::getCString $pg GetName]
                if {[string equal -nocase $pName $pageQ] || [string match -nocase "*$pageQ*" $pName]} {
                    set targetSch $sch
                    set targetSchName $sName
                    set targetPage $pg
                    set targetPageName $pName
                    break
                }
            }
            catch {delete_DboSchematicPagesIter $pIter}
            if {$targetPage ne "NULL"} { break }
        }
        if {$targetPage eq "NULL"} {
            error "Page not found: $pageQ"
        }

        # Build authoritative schematic-level pin->net lookup when include_pins is requested.
        # In OrCAD Capture (e.g. SPB 17.2+), DboPortInst::GetNet -> GetName frequently returns ""
        # on multi-part IC pins even when electrically connected to a DboSchematicNet.
        array unset pinNetById
        array unset pinNetByRefPin
        if {$includePins} {
            if {![catch {set nIter [$targetSch NewNetsIter $st]}]} {
                while {1} {
                    set sNet [$nIter NextNet $st]
                    if {$sNet eq "NULL" || $sNet eq ""} { break }
                    set sNetName [::BoomFlowMCP::getCString $sNet GetName]
                    if {$sNetName eq ""} { continue }
                    if {![catch {set npIter [$sNet NewPortInstsIter $st]}]} {
                        while {1} {
                            set nPort [$npIter NextPortInst $st]
                            if {$nPort eq "NULL" || $nPort eq ""} { break }
                            set nPortId ""
                            catch {set nPortId [$nPort GetId $st]}
                            if {$nPortId ne ""} {
                                set pinNetById($nPortId) $sNetName
                            }
                            set nOwner ""
                            catch {set nOwner [$nPort GetOwner]}
                            if {$nOwner ne "NULL" && $nOwner ne ""} {
                                set oRef [::BoomFlowMCP::getCString $nOwner GetReferenceDesignator]
                                set oPin [::BoomFlowMCP::getCString $nPort GetPinNumber]
                                if {$oRef ne "" && $oPin ne ""} {
                                    set pinNetByRefPin(${oRef}|${oPin}) $sNetName
                                }
                            }
                        }
                        catch {delete_DboSchematicNetPortInstsIter $npIter}
                    }
                }
                catch {delete_DboSchematicNetsIter $nIter}
            }
        }

        set partItems {}
        set piIter [$targetPage NewPartInstsIter $st]
        while {1} {
            set pi [$piIter NextPartInst $st]
            if {$pi eq "NULL" || $pi eq ""} { break }
            set ref [::BoomFlowMCP::getCString $pi GetReferenceDesignator]
            if {$refFilter ne "" && ![string match -nocase $refFilter $ref]} { continue }
            set val [::BoomFlowMCP::getCString $pi GetPartValue]
            set pCount 0 ; catch {set pCount [$pi GetPinCount $st]}
            set x 0 ; set y 0
            catch {
                set loc [$pi GetLocation $st]
                set x [DboTclHelper_sGetCPointX $loc]
                set y [DboTclHelper_sGetCPointY $loc]
            }
            set srcPkg "" ; set pcbFp ""
            set cs [DboTclHelper_sMakeCString]
            if {![catch {set epSt [$pi GetEffectivePropStringValue [DboTclHelper_sMakeCString "Source Package"] $cs]}] && [$epSt OK]} {
                set srcPkg [DboTclHelper_sGetConstCharPtr $cs]
            }
            set cs2 [DboTclHelper_sMakeCString]
            if {![catch {set epSt2 [$pi GetEffectivePropStringValue [DboTclHelper_sMakeCString "PCB Footprint"] $cs2]}] && [$epSt2 OK]} {
                set pcbFp [DboTclHelper_sGetConstCharPtr $cs2]
            }
            set pinsJson ""
            if {$includePins} {
                set pList {}
                if {![catch {set pinIter [$pi NewPinsIter $st]}]} {
                    while {1} {
                        set pObj [$pinIter NextPin $st]
                        if {$pObj eq "NULL" || $pObj eq ""} { break }
                        set pNum [::BoomFlowMCP::getCString $pObj GetPinNumber]
                        set pName [::BoomFlowMCP::getCString $pObj GetPinName]
                        set netName ""
                        catch {
                            set netObj [$pObj GetNet $st]
                            if {$netObj ne "NULL" && $netObj ne ""} {
                                set netName [::BoomFlowMCP::getCString $netObj GetName]
                            }
                        }
                        if {$netName eq ""} {
                            set pId ""
                            catch {set pId [$pObj GetId $st]}
                            if {$pId ne "" && [info exists pinNetById($pId)]} {
                                set netName $pinNetById($pId)
                            } elseif {[info exists pinNetByRefPin(${ref}|${pNum})]} {
                                set netName $pinNetByRefPin(${ref}|${pNum})
                            }
                        }
                        lappend pList [format "{\"number\":%s,\"name\":%s,\"net\":%s}" \
                            [::BoomFlowMCP::jsonStr $pNum] [::BoomFlowMCP::jsonStr $pName] [::BoomFlowMCP::jsonStr $netName]]
                    }
                    catch {delete_DboPartInstPinsIter $pinIter}
                }
                set pinsJson ",\"pins\":\[[join $pList ","]\]"
            }
            lappend partItems [format "{\"ref\":%s,\"value\":%s,\"sourcePackage\":%s,\"pcbFootprint\":%s,\"pinCount\":%d,\"x\":%d,\"y\":%d%s}" \
                [::BoomFlowMCP::jsonStr $ref] [::BoomFlowMCP::jsonStr $val] \
                [::BoomFlowMCP::jsonStr $srcPkg] [::BoomFlowMCP::jsonStr $pcbFp] \
                $pCount $x $y $pinsJson]
        }
        catch {delete_DboPagePartInstsIter $piIter}

        set pW 0 ; catch {set pW [$targetPage GetPageWidth]}
        set pH 0 ; catch {set pH [$targetPage GetPageHeight]}
        set pMetric 0 ; catch {set pMetric [$targetPage GetIsMetric]}
        set pWires 0 ; catch {set pWires [$targetPage GetWireCount $st]}
        set pMod 0 ; catch {set pMod [$targetPage IsModified $st]}
        return [::BoomFlowMCP::buildOk $id [format "{\"scope\":%s,\"design\":%s,\"schematic\":%s,\"page\":%s,\"isModified\":%s,\"width\":%d,\"height\":%d,\"isMetric\":%d,\"wireCount\":%d,\"partCount\":%d,\"parts\":\[%s\]}" \
            [::BoomFlowMCP::jsonStr $scope] [::BoomFlowMCP::jsonStr $dName] \
            [::BoomFlowMCP::jsonStr $targetSchName] [::BoomFlowMCP::jsonStr $targetPageName] \
            [expr {$pMod ? "true" : "false"}] $pW $pH $pMetric $pWires [llength $partItems] [join $partItems ","]]]
    }

    error "Unknown inspect scope: $scope"
}

proc ::BoomFlowMCP::handleEvalTcl {id line} {
    variable outputBuffer
    set codeB64 [::BoomFlowMCP::jsonGetString $line "code_b64" ""]
    if {$codeB64 eq ""} {
        return [::BoomFlowMCP::buildErr $id "INVALID_PARAMS" "Missing code_b64"]
    }
    set code [::BoomFlowMCP::b64DecodeUtf8 $codeB64]
    set outputBuffer {}
    set ::errorInfo ""
    set rc [catch {uplevel #0 $code} value]
    set outText [join $outputBuffer "\n"]
    set outputBuffer {}
    # Treat both TCL_OK (0) and TCL_RETURN (2, from top-level `return $val`) as success
    if {$rc != 0 && $rc != 2} {
        set errInfo ""
        if {[info exists ::errorInfo]} { set errInfo $::errorInfo }
        set res [format "{\"ok\":false,\"error_b64\":%s,\"errorInfo_b64\":%s,\"output_b64\":%s}" \
            [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $value]] \
            [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $errInfo]] \
            [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $outText]]]
        return [::BoomFlowMCP::buildOk $id $res]
    }
    set res [format "{\"ok\":true,\"result_b64\":%s,\"output_b64\":%s}" \
        [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $value]] \
        [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $outText]]]
    return [::BoomFlowMCP::buildOk $id $res]
}

proc ::BoomFlowMCP::handleRunFile {id line} {
    variable outputBuffer
    set pathB64 [::BoomFlowMCP::jsonGetString $line "path_b64" ""]
    if {$pathB64 eq ""} {
        return [::BoomFlowMCP::buildErr $id "INVALID_PARAMS" "Missing path_b64"]
    }
    set filePath [string map {"\\" "/"} [::BoomFlowMCP::b64DecodeUtf8 $pathB64]]
    if {![file exists $filePath]} {
        return [::BoomFlowMCP::buildErr $id "FILE_NOT_FOUND" "Script file not found: $filePath"]
    }
    set outputBuffer {}
    set ::errorInfo ""
    set rc [catch {uplevel #0 [list source -encoding utf-8 $filePath]} value]
    set outText [join $outputBuffer "\n"]
    set outputBuffer {}
    if {$rc != 0 && $rc != 2} {
        set errInfo ""
        if {[info exists ::errorInfo]} { set errInfo $::errorInfo }
        set res [format "{\"ok\":false,\"path\":%s,\"error_b64\":%s,\"errorInfo_b64\":%s,\"output_b64\":%s}" \
            [::BoomFlowMCP::jsonStr $filePath] \
            [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $value]] \
            [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $errInfo]] \
            [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $outText]]]
        return [::BoomFlowMCP::buildOk $id $res]
    }
    set res [format "{\"ok\":true,\"path\":%s,\"result_b64\":%s,\"output_b64\":%s}" \
        [::BoomFlowMCP::jsonStr $filePath] \
        [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $value]] \
        [::BoomFlowMCP::jsonStr [::BoomFlowMCP::b64EncodeUtf8 $outText]]]
    return [::BoomFlowMCP::buildOk $id $res]
}

proc ::BoomFlowMCP::handleSave {id line} {
    set designQ [::BoomFlowMCP::b64DecodeUtf8 [::BoomFlowMCP::jsonGetString $line "design_b64" ""]]
    set pageQ [::BoomFlowMCP::b64DecodeUtf8 [::BoomFlowMCP::jsonGetString $line "page_b64" ""]]

    set st [DboState]
    set sess $::DboSession_s_pDboSession
    DboSession -this $sess

    lassign [::BoomFlowMCP::findDesign $designQ] dName dMod dObj

    set savedPages {}
    set failedPages {}
    set sIter [$dObj NewViewsIter $st $::IterDefs_SCHEMATICS]
    while {1} {
        set v [$sIter NextView $st]
        if {$v eq "NULL" || $v eq ""} { break }
        set sch [DboViewToDboSchematic $v]
        set pIter [$sch NewPagesIter $st]
        while {1} {
            set pg [$pIter NextPage $st]
            if {$pg eq "NULL" || $pg eq ""} { break }
            set pName [::BoomFlowMCP::getCString $pg GetName]
            set pMod 0 ; catch {set pMod [$pg IsModified $st]}
            set shouldSave 0
            if {$pageQ ne ""} {
                if {[string equal -nocase $pName $pageQ]} { set shouldSave 1 }
            } elseif {$pMod} {
                set shouldSave 1
            }
            if {$shouldSave} {
                set pSt [$sch SavePage $pg]
                if {[$pSt OK]} {
                    lappend savedPages [::BoomFlowMCP::jsonStr $pName]
                } else {
                    lappend failedPages [::BoomFlowMCP::jsonStr $pName]
                }
            }
        }
        catch {delete_DboSchematicPagesIter $pIter}
    }
    catch {delete_DboLibViewsIter $sIter}

    set dSt [DboSession_SaveDesign $sess $dObj]
    set designOK [$dSt OK]

    # Verify remaining modified pages
    set remainingMod {}
    set sIter2 [$dObj NewViewsIter $st $::IterDefs_SCHEMATICS]
    while {1} {
        set v [$sIter2 NextView $st]
        if {$v eq "NULL" || $v eq ""} { break }
        set sch [DboViewToDboSchematic $v]
        set pIter [$sch NewPagesIter $st]
        while {1} {
            set pg [$pIter NextPage $st]
            if {$pg eq "NULL" || $pg eq ""} { break }
            if {[$pg IsModified $st]} {
                lappend remainingMod [::BoomFlowMCP::jsonStr [::BoomFlowMCP::getCString $pg GetName]]
            }
        }
        catch {delete_DboSchematicPagesIter $pIter}
    }
    catch {delete_DboLibViewsIter $sIter2}

    set ok [expr {$designOK && [llength $failedPages] == 0}]
    set res [format "{\"ok\":%s,\"design\":%s,\"designOK\":%d,\"savedPages\":\[%s\],\"failedPages\":\[%s\],\"remainingModifiedPages\":\[%s\]}" \
        [expr {$ok ? "true" : "false"}] \
        [::BoomFlowMCP::jsonStr $dName] $designOK \
        [join $savedPages ","] [join $failedPages ","] [join $remainingMod ","]]
    return [::BoomFlowMCP::buildOk $id $res]
}

proc ::BoomFlowMCP::dispatch {id command line} {
    switch -exact -- $command {
        "ping"     { return [::BoomFlowMCP::handlePing $id] }
        "status"   { return [::BoomFlowMCP::handlePing $id] }
        "inspect"  { return [::BoomFlowMCP::handleInspect $id $line] }
        "eval_tcl" { return [::BoomFlowMCP::handleEvalTcl $id $line] }
        "run_file" { return [::BoomFlowMCP::handleRunFile $id $line] }
        "save"     { return [::BoomFlowMCP::handleSave $id $line] }
        default    { return [::BoomFlowMCP::buildErr $id "UNKNOWN_COMMAND" "Unknown command: $command"] }
    }
}

proc ::BoomFlowMCP::handleClient {sock} {
    variable clientAuth
    variable sessionToken
    variable authMode

    if {[eof $sock]} {
        catch {dict unset clientAuth $sock}
        catch {close $sock}
        return
    }
    set readLen [gets $sock line]
    if {$readLen < 0} { return }
    set line [string trim $line]
    if {$line eq ""} { return }

    set authenticated 0
    set challenge ""
    if {[dict exists $clientAuth $sock]} {
        set info [dict get $clientAuth $sock]
        set authenticated [dict get $info authenticated]
        set challenge [dict get $info challenge]
    }

    set id [::BoomFlowMCP::jsonGetString $line "id" "unknown"]
    set command [::BoomFlowMCP::jsonGetString $line "command" ""]

    if {!$authenticated} {
        set authOk 0
        if {$authMode eq "hmac-sha256"} {
            set clientMac [string tolower [::BoomFlowMCP::jsonGetString $line "hmac" ""]]
            set expectedMac [::BoomFlowMCP::computeHmac $sessionToken $challenge]
            if {$expectedMac ne "" && $clientMac eq $expectedMac} {
                set authOk 1
            }
        } else {
            set clientTok [::BoomFlowMCP::jsonGetString $line "token" ""]
            if {$clientTok ne "" && $clientTok eq $sessionToken} {
                set authOk 1
            }
        }
        if {!$authOk} {
            set resp [::BoomFlowMCP::buildErr $id "AUTH_FAILED" "Authentication failed"]
            catch {puts $sock $resp; flush $sock}
            catch {dict unset clientAuth $sock}
            catch {close $sock}
            return
        }
        dict set clientAuth $sock [dict create authenticated 1 challenge $challenge]
    }

    if {$command eq ""} {
        set resp [::BoomFlowMCP::buildErr $id "INVALID_REQUEST" "Missing command"]
    } else {
        if {[catch {set resp [::BoomFlowMCP::dispatch $id $command $line]} err]} {
            set errInfo ""
            if {[info exists ::errorInfo]} { set errInfo $::errorInfo }
            set resp [::BoomFlowMCP::buildErr $id "EXECUTION_ERROR" $err $errInfo]
        }
    }

    set resp [string map [list "\n" "" "\r" ""] $resp]
    catch {puts $sock $resp; flush $sock}
}

proc ::BoomFlowMCP::acceptClient {sock addr clientPort} {
    variable clientAuth
    variable authMode
    variable protocolVersion

    fconfigure $sock -buffering line -translation lf -encoding utf-8
    set challenge [::BoomFlowMCP::randomHex 16]
    dict set clientAuth $sock [dict create authenticated 0 challenge $challenge]
    set hello [format "{\"challenge\":%s,\"auth\":%s,\"app\":\"capture\",\"protocol\":%s}" \
        [::BoomFlowMCP::jsonStr $challenge] [::BoomFlowMCP::jsonStr $authMode] [::BoomFlowMCP::jsonStr $protocolVersion]]
    catch {puts $sock $hello; flush $sock}
    fileevent $sock readable [list ::BoomFlowMCP::handleClient $sock]
}

proc ::BoomFlowMCP::start {} {
    variable started
    variable serverSock
    variable port
    variable portStart
    variable portEnd
    variable instanceId
    variable sessionToken
    variable authMode

    if {$started} {
        ::BoomFlowMCP::writeRegistry
        ::BoomFlowMCP::log "already running on 127.0.0.1:$port (instance=$instanceId)"
        return $port
    }

    ::BoomFlowMCP::detectAuthMode
    set sessionToken [::BoomFlowMCP::randomHex 32]
    set instanceId "capture-[pid]-[clock milliseconds]"

    set boundPort 0
    for {set p $portStart} {$p <= $portEnd} {incr p} {
        if {[catch {socket -server ::BoomFlowMCP::acceptClient -myaddr 127.0.0.1 $p} sockOrErr] == 0} {
            set serverSock $sockOrErr
            set boundPort $p
            break
        }
    }
    if {$boundPort == 0} {
        error "No free port available in range ${portStart}-${portEnd} on 127.0.0.1"
    }

    set port $boundPort
    set started 1
    ::BoomFlowMCP::writeRegistry
    ::BoomFlowMCP::log "Capture bridge ready on 127.0.0.1:$port (auth=$authMode, instance=$instanceId)"
    return $port
}

proc ::BoomFlowMCP::stop {} {
    variable started
    variable serverSock
    variable registryFile
    variable clientAuth

    if {$serverSock ne ""} {
        catch {close $serverSock}
        set serverSock ""
    }
    set clientAuth [dict create]
    if {$registryFile ne "" && [file exists $registryFile]} {
        catch {file delete -force $registryFile}
    }
    set started 0
    ::BoomFlowMCP::log "Capture bridge stopped."
}

# Auto-start when loaded by capAutoLoad or manually sourced
if {[catch {::BoomFlowMCP::start} _bfmcpErr]} {
    ::BoomFlowMCP::log "Failed to start Capture bridge: $_bfmcpErr"
}
