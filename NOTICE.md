# Avisos de terceros

El archivo `internal/dict/data/es.dict` (incrustado en el ejecutable) se genera
con `tools/mkdict` a partir de:

- **Diccionarios hunspell de español** del proyecto *rla-es*, de Santiago Bosio
  (LibreOffice/Apache OpenOffice), en el empaquetado UTF-8 de
  [wooorm/dictionaries](https://github.com/wooorm/dictionaries) para las
  variantes AR, BO, CL, CO, CR, CU, DO, EC, GT, HN, MX, NI, PA, PE, PR, PY, SV,
  US, UY y VE. Licencia triple a elección: GNU GPL v3+, GNU LGPL v3+ o MPL
  1.1+. Texto en `third_party/LICENSE-es-dictionaries.txt`.
- **Frecuencia de palabras** de
  [hermitdave/FrequencyWords](https://github.com/hermitdave/FrequencyWords)
  (basado en OpenSubtitles), español `es_full` e inglés `en_50k`. Contenido
  bajo CC-BY-SA 4.0. Solo se usa para ordenar sugerencias y para la lista de
  palabras en inglés que nunca se corrigen.

El código del proyecto no incluye ni enlaza ninguna librería de terceros:
únicamente la biblioteca estándar de Go.
