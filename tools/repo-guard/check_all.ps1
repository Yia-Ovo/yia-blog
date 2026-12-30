<#
.SYNOPSIS
  yia-blog 本地一键全量自检脚本（五端：repo-guard / blog-server / tools/project-link / blog-web / codex-sync & deploy）。
.DESCRIPTION
  兼容 Windows PowerShell 5.1 与 PowerShell 7+。顺序执行以防多进程抢占 CPU 导致 jsdom 测试超时。
  任意一项失败立即返回非零退出码。
#>
param(
  [switch]$SkipFrontendBuild,
  [string]$QuotePython = 'python',
  [switch]$IncludeDockerIntegration
)

$ErrorActionPreference = 'Stop'
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$RunName = 'check-all-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '-' + $PID
$EvidenceRoot = Join-Path $RepoRoot ('.review-commit-prep\' + $RunName)
$FixtureRoot = Join-Path $RepoRoot ('.review-commit-prep\ct-' + $PID)
if (Test-Path -LiteralPath $EvidenceRoot) { throw "Evidence directory already exists: $EvidenceRoot" }
New-Item -ItemType Directory -Path $EvidenceRoot | Out-Null
$NativePlatform = $env:OS -eq 'Windows_NT'

function Invoke-Contract {
  param([string]$Group, [string]$Interpreter = 'python')
  & $Interpreter -B tools/ci/run_checks.py $Group --output-dir (Join-Path $EvidenceRoot $Group) --temp-root $FixtureRoot
  if ($LASTEXITCODE -ne 0) { throw "Contract '$Group' failed; evidence: $EvidenceRoot" }
}

function Invoke-Step {
  param(
    [string]$Label,
    [string]$WorkingDirectory,
    [scriptblock]$Action
  )
  Write-Host "`n==> [$Label]" -ForegroundColor Cyan
  Push-Location $WorkingDirectory
  try {
    & $Action
    if ($LASTEXITCODE -ne 0) {
      throw "Step '$Label' exited with code $LASTEXITCODE"
    }
  } finally {
    Pop-Location
  }
}

$sw = [System.Diagnostics.Stopwatch]::StartNew()

Invoke-Step -Label '1/8 repo-guard structure, secrets & runner tests' -WorkingDirectory $RepoRoot -Action {
  python -B tools/repo-guard/check_structure.py
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  python -B tools/repo-guard/check_secrets.py
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  Invoke-Contract -Group 'guards'
  python -B -m unittest discover -s tools/ci -p "test_*.py"
}

Invoke-Step -Label '2/8 blog-server vet, tests (incl. DDD archtest) & build' -WorkingDirectory (Join-Path $RepoRoot 'blog-server') -Action {
  go vet ./...
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  go test -count=1 ./...
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  go build ./...
}

Invoke-Step -Label '3/8 project-link vet, tests & build' -WorkingDirectory (Join-Path $RepoRoot 'tools\project-link') -Action {
  go vet ./...
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  go test -count=1 ./...
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  go build ./...
}

Invoke-Step -Label '4/8 bridge, export and platform-native contracts' -WorkingDirectory $RepoRoot -Action {
  if ($NativePlatform) { Invoke-Contract -Group 'native' } else { Invoke-Contract -Group 'codex' }
}

Invoke-Step -Label '5/8 deploy and Ubuntu contracts' -WorkingDirectory $RepoRoot -Action {
  Invoke-Contract -Group 'deploy'
  Invoke-Contract -Group 'ubuntu'
  node --test deploy/test_release_live.mjs
}

Invoke-Step -Label '6/8 quote-service tests (configured isolated interpreter)' -WorkingDirectory $RepoRoot -Action {
  Invoke-Contract -Group 'quote' -Interpreter $QuotePython
}

Invoke-Step -Label '7/8 blog-web tests & build' -WorkingDirectory (Join-Path $RepoRoot 'blog-web') -Action {
  npm.cmd test
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  if (-not $SkipFrontendBuild) {
    npm.cmd run build
  }
}

if ($IncludeDockerIntegration) {
  Invoke-Step -Label '8/8 Docker Linux Nginx integration' -WorkingDirectory (Join-Path $RepoRoot 'deploy\ubuntu') -Action {
    python -B test_nginx_rate_limit.py
  }
} else {
  Write-Host '8/8 Docker integration was not requested; it is not included in this result.'
}

$sw.Stop()
$Coverage = if ($SkipFrontendBuild -or -not $IncludeDockerIntegration) { 'BASE CHECKS PASSED (partial integration coverage)' } else { 'ALL REQUESTED CHECKS PASSED' }
Write-Host "`n$Coverage in $([math]::Round($sw.Elapsed.TotalSeconds, 1))s. Evidence: $EvidenceRoot" -ForegroundColor Green
