# Ejecuta las pruebas y compila dist\autocorrector.exe (sin ventana de consola).
$ErrorActionPreference = 'Stop'
Push-Location (Split-Path $PSScriptRoot -Parent)
try {
    go test ./...
    if ($LASTEXITCODE) { throw 'las pruebas fallaron' }
    New-Item -ItemType Directory -Force dist | Out-Null
    go build -trimpath -ldflags '-s -w -H=windowsgui' -o dist\autocorrector.exe ./cmd/autocorrector
    if ($LASTEXITCODE) { throw 'la compilación falló' }
    Get-Item dist\autocorrector.exe | Select-Object Name, @{n='MB'; e={[math]::Round($_.Length / 1MB, 1)}}
} finally { Pop-Location }
