param(
    [string]$OutputRoot = '',
    [Parameter(Mandatory = $true)][string]$FrontendBuildDir,
    [Parameter(Mandatory = $true)][string]$FrontendBuildProof,
    [Parameter(Mandatory = $true)][string]$CdnManifest,
    [Parameter(Mandatory = $true)][string]$CdnAcceptance,
    [Parameter(Mandatory = $true)][string]$PublicCdnOrigin,
    [string]$BackendGoExecutable = '',
    [string]$BackendCacheRoot = '',
    [string]$BackendTempRoot = '',
    [string]$BackendModuleCache = '',
    [string]$BackendAllowedSkips = ''
)

$ErrorActionPreference = 'Stop'
# 正式包消费已经上传并验收的同一份前端，不再次构建改变资源字节。
if ($PublicCdnOrigin -notmatch '^https://[a-f0-9]{8}\.yia-static-pilot\.pages\.dev$') {
    throw '正式发布须使用已验收的八位固定 CDN 部署域。'
}
$FrontendBuildDir = [IO.Path]::GetFullPath($FrontendBuildDir)
$FrontendBuildProof = [IO.Path]::GetFullPath($FrontendBuildProof)
$CdnManifest = [IO.Path]::GetFullPath($CdnManifest)
$CdnAcceptance = [IO.Path]::GetFullPath($CdnAcceptance)
$taskRepoRoot = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$taskGate = Join-Path $PSScriptRoot 'release_gate.py'
& python -B $taskGate check-inputs --build-dir $FrontendBuildDir --build-proof $FrontendBuildProof --manifest $CdnManifest --cdn-acceptance $CdnAcceptance --cdn-origin $PublicCdnOrigin
if ($LASTEXITCODE -ne 0) { throw '发布输入未通过统一检查；未创建发布目录或构建后端。' }
if (-not $OutputRoot) { $OutputRoot = Join-Path $taskRepoRoot '.review-commit-prep/releases' }
$OutputRoot = [IO.Path]::GetFullPath($OutputRoot)
if (-not $OutputRoot.StartsWith($taskRepoRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
    throw '发布产物须位于当前仓库内，避免写入其他项目或 C 盘缓存目录。'
}
$taskReleaseName = 'yia-blog-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '-linux-amd64'
$taskReleaseDir = Join-Path $OutputRoot $taskReleaseName
$taskEntryDir = Join-Path $OutputRoot ($taskReleaseName + '-entry')
if (Test-Path -LiteralPath $taskReleaseDir) { throw '同名发布目录已存在，请稍后重试。' }
$taskCacheRoot = if ($BackendCacheRoot) { [IO.Path]::GetFullPath($BackendCacheRoot) } else { Join-Path $taskRepoRoot '.review-commit-prep/backend-cache' }
$taskBackendCandidate = Join-Path $OutputRoot ($taskReleaseName + '-backend')
$taskBackendProducer = Join-Path $PSScriptRoot 'build_backend_candidate.py'
$taskLogDir = Join-Path $OutputRoot ($taskReleaseName + '-validation')
$taskUtf8 = [Text.UTF8Encoding]::new($false)
New-Item -ItemType Directory -Force -Path $OutputRoot, $taskLogDir, (Join-Path $taskCacheRoot 'go-cache'), (Join-Path $taskCacheRoot 'go-tmp'), (Join-Path $taskCacheRoot 'npm-cache') | Out-Null
New-Item -ItemType Directory -Path $taskReleaseDir | Out-Null

$taskEnv = @{
    GOCACHE = Join-Path $taskCacheRoot 'go-cache'
    GOTMPDIR = Join-Path $taskCacheRoot 'go-tmp'
    TEMP = Join-Path $taskCacheRoot 'go-tmp'
    TMP = Join-Path $taskCacheRoot 'go-tmp'
    GOPROXY = 'off'
    GOSUMDB = 'off'
    GOTOOLCHAIN = 'local'
    CGO_ENABLED = '0'
    GOOS = 'linux'
    GOARCH = 'amd64'
    GOFLAGS = '-buildvcs=false'
    npm_config_cache = Join-Path $taskCacheRoot 'npm-cache'
    VITE_API_BASE_URL = '/api/blog/v1'
    VITE_PUBLIC_CDN_ORIGIN = $PublicCdnOrigin
}
$taskSavedEnv = @{}
foreach ($key in $taskEnv.Keys) {
    $taskSavedEnv[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
    [Environment]::SetEnvironmentVariable($key, $taskEnv[$key], 'Process')
}
try {
    & python -B $taskGate prepare --build-dir $FrontendBuildDir --build-proof $FrontendBuildProof --manifest $CdnManifest --cdn-acceptance $CdnAcceptance --cdn-origin $PublicCdnOrigin --output-dir $taskEntryDir 2>&1 | Tee-Object -FilePath (Join-Path $taskLogDir 'frontend-gate-prepare.log')
    if ($LASTEXITCODE -ne 0) { throw '固定 CDN 入口准备失败。' }
    & python -B $taskGate verify --build-dir $FrontendBuildDir --build-proof $FrontendBuildProof --manifest $CdnManifest --cdn-acceptance $CdnAcceptance --cdn-origin $PublicCdnOrigin --entry-dir $taskEntryDir 2>&1 | Tee-Object -FilePath (Join-Path $taskLogDir 'frontend-gate-verify.log')
    if ($LASTEXITCODE -ne 0) { throw '固定 CDN 入口和资源复验失败。' }
    $taskPublicDir = Join-Path $taskReleaseDir 'public'
    New-Item -ItemType Directory -Path $taskPublicDir | Out-Null
    Copy-Item -LiteralPath (Join-Path $FrontendBuildDir 'assets') -Destination (Join-Path $taskPublicDir 'assets') -Recurse
    Copy-Item -LiteralPath (Join-Path $FrontendBuildDir 'favicon.svg') -Destination (Join-Path $taskPublicDir 'favicon.svg')
    Copy-Item -LiteralPath (Join-Path $taskEntryDir 'index.html') -Destination (Join-Path $taskPublicDir 'index.html')
    $taskBackendArgs = @('-B', $taskBackendProducer, 'build', '--repo-root', $taskRepoRoot, '--output-dir', $taskBackendCandidate, '--cache-root', $taskCacheRoot)
    foreach ($option in @(
        @{ Name = '--go-executable'; Value = $BackendGoExecutable },
        @{ Name = '--temp-root'; Value = $BackendTempRoot },
        @{ Name = '--module-cache'; Value = $BackendModuleCache },
        @{ Name = '--allowed-skips'; Value = $BackendAllowedSkips }
    )) { if ($option.Value) { $taskBackendArgs += @($option.Name, [IO.Path]::GetFullPath($option.Value)) } }
    & python @taskBackendArgs 2>&1 | Tee-Object -FilePath (Join-Path $taskLogDir 'backend-candidate.log')
    if ($LASTEXITCODE -ne 0) { throw '冻结后端候选的检查、测试或构建失败，禁止归档。' }
    foreach ($name in @('blog-server', 'bootstrap-admin', 'devcheck')) {
        Copy-Item -LiteralPath (Join-Path $taskBackendCandidate ('bin/' + $name)) -Destination (Join-Path $taskReleaseDir $name)
    }
    Copy-Item -LiteralPath (Join-Path $taskBackendCandidate 'backend-build-proof.json') -Destination (Join-Path $taskReleaseDir 'BACKEND-BUILD.json')
    New-Item -ItemType Directory -Path (Join-Path $taskReleaseDir 'deploy') | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $taskReleaseDir 'deploy/ubuntu') | Out-Null
    # 明确列出发布文件，避免将来误把同目录的真实配置或备份一起打包。
    foreach ($name in @('README.md', 'README-quote.md', 'bootstrap-admin.sh', 'check.sh', 'config.prod.example.yaml', 'install.sh', 'mysql-low-memory.cnf', 'nginx.conf', 'nginx-preflight.py', 'preflight.sh', 'prepare-secrets.py', 'redis-low-memory.conf', 'yia-blog.service', 'yia-blog-quote.service', 'backup.py', 'yia-blog-backup.service', 'yia-blog-backup.timer')) {
        Copy-Item -LiteralPath (Join-Path $taskRepoRoot ('deploy/ubuntu/' + $name)) -Destination (Join-Path $taskReleaseDir ('deploy/ubuntu/' + $name))
    }
    # 只携带运行源码，不携带本机语录池、venv、密钥或测试。
    $taskQuoteFiles = @(
        'README.md', 'requirements.prod.txt',
        'app/__init__.py', 'app/config.py', 'app/models.py', 'app/cleaner.py',
        'app/main.py', 'app/scheduler.py', 'app/store.py',
        'app/fetchers/__init__.py', 'app/fetchers/base.py',
        'app/fetchers/hitokoto.py', 'app/fetchers/jinrishici.py', 'app/fetchers/wikiquote.py'
    )
    foreach ($name in $taskQuoteFiles) {
        $taskQuoteSource = Join-Path $taskRepoRoot ('quote-service/' + $name)
        $taskQuoteItem = Get-Item -LiteralPath $taskQuoteSource
        if ($taskQuoteItem.PSIsContainer -or ($taskQuoteItem.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw '语录运行输入必须是普通文件。' }
        $taskQuoteTarget = Join-Path $taskReleaseDir ('quote-service/' + $name)
        New-Item -ItemType Directory -Force -Path (Split-Path $taskQuoteTarget -Parent) | Out-Null
        Copy-Item -LiteralPath $taskQuoteSource -Destination $taskQuoteTarget
    }
    Copy-Item -LiteralPath (Join-Path $taskBackendCandidate 'source/blog-server/migrations/20260913_initial_schema.sql') -Destination (Join-Path $taskReleaseDir 'initial_schema.sql')
    New-Item -ItemType Directory -Path (Join-Path $taskReleaseDir 'migrations') | Out-Null
    # 迁移仅随包提供，执行及唯一所有者绑定须按目标数据库状态明确确认。
    $taskMigrationFiles = @()
    foreach ($name in @('20260913_initial_schema.sql', '20261214_add_admin_roles.sql', '20261214_merge_admin_roles.sql', 'README.md')) {
        $taskMigrationSource = Join-Path $taskBackendCandidate ('source/blog-server/migrations/' + $name)
        # 不同源码版本的增量不同；只记录当前存在的增量，不伪造缺失迁移。
        if (-not (Test-Path -LiteralPath $taskMigrationSource)) {
            if ($name -in @('20260913_initial_schema.sql', 'README.md')) { throw '发布必需的迁移基线或说明缺失。' }
            continue
        }
        Copy-Item -LiteralPath $taskMigrationSource -Destination (Join-Path $taskReleaseDir ('migrations/' + $name))
        $taskMigrationFiles += 'migrations/' + $name
    }
    # Windows 检出可能使用 CRLF；只规范化发布副本，不改写原工作区文件。
    $taskTextFiles = @(Get-ChildItem -LiteralPath (Join-Path $taskReleaseDir 'deploy') -File -Recurse)
    $taskTextFiles += Get-ChildItem -LiteralPath (Join-Path $taskReleaseDir 'quote-service') -File -Recurse
    $taskTextFiles += Get-ChildItem -LiteralPath (Join-Path $taskReleaseDir 'migrations') -File
    $taskTextFiles += Get-Item -LiteralPath (Join-Path $taskReleaseDir 'initial_schema.sql')
    foreach ($file in $taskTextFiles) {
        $content = [IO.File]::ReadAllText($file.FullName).Replace("`r`n", "`n")
        if ($file.Name -eq 'README.md') {
            $content = $content.Replace('../../blog-server/migrations/20260913_initial_schema.sql', '../../initial_schema.sql')
        }
        [IO.File]::WriteAllText($file.FullName, $content, $taskUtf8)
    }
    $taskBaseCommit = & git -c "safe.directory=$($taskRepoRoot.Replace('\', '/'))" -C $taskRepoRoot rev-parse HEAD
    if ($LASTEXITCODE -ne 0) { throw '无法记录基础 Git 版本。' }
    $taskSourceStatus = @(& git -c "safe.directory=$($taskRepoRoot.Replace('\', '/'))" -C $taskRepoRoot status --porcelain -- blog-server blog-web quote-service deploy blog-server/migrations/20260913_initial_schema.sql)
    if ($LASTEXITCODE -ne 0) { throw '无法记录工作区状态。' }
    $taskSource = @{
        built_at = (Get-Date).ToString('o')
        base_commit = "$taskBaseCommit"
        source = 'backend from the frozen and verified candidate; frontend from the exact prebuilt and CDN-verified candidate'
        source_status = $taskSourceStatus
        target = 'linux/amd64; CGO_ENABLED=0'
        frontend_api_base = '/api/blog/v1'
        frontend_public_cdn_origin = $PublicCdnOrigin
        frontend_gate_receipt_sha256 = (Get-FileHash -LiteralPath (Join-Path $taskEntryDir 'entry-receipt.json') -Algorithm SHA256).Hash.ToLowerInvariant()
        frontend_build_proof_sha256 = (Get-FileHash -LiteralPath $FrontendBuildProof -Algorithm SHA256).Hash.ToLowerInvariant()
        frontend_cdn_manifest_sha256 = (Get-FileHash -LiteralPath $CdnManifest -Algorithm SHA256).Hash.ToLowerInvariant()
        frontend_cdn_acceptance_sha256 = (Get-FileHash -LiteralPath $CdnAcceptance -Algorithm SHA256).Hash.ToLowerInvariant()
        frontend_rebuilt_during_packaging = $false
        backend_build_proof_sha256 = (Get-FileHash -LiteralPath (Join-Path $taskReleaseDir 'BACKEND-BUILD.json') -Algorithm SHA256).Hash.ToLowerInvariant()
        backend_source_method = 'PUBLIC_ALLOWLIST_FROZEN_AND_HASHED_BEFORE_AFTER_EACH_CHECK'
        backend_binaries_rebuilt_during_packaging = $false
        quote_service = 'runtime source included; install isolated venv per deploy/ubuntu/README-quote.md'
        migration_files = $taskMigrationFiles
        migration_execution = 'manual; existing database must not replay initial schema; owner binding requires an explicitly selected account; legacy roles 2/3 merge requires audited conversion and token revocation'
        secrets_included = $false
    } | ConvertTo-Json -Depth 4
    [IO.File]::WriteAllText((Join-Path $taskReleaseDir 'SOURCE.json'), $taskSource + "`n", $taskUtf8)
    & python -B $taskBackendProducer verify --repo-root $taskRepoRoot --candidate-dir $taskBackendCandidate --package-dir $taskReleaseDir 2>&1 | Tee-Object -FilePath (Join-Path $taskLogDir 'backend-package-verify.log')
    if ($LASTEXITCODE -ne 0) { throw '发布包后端字节或构建证明发生变化，禁止归档。' }
    & python -B $taskGate check-package --build-dir $FrontendBuildDir --build-proof $FrontendBuildProof --manifest $CdnManifest --cdn-acceptance $CdnAcceptance --cdn-origin $PublicCdnOrigin --entry-dir $taskEntryDir --public-dir $taskPublicDir 2>&1 | Tee-Object -FilePath (Join-Path $taskLogDir 'frontend-gate-package.log')
    if ($LASTEXITCODE -ne 0) { throw '实际发布包未通过统一检查，禁止归档。' }
    Copy-Item -LiteralPath (Join-Path $taskEntryDir 'entry-receipt.json') -Destination (Join-Path $taskReleaseDir 'FRONTEND-GATE.json')
    $taskSums = foreach ($file in Get-ChildItem -LiteralPath $taskReleaseDir -File -Recurse | Sort-Object FullName) {
        $relative = $file.FullName.Substring($taskReleaseDir.Length + 1).Replace('\', '/')
        (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant() + '  ' + $relative
    }
    [IO.File]::WriteAllText((Join-Path $taskReleaseDir 'SHA256SUMS'), ($taskSums -join "`n") + "`n", $taskUtf8)
    & python -B $taskBackendProducer verify --repo-root $taskRepoRoot --candidate-dir $taskBackendCandidate --package-dir $taskReleaseDir 2>&1 | Tee-Object -FilePath (Join-Path $taskLogDir 'backend-prearchive-verify.log')
    if ($LASTEXITCODE -ne 0) { throw '归档前后端验证失败。' }
    $taskArchive = Join-Path $OutputRoot ($taskReleaseName + '.tar.gz')
    & python (Join-Path $taskRepoRoot 'deploy/archive-release.py') $taskReleaseDir
    if ($LASTEXITCODE -ne 0) { throw '归档创建失败。' }
    $taskArchiveHash = (Get-FileHash -LiteralPath $taskArchive -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText(($taskArchive + '.sha256'), "$taskArchiveHash  $taskReleaseName.tar.gz`n", $taskUtf8)
    [IO.File]::WriteAllText((Join-Path $OutputRoot 'latest-release.txt'), $taskReleaseName + "`n", $taskUtf8)
    Write-Output "发布包：$taskArchive"
    Write-Output "SHA256：$taskArchiveHash"
} finally {
    foreach ($key in $taskSavedEnv.Keys) {
        [Environment]::SetEnvironmentVariable($key, $taskSavedEnv[$key], 'Process')
    }
}
