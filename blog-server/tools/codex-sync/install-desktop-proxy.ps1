param(
    [string]$BuildDirectory,
    [switch]$Enable,
    [switch]$Restore,
    [string]$InstallationDirectory
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$utf8 = New-Object Text.UTF8Encoding($false)
$localDirectory = [Environment]::GetFolderPath('LocalApplicationData').TrimEnd('\')
$bridgeDirectory = Join-Path $localDirectory 'Yia\CodexBridge'
$proxyRoot = Join-Path $bridgeDirectory 'desktop-proxy'
$registryDirectory = Join-Path $proxyRoot 'registry'
$devicePath = Join-Path $bridgeDirectory 'device.json'
$payloadNames = @('DesktopProxyLauncher.cs', 'stdio_proxy.py', 'stdio_protocol.py', 'stdio_router.py', 'stdio_native.py', 'stdio_io.py', 'stdio_output.py', 'prepare-desktop-proxy.ps1', 'install-desktop-proxy.ps1', 'DesktopProxyLauncher.exe', 'launcher.json')

function Assert-SafeTarget([string]$Path, [string]$Root) {
    $full = [IO.Path]::GetFullPath($Path).TrimEnd('\')
    $safeRoot = [IO.Path]::GetFullPath($Root).TrimEnd('\')
    if ($full -ine $safeRoot -and -not $full.StartsWith($safeRoot + '\', [StringComparison]::OrdinalIgnoreCase)) { throw 'The destination is outside the expected local bridge directory.' }
    $candidate = $full
    while ($candidate.Length -ge $localDirectory.Length) {
        if (Test-Path -LiteralPath $candidate) {
            $item = Get-Item -LiteralPath $candidate -Force
            if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { throw 'The destination must not contain a link or junction.' }
        }
        if ($candidate -ieq $localDirectory) { break }
        $candidate = Split-Path -Parent $candidate
    }
    return $full
}

function Get-Sha256([byte[]]$Bytes) {
    $algorithm = [Security.Cryptography.SHA256]::Create()
    try { return ([BitConverter]::ToString($algorithm.ComputeHash($Bytes))).Replace('-', '').ToLowerInvariant() }
    finally { $algorithm.Dispose() }
}

function Read-JsonFile([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf) -or (Get-Item -LiteralPath $Path).Length -gt 1048576) { throw 'A required JSON file is missing or too large.' }
    try { return ([IO.File]::ReadAllText($Path, $utf8) | ConvertFrom-Json) }
    catch { throw 'A required JSON file is invalid.' }
}

function Write-JsonFile([string]$Path, $Value) {
    [IO.File]::WriteAllText($Path, ($Value | ConvertTo-Json -Depth 100), $utf8)
}

function Get-UserOverride {
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $false)
    try {
        if ($null -eq $key -or -not ($key.GetValueNames() -icontains 'CODEX_CLI_PATH')) { return [pscustomobject]@{ existed = $false; value = $null; kind = 'String' } }
        $kind = $key.GetValueKind('CODEX_CLI_PATH').ToString()
        if ($kind -notin @('String', 'ExpandString')) { throw 'The existing user override uses an unsupported registry type.' }
        return [pscustomobject]@{ existed = $true; value = [string]$key.GetValue('CODEX_CLI_PATH', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames); kind = $kind }
    }
    finally { if ($null -ne $key) { $key.Dispose() } }
}

function Test-SameOverride($Left, $Right) {
    return ($Left.existed -eq $Right.existed -and $Left.kind -ceq $Right.kind -and [string]$Left.value -ceq [string]$Right.value)
}

function Set-UserOverride($Value) {
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    try {
        if ($Value.existed) {
            $kind = [Microsoft.Win32.RegistryValueKind][Enum]::Parse([Microsoft.Win32.RegistryValueKind], [string]$Value.kind)
            $key.SetValue('CODEX_CLI_PATH', [string]$Value.value, $kind)
        }
        else { $key.DeleteValue('CODEX_CLI_PATH', $false) }
    }
    finally { $key.Dispose() }
    # 通知正常启动的应用读取新用户环境；当前脚本和已运行桌面不会被重启。
    if (-not ('YiaDesktopProxy.EnvironmentNotification' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
namespace YiaDesktopProxy {
    public static class EnvironmentNotification {
        [DllImport("user32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
        private static extern IntPtr SendMessageTimeout(IntPtr window, uint message, UIntPtr wParam, string lParam, uint flags, uint timeout, out UIntPtr result);
        public static void Broadcast() { UIntPtr result; SendMessageTimeout(new IntPtr(0xffff), 0x1a, UIntPtr.Zero, "Environment", 2, 5000, out result); }
    }
}
'@
    }
    [YiaDesktopProxy.EnvironmentNotification]::Broadcast()
}

function New-PrivateDirectory([string]$Path) {
    $null = Assert-SafeTarget $Path $proxyRoot
    New-Item -ItemType Directory -Path $Path | Out-Null
    $security = New-Object Security.AccessControl.DirectorySecurity
    $security.SetAccessRuleProtection($true, $false)
    $owner = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $system = New-Object Security.Principal.SecurityIdentifier('S-1-5-18')
    $inheritance = [Security.AccessControl.InheritanceFlags]'ContainerInherit, ObjectInherit'
    foreach ($identity in @($owner, $system)) {
        $rule = New-Object Security.AccessControl.FileSystemAccessRule($identity, 'FullControl', $inheritance, 'None', 'Allow')
        $security.AddAccessRule($rule)
    }
    $security.SetOwner($owner)
    Set-Acl -LiteralPath $Path -AclObject $security
}

function Set-DeviceBytes([byte[]]$Bytes, [string]$Version) {
    $null = Assert-SafeTarget $devicePath $bridgeDirectory
    $temporary = Join-Path $bridgeDirectory ('device.json.desktop-proxy-' + $Version + '-' + [Guid]::NewGuid().ToString('N') + '.tmp')
    $null = Assert-SafeTarget $temporary $bridgeDirectory
    try {
        $stream = [IO.File]::Open($temporary, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
        try { $stream.Write($Bytes, 0, $Bytes.Length); $stream.Flush($true) }
        finally { $stream.Dispose() }
        # PS5 会把 $null 绑定成空路径；NullString 明确表示不生成第三个备份文件。
        [IO.File]::Replace($temporary, $devicePath, [System.Management.Automation.Language.NullString]::Value)
    }
    finally {
        if (Test-Path -LiteralPath $temporary) {
            $null = Assert-SafeTarget $temporary $bridgeDirectory
            Remove-Item -LiteralPath $temporary -Force
        }
    }
}

function Get-DeviceAfterBytes([byte[]]$BeforeBytes) {
    # 只改两个代理字段；DPAPI 密文、设备身份与项目列表不解密也不输出。
    try { $device = ($utf8.GetString($BeforeBytes) | ConvertFrom-Json) }
    catch { throw 'The pairing configuration is not valid JSON; no changes were applied.' }
    if ($null -eq $device -or -not ($device -is [pscustomobject])) { throw 'The pairing configuration must contain an object.' }
    foreach ($required in @('protected_token', 'device_id', 'projects')) {
        if ($null -eq $device.PSObject.Properties[$required]) { throw 'The existing pairing configuration is incomplete.' }
    }
    if (-not ($device.protected_token -is [string]) -or [string]::IsNullOrWhiteSpace($device.protected_token)) { throw 'The protected pairing token is missing.' }
    $protectedToken = $device.protected_token
    $deviceId = $device.device_id | ConvertTo-Json -Depth 100 -Compress
    $projects = $device.projects | ConvertTo-Json -Depth 100 -Compress
    $device | Add-Member -NotePropertyName desktop_proxy -NotePropertyValue $true -Force
    $device | Add-Member -NotePropertyName desktop_proxy_dir -NotePropertyValue $registryDirectory -Force
    $after = $utf8.GetBytes(($device | ConvertTo-Json -Depth 100))
    $verified = $utf8.GetString($after) | ConvertFrom-Json
    $sameDeviceId = ($verified.device_id | ConvertTo-Json -Depth 100 -Compress) -ceq $deviceId
    $sameProjects = ($verified.projects | ConvertTo-Json -Depth 100 -Compress) -ceq $projects
    if ($verified.protected_token -cne $protectedToken -or -not $sameDeviceId -or -not $sameProjects) { throw 'The pairing fields could not be preserved.' }
    return ,$after
}

function Read-PreparedBuild([string]$Directory) {
    if ([string]::IsNullOrWhiteSpace($Directory) -or -not [IO.Path]::IsPathRooted($Directory)) { throw 'Provide an absolute BuildDirectory.' }
    $full = [IO.Path]::GetFullPath($Directory).TrimEnd('\')
    $manifest = Read-JsonFile (Join-Path $full 'build-manifest.json')
    if ($manifest.schema_version -ne 1 -or $manifest.version -notmatch '^\d{8}T\d{6}Z-[a-f0-9]{8}$') { throw 'The build manifest has an unsupported format.' }
    if ((Split-Path -Leaf $full) -cne $manifest.version -or @($manifest.files).Count -ne $payloadNames.Count) { throw 'The build version or payload list is invalid.' }
    $seen = @{}
    foreach ($file in $manifest.files) {
        if ($file.name -cnotin $payloadNames -or $seen.ContainsKey($file.name) -or $file.sha256 -notmatch '^[a-f0-9]{64}$') { throw 'The build payload list is invalid.' }
        $seen[$file.name] = $true
        $path = Join-Path $full $file.name
        if (-not (Test-Path -LiteralPath $path -PathType Leaf) -or ((Get-Item -LiteralPath $path -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { throw 'A prepared payload file is missing or is a link.' }
        if ((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant() -cne $file.sha256) { throw 'A prepared payload hash does not match the manifest.' }
    }
    $configuration = Read-JsonFile (Join-Path $full 'launcher.json')
    foreach ($name in @('python', 'real_codex')) {
        $value = [string]$configuration.$name
        if (-not [IO.Path]::IsPathRooted($value) -or [IO.Path]::GetExtension($value) -ine '.exe' -or -not (Test-Path -LiteralPath $value -PathType Leaf)) { throw 'A configured executable is missing.' }
    }
    $sourceLauncher = Join-Path $full 'DesktopProxyLauncher.exe'
    if ($configuration.real_codex -ieq $sourceLauncher -or $configuration.python -ieq $sourceLauncher -or $configuration.python -ieq $configuration.real_codex) { throw 'The configured executables would recurse.' }
    return [pscustomobject]@{ directory = $full; manifest = $manifest; configuration = $configuration }
}

if ($Enable -and $Restore) { throw 'Choose Enable or Restore, never both.' }
if ($Restore) {
    if (-not [string]::IsNullOrWhiteSpace($BuildDirectory) -or [string]::IsNullOrWhiteSpace($InstallationDirectory) -or -not [IO.Path]::IsPathRooted($InstallationDirectory)) { throw 'Restore requires only an absolute InstallationDirectory.' }
    $InstallationDirectory = Assert-SafeTarget $InstallationDirectory $proxyRoot
    $version = Split-Path -Leaf $InstallationDirectory
    if ($version -notmatch '^\d{8}T\d{6}Z-[a-f0-9]{8}$' -or (Split-Path -Parent $InstallationDirectory) -ine $proxyRoot) { throw 'Restore requires an exact installed version directory.' }
    $statePath = Join-Path $InstallationDirectory 'restore.json'
    $state = Read-JsonFile $statePath
    $expectedExe = Join-Path $InstallationDirectory 'DesktopProxyLauncher.exe'
    if ($state.schema_version -ne 1 -or $state.version -cne $version -or $state.installed_exe -ine $expectedExe -or $state.device_path -ine $devicePath) { throw 'The restore record does not describe this installation.' }
    $beforePath = Assert-SafeTarget (Join-Path $InstallationDirectory 'restore\device.before.json') $InstallationDirectory
    $beforeBytes = [IO.File]::ReadAllBytes($beforePath)
    if ((Get-Sha256 $beforeBytes) -cne $state.device_before_sha256) { throw 'The pairing backup does not match the restore record.' }
    $null = Assert-SafeTarget $devicePath $bridgeDirectory
    $currentDeviceHash = Get-Sha256 ([IO.File]::ReadAllBytes($devicePath))
    if ($currentDeviceHash -cne $state.device_after_sha256 -and $currentDeviceHash -cne $state.device_before_sha256) { throw 'The pairing configuration changed after installation; restore was not applied.' }
    $installedOverride = [pscustomobject]@{ existed = $true; value = $expectedExe; kind = 'String' }
    $currentOverride = Get-UserOverride
    if (-not (Test-SameOverride $currentOverride $installedOverride) -and -not (Test-SameOverride $currentOverride $state.previous_user_override)) { throw 'The user override changed after installation; restore was not applied.' }
    if ($currentDeviceHash -cne $state.device_before_sha256) { Set-DeviceBytes $beforeBytes $version }
    if (-not (Test-SameOverride $currentOverride $state.previous_user_override)) { Set-UserOverride $state.previous_user_override }
    $state | Add-Member -NotePropertyName restored_utc -NotePropertyValue (Get-Date).ToUniversalTime().ToString('o') -Force
    $state.status = 'restored'
    Write-JsonFile $statePath $state
    Write-Host 'Restored the earlier user override and exact pairing-file bytes. Installation files and backups were retained.'
    Write-Host 'Normally exit Codex and reopen it for the restored setting to take effect. No application or scheduled task was stopped.'
    return
}

if (-not [string]::IsNullOrWhiteSpace($InstallationDirectory)) { throw 'InstallationDirectory is used only with Restore.' }
$build = Read-PreparedBuild $BuildDirectory
$target = Assert-SafeTarget (Join-Path $proxyRoot $build.manifest.version) $proxyRoot
$null = Assert-SafeTarget $registryDirectory $proxyRoot
$null = Assert-SafeTarget $devicePath $bridgeDirectory
$previousOverride = Get-UserOverride
Write-Host ('Installation target: ' + $target)
Write-Host ('Desktop registry: ' + $registryDirectory)
Write-Host 'Enable backs up the user override and exact pairing-file bytes, then sets CODEX_CLI_PATH and the two desktop proxy fields.'
Write-Host 'The user override affects other applications that read CODEX_CLI_PATH; review this scope before enabling.'
if (-not $Enable) {
    Write-Host 'Plan only: no files or settings changed. Enable requires the explicit -Enable switch.'
    if ($previousOverride.existed -and -not [string]::IsNullOrEmpty($previousOverride.value)) { Write-Host 'An existing nonempty user override blocks enable until it is reviewed separately.' }
    return
}
if ($previousOverride.existed -and -not [string]::IsNullOrEmpty($previousOverride.value)) { throw 'An existing nonempty user CODEX_CLI_PATH override must be reviewed separately; it was not overwritten.' }
if (Test-Path -LiteralPath $target) { throw 'This installation version already exists. Its files and backups were preserved.' }
if (-not (Test-Path -LiteralPath $devicePath -PathType Leaf)) { throw 'Pair the existing bridge before enabling the desktop proxy.' }
$beforeBytes = [IO.File]::ReadAllBytes($devicePath)
$beforeHash = Get-Sha256 $beforeBytes
$afterBytes = Get-DeviceAfterBytes $beforeBytes
$afterHash = Get-Sha256 $afterBytes
if (-not (Test-Path -LiteralPath $proxyRoot)) { New-PrivateDirectory $proxyRoot }
if (-not (Test-Path -LiteralPath $registryDirectory)) { New-PrivateDirectory $registryDirectory }
New-PrivateDirectory $target
$backupDirectory = Join-Path $target 'restore'
New-PrivateDirectory $backupDirectory
foreach ($name in $payloadNames) { Copy-Item -LiteralPath (Join-Path $build.directory $name) -Destination (Join-Path $target $name) }
Copy-Item -LiteralPath (Join-Path $build.directory 'build-manifest.json') -Destination (Join-Path $target 'build-manifest.json')
$installedExe = Join-Path $target 'DesktopProxyLauncher.exe'
$configuration = [ordered]@{ schema_version = 1; python = $build.configuration.python; real_codex = $build.configuration.real_codex; proxy_script = (Join-Path $target 'stdio_proxy.py'); registry_dir = $registryDirectory }
Write-JsonFile (Join-Path $target 'launcher.json') $configuration
[IO.File]::WriteAllBytes((Join-Path $backupDirectory 'device.before.json'), $beforeBytes)
[IO.File]::WriteAllBytes((Join-Path $backupDirectory 'device.after.json'), $afterBytes)
$state = [ordered]@{ schema_version = 1; version = $build.manifest.version; status = 'prepared'; installed_exe = $installedExe; device_path = $devicePath; device_before_sha256 = $beforeHash; device_after_sha256 = $afterHash; previous_user_override = $previousOverride; prepared_utc = (Get-Date).ToUniversalTime().ToString('o') }
$statePath = Join-Path $target 'restore.json'
Write-JsonFile $statePath $state
$installedHashes = @()
foreach ($name in $payloadNames) { $installedHashes += [ordered]@{ name = $name; sha256 = (Get-FileHash -LiteralPath (Join-Path $target $name) -Algorithm SHA256).Hash.ToLowerInvariant() } }
Write-JsonFile (Join-Path $target 'installed-manifest.json') ([ordered]@{ schema_version = 1; version = $build.manifest.version; files = $installedHashes })
$installedOverride = [pscustomobject]@{ existed = $true; value = $installedExe; kind = 'String' }
$activationPhase = 'preflight'
try {
    # 激活前重新核对，防止覆盖构建期间的配对或环境修改。
    if ((Get-Sha256 ([IO.File]::ReadAllBytes($devicePath))) -cne $beforeHash -or -not (Test-SameOverride (Get-UserOverride) $previousOverride)) { throw 'Pairing or the user override changed during preparation; activation was cancelled.' }
    $activationPhase = 'pairing-file write'
    Set-DeviceBytes $afterBytes $build.manifest.version
    $activationPhase = 'user-environment write'
    Set-UserOverride $installedOverride
    $activationPhase = 'restore-record write'
    $state.status = 'enabled'
    $state.enabled_utc = (Get-Date).ToUniversalTime().ToString('o')
    Write-JsonFile $statePath $state
}
catch {
    $failureType = $_.Exception.GetType().FullName
    # 回滚只覆盖本次写入的值；发现其他修改时保留现场和恢复记录。
    try {
        if ((Get-Sha256 ([IO.File]::ReadAllBytes($devicePath))) -ceq $afterHash) { Set-DeviceBytes $beforeBytes $build.manifest.version }
        if (Test-SameOverride (Get-UserOverride) $installedOverride) { Set-UserOverride $previousOverride }
    }
    catch { Write-Host ('Automatic restoration could not finish. Review the retained restore record: ' + $statePath) }
    throw ('Desktop proxy activation failed during ' + $activationPhase + ' (' + $failureType + '); installation files and the restore record were retained.')
}
Write-Host ('Enabled the prepared desktop proxy: ' + $installedExe)
Write-Host ('Restore record: ' + $statePath)
Write-Host 'Normally exit Codex and reopen it for the new user setting to take effect. No application or scheduled task was stopped or restarted.'
