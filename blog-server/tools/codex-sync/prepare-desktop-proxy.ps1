param(
    [Parameter(Mandatory = $true)][string]$RealCodex,
    [string]$Python = 'C:\Python314\python.exe',
    [string]$OutputDirectory,
    [string]$Version = ((Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssZ') + '-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$workspace = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\..\..')).TrimEnd('\')
if ($PSScriptRoot.TrimEnd('\') -ine (Join-Path $workspace 'blog-server\tools\codex-sync') -or -not (Test-Path -LiteralPath (Join-Path $workspace 'CLAUDE.md') -PathType Leaf)) { throw 'Run preparation from the repository source script, not its archived build copy.' }
$artifactRoot = Join-Path $workspace '.review-commit-prep\codex-desktop-proxy'
$utf8 = New-Object Text.UTF8Encoding($false)
$payloadNames = @('DesktopProxyLauncher.cs', 'stdio_proxy.py', 'stdio_protocol.py', 'stdio_router.py', 'stdio_native.py', 'stdio_io.py', 'stdio_output.py', 'prepare-desktop-proxy.ps1', 'install-desktop-proxy.ps1')

function Assert-SafePath([string]$Path, [string]$Root) {
    $full = [IO.Path]::GetFullPath($Path).TrimEnd('\')
    $boundary = [IO.Path]::GetFullPath($Root).TrimEnd('\') + '\'
    if (-not $full.StartsWith($boundary, [StringComparison]::OrdinalIgnoreCase)) { throw 'The build directory must be inside the workspace artifact directory.' }
    $candidate = $full
    while ($candidate.Length -ge $workspace.Length) {
        if (Test-Path -LiteralPath $candidate) {
            $item = Get-Item -LiteralPath $candidate -Force
            if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { throw 'The build path must not contain a link or junction.' }
        }
        if ($candidate -eq $workspace) { break }
        $candidate = Split-Path -Parent $candidate
    }
    return $full
}

function Resolve-Executable([string]$Path) {
    if (-not [IO.Path]::IsPathRooted($Path) -or -not (Test-Path -LiteralPath $Path -PathType Leaf)) { throw 'An existing absolute executable path is required.' }
    $resolved = (Resolve-Path -LiteralPath $Path).ProviderPath
    if ([IO.Path]::GetExtension($resolved) -ine '.exe') { throw 'Python and the real Codex CLI must be executable files.' }
    return $resolved
}

if ($Version -notmatch '^\d{8}T\d{6}Z-[a-f0-9]{8}$') { throw 'Version must use yyyyMMddTHHmmssZ followed by an eight-character lowercase hex suffix.' }
if ([string]::IsNullOrWhiteSpace($OutputDirectory)) { $OutputDirectory = Join-Path $artifactRoot $Version }
$OutputDirectory = Assert-SafePath $OutputDirectory $artifactRoot
if ((Split-Path -Leaf $OutputDirectory) -cne $Version) { throw 'The final build directory component must equal Version.' }
if (Test-Path -LiteralPath $OutputDirectory) { throw 'The build directory already exists. Use a new version to preserve the earlier artifacts.' }
$realExecutable = Resolve-Executable $RealCodex
$pythonExecutable = Resolve-Executable $Python
if ($realExecutable -ieq $pythonExecutable) { throw 'Python and the real Codex executable must differ.' }
foreach ($name in $payloadNames) {
    $source = Join-Path $PSScriptRoot $name
    if (-not (Test-Path -LiteralPath $source -PathType Leaf)) { throw ('A required source file is missing: ' + $name) }
    if (((Get-Item -LiteralPath $source -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { throw 'Build sources must not be links.' }
}
$compiler = Join-Path ([Environment]::GetFolderPath('Windows')) 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
if (-not (Test-Path -LiteralPath $compiler -PathType Leaf)) { throw 'The Windows .NET Framework 64-bit C# compiler is unavailable.' }

# 本脚本只生成工作区产物，不读取配对文件，也不修改用户环境或计划任务。
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
$registryDirectory = Join-Path $OutputDirectory 'registry'
New-Item -ItemType Directory -Path $registryDirectory | Out-Null
foreach ($name in $payloadNames) { Copy-Item -LiteralPath (Join-Path $PSScriptRoot $name) -Destination (Join-Path $OutputDirectory $name) }
$launcher = Join-Path $OutputDirectory 'DesktopProxyLauncher.exe'
$compilerArgs = @('/nologo', '/target:winexe', '/platform:x64', '/optimize+', '/debug-', '/checked+', '/warnaserror+', '/codepage:65001', '/reference:System.Web.Extensions.dll', ('/out:' + $launcher), (Join-Path $OutputDirectory 'DesktopProxyLauncher.cs'))
& $compiler @compilerArgs
if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $launcher -PathType Leaf)) { throw 'Launcher compilation failed. The partial build was retained for inspection.' }
$configuration = [ordered]@{
    schema_version = 1
    python = $pythonExecutable
    real_codex = $realExecutable
    proxy_script = (Join-Path $OutputDirectory 'stdio_proxy.py')
    registry_dir = $registryDirectory
}
[IO.File]::WriteAllText((Join-Path $OutputDirectory 'launcher.json'), ($configuration | ConvertTo-Json -Depth 8), $utf8)
$hashes = @()
foreach ($name in ($payloadNames + @('DesktopProxyLauncher.exe', 'launcher.json'))) {
    $hashes += [ordered]@{ name = $name; sha256 = (Get-FileHash -LiteralPath (Join-Path $OutputDirectory $name) -Algorithm SHA256).Hash.ToLowerInvariant() }
}
$manifest = [ordered]@{
    schema_version = 1
    version = $Version
    created_utc = (Get-Date).ToUniversalTime().ToString('o')
    compiler = $compiler
    compiler_sha256 = (Get-FileHash -LiteralPath $compiler -Algorithm SHA256).Hash.ToLowerInvariant()
    files = $hashes
}
[IO.File]::WriteAllText((Join-Path $OutputDirectory 'build-manifest.json'), ($manifest | ConvertTo-Json -Depth 8), $utf8)
Write-Host ('Prepared workspace build: ' + $OutputDirectory)
Write-Host 'No user settings changed. Review the manifest and run installation without switches to inspect its plan.'
