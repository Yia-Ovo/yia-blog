$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$workspace = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\..\..')).TrimEnd('\')
if ($PSScriptRoot.TrimEnd('\') -ine (Join-Path $workspace 'blog-server\tools\codex-sync')) { throw 'Run this fixture from its repository source location.' }
$fixtureDirectory = Join-Path $PSScriptRoot ('.install-fixture-' + [Guid]::NewGuid().ToString('N'))
if (-not $fixtureDirectory.StartsWith($PSScriptRoot.TrimEnd('\') + '\.install-fixture-', [StringComparison]::OrdinalIgnoreCase) -or (Test-Path -LiteralPath $fixtureDirectory)) { throw 'The synthetic fixture path is invalid or already exists.' }
$installer = Join-Path $PSScriptRoot 'install-desktop-proxy.ps1'
$tokens = $null
$parseErrors = $null
$ast = [Management.Automation.Language.Parser]::ParseFile($installer, [ref]$tokens, [ref]$parseErrors)
if (@($parseErrors).Count -ne 0) { throw 'Installer parsing failed.' }
foreach ($functionName in @('Assert-SafeTarget', 'Get-Sha256', 'Set-DeviceBytes', 'Get-DeviceAfterBytes', 'Test-SameOverride')) {
    $definition = $ast.Find({ param($node) $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -ceq $functionName }, $true)
    if ($null -eq $definition) { throw ('A fixture function is missing: ' + $functionName) }
    . ([ScriptBlock]::Create($definition.Extent.Text))
}

# 仅抽取函数并重定向到新建的合成文件，不运行安装脚本入口或用户环境读写。
$localDirectory = $workspace
$bridgeDirectory = $fixtureDirectory
$devicePath = Join-Path $fixtureDirectory 'device.json'
$registryDirectory = Join-Path $fixtureDirectory 'registry'
$utf8 = New-Object Text.UTF8Encoding($false)
$version = '20261119T010000Z-abcdef12'
$checks = @()
try {
    New-Item -ItemType Directory -Path $fixtureDirectory | Out-Null
    $synthetic = [ordered]@{
        device_id = 'synthetic-id'
        protected_token = 'synthetic-ciphertext'
        projects = @('D:\synthetic\one', 'D:\synthetic\two')
        extra = @{ keep = @('a', 'b') }
    }
    $beforeBytes = $utf8.GetBytes(($synthetic | ConvertTo-Json -Depth 10))
    [IO.File]::WriteAllBytes($devicePath, $beforeBytes)
    $afterBytes = Get-DeviceAfterBytes $beforeBytes
    $after = $utf8.GetString($afterBytes) | ConvertFrom-Json
    if ($after.device_id -cne $synthetic.device_id -or $after.protected_token -cne $synthetic.protected_token -or @($after.projects).Count -ne 2 -or @($after.extra.keep).Count -ne 2 -or -not $after.desktop_proxy -or $after.desktop_proxy_dir -cne $registryDirectory) { throw 'Synthetic pairing fields were not preserved.' }
    $checks += 'pairing fields preserved'

    Set-DeviceBytes $afterBytes $version
    if ((Get-Sha256 ([IO.File]::ReadAllBytes($devicePath))) -cne (Get-Sha256 $afterBytes)) { throw 'Atomic synthetic pairing replacement failed.' }
    $checks += 'atomic replacement'
    Set-DeviceBytes $beforeBytes $version
    if ((Get-Sha256 ([IO.File]::ReadAllBytes($devicePath))) -cne (Get-Sha256 $beforeBytes)) { throw 'Exact synthetic pairing restoration failed.' }
    $checks += 'exact byte restoration'

    $state = [ordered]@{ status = 'prepared' }
    $state.status = 'enabled'
    $state.enabled_utc = (Get-Date).ToUniversalTime().ToString('o')
    if (-not $state.Contains('enabled_utc') -or (($state | ConvertTo-Json | ConvertFrom-Json).status -cne 'enabled')) { throw 'Ordered restore-record update failed.' }
    $checks += 'ordered restore-record update'
    $absent = [pscustomobject]@{ existed = $false; value = $null; kind = 'String' }
    $empty = [pscustomobject]@{ existed = $true; value = ''; kind = 'String' }
    if (Test-SameOverride $absent $empty) { throw 'Absent and empty user values were conflated.' }
    $checks += 'empty user-value distinction'

    [pscustomobject]@{ powershell_version = $PSVersionTable.PSVersion.ToString(); passed = $checks.Count; checks = $checks } | ConvertTo-Json -Depth 5
}
finally {
    # 只删除本 fixture 的已知假文件和空目录；不递归清理，也不枚举后批量删除。
    if (Test-Path -LiteralPath $devicePath) { Remove-Item -LiteralPath $devicePath -Force }
    if (Test-Path -LiteralPath $fixtureDirectory) { Remove-Item -LiteralPath $fixtureDirectory -Force }
}
