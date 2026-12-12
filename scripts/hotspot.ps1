$ErrorActionPreference = 'Stop'
$config = $env:MAX_SHARE_AP | ConvertFrom-Json
$publisher = [Windows.Devices.WiFiDirect.WiFiDirectAdvertisementPublisher,Windows.Devices.WiFiDirect,ContentType=WindowsRuntime]::new()
$publisher.Advertisement.IsAutonomousGroupOwnerEnabled = $true
$legacy = $publisher.Advertisement.LegacySettings
$legacy.IsEnabled = $true
$legacy.Ssid = $config.SSID
$password = [Windows.Security.Credentials.PasswordCredential,Windows.Security.Credentials,ContentType=WindowsRuntime]::new()
$password.Password = $config.Password
$legacy.Passphrase = $password
try {
    $publisher.Start()
    Start-Sleep -Milliseconds 750
    if ($env:MAX_READY_FILE -and $publisher.Status.ToString() -eq 'Started') {
        [IO.File]::WriteAllText($env:MAX_READY_FILE, 'ready')
    }
    while ($publisher.Status.ToString() -eq 'Started' -and (Get-Process -Id ([int]$env:MAX_SHARE_PARENT) -ErrorAction SilentlyContinue)) {Start-Sleep -Seconds 1}
    throw 'Wi-Fi Direct group owner stopped'
} finally {$publisher.Stop()}
