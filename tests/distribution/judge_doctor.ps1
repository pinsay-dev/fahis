# JudgeDoctorText: judges the text of `fahis doctor --json`. Dot-sourced by matrix-windows.ps1 and its test.
# Returns @{ Doctor = 'ok'|'bad'; Reason }.
function JudgeDoctorText([string]$docText) {
    $r = @{ Doctor = 'bad'; Reason = '' }
    $statuses = @('pass', 'warn', 'fail', 'not_applicable')
    try {
        $d = ConvertFrom-Json -InputObject $docText
    } catch {
        $r.Reason = 'doctor: not JSON'
        return $r
    }
    # Windows PowerShell 5.1 unwraps a one-element top-level array into its element, so also check the raw text.
    if ($docText.TrimStart().StartsWith('[') -or $d -isnot [pscustomobject]) { $r.Reason = 'doctor: not JSON object'; return $r }
    if (-not ($d.PSObject.Properties.Name -contains 'checks')) { $r.Reason = 'doctor: no checks'; return $r }
    $checks = $d.checks
    if ($checks -isnot [System.Array]) { $r.Reason = 'doctor: checks is not a list'; return $r }
    if ($checks.Count -eq 0) { $r.Reason = 'doctor: no checks'; return $r }
    $i = 0
    foreach ($c in $checks) {
        $hasFix = $null -ne $c -and $c -is [pscustomobject] -and ($c.PSObject.Properties.Name -contains 'fix')
        if ($null -eq $c -or $c -isnot [pscustomobject] -or $c.id -isnot [string] -or [string]::IsNullOrEmpty($c.id) -or
            $statuses -notcontains $c.status -or ($hasFix -and $c.fix -isnot [string])) {
            $r.Reason = "doctor: bad check entry $i"
            return $r
        }
        $i++
    }
    $noFix = @($checks | Where-Object { $_.status -eq 'fail' -and [string]::IsNullOrWhiteSpace([string]$_.fix) })
    if ($noFix.Count -gt 0) { $r.Reason = "doctor: failing check without fix: $($noFix[0].id)"; return $r }
    $r.Doctor = 'ok'
    return $r
}
