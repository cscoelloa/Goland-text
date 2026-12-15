# Descarga los diccionarios hunspell (wooorm/dictionaries) y las listas de
# frecuencia (hermitdave/FrequencyWords) y regenera internal\dict\data\es.dict.
# Es lo único del proyecto que usa internet, y solo al desarrollar: el
# ejecutable final no contiene código de red.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$base = 'https://raw.githubusercontent.com/wooorm/dictionaries/main/dictionaries'
$variants = 'AR BO CL CO CR CU DO EC GT HN MX NI PA PE PR PY SV US UY VE'.Split(' ')

foreach ($v in $variants) {
    $dir = Join-Path $root "dictsrc\es-$v"      # un directorio propio por descarga
    New-Item -ItemType Directory -Force $dir | Out-Null
    foreach ($ext in 'dic', 'aff') {
        Invoke-WebRequest "$base/es-$v/index.$ext" -OutFile (Join-Path $dir "index.$ext")
    }
}

$freq = 'https://raw.githubusercontent.com/hermitdave/FrequencyWords/master/content/2018'
New-Item -ItemType Directory -Force (Join-Path $root 'freqsrc\es'), (Join-Path $root 'freqsrc\en') | Out-Null
Invoke-WebRequest "$freq/es/es_full.txt" -OutFile (Join-Path $root 'freqsrc\es\es_full.txt')
Invoke-WebRequest "$freq/en/en_50k.txt"  -OutFile (Join-Path $root 'freqsrc\en\en_50k.txt')

Push-Location $root
try {
    go run ./tools/mkdict -dicts dictsrc -freq-es freqsrc/es/es_full.txt -freq-en freqsrc/en/en_50k.txt -out internal/dict/data/es.dict
} finally { Pop-Location }
