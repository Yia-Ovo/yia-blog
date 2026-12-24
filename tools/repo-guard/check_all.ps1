<#
.SYNOPSIS
  yia-blog 本地一键全量自检脚本（五端：repo-guard / blog-server / tools/project-link / blog-web / codex-sync & deploy）。
.DESCRIPTION
  兼容 Windows PowerShell 5.1 与 PowerShell 7+。顺序执行以防多进程抢占 CPU 导致 jsdom 测试超时。
  任意一项失败立即返回非零退出码。
#>
param(
  [switch]$SkipFrontendBuild
)

$ErrorActionPreference = 'Stop'
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path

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

Invoke-Step -Label '1/6 repo-guard structure, secrets & tests' -WorkingDirectory $RepoRoot -Action {
  python -B tools/repo-guard/check_structure.py
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  python -B tools/repo-guard/check_secrets.py
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  python -B -m unittest discover -s tools/repo-guard -p "test_*.py"
}

Invoke-Step -Label '2/6 blog-server go vet & go test (incl. DDD archtest)' -WorkingDirectory (Join-Path $RepoRoot 'blog-server') -Action {
  go vet ./...
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  go test -count=1 ./...
}

Invoke-Step -Label '3/6 tools/project-link go vet & go test' -WorkingDirectory (Join-Path $RepoRoot 'tools\project-link') -Action {
  go vet ./...
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  go test -count=1 ./...
}

Invoke-Step -Label '4/6 codex-sync Python bridge tests' -WorkingDirectory (Join-Path $RepoRoot 'blog-server\tools\codex-sync') -Action {
  python -B -m unittest test_bridge_attachments test_bridge_scheduler test_desktop_proxy_integration test_desktop_transport test_stdio_proxy
}

Invoke-Step -Label '5/6 deploy release gate & live checker contract tests' -WorkingDirectory $RepoRoot -Action {
  python -B -m unittest discover -s deploy -p "test_*.py"
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  node --test deploy/test_release_live.mjs
}

Invoke-Step -Label '6/6 blog-web tests & build' -WorkingDirectory (Join-Path $RepoRoot 'blog-web') -Action {
  npm.cmd test
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  if (-not $SkipFrontendBuild) {
    npm.cmd run build
  }
}

$sw.Stop()
Write-Host "`nALL CHECKS PASSED in $([math]::Round($sw.Elapsed.TotalSeconds, 1))s." -ForegroundColor Green
