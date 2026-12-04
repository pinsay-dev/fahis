# Tests JudgeDoctorText without a binary. Prints "ok <case>" per case, exits 1 on any mismatch.
. (Join-Path $PSScriptRoot 'judge_doctor.ps1')
$cases = @(
    @('valid one-check array', '{"checks":[{"id":"a","status":"pass"}]}', 'ok', ''),
    @('valid three-check array', '{"checks":[{"id":"a","status":"pass"},{"id":"b","status":"warn","fix":"x"},{"id":"c","status":"fail","fix":"do it"}]}', 'ok', ''),
    @('checks is an object', '{"checks":{"id":"x","status":"pass"}}', 'bad', 'doctor: checks is not a list'),
    @('top-level array', '[{"checks":[]}]', 'bad', 'doctor: not JSON object'),
    @('empty object', '{}', 'bad', 'doctor: no checks'),
    @('empty checks', '{"checks":[]}', 'bad', 'doctor: no checks'),
    @('null fix', '{"checks":[{"id":"a","status":"pass","fix":null}]}', 'bad', 'doctor: bad check entry 0'),
    @('failing blank fix', '{"checks":[{"id":"a","status":"fail","fix":" "}]}', 'bad', 'doctor: failing check without fix'),
    @('not json', 'not json', 'bad', 'doctor: not JSON')
)
$failed = 0
foreach ($c in $cases) {
    $r = JudgeDoctorText $c[1]
    if ($r.Doctor -eq $c[2] -and $r.Reason.StartsWith($c[3])) { Write-Output "ok $($c[0])" }
    else { Write-Output "FAIL $($c[0]): got $($r.Doctor) '$($r.Reason)'"; $failed = 1 }
}
exit $failed
