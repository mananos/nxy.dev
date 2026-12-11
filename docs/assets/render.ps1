# Regenera los visuales de la documentacion: la portada y los diagramas (HTML de docs/assets/ -> PNG con Chromium).
#
#   powershell -File docs/assets/render.ps1 [-DryRun] [todo|portada|diagramas] [nombres...]
#
# Mismo contrato que render.sh: sin nombres regenera todo el grupo; con nombres, solo esos.
# Todo corre en Docker, que nunca baja ni construye una imagen: si falta, imprime el comando y sale con 2.
param(
    [switch]$DryRun,
    [Parameter(Position = 0)][string]$Group = 'todo',
    [Parameter(Position = 1, ValueFromRemainingArguments = $true)][string[]]$Names = @()
)

$ErrorActionPreference = 'Stop'

$Image = 'nxy-docs:1'
$ImageSize = 'unos 700 MB en disco (node, chromium, fuentes y puppeteer-core)'
$ImageBuild = 'docker build -t nxy-docs:1 docs/assets/docker'

if (@('todo', 'portada', 'diagramas') -notcontains $Group) {
    [Console]::Error.WriteLine("Grupo desconocido: $Group. Opciones: todo, portada, diagramas.")
    exit 1
}

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
Set-Location $Root

function Get-BaseNames($dir, $filter) {
    $p = Join-Path $Root $dir
    if (-not (Test-Path $p)) { return @() }
    @(Get-ChildItem -Path $p -Filter $filter -File | ForEach-Object { $_.BaseName } | Sort-Object)
}
$Diagrams = Get-BaseNames 'docs/assets/diagrams' '*.html'

switch ($Group) {
    'portada' { $Valid = @('banner') }
    'diagramas' { $Valid = $Diagrams }
    default { $Valid = @('banner') + @($Diagrams) }
}
foreach ($n in $Names) {
    if ($Valid -notcontains $n) {
        [Console]::Error.WriteLine("No existe '$n' en el grupo $Group. Nombres validos:")
        $Valid | ForEach-Object { [Console]::Error.WriteLine("  $_") }
        exit 1
    }
}

function Test-Wanted($n) { ($Names.Count -eq 0) -or ($Names -contains $n) }

function Invoke-Step {
    # Imprime el comando; lo ejecuta salvo con -DryRun.
    param([string]$Exe, [string[]]$ArgList)
    Write-Host ("+ $Exe " + ($ArgList -join ' '))
    if ($DryRun) { return }
    & $Exe @ArgList
    if ($LASTEXITCODE -ne 0) { exit 1 }
}

function Test-Docker {
    if ($DryRun) { return }
    & docker info *> $null
    if ($LASTEXITCODE -ne 0) {
        [Console]::Error.WriteLine('Docker no responde: abrí Docker Desktop y volvé a correr este comando.')
        exit 2
    }
}

function Test-Image($image, $size, $cmd) {
    if ($DryRun) { return }
    & docker image inspect $image *> $null
    if ($LASTEXITCODE -ne 0) {
        [Console]::Error.WriteLine("Falta la imagen $image (pesa $size). Este script no la baja solo; conseguila con:")
        [Console]::Error.WriteLine("  $cmd")
        exit 2
    }
}

function Step-Portada {
    Write-Host '== Portada =='
    if (-not (Test-Wanted 'banner')) { return }
    Test-Docker
    Test-Image $Image $ImageSize $ImageBuild
    Invoke-Step 'docker' @('run', '--rm', '--shm-size=1g', '-v', "${Root}:/work", '-w', '/work', $Image,
        'node', 'docs/assets/brand/captura.cjs', 'banner')
}

function Step-Diagramas {
    Write-Host '== Diagramas (HTML -> PNG) =='
    if ($Diagrams.Count -eq 0) {
        Write-Host 'No hay diagramas en docs/assets/diagrams/*.html: nada que dibujar.'
        return
    }
    $wanted = @($Diagrams | Where-Object { Test-Wanted $_ })
    if ($wanted.Count -eq 0) { return }
    Test-Docker
    Test-Image $Image $ImageSize $ImageBuild
    Invoke-Step 'docker' (@('run', '--rm', '--shm-size=1g', '-v', "${Root}:/work", '-w', '/work', $Image,
            'node', 'docs/assets/brand/captura.cjs', 'diagrama') + $wanted)
}

switch ($Group) {
    'todo' { Step-Portada; Step-Diagramas }
    'portada' { Step-Portada }
    'diagramas' { Step-Diagramas }
}
