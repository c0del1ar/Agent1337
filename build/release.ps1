# Wails v3 on Windows x64. Sign the application before NSIS and ZIP consume it.
$ErrorActionPreference = "Stop"
Set-Location (Join-Path $PSScriptRoot "..")
if ($args.Count) { throw "Use RELEASE_VERSION and RELEASE_NSIS instead of CLI flags" }
function Invoke-Checked([string]$Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program failed with exit code $LASTEXITCODE" }
}

$version = if ($env:RELEASE_VERSION) { $env:RELEASE_VERSION } else { "0.0.0-dev" }
if ($version -notmatch '^v?([0-9]+\.[0-9]+\.[0-9]+)(-[0-9A-Za-z.-]+)?$') {
    throw "Expected a version such as v1.2.3-beta"
}
$numeric = $Matches[1]
$originalDir = $env:WAILS_BIN_DIR
$originalInfo = $env:WAILS_WIN_INFO
$out = if ($originalDir) { $originalDir } else { "build/bin" }
$out = (New-Item -ItemType Directory -Force -Path $out).FullName
$work = (New-Item -ItemType Directory -Path (Join-Path $out ([guid]::NewGuid().ToString()))).FullName

function Sign-Binary([string]$Path) {
    if ($env:WINDOWS_PFX_FILE) {
        Invoke-Checked $signtool.FullName @("sign", "/fd", "SHA256", "/tr", "http://timestamp.digicert.com",
            "/td", "SHA256", "/f", $env:WINDOWS_PFX_FILE, "/p", $env:WINDOWS_PFX_PASSWORD, $Path)
        Invoke-Checked $signtool.FullName @("verify", "/pa", $Path)
    }
}

try {
    if ($env:WINDOWS_PFX_FILE) {
        if (!$env:WINDOWS_PFX_PASSWORD) { throw "Missing PFX password" }
        $signtool = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\signtool.exe" |
            Sort-Object FullName -Descending | Select-Object -First 1
        if (!$signtool) { throw "Signing requires signtool.exe" }
    } else {
        Write-Warning "Unsigned Windows build for testing only."
    }

    $env:WAILS_BIN_DIR = $work.Replace('\', '/')
    $env:WAILS_WIN_INFO = "$env:WAILS_BIN_DIR/info.json"
    $info = Get-Content -Raw build/windows/info.json | ConvertFrom-Json
    $info.fixed.file_version = "$numeric.0"
    $info.fixed.product_version = "$numeric.0"
    $info.info.'0000'.FileVersion = "$numeric.0"
    $info.info.'0000'.ProductVersion = "$numeric.0"
    $info | ConvertTo-Json -Depth 5 | Set-Content -Encoding utf8NoBOM $env:WAILS_WIN_INFO
    Invoke-Checked wails3 @("build")
    $exe = Join-Path $work "agent1337.exe"
    $metadata = (Get-Item $exe).VersionInfo
    if ($metadata.ProductName -ne "Agent1337" -or $metadata.FileVersion -ne "$numeric.0") {
        throw "Missing Windows resources or incorrect file version"
    }
    Sign-Binary $exe
    $zip = Join-Path $work "agent1337-windows-x86_64.zip"
    Compress-Archive -LiteralPath $exe -DestinationPath $zip
    Expand-Archive -LiteralPath $zip -DestinationPath "$work/check"
    if ((Get-FileHash $exe).Hash -ne (Get-FileHash "$work/check/agent1337.exe").Hash) {
        throw "ZIP did not preserve the executable"
    }

    if ($env:RELEASE_NSIS -eq "1") {
        $installer = Join-Path $work "agent1337-amd64-installer.exe"
        Invoke-Checked wails3 @("generate", "webview2bootstrapper", "-dir", $work)
        $bootstrap = Join-Path $work "MicrosoftEdgeWebview2Setup.exe"
        Invoke-Checked makensis @("/DARG_WAILS_AMD64_BINARY=$exe", "/DINFO_PRODUCTVERSION=$numeric",
            "/DWEBVIEW_BOOTSTRAPPER=$bootstrap", "/DINSTALLER_OUTPUT=$installer", "build/windows/installer/project.nsi")
        if ((Get-Item $installer).Length -eq 0) { throw "Empty NSIS installer" }
        Sign-Binary $installer
        Copy-Item $installer "$out/agent1337-windows-x64.exe" -Force
        Copy-Item $installer $out -Force
    }
    Copy-Item $exe, $zip -Destination $out -Force
    Set-Content -NoNewline -Encoding ascii -Path "$out/agent1337-windows.seed" -Value "standard-release"
} finally {
    $env:WAILS_BIN_DIR = $originalDir
    $env:WAILS_WIN_INFO = $originalInfo
    Remove-Item -LiteralPath $work -Recurse -Force
}
