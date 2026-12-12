param(
  [string]$Exe = "C:\stremio-jellyfin\stremio-jellyfin.exe",
  [string]$Config = "C:\ProgramData\stremio-jellyfin\config.json"
)

$action = New-ScheduledTaskAction -Execute $Exe -Argument "--config `"$Config`""
$trigger = New-ScheduledTaskTrigger -AtStartup
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
$principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
Register-ScheduledTask -TaskName "stremio-jellyfin" -Action $action -Trigger $trigger -Settings $settings -Principal $principal -Force
Write-Host "Registered scheduled task stremio-jellyfin"
