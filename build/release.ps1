# Release build Agent1337 (Windows) — obfuscasi garble dengan seed
# tercatat + NSIS installer + code signing (PLAN/07 §6.2).
#
# Seed acak per build, disimpan ke build/bin/agent1337.seed agar binary
# rilis bisa dibangun ulang persis. Override: $env:GARBLE_SEED="<hex>"
# Lihat build/release.sh untuk penjelasan flag garble.
#
# ============ packaging & signing (semua OPSIONAL) ============
# Tanpa env di bawah, build tetap jalan sebagai UNSIGNED dengan
# peringatan keras — jangan pernah rilis publik tanpa tanda tangan
# (SmartScreen akan memblokir binary unsigned).
#
#   RELEASE_NSIS=1                  bangun NSIS installer (butuh makensis di PATH)
#   RELEASE_VERSION                 versi untuk penamaan (default 0.0.0-dev)
#   WINDOWS_PFX_FILE                path ke sertifikat .pfx (code signing)
#   WINDOWS_PFX_PASSWORD            password .pfx
#
# .pfx TIDAK di-commit; di CI di-decode dari secret WINDOWS_PFX_BASE64.

$ErrorActionPreference = "Stop"
Set-Location (Join-Path $PSScriptRoot "..")

if (-not (Get-Command wails -ErrorAction SilentlyContinue)) {
    throw "error: wails CLI not in PATH"
}
if (-not (Get-Command garble -ErrorAction SilentlyContinue)) {
    throw "error: garble not in PATH (go install mvdan.cc/garble@latest)"
}

if ($env:GARBLE_SEED) {
    $seed = $env:GARBLE_SEED
} else {
    # garble -seed mengharapkan string base64 dari 8 bytes (mis. o9WDTZ4CN4w).
    $bytes = New-Object byte[] 8
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    $seed = [Convert]::ToBase64String($bytes).TrimEnd('=')
}

$version = if ($env:RELEASE_VERSION) { $env:RELEASE_VERSION } else { "0.0.0-dev" }
New-Item -ItemType Directory -Force -Path build/bin | Out-Null
Write-Host "[release] version: $version"
Write-Host "[release] garble seed: $seed"

$wailsArgs = @("build", "-obfuscated", "-garbleargs", "-literals -tiny -seed=$seed")
if ($env:RELEASE_NSIS -eq "1") {
    if (-not (Get-Command makensis -ErrorAction SilentlyContinue)) {
        Write-Warning "RELEASE_NSIS=1 tapi makensis tidak ada di PATH — installer dilewati (binary tetap dibangun)."
    } else {
        $wailsArgs += "-nsis"
    }
}
wails @wailsArgs @args

Set-Content -NoNewline -Path build/bin/agent1337.seed -Value $seed

# ============ code signing (signtool, opsi) ============
if ($env:WINDOWS_PFX_FILE -and $env:WINDOWS_PFX_PASSWORD) {
    $signtool = Get-ChildItem "C:\Program Files (x86)\Windows Kits\10\bin" -Recurse -Filter signtool.exe |
        Sort-Object FullName -Descending | Select-Object -First 1
    if (-not $signtool) {
        Write-Warning "signtool.exe tidak ditemukan di Windows Kits — binary tetap unsigned."
    } else {
        $targets = @(Get-ChildItem build/bin -Filter "agent1337*.exe") +
                   @(Get-ChildItem build/bin -Filter "*installer*.exe")
        foreach ($t in ($targets | Sort-Object FullName -Unique)) {
            Write-Host "[release] signing: $($t.Name)"
            & $signtool.FullName sign /fd SHA256 /tr http://timestamp.digicert.com /td SHA256 `
                /f $env:WINDOWS_PFX_FILE /p $env:WINDOWS_PFX_PASSWORD $t.FullName
            if ($LASTEXITCODE -ne 0) { throw "signtool gagal untuk $($t.Name)" }
        }
    }
} else {
    Write-Warning "WINDOWS_PFX_FILE/WINDOWS_PFX_PASSWORD tidak diset — build UNSIGNED. SmartScreen akan memblokir; jangan distribusikan tanpa tanda tangan."
}

# Standardized binary and installer naming for release matching
$installer = Get-ChildItem build/bin -Filter "*installer*.exe" | Select-Object -First 1
if ($installer) {
    Copy-Item $installer.FullName -Destination "build/bin/agent1337-windows-x64.exe" -Force
} elseif (Test-Path "build/bin/agent1337.exe") {
    Copy-Item "build/bin/agent1337.exe" -Destination "build/bin/agent1337-windows-x64.exe" -Force
}

# Portable zip package
if (Test-Path "build/bin/agent1337.exe") {
    Compress-Archive -Path "build/bin/agent1337.exe" -DestinationPath "build/bin/agent1337-windows-x86_64.zip" -Force
}

if (Test-Path "build/bin/agent1337.seed") {
    Copy-Item "build/bin/agent1337.seed" -Destination "build/bin/agent1337-windows.seed" -Force
    Remove-Item "build/bin/agent1337.seed" -Force -ErrorAction SilentlyContinue
}

Write-Host "[release] done: build/bin/agent1337.exe & agent1337-windows-x64.exe (seed tersimpan di build/bin/agent1337-windows.seed)"
