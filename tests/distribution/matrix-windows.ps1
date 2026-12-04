# Windows cells of the distribution matrix. matrix.sh copies this file, scripts/install.ps1, the rendered package
# manifests (pkg\) and two npm tarballs to the VM and runs it over ssh with a reverse tunnel on 127.0.0.1:<Port>.
# Every cell is printed as one line "MATRIXCELL {json}" on stdout; matrix.sh appends those to matrix.jsonl.
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [Parameter(Mandatory = $true)][int]$Port,
    [Parameter(Mandatory = $true)][string]$Dir
)
$ErrorActionPreference = 'Continue'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)

$VmArch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$Work = Join-Path $Dir ('run-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Force -Path $Work | Out-Null

. (Join-Path $PSScriptRoot 'judge_doctor.ps1')

function Emit($arch, $channel, $result, $ver, $reason, $doctor) {
    $cell = [ordered]@{ host = 'windows'; arch = $arch; channel = $channel; result = $result; version = $ver; reason = $reason; doctor = $doctor }
    Write-Output ('MATRIXCELL ' + (ConvertTo-Json -InputObject $cell -Compress))
}

# Judge <fahis.exe>: returns @{ Result; Reason; Doctor } from `fahis version` and `fahis doctor --json`.
function Judge($exe) {
    $r = @{ Result = 'fail'; Reason = ''; Doctor = 'bad' }
    if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) { $r.Reason = "fahis binary not found at $exe"; return $r }
    $ver = (& $exe version 2>&1 | Out-String)
    $vrc = $LASTEXITCODE
    if ($vrc -ne 0) { $r.Reason = "fahis version exited $vrc"; return $r }
    $docText = (& $exe doctor --json 2>$null | Out-String)
    if (-not $ver.Contains($Version)) {
        $r.Reason = "fahis version does not contain ${Version}: " + $ver.Trim()
        return $r
    }
    $jd = JudgeDoctorText $docText
    $r.Doctor = $jd.Doctor
    $r.Reason = $jd.Reason
    if ($r.Doctor -eq 'ok') { $r.Result = 'pass' }
    return $r
}

function LastLine($text) {
    $lines = @(($text | Out-String) -split "`r?`n" | Where-Object { $_.Trim() })
    if ($lines.Count -eq 0) { return '' }
    return $lines[$lines.Count - 1].Trim()
}

# install.ps1 for each arch (the arch comes from the process environment, so amd64 runs the x64 build under emulation).
foreach ($arch in @('arm64', 'amd64')) {
    $dest = Join-Path $Work "ps1-$arch"
    $savedBase = $env:FAHIS_INSTALL_BASE_URL
    $savedArchW = $env:PROCESSOR_ARCHITEW6432
    $env:FAHIS_INSTALL_BASE_URL = "http://127.0.0.1:$Port"
    if ($arch -eq 'amd64') { $env:PROCESSOR_ARCHITEW6432 = 'AMD64' } else { $env:PROCESSOR_ARCHITEW6432 = $null }
    $out = (& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Dir 'install.ps1') -Version $Version -InstallDir $dest 2>&1 | Out-String)
    $rc = $LASTEXITCODE
    $env:FAHIS_INSTALL_BASE_URL = $savedBase
    $env:PROCESSOR_ARCHITEW6432 = $savedArchW
    if ($rc -ne 0) {
        Emit $arch 'install.ps1' 'fail' '' ("install.ps1 failed: " + (LastLine $out)) 'bad'
        continue
    }
    $j = Judge (Join-Path $dest 'fahis.exe')
    Emit $arch 'install.ps1' $j.Result $Version $j.Reason $j.Doctor
}

# npm
if (Get-Command node -ErrorAction SilentlyContinue) {
    $prefix = Join-Path $Work 'npm'
    $wrap = Join-Path $Dir "pinsay-fahis-$Version.tgz"
    $plat = Join-Path $Dir "pinsay-fahis-win32-arm64-$Version.tgz"
    $out = (& npm install --no-audit --no-fund --prefix $prefix $wrap $plat 2>&1 | Out-String)
    if ($LASTEXITCODE -ne 0) { $out = (& npm install --no-audit --no-fund --offline --prefix $prefix $wrap $plat 2>&1 | Out-String) }
    if ($LASTEXITCODE -ne 0) {
        Emit $VmArch 'npm' 'fail' '' ("npm install failed: " + (LastLine $out)) 'bad'
    } else {
        $j = Judge (Join-Path $prefix 'node_modules\.bin\fahis.cmd')
        Emit $VmArch 'npm' $j.Result $Version $j.Reason $j.Doctor
    }
} else {
    Emit $VmArch 'npm' 'skip' '' 'node not installed on the VM' 'ok'
}

# scoop
if (Get-Command scoop -ErrorAction SilentlyContinue) {
    $manifest = Join-Path $Dir 'pkg\scoop\fahis.json'
    $out = (& scoop install $manifest 2>&1 | Out-String)
    if ($LASTEXITCODE -ne 0) {
        Emit $VmArch 'scoop' 'fail' '' ("scoop install failed: " + (LastLine $out)) 'bad'
    } else {
        $prefixDir = (& scoop prefix fahis 2>&1 | Out-String).Trim()
        $j = Judge (Join-Path $prefixDir 'fahis.exe')
        Emit $VmArch 'scoop' $j.Result $Version $j.Reason $j.Doctor
    }
    & scoop uninstall fahis 2>&1 | Out-Null
} else {
    Emit $VmArch 'scoop' 'skip' '' 'scoop not installed on the VM' 'ok'
}

# winget
if (Get-Command winget -ErrorAction SilentlyContinue) {
    $manifestDir = Join-Path $Dir "pkg\winget\manifests\p\PinSay\Fahis\$Version"
    $out = (& winget validate --manifest $manifestDir 2>&1 | Out-String)
    if ($LASTEXITCODE -ne 0) {
        Emit $VmArch 'winget' 'fail' '' ("winget validate failed: " + (LastLine $out)) 'bad'
    } else {
        $settings = (& winget settings export 2>&1 | Out-String)
        if ($settings -match '"LocalManifestFiles"\s*:\s*true') {
            $out = (& winget install --manifest $manifestDir --accept-package-agreements --accept-source-agreements 2>&1 | Out-String)
            if ($LASTEXITCODE -ne 0) {
                Emit $VmArch 'winget' 'fail' '' ("winget install failed: " + (LastLine $out)) 'bad'
            } else {
                $cmd = Get-Command fahis.exe -ErrorAction SilentlyContinue | Select-Object -First 1
                $j = Judge $(if ($cmd) { $cmd.Source } else { '' })
                Emit $VmArch 'winget' $j.Result $Version $j.Reason $j.Doctor
                & winget uninstall --id PinSay.Fahis 2>&1 | Out-Null
            }
        } else {
            Emit $VmArch 'winget' 'pass' $Version 'validate only' 'ok'
        }
    }
} else {
    Emit $VmArch 'winget' 'skip' '' 'winget not installed on the VM' 'ok'
}

Remove-Item -Recurse -Force -LiteralPath $Work -ErrorAction SilentlyContinue
exit 0
