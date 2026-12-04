<#
Fahis verified Windows installer (SPEC 19.2, 19.4).

Usage:
  powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 -Version 0.1.0 [-InstallDir <dir>]

What is verified, in order:
  1. manifest.json.sshsig is an OpenSSH SSHSIG (namespace fahis-release, sha512) of manifest.json made with the
     Fahis Ed25519 release key embedded below. It is checked with ssh-keygen -Y verify (the "OpenSSH Client"
     that ships with Windows 10 1809+ and Windows 11). If no ssh-keygen is found the installer stops and prints
     manual verification steps: signature verification is never skipped.
  2. The zip size and SHA-256 must equal the values in the signed manifest.
  3. Only fahis.exe is extracted from the zip. PATH is never changed; the installer prints the command to do so.

Environment (testing): FAHIS_INSTALL_BASE_URL (HTTPS, or HTTP for loopback only), FAHIS_INSTALL_SSH_KEYGEN.

Embedded key: the Fahis release key (generated 2026-12-04; the private key is kept off the repository).
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'Programs\fahis')
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 3.0
$ProgressPreference = 'SilentlyContinue'

$ExpectedKeyId = '0349674986ee2885'
$AllowedSigner = 'fahis-release namespaces="fahis-release" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDVUEC+KNtXhwP1Rm0y/lgCv8ZakjM9KHgmt9hPqrOR9'
$DefaultBaseUrl = 'https://github.com/pinsay-dev/fahis/releases/download'

function Fail([string]$Message) {
    [Console]::Error.WriteLine("fahis-install: error: $Message")
    exit 1
}

if ($Version -ceq 'latest') {
    Fail "'latest' is not allowed; pass an exact version (e.g. -Version 0.1.0)"
}
if ($Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$') {
    Fail "invalid version '$Version' (expected exact X.Y.Z without leading 'v')"
}
if ([string]::IsNullOrWhiteSpace($InstallDir)) {
    Fail '-InstallDir must not be empty'
}

$a = $env:PROCESSOR_ARCHITEW6432
if (-not $a) { $a = $env:PROCESSOR_ARCHITECTURE }
switch ($a) {
    'AMD64' { $Arch = 'amd64' }
    'ARM64' { $Arch = 'arm64' }
    default { Fail "unsupported architecture: $a (supported: AMD64, ARM64)" }
}

$BaseUrl = $env:FAHIS_INSTALL_BASE_URL
if (-not $BaseUrl) { $BaseUrl = $DefaultBaseUrl }
$BaseUrl = $BaseUrl.TrimEnd('/')
$BadUrl = "unsupported base URL '$BaseUrl' (HTTPS is required; HTTP is only allowed for loopback 127.0.0.1, [::1], or localhost)"
if ($BaseUrl -match '\s') { Fail $BadUrl }
if ($BaseUrl -match '^https://') {
    # ok
} elseif ($BaseUrl -match '^http://') {
    if ($BaseUrl -notmatch '^http://(127\.0\.0\.1|\[::1\]|localhost)(:[0-9]{1,5})?(/.*)?$') { Fail $BadUrl }
} else {
    Fail $BadUrl
}
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$AssetName = "fahis_${Version}_windows_${Arch}.zip"

$AllowHttp = ($BaseUrl -match '^http://')

# Bounded download: 600 s total timeout, at most 5 redirects, final URI must be https (unless the loopback HTTP test
# mode is on), Content-Length and the streamed byte count are both capped at MaxBytes.
function Get-Bounded([string]$Uri, [string]$OutFile, [long]$MaxBytes) {
    Add-Type -AssemblyName System.Net.Http
    $handler = New-Object System.Net.Http.HttpClientHandler
    $handler.MaxAutomaticRedirections = 5
    $client = New-Object System.Net.Http.HttpClient($handler)
    $client.Timeout = [TimeSpan]::FromSeconds(600)
    $fileStream = $null
    $netStream = $null
    $response = $null
    $tooBig = $false
    $tooSlow = $false
    $sw = [Diagnostics.Stopwatch]::StartNew()
    try {
        $response = $client.GetAsync($Uri, [System.Net.Http.HttpCompletionOption]::ResponseHeadersRead).GetAwaiter().GetResult()
        [void]$response.EnsureSuccessStatusCode()
        $final = $response.RequestMessage.RequestUri
        if ($final.Scheme -ne 'https' -and -not $AllowHttp) { Fail "refusing non-HTTPS download URL: $final" }
        $len = $response.Content.Headers.ContentLength
        if (($null -ne $len) -and ($len -gt $MaxBytes)) { $tooBig = $true }
        if (-not $tooBig) {
            $netStream = $response.Content.ReadAsStreamAsync().GetAwaiter().GetResult()
            $fileStream = [IO.File]::Create($OutFile)
            $buffer = New-Object byte[] 81920
            $total = [long]0
            while ($true) {
                if ($sw.Elapsed.TotalSeconds -gt 600) { $tooSlow = $true; break }
                $t = $netStream.ReadAsync($buffer, 0, $buffer.Length)
                if (-not $t.Wait(60000)) { $tooSlow = $true; break }
                $n = $t.Result
                if ($n -le 0) { break }
                $total += $n
                if ($total -gt $MaxBytes) { $tooBig = $true; break }
                $fileStream.Write($buffer, 0, $n)
            }
        }
    } catch {
        if ($fileStream) { $fileStream.Dispose(); $fileStream = $null }
        if (Test-Path -LiteralPath $OutFile) { Remove-Item -Force -LiteralPath $OutFile }
        Fail "download failed: $($_.Exception.Message)"
    } finally {
        if ($fileStream) { $fileStream.Dispose() }
        if ($netStream) { $netStream.Dispose() }
        if ($response) { $response.Dispose() }
        $client.Dispose()
    }
    if ($tooSlow) {
        if (Test-Path -LiteralPath $OutFile) { Remove-Item -Force -LiteralPath $OutFile }
        Fail "download too slow or stalled: $Uri"
    }
    if ($tooBig) {
        if (Test-Path -LiteralPath $OutFile) { Remove-Item -Force -LiteralPath $OutFile }
        Fail "download larger than allowed ($MaxBytes bytes): $Uri"
    }
}

function Show-ManualVerification {
    [Console]::Error.WriteLine(@"
fahis-install: error: ssh-keygen (OpenSSH) is required to verify the release signature.
Signature verification is never skipped.

Enable the Windows "OpenSSH Client" optional feature (Settings > Apps > Optional features), or verify on another machine:
  1. Download manifest.json, manifest.json.sshsig and $AssetName from:
     $BaseUrl/v$Version/
  2. Save this line (Fahis release key, key ID $ExpectedKeyId) to a file named allowed_signers:
$AllowedSigner
  3. Verify the manifest signature (it must print: Good "fahis-release" signature):
     ssh-keygen -Y verify -f allowed_signers -I fahis-release -n fahis-release -s manifest.json.sshsig < manifest.json
  4. Compare the zip's SHA-256 with the sha256 of $AssetName in manifest.json:
     Get-FileHash -Algorithm SHA256 $AssetName
  5. Extract only fahis.exe from the zip into the folder of your choice.
"@)
}

$SshKeygen = $null
if ($env:FAHIS_INSTALL_SSH_KEYGEN) {
    if (Test-Path -LiteralPath $env:FAHIS_INSTALL_SSH_KEYGEN -PathType Leaf) { $SshKeygen = $env:FAHIS_INSTALL_SSH_KEYGEN }
} else {
    $cmd = Get-Command ssh-keygen.exe -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($cmd) {
        $SshKeygen = $cmd.Source
    } elseif ($env:SystemRoot) {
        $candidate = Join-Path $env:SystemRoot 'System32\OpenSSH\ssh-keygen.exe'
        if (Test-Path -LiteralPath $candidate -PathType Leaf) { $SshKeygen = $candidate }
    }
}
if (-not $SshKeygen) {
    Show-ManualVerification
    exit 1
}

$Tmp = Join-Path ([IO.Path]::GetTempPath()) ("fahis-install-" + [guid]::NewGuid())
try {
    New-Item -ItemType Directory -Path $Tmp | Out-Null
    $ReleaseUrl = "$BaseUrl/v$Version"
    $ManifestFile = Join-Path $Tmp 'manifest.json'
    $SigFile = Join-Path $Tmp 'manifest.json.sshsig'
    $SignersFile = Join-Path $Tmp 'allowed_signers'

    Get-Bounded "$ReleaseUrl/manifest.json" $ManifestFile 1048576
    Get-Bounded "$ReleaseUrl/manifest.json.sshsig" $SigFile 65536

    [IO.File]::WriteAllText($SignersFile, $AllowedSigner + "`n", (New-Object Text.UTF8Encoding($false)))

    # ssh-keygen.exe hangs when started with .NET stdin/stdout pipes, so cmd.exe feeds it the manifest bytes from
    # the downloaded file and collects its output in a file; the files are unchanged downloads in the temp dir.
    $VerifyOut = Join-Path $Tmp 'verify.out'
    $psi = New-Object Diagnostics.ProcessStartInfo
    $psi.FileName = Join-Path $env:SystemRoot 'System32\cmd.exe'
    $psi.Arguments = "/d /c `"`"$SshKeygen`" -Y verify -f `"$SignersFile`" -I fahis-release -n fahis-release -s `"$SigFile`" < `"$ManifestFile`" > `"$VerifyOut`" 2>&1`""
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardInput = $true
    $proc = New-Object Diagnostics.Process
    $proc.StartInfo = $psi
    [void]$proc.Start()
    $proc.StandardInput.Close()
    $proc.WaitForExit()
    $verifyOutput = [IO.File]::ReadAllText($VerifyOut)
    if ($proc.ExitCode -ne 0 -or -not $verifyOutput.Contains('Good "fahis-release" signature')) {
        Fail 'manifest signature verification failed'
    }

    $m = Get-Content -Raw -Encoding UTF8 -LiteralPath $ManifestFile | ConvertFrom-Json
    function Get-Prop($obj, [string]$name) {
        $p = $obj.PSObject.Properties[$name]
        if ($p) { return $p.Value }
        return $null
    }
    if ((Get-Prop $m 'schemaVersion') -ne 1) { Fail 'unsupported manifest schemaVersion' }
    $mv = Get-Prop $m 'version'
    if (($mv -isnot [string]) -or ($mv -cne $Version)) { Fail "manifest version '$mv' does not match requested version '$Version'" }
    $matches_ = @(@(Get-Prop $m 'assets') | Where-Object { $_ -and ((Get-Prop $_ 'name') -ceq $AssetName) })
    if ($matches_.Count -ne 1) { Fail "asset '$AssetName' not found exactly once in signed manifest" }
    $asset = $matches_[0]
    $ExpectedSha = Get-Prop $asset 'sha256'
    if (($ExpectedSha -isnot [string]) -or ($ExpectedSha -cnotmatch '^[0-9a-f]{64}$')) {
        Fail "asset '$AssetName' has no valid sha256 in signed manifest"
    }
    $ExpectedSize = Get-Prop $asset 'size'
    if ((($ExpectedSize -isnot [int]) -and ($ExpectedSize -isnot [long])) -or $ExpectedSize -le 0) {
        Fail "asset '$AssetName' has no valid size in signed manifest"
    }

    $ZipFile = Join-Path $Tmp $AssetName
    Get-Bounded "$ReleaseUrl/$AssetName" $ZipFile ([long]$ExpectedSize)
    $ActualSize = (Get-Item -LiteralPath $ZipFile).Length
    if ($ActualSize -ne $ExpectedSize) {
        Fail "size mismatch for $AssetName (expected $ExpectedSize, got $ActualSize)"
    }
    $ActualSha = (Get-FileHash -Algorithm SHA256 -LiteralPath $ZipFile).Hash.ToLowerInvariant()
    if ($ActualSha -cne $ExpectedSha) {
        Fail "SHA-256 checksum mismatch for $AssetName (expected $ExpectedSha, got $ActualSha)"
    }
    Write-Host 'Checksum verification is backed by the signed manifest.'

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $ExtractedFile = Join-Path $Tmp 'fahis.exe'
    $zip = [IO.Compression.ZipFile]::OpenRead($ZipFile)
    try {
        $entries = @($zip.Entries | Where-Object { $_.FullName -ceq 'fahis.exe' })
        if ($entries.Count -ne 1) { Fail "archive $AssetName must contain fahis.exe exactly once" }
        $in = $entries[0].Open()
        try {
            $out = [IO.File]::Create($ExtractedFile)
            try { $in.CopyTo($out) } finally { $out.Dispose() }
        } finally {
            $in.Dispose()
        }
    } finally {
        $zip.Dispose()
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $Target = Join-Path $InstallDir 'fahis.exe'
    Move-Item -Force -LiteralPath $ExtractedFile -Destination $Target
    Write-Host "Installed fahis $Version to $Target"

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not $userPath) { $userPath = '' }
    $full = [IO.Path]::GetFullPath($InstallDir).TrimEnd('\')
    $onPath = $false
    foreach ($p in ($userPath -split ';')) {
        if ($p -and ($p.TrimEnd('\') -ieq $full)) { $onPath = $true }
    }
    if (-not $onPath) {
        Write-Host "Note: $InstallDir is not in your user PATH. Add it with:"
        Write-Host "  [Environment]::SetEnvironmentVariable('Path', ([Environment]::GetEnvironmentVariable('Path', 'User') + ';$full'), 'User')"
    }
} finally {
    if (Test-Path -LiteralPath $Tmp) { Remove-Item -Recurse -Force -LiteralPath $Tmp -ErrorAction SilentlyContinue }
}
