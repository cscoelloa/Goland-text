# Prueba extremo a extremo: arranca el autocorrector con una configuración
# temporal, abre una ventana de prueba que teclea sola y compara el resultado.
# Durante unos segundos esa ventana toma el foco del teclado.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$exe = Join-Path $root 'dist\autocorrector.exe'
$tmp = Join-Path $env:TEMP ('ac-e2e-' + [guid]::NewGuid())
New-Item -ItemType Directory $tmp | Out-Null
$env:AUTOCORRECTOR_DIR = $tmp   # config e ignore.txt aislados de los reales

& $exe -stop
Start-Process $exe | Out-Null
Start-Sleep -Seconds 2
Push-Location $root
try {
    go run ./tools/e2e
    $code = $LASTEXITCODE

    # Con todo cargado (incluido UI Automation): ¿alguna señal de red?
    $app = Get-Process autocorrector -ErrorAction SilentlyContinue
    if ($app) {
        $net = ($app.Modules.ModuleName) -match '^(ws2_32|mswsock|winhttp|wininet|dnsapi|winnsi|rasadhlp|fwpuclnt)\.dll$'
        $tcp = Get-NetTCPConnection -OwningProcess $app.Id -ErrorAction SilentlyContinue
        $udp = Get-NetUDPEndpoint -OwningProcess $app.Id -ErrorAction SilentlyContinue
        'Módulos de red cargados : ' + $(if ($net) { $net -join ', ' } else { 'ninguno' })
        'Conexiones TCP / UDP    : {0} / {1}' -f @($tcp).Count, @($udp).Count
        'RAM (working set)       : {0:N1} MB' -f ($app.WorkingSet64 / 1MB)
    }
} finally {
    Pop-Location
    & $exe -stop
    Remove-Item -Recurse -Force $tmp
}
exit $code
