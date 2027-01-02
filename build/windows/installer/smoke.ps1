# Only for ephemeral GitHub-hosted Windows VMs. NSIS writes shared shortcuts and HKLM.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:INSTALLER_RUNNER -ne 'github-hosted' -or !$IsWindows) {
    throw 'Installer tests require a disposable Windows runner'
}
$installer = (Resolve-Path 'build/bin/agent1337-windows-x64.exe').Path
$expected = (Get-FileHash 'build/bin/agent1337.exe').Hash
$installDir = Join-Path $env:ProgramFiles 'agent1337/agent1337'
$key = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\agent1337agent1337'
if ((Test-Path $installDir) -or (Test-Path $key)) { throw 'Unexpected prior installation' }

function Invoke-Setup([string]$File) {
    $process = Start-Process -FilePath $File -ArgumentList '/S' -PassThru -Wait
    if ($process.ExitCode -ne 0) { throw "Setup failed with exit code $($process.ExitCode)" }
}

foreach ($phase in 'install', 'reinstall') {
    Invoke-Setup $installer
    if ($phase -eq 'install') {
        Set-Content -LiteralPath "$installDir/keep.txt" -Value 'user data'
    }
    if (!(Test-Path $key) -or (Get-FileHash "$installDir/agent1337.exe").Hash -ne $expected) {
        throw "Invalid $phase"
    }
}
Invoke-Setup "$installDir/uninstall.exe"
if ((Test-Path "$installDir/agent1337.exe") -or (Test-Path $key)) { throw 'Uninstall failed' }
if ((Get-Content -LiteralPath "$installDir/keep.txt") -ne 'user data') { throw 'User file changed' }
Remove-Item -LiteralPath "$installDir/keep.txt"
