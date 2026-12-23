param(
    [Parameter(Mandatory=$true)]
    [ValidateSet('prepare','create','read','baseline','optimize','retest','stop','reset','verify')]
    [string]$Action,
    [ValidateRange(1,1000)][int]$Owners = 1000,
    [ValidateRange(1,1000)][int]$PerOwner = 100,
    [ValidateRange(1,64)][int]$VUs = 8,
    [ValidateRange(5,300)][int]$Seconds = 30,
    [ValidateRange(1,10)][int]$Repeats = 3,
    [ValidateRange(1024,65535)][int]$ApiPort = 18080,
    [ValidateRange(1024,65535)][int]$DbPort = 15433,
    [string]$ResultGroup = 'baseline',
    [switch]$ConfirmReset,
    [switch]$SkipBuild
)

$ErrorActionPreference = 'Stop'
if ($Owners * $PerOwner -gt 100000 -or $ApiPort -eq $DbPort -or $ResultGroup -notmatch '^[a-zA-Z0-9_-]+$') {
    throw 'Invalid benchmark parameters.'
}
$root = Split-Path -Parent $PSScriptRoot
$local = Join-Path $PSScriptRoot '.local'
$results = Join-Path $PSScriptRoot 'results'
$envFile = Join-Path $local 'perf.env'
$manifestFile = Join-Path $local 'manifest.json'
$utf8 = New-Object System.Text.UTF8Encoding($false)
$project = 'music-perf'
$dockerCommand = Get-Command docker.exe,docker -ErrorAction SilentlyContinue | Select-Object -First 1
if ($dockerCommand) { $docker = $dockerCommand.Source }
else { $docker = Join-Path $env:LOCALAPPDATA 'Programs\DockerDesktop\resources\bin\docker.exe' }
if (-not (Test-Path -LiteralPath $docker)) { throw 'Docker CLI is unavailable. Start Docker Desktop.' }

New-Item -ItemType Directory -Force -Path $local,$results | Out-Null
if (-not (Test-Path -LiteralPath $envFile)) {
    $keys = @('DOCKER_POSTGRES_PASSWORD','MUSIC_MIGRATOR_PASSWORD','MUSIC_API_PASSWORD','MUSIC_AUTH_PASSWORD','MUSIC_USERS_PASSWORD','MUSIC_ARTIST_PASSWORD','MUSIC_MONITOR_PASSWORD')
    $entries = @($keys | ForEach-Object { "$_=$([guid]::NewGuid().ToString('N'))" })
    $entries += @("DOCKER_HTTP_PORT=$ApiPort", "DOCKER_POSTGRES_PORT=$DbPort", 'APP_COOKIE_SECURE=false', 'APP_SESSION_TTL=24h', 'MUSIC_API_POOL_MAX_CONNS=8', 'MUSIC_API_POOL_ACQUIRE_TIMEOUT=250ms', 'LOG_LEVEL=info')
    [IO.File]::WriteAllLines($envFile, [string[]]$entries, $utf8)
}
$settings = @{}
foreach ($line in Get-Content -LiteralPath $envFile) {
    if ($line -match '^([A-Z_]+)=(.*)$') { $settings[$Matches[1]] = $Matches[2] }
}
if ($settings.DOCKER_HTTP_PORT -ne "$ApiPort" -or $settings.DOCKER_POSTGRES_PORT -ne "$DbPort") {
    throw 'The existing test environment uses different ports. Supply its port parameters.'
}

# Explicit environment settings take precedence over inherited shell variables.
$previousEnvironment = @{}
foreach ($key in @($settings.Keys) + 'PGPASSWORD') {
    $previousEnvironment[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
}
foreach ($key in $settings.Keys) { Set-Item -Path "Env:$key" -Value $settings[$key] }
$compose = @('compose','-p',$project,'--env-file',$envFile,'-f',(Join-Path $root 'compose.yaml'),'-f',(Join-Path $PSScriptRoot 'compose.perf.yaml'))
function Invoke-Compose([string[]]$Command) {
    & $docker @compose @Command
    if ($LASTEXITCODE -ne 0) { throw "Docker Compose command failed (exit $LASTEXITCODE): $($Command[0])" }
}

function Save-Text([string]$Path, [string[]]$Lines) {
    [IO.File]::WriteAllLines($Path, $Lines, $utf8)
}

function Invoke-DB([string[]]$Arguments) {
    $env:PGPASSWORD = $settings.DOCKER_POSTGRES_PASSWORD
    $command = @('exec','-T','-e','PGPASSWORD','db','psql','-X','-w','-U','music','-d','music','-v','ON_ERROR_STOP=1') + $Arguments
    try { Invoke-Compose $command }
    finally { Remove-Item Env:PGPASSWORD -ErrorAction SilentlyContinue }
}

function Invoke-SQLFile([string]$Name, [string[]]$Arguments = @()) {
    $path = Join-Path $PSScriptRoot $Name
    $env:PGPASSWORD = $settings.DOCKER_POSTGRES_PASSWORD
    try {
        Get-Content -LiteralPath $path -Raw -Encoding UTF8 | & $docker @compose exec -T -e PGPASSWORD db psql -X -w -U music -d music -v ON_ERROR_STOP=1 @Arguments
        if ($LASTEXITCODE -ne 0) { throw "SQL failed: $Name" }
    } finally { Remove-Item Env:PGPASSWORD -ErrorAction SilentlyContinue }
}

function Get-Manifest {
    if (-not (Test-Path -LiteralPath $manifestFile)) { throw 'Run prepare first.' }
    $data = Get-Content -LiteralPath $manifestFile -Raw | ConvertFrom-Json
    if ($data.runId -notmatch '^[a-f0-9]{12}$' -or $data.port -ne $ApiPort) { throw 'Invalid manifest.' }
    return $data
}

function Get-Variables {
    $data = Get-Manifest
    return @('-v',"run_id=$($data.runId)",'-v',"owners=$($data.ownerCount)",'-v',"per_owner=$($data.perOwner)")
}

function Get-VerifiedDataset([string]$File) {
    $variables = Get-Variables
    $jsonLines = @(Invoke-SQLFile 'verify.sql' (@('-qAt') + $variables))
    Save-Text $File $jsonLines
    return ($jsonLines -join "`n" | ConvertFrom-Json)
}

function Assert-Dataset($data) {
    $manifest = Get-Manifest
    if ($data.actual -ne $data.expected -or $data.total_playlist_rows -ne $data.expected -or $data.matched -ne $data.expected -or
        $data.distinct_titles -ne $data.expected -or $data.owners_with_playlists -ne $manifest.ownerCount -or
        $data.min_per_owner -ne $manifest.perOwner -or $data.max_per_owner -ne $manifest.perOwner) {
        throw 'Dataset is incomplete or contains duplicate/misassigned playlists. See verification report.'
    }
}

function Assert-Stand {
    $health = Invoke-RestMethod -Uri "http://127.0.0.1:$ApiPort/health" -TimeoutSec 10
    if ($health.status -ne 'ok') { throw 'Test stand is unhealthy.' }
    $id = (Invoke-Compose @('ps','-q','server') | Select-Object -First 1)
    if (-not $id) { throw 'Test API container is not running.' }
    $labels = & $docker inspect --format '{{json .Config.Labels}}' $id | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0 -or $labels.'com.docker.compose.project' -ne $project) { throw 'Unexpected API container.' }
}

function Snapshot([string]$Directory, [string]$Label) {
    $stats = @(Invoke-Compose @('ps','-q','server','auth','db'))
    if ($stats.Count) {
        $samples = & $docker stats --no-stream --format '{{json .}}' @stats
        if ($LASTEXITCODE -ne 0) { throw 'docker stats failed' }
        Save-Text (Join-Path $Directory "$Label-containers.jsonl") @($samples)
    }
    $info = Invoke-DB @('-At','-c',"SELECT json_build_object('database_bytes',pg_database_size(current_database()),'connections',(SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()),'active',(SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND state='active'), 'max_connections',current_setting('max_connections'));")
    Save-Text (Join-Path $Directory "$Label-db.json") @($info)
}

function Invoke-Load([string]$Script, [string]$Group, [string]$Name, [int]$Duration = $Seconds, [switch]$Reconcile) {
    $directory = Join-Path $results $Group
    New-Item -ItemType Directory -Force -Path $directory | Out-Null
    $file = Join-Path $directory "$Name.json"
    if (Test-Path -LiteralPath $file) { throw "Result already exists: $file. Use a new result group or name." }
    Snapshot $directory "$Name-before"
    $reconcileValue = if ($Reconcile) { '1' } else { '0' }
    $envArgs = @('-e',"PERF_VUS=$VUs",'-e',"PERF_DURATION=${Duration}s",'-e',"PERF_RECONCILE=$reconcileValue",'-e',"PERF_SUMMARY=/results/$Group/$Name.json")
    $command = @('run','--rm','--no-deps','-T') + $envArgs + @('k6','run',"/work/$Script.js")
    # Sample during the actual load. The synchronous CLI output remains visible.
    $job = Start-Job -ScriptBlock {
        param($DockerPath,$ProjectName,$Destination)
        while ($true) {
            $ids = @(& $DockerPath ps --filter "label=com.docker.compose.project=$ProjectName" --format '{{.ID}}')
            if ($ids.Count) {
                $lines = @(& $DockerPath stats --no-stream --format '{{json .}}' @ids 2>$null)
                $stamp = [DateTime]::UtcNow.ToString('o')
                foreach($line in $lines) {
                    try {
                        $diskFree = if ($env:OS -eq 'Windows_NT') { [System.IO.DriveInfo]::new('C').AvailableFreeSpace } else { $null }
                        $sample = [pscustomobject]@{ timestamp=$stamp; disk_free_bytes=$diskFree; container=($line | ConvertFrom-Json) }
                        Add-Content -Encoding UTF8 -LiteralPath $Destination -Value ($sample | ConvertTo-Json -Compress -Depth 4)
                    } catch { }
                }
                if ($env:OS -eq 'Windows_NT' -and [System.IO.DriveInfo]::new('C').AvailableFreeSpace -lt 600MB) {
                    $loadContainers = @(& $DockerPath ps --filter "label=com.docker.compose.project=$ProjectName" --filter 'label=com.docker.compose.service=k6' --format '{{.ID}}')
                    if ($loadContainers.Count) { & $DockerPath stop @loadContainers | Out-Null }
                    break
                }
            }
            Start-Sleep -Seconds 5
        }
    } -ArgumentList $docker,$project,(Join-Path $directory "$Name-monitor.jsonl")
    try {
        & $docker @compose @command
        $exit = $LASTEXITCODE
    } finally {
        Stop-Job $job -ErrorAction SilentlyContinue
        Remove-Job $job -Force -ErrorAction SilentlyContinue
    }
    Snapshot $directory "$Name-after"
    if (-not (Test-Path -LiteralPath $file)) { throw "No k6 summary saved for $Name (exit $exit)" }
    if ($exit -ne 0) {
        if ($Script -eq 'create') {
            Write-Warning "k6 creation checks failed in $Name; verifying persisted rows before reconciliation. Summary retained."
        } else {
            throw "k6 read checks failed in $Name. Summary retained: $file"
        }
    }
}

function Save-Explain([string]$Directory) {
    $variables = Get-Variables
    $plan = Invoke-SQLFile 'explain.sql' $variables
    Save-Text (Join-Path $Directory 'explain.txt') @($plan)
}

function Save-Statements([string]$Directory, [string]$Name) {
    $rows = Invoke-SQLFile 'statements.sql'
    Save-Text (Join-Path $Directory "$Name-statements.txt") @($rows)
}

function Run-Read([string]$Group) {
    Assert-Stand
    $directory = Join-Path $results $Group
    New-Item -ItemType Directory -Force -Path $directory | Out-Null
    Assert-Dataset (Get-VerifiedDataset (Join-Path $directory 'dataset.json'))
    Invoke-DB @('-q','-c','ANALYZE playlist; ANALYZE playlist_item; ANALYZE account; ANALYZE track;') | Out-Null
    Save-Explain $directory
    Invoke-Load 'read' $Group 'warmup' 10
    for ($i=1; $i -le $Repeats; $i++) {
        Invoke-DB @('-q','-c','SELECT db_metrics.pg_stat_statements_reset();') | Out-Null
        Invoke-Load 'read' $Group "read-$i"
        Save-Statements $directory "read-$i"
        if ($i -lt $Repeats) { Start-Sleep -Seconds 5 }
    }
}

function Run-Create([string]$Group) {
    Assert-Stand
    $directory = Join-Path $results $Group
    New-Item -ItemType Directory -Force -Path $directory | Out-Null
    $before = Get-VerifiedDataset (Join-Path $directory 'dataset-before.json')
    if ($before.total_playlist_rows -ne 0) { throw 'Creation measurement requires an empty playlist table. Use reset or read.' }
    Invoke-DB @('-q','-c','SELECT db_metrics.pg_stat_statements_reset();') | Out-Null
    Invoke-Load 'create' $Group 'create'
    Save-Statements $directory 'create'
    $after = Get-VerifiedDataset (Join-Path $directory 'dataset-after-create.json')
    if ($after.actual -lt $after.expected -and $after.actual -eq $after.matched) {
        $variables = Get-Variables
        $missing = @(Invoke-SQLFile 'missing.sql' (@('-qAt') + $variables))
        Save-Text (Join-Path $local 'pending.json') $missing
        Invoke-Load 'create' $Group 'reconcile' -Reconcile
        $after = Get-VerifiedDataset (Join-Path $directory 'dataset-after-reconcile.json')
    }
    Assert-Dataset $after
    Write-Host "Verified exactly $($after.actual) playlists."
}

try { switch ($Action) {
    'prepare' {
        $configJson = @(Invoke-Compose @('config','--format','json')) -join "`n"
        $config = $configJson | ConvertFrom-Json
        foreach ($service in @('server','users')) {
            $volumes = @($config.services.$service.volumes | Where-Object target -eq '/app/media')
            if ($config.services.$service.image -ne 'navse200-backend:perf' -or $volumes.Count -ne 1 -or $volumes[0].source -ne 'perf_media') { throw "Unsafe merged Compose configuration: $service" }
        }
        if ($config.name -ne $project -or $config.volumes.postgres_data.name -ne 'music-perf_postgres_data') { throw 'Unexpected Compose database volume.' }
        $up = @('up','-d','--wait')
        if (-not $SkipBuild) { $up += '--build' }
        Invoke-Compose ($up + 'server')
        Assert-Stand
        if (-not (Test-Path -LiteralPath $manifestFile)) {
            # The final project may already contain the tested index in a migration.
            # Reproduce the original baseline on the isolated database only.
            Invoke-DB @('-q','-c','DROP INDEX IF EXISTS public.playlist_owner_created_idx;') | Out-Null
        }
        $ddl = Join-Path $PSScriptRoot 'init.sql'
        if (-not (Test-Path -LiteralPath $ddl)) {
            $env:PGPASSWORD = $settings.DOCKER_POSTGRES_PASSWORD
            try { Invoke-Compose @('exec','-T','-e','PGPASSWORD','db','pg_dump','-U','music','-d','music','--schema-only','--no-owner','--no-privileges','-f','/tmp/perf-init.sql') }
            finally { Remove-Item Env:PGPASSWORD -ErrorAction SilentlyContinue }
            Invoke-Compose @('cp','db:/tmp/perf-init.sql',$ddl)
        }
        & node (Join-Path $PSScriptRoot 'prepare.mjs') $local $ApiPort $Owners $PerOwner
        if ($LASTEXITCODE -ne 0) { throw 'Account preparation failed.' }
        $environment = [ordered]@{
            recorded_at = [DateTime]::UtcNow.ToString('o')
            commit = (& git -C $root rev-parse HEAD)
            docker = (& $docker version --format '{{.Server.Version}}')
            compose = (& $docker compose version --short)
            docker_cpu = (& $docker info --format '{{.NCPU}}')
            docker_ram_bytes = (& $docker info --format '{{.MemTotal}}')
            postgres = (Invoke-DB @('-At','-c','SHOW server_version;'))
            k6_image = 'grafana/k6:1.0.0'
            api_pool = $settings.MUSIC_API_POOL_MAX_CONNS
            api_pool_acquire_timeout = $settings.MUSIC_API_POOL_ACQUIRE_TIMEOUT
            owners = $Owners; per_owner = $PerOwner
        }
        $environmentDirectory = Join-Path $results $ResultGroup
        New-Item -ItemType Directory -Force -Path $environmentDirectory | Out-Null
        Save-Text (Join-Path $environmentDirectory 'environment.json') @($environment | ConvertTo-Json -Depth 4)
    }
    'create' { Run-Create $ResultGroup }
    'read' { Run-Read $ResultGroup }
    'baseline' { Run-Create $ResultGroup; Run-Read $ResultGroup }
    'optimize' {
        Assert-Stand
        if (-not (Test-Path -LiteralPath (Join-Path $results "$ResultGroup/explain.txt"))) { throw 'Run baseline and review the plan before applying the index.' }
        Invoke-SQLFile 'optimizations/001_playlist_owner_index.sql'
    }
    'retest' { Run-Read $ResultGroup }
    'verify' { $group=Join-Path $results $ResultGroup; New-Item -ItemType Directory -Force -Path $group | Out-Null; $data=Get-VerifiedDataset (Join-Path $group 'verification.json'); $data; Assert-Dataset $data }
    'stop' { Invoke-Compose @('stop') }
    'reset' {
        if (-not $ConfirmReset) { throw 'Supply -ConfirmReset to delete only the isolated music-perf volumes and dataset.' }
        Invoke-Compose @('down','--volumes')
        foreach ($name in @('manifest.json','credentials.json','sessions.json','sessions.json.tmp','pending.json')) {
            $file = Join-Path $local $name
            if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file -Force }
        }
    }
} } finally {
    foreach ($key in $previousEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($key, $previousEnvironment[$key], 'Process')
    }
}
