$ErrorActionPreference = "Stop"
$base = Join-Path $env:RUNNER_TEMP "maxshare-smoke"
$app = Resolve-Path "dist/MAX-Share-Windows.exe"
$proc = Start-Process $app -PassThru -ArgumentList @("-headless", "-state", "$base/state", "-files", "$base/files", "-port", "0")
try {
    $session = Join-Path $base "state/session"
    for ($i = 0; $i -lt 100 -and !(Test-Path $session); $i++) { Start-Sleep -Milliseconds 100 }
    $url = [uri](Get-Content -Raw $session)
    $headers = @{ Authorization = "Bearer " + $url.Fragment.Substring(1) }
    $status = Invoke-RestMethod -Method Post -Uri ($url.GetLeftPart("Authority") + "/api/state") -Headers $headers -Body "{}"
    if (!(Test-Path $status.share)) { throw "Shared folder unavailable" }
    $page = Invoke-WebRequest -Uri ($url.GetLeftPart("Authority") + "/")
    if (!$page.Content.Contains("MAX Share")) { throw "Control panel unavailable" }
} finally { if (!$proc.HasExited) { Stop-Process -Id $proc.Id -Force } }
$install = Join-Path $base "installed"
$p = Start-Process "dist/MAX-Share-Setup.exe" -ArgumentList "/S", "/D=$install" -Wait -PassThru
if ($p.ExitCode -ne 0 -or !(Test-Path "$install/MAX-Share-Windows.exe")) { throw "Install failed" }
if ((Get-FileHash $app).Hash -ne (Get-FileHash "$install/MAX-Share-Windows.exe").Hash) { throw "Installed executable differs" }
Start-Process "$install/Uninstall.exe" -ArgumentList "/S" -Wait
for ($i=0; $i -lt 100 -and (Test-Path "$install/MAX-Share-Windows.exe"); $i++){Start-Sleep -Milliseconds 100}
if (Test-Path "$install/MAX-Share-Windows.exe"){throw "Uninstall failed"}
