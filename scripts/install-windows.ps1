param(
    [switch]$SkipBuild,
    [switch]$Start,
    [switch]$AutoStart,
    [switch]$WithMemory,
    [switch]$WithWebhooks,
    [int]$Port = 8088,
    [string]$WorkspaceDir = ""
)

$ErrorActionPreference = "Stop"

$RepoRoot = Split-Path -Parent $PSScriptRoot
if (-not $WorkspaceDir) {
    $WorkspaceDir = $RepoRoot
}

$InstallBinDir = Join-Path $env:LOCALAPPDATA "agy\bin"
$DataDir = Join-Path $env:LOCALAPPDATA "agy-gateway"
$LogDir = Join-Path $DataDir "logs"
$EnvFile = Join-Path $DataDir ".env"

New-Item -ItemType Directory -Force -Path $InstallBinDir, $DataDir, $LogDir | Out-Null

Write-Host "==> [1/4] Parando instancias antigas do AGY Gateway / Cockpit..." -ForegroundColor Cyan
Get-Process -Name "agy-gateway", "agy-cockpit" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
$ttydConn = Get-NetTCPConnection -LocalPort 7681 -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($ttydConn) {
    Stop-Process -Id $ttydConn.OwningProcess -Force -ErrorAction SilentlyContinue
}
Start-Sleep -Milliseconds 400

if (-not $SkipBuild) {
    Write-Host "==> [2/4] Compilando frontend Svelte 5 e binarios Go..." -ForegroundColor Cyan
    $npmCmd = Get-Command npm -ErrorAction SilentlyContinue
    $distIndex = Join-Path $RepoRoot "backend-go\internal\web\static\dist\index.html"
    if ($npmCmd) {
        Push-Location (Join-Path $RepoRoot "frontend")
        try {
            if (-not (Test-Path "node_modules")) {
                npm install --no-audit --no-fund
                if ($LASTEXITCODE -ne 0) { throw "npm install falhou ($LASTEXITCODE)" }
            }
            npm run build
            if ($LASTEXITCODE -ne 0) { throw "npm run build falhou ($LASTEXITCODE)" }
        } finally {
            Pop-Location
        }
    } elseif (Test-Path $distIndex) {
        Write-Host "    Aviso: npm nao encontrado; usando bundle web pre-compilado do repositorio." -ForegroundColor Yellow
    } else {
        throw "Node.js/npm necessario para compilar o frontend na primeira vez."
    }

    $env:CGO_ENABLED = "0"
    Push-Location (Join-Path $RepoRoot "backend-go")
    try {
        go build -o agy-gateway.exe ./cmd/agy-gateway
        if ($LASTEXITCODE -ne 0) { throw "go build agy-gateway.exe falhou ($LASTEXITCODE)" }
    } finally {
        Pop-Location
    }

    Push-Location (Join-Path $RepoRoot "packages\cockpit")
    try {
        go build -o agy-cockpit.exe ./cmd/agy-cockpit
        if ($LASTEXITCODE -ne 0) { throw "go build agy-cockpit.exe falhou ($LASTEXITCODE)" }
    } finally {
        Pop-Location
    }
}

Write-Host "==> [3/4] Instalando binarios, .env e atalhos silenciosos em $InstallBinDir..." -ForegroundColor Cyan
$GatewaySrc = Join-Path $RepoRoot "backend-go\agy-gateway.exe"
$CockpitSrc = Join-Path $RepoRoot "packages\cockpit\agy-cockpit.exe"
$IconSrc = Join-Path $RepoRoot "backend-go\cmd\agy-gateway\app.ico"

Copy-Item -Path $GatewaySrc -Destination (Join-Path $InstallBinDir "agy-gateway.exe") -Force
if (Test-Path $CockpitSrc) {
    Copy-Item -Path $CockpitSrc -Destination (Join-Path $InstallBinDir "agy-cockpit.exe") -Force
}
if (Test-Path $IconSrc) {
    Copy-Item -Path $IconSrc -Destination (Join-Path $InstallBinDir "agy-gateway.ico") -Force
}

$ResolvedAgyBin = Join-Path $env:USERPROFILE ".gemini\bin\agy.exe"
if (-not (Test-Path $ResolvedAgyBin)) {
    $cmdAgy = Get-Command agy -ErrorAction SilentlyContinue
    if ($cmdAgy) { $ResolvedAgyBin = $cmdAgy.Source } else { $ResolvedAgyBin = "agy" }
}

function New-RandomHexSecret {
    $rngBytes = New-Object byte[] 24
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($rngBytes)
    return ([System.BitConverter]::ToString($rngBytes) -replace "-", "").ToLowerInvariant()
}

function Set-DotEnvKeys([string]$Path, [hashtable]$Updates) {
    $lines = if (Test-Path $Path) { @(Get-Content $Path -Encoding UTF8) } else { @() }
    foreach ($entry in $Updates.GetEnumerator()) {
        $key = [string]$entry.Key
        $val = [string]$entry.Value
        $found = $false
        $lines = @(foreach ($line in $lines) {
            if ($line -match "^\s*$([regex]::Escape($key))\s*=") {
                $found = $true
                "$key=$val"
            } else {
                $line
            }
        })
        if (-not $found) {
            $lines += "$key=$val"
        }
    }
    $content = ($lines -join "`r`n").TrimEnd() + "`r`n"
    [System.IO.File]::WriteAllText($Path, $content, [System.Text.UTF8Encoding]::new($false))
}

if (-not (Test-Path $EnvFile)) {
    $CockpitToken = New-RandomHexSecret
    $WebhookSecret = if ($WithWebhooks) { New-RandomHexSecret } else { "" }
    $defaultEnv = @"
GATEWAY_MODE=standalone
PORT=$Port
ENABLE_TERMINAL=true
ENABLE_TELEMETRY=true
ENABLE_COCKPIT=true
ENABLE_OLLAMA=true
COCKPIT_ADDR=127.0.0.1:8099
COCKPIT_URL=http://127.0.0.1:8099
COCKPIT_ALLOW_POWER=false
COCKPIT_TOKEN=$CockpitToken
TTYD_WS_URL=ws://127.0.0.1:7681/terminal/ws
AGY_BIN=$ResolvedAgyBin
AGY_WORKSPACE=$WorkspaceDir
ENABLE_WEBHOOKS=$(if ($WithWebhooks) { "true" } else { "false" })
$(if ($WithWebhooks) { "WEBHOOK_SECRET=$WebhookSecret" } else { "# WEBHOOK_SECRET=" })
ENABLE_AI_MEMORY=$(if ($WithMemory) { "true" } else { "false" })
$(if ($WithMemory) { "AI_MEMORY_SERVER_URL=http://127.0.0.1:49374/mcp" } else { "" })
"@
    [System.IO.File]::WriteAllText($EnvFile, ($defaultEnv.TrimEnd() + "`r`n"), [System.Text.UTF8Encoding]::new($false))
} else {
    $curEnv = Get-Content $EnvFile -Raw -ErrorAction SilentlyContinue
    $updates = @{}
    if (-not ($curEnv -match "(?m)^\s*AGY_WORKSPACE=")) {
        $updates["AGY_WORKSPACE"] = $WorkspaceDir
    }
    if ($WithWebhooks) {
        $updates["ENABLE_WEBHOOKS"] = "true"
        if (-not ($curEnv -match "(?m)^\s*WEBHOOK_SECRET=\S+")) {
            $updates["WEBHOOK_SECRET"] = New-RandomHexSecret
        }
    }
    if ($updates.Count -gt 0) {
        Set-DotEnvKeys -Path $EnvFile -Updates $updates
    }
}

if ($WithWebhooks) {
    Write-Host "    Webhooks ativados em $EnvFile (ENABLE_WEBHOOKS=true). Copie WEBHOOK_SECRET para AGY_GATEWAY_SECRET no Aegys Bot." -ForegroundColor Cyan
}

if ($WithMemory) {
    Write-Host "    Sidecar ai-memory habilitado (ENABLE_AI_MEMORY=true). Suba o container com: docker compose --profile memory up -d" -ForegroundColor Cyan
}

$InstallGatewayExe = Join-Path $InstallBinDir "agy-gateway.exe"
$DaemonScriptPath = Join-Path $InstallBinDir "start-agy-daemons.ps1"
if (Test-Path $DaemonScriptPath) { Remove-Item $DaemonScriptPath -Force -ErrorAction SilentlyContinue }

$StartupVbs = Join-Path $InstallBinDir "agy-startup.vbs"
$OpenVbs = Join-Path $InstallBinDir "agy-open.vbs"
if (Test-Path $OpenVbs) {
    Remove-Item $OpenVbs -Force -ErrorAction SilentlyContinue
}

if ($AutoStart) {
    & $InstallGatewayExe --autostart on
    if ($LASTEXITCODE -ne 0) { throw "Falha ao ativar auto-start" }
} else {
    & $InstallGatewayExe --autostart off | Out-Null
    Write-Host "    Auto-start ao ligar/logar desativado (pode alternar no painel [7] a qualquer momento)." -ForegroundColor Green
}

$env:AGY_WORKSPACE = $WorkspaceDir
& $InstallGatewayExe --sync-shortcuts | Out-Null
if ($LASTEXITCODE -ne 0) { Write-Host "    Aviso: nao foi possivel sincronizar atalhos automaticamente." -ForegroundColor Yellow }

if ($Start) {
    Write-Host "==> [4/4] Abrindo painel interativo do AGY..." -ForegroundColor Cyan
    Start-Process -FilePath $InstallGatewayExe -ArgumentList "--panel" -WorkingDirectory $WorkspaceDir
}

Write-Host "==> Instalacao Windows concluida! Use o atalho AGY (Menu Iniciar ou Area de Trabalho) para controlar e ativar Auto-Start se quiser." -ForegroundColor Green
