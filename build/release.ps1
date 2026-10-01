# Release build Agent1337 (Windows) — obfuscasi garble dengan seed tercatat.
#
# Seed acak per build, disimpan ke build/bin/agent1337.seed agar binary
# rilis bisa dibangun ulang persis. Override: $env:GARBLE_SEED="<hex>"
# Lihat build/release.sh untuk penjelasan flag garble.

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
    # garble hanya memakai 8 byte pertama seed (16 hex chars).
    $bytes = New-Object byte[] 8
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    $seed = ($bytes | ForEach-Object { $_.ToString("x2") }) -join ""
}

New-Item -ItemType Directory -Force -Path build/bin | Out-Null
Write-Host "[release] garble seed: $seed"

wails build -obfuscated -garbleargs "-literals -tiny -seed=$seed" @args

Set-Content -NoNewline -Path build/bin/agent1337.seed -Value $seed
Write-Host "[release] done: build/bin/agent1337.exe (seed tersimpan di build/bin/agent1337.seed)"
