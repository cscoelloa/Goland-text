# autocorrector-es

Autocorrector ortográfico de español latinoamericano para Windows. Corrige
mientras escribes en **cualquier aplicación** (navegador, Word, chats,
terminal…), 100 % local y escrito en Go.

```
tambien  →  también        Informacion  →  Información        holaa  →  hola
```

## Instalar

Requiere Windows 10 (1607) o superior y [Go](https://go.dev/dl/) (la versión
que indica `go.mod`). No hay dependencias que descargar.

```powershell
git clone https://github.com/cscoelloa/Goland-text.git
cd Goland-text
.\scripts\build.ps1                       # pruebas + dist\autocorrector.exe
.\dist\autocorrector.exe -install         # copia a %LOCALAPPDATA%, inicia con Windows y arranca
```

Aparece un icono verde «ñ» en la bandeja del sistema. Para quitarlo todo:
`autocorrector.exe -uninstall`. Otros comandos: `-stop`, `-check palabra`
(muestra cómo se corregiría, sin tocar el teclado).

| Acción | Cómo |
|---|---|
| Pausar / reanudar | `Ctrl+Alt+F9`, doble clic en el icono, o menú (clic derecho) |
| Deshacer una corrección | `Retroceso` justo después de una corrección hecha con Espacio: vuelve a tu palabra y **no la vuelve a corregir** (con Enter el texto ya se envió, así que no se puede deshacer) |
| Iniciar con Windows | menú de la bandeja, o `-install` / `-uninstall` |

## Qué corrige (y qué no)

Corrige al pulsar **Espacio o Enter**, solo cuando la palabra no existe en el
diccionario (~690 000 formas: conjugaciones, plurales, regionalismos de 20
países) y hay una corrección clara:

1. **Tildes y ñ faltantes**: `tambien`, `espanol`, `pais`, `mexico → México`.
   En palabras de 3 letras solo las más comunes (`dia`, `asi`, `ahi`, `mia`);
   `max`, `min`, `pag`, `num` o `uni` se quedan como están.
2. **Un error de tecleo**: letra de más, de menos, cambiada o letras
   intercambiadas (`holaa`, `hoal`, `komo`, `hablr → hablar`). Solo si la
   candidata es una palabra común y gana con claridad a las demás. En palabras
   de 3 letras solo se arregla si la candidata es de las más comunes, empieza
   igual, tiene 3 letras y lo escrito lleva una vocal (`qre → que`); `cdn`,
   `ptr`, `cmd` o `src` no se tocan.
3. **Letras omitidas** (hasta dos, en palabras de 5+ letras): `tambn → también`,
   `infrmcion → información`, `prgrma → programa`. Lo escrito debe estar dentro
   de la candidata, en orden y empezando igual, y la candidata debe ser común.
4. **Mayúscula de más** (un Shift que se pegó): `serIa → sería`,
   `tamBien → también`, `TEngo → Tengo`. Es una sola mayúscula en medio de la
   palabra, o dos al principio, y solo se arregla si el resultado es una palabra
   válida o corregible. `iPhone`, `WhatsApp`, `macOS`, `getValue` o las SIGLAS
   no se tocan.
5. **Mayúscula al empezar una oración**: después de `.`, `?`, `!` (con comillas
   o paréntesis de cierre detrás, si los hay) o de Enter, la primera palabra se
   escribe con mayúscula si está en el diccionario: `hola. como estas →
   hola. Como estas`. No se aplica tras `...` o `…`, tras abreviaturas
   (`etc.`, `Sr.`, `p.ej.`) o iniciales (`J.`), ni en terminales. Tampoco a la
   primera palabra que escribes después de un clic, una flecha, un atajo o un
   cambio de ventana: ahí el programa no sabe si estás al principio de una
   oración. Retroceso no la deshace (sigue borrando el espacio). Se apaga con
   `"capitalize_sentences": false`.

No toca: palabras ya válidas (no corrige `esta` → `está`, eso requiere
contexto), SIGLAS, `camelCase`, tokens con números, rutas, `archivo.txt`,
`@usuario`, palabras que empiezan con mayúscula a mitad de frase (nombres
propios), inglés y términos técnicos frecuentes (`status`, `commit`,
`whatsapp`…), ni corrige palabras de menos de 3 letras (solo les pone la
mayúscula inicial de oración). En **terminales** es más estricto: ignora el
primer token de cada línea (el comando), no pone mayúsculas y no corrige
errores de tecleo en palabras de menos de 5 letras.

## Cómo funciona

```
 tecla ─▶ hook de teclado ─▶ ¿qué carácter es? ─▶ palabra en curso ─┐
 (Windows)  (WH_KEYBOARD_LL)   (distribución,        (solo la actual) │ Espacio/Enter
                                tildes, Shift)                        ▼
 aplicación ◀── SendInput ◀── corrección ◀── diccionario ◀── ¿es candidata?
 (recibe el texto   (Retroceso×n +        (tildes, 1 error,    (filtros de
  ya corregido)      letras + tu tecla)     letras omitidas)     seguridad)
```

1. **Hook global.** El programa registra un hook de teclado de bajo nivel
   (`SetWindowsHookEx`, `WH_KEYBOARD_LL`) en un hilo con bucle de mensajes.
   Windows lo avisa de cada tecla *antes* de que llegue a la aplicación. Un
   segundo hook, de ratón, solo detecta clics: si cambió el cursor de sitio,
   la palabra en curso ya no es fiable y se olvida.
2. **Tecla → carácter.** Con `ToUnicodeEx` se averigua qué letra produce la
   tecla en *tu* distribución (Shift, Bloq Mayús, AltGr). Se usa el flag `0x4`,
   que no altera el estado del teclado, para que las teclas muertas (`´`, `¨`)
   sigan componiendo bien en la aplicación; la combinación `´`+`a` = `á` la
   calcula el programa por su cuenta para saber qué letra quedó escrita.
3. **Palabra en curso.** El motor (`internal/engine`) solo guarda los
   caracteres desde el último espacio. Se olvidan con clics, flechas, Tab,
   Ctrl/Alt/Win+tecla, cambio de ventana y Escape. Nada se escribe a disco.
4. **Al pulsar Espacio o Enter** la palabra se separa en signos iniciales
   (`¿`), palabra y signos finales (`?`), y pasa por los filtros: no corregir si
   es válida, SIGLA, `camelCase`, tiene números o símbolos, es un nombre propio
   a mitad de frase, está en la lista de inglés/términos técnicos o en tu
   `ignore.txt`. Antes de esto, una mayúscula suelta (`serIa`) se baja a
   minúscula, y si el motor vio terminar una oración la palabra se escribirá
   con mayúscula inicial.
5. **Buscar la corrección** (`internal/dict`). El diccionario son ~690 000
   palabras ordenadas (búsqueda binaria) más un índice «plegado» sin tildes.
   Tres pasos, del más al menos seguro:
   - *mismas letras sin tildes*: `tambien` → `también`;
   - *una edición* (borrar, insertar, cambiar, intercambiar): `holaa` → `hola`;
   - *letras omitidas*: `prgrma` → `programa`.

   Se ordena por frecuencia de uso real y **solo se corrige si el ganador es
   común y le saca ventaja clara al segundo**; ante la duda no se toca.
6. **Aplicar el cambio.** Se «traga» la tecla Espacio/Enter y, con una sola
   llamada a `SendInput`, se envían: los Retroceso necesarios, solo las letras
   desde la primera que cambia, y por último tu tecla original. La aplicación
   ve texto ya corregido, como si lo hubieras escrito tú. Estos eventos llevan
   una firma propia para que el hook no los procese de nuevo.
7. **Contraseñas.** Antes del paso 6 se comprueba que el campo no sea de
   contraseña (ver más abajo). Si hay duda, no se corrige.
8. **Deshacer.** Si el siguiente gesto es Retroceso, se restituye tu palabra y
   se guarda en `ignore.txt` para no volver a corregirla.

Todo ocurre en un único hilo (sin bloqueos ni condiciones de carrera); la
consulta de contraseñas va en otro hilo propio. El diccionario se genera una
sola vez, al desarrollar, con `tools/mkdict` (expande los afijos hunspell,
añade frecuencias y escribe `internal/dict/data/es.dict`); queda incrustado en
el ejecutable y se lee directamente de él sin copiarlo a memoria.

## Privacidad: todo local, verificable

- **Sin red**: el ejecutable ni siquiera enlaza el paquete `net`. Una prueba
  automática (`internal/offline`) falla si alguien introduce una dependencia de
  red. No usa sockets, puertos, ni IPC por red: la instancia única es un mutex
  con nombre y `-stop` usa un mensaje de ventana.
- **Sin registros**: nunca se escribe lo que tecleas. En memoria solo vive la
  palabra en curso. Lo único que se guarda en disco, en
  `%APPDATA%\autocorrector-es\`, es `config.json` y `ignore.txt` (las palabras
  que *tú* deshiciste con Retroceso; puedes editarlo o borrarlo).
- **Cero dependencias**: solo la biblioteca estándar de Go; las DLL de sistema
  se cargan con ruta absoluta de `System32`.
- Comprobado en ejecución (también con UI Automation cargado): ningún socket
  TCP/UDP y ningún módulo de red (`ws2_32`, `winhttp`…). Unos 12 MB de RAM en
  reposo y entre 20 y 30 MB una vez que has escrito (se carga UI Automation);
  ~0 % de CPU.

## Contraseñas: nunca se tocan

Antes de corregir se pregunta a Windows (UI Automation) si el campo enfocado es
de contraseña. Funciona en aplicaciones Win32, WPF, UWP, Electron y
**navegadores** (probado con Edge: corrige el campo de texto y deja intacto
`<input type=password>`). Capas de protección:

1. UI Automation: el control enfocado es un campo de contraseña.
2. Caja de contraseña clásica de Win32 (`ES_PASSWORD`).
3. Título de ventana con palabras como «iniciar sesión», «contraseña»,
   «login», «password» (`sensitive_title_words` en `config.json`): cubre
   aplicaciones que no informan de sus campos. Esto también protege el usuario
   y el correo de esas páginas.
4. **Si la respuesta aún no llegó, no se corrige** (falla del lado seguro). La
   consulta se hace en un hilo aparte y nunca retrasa tu escritura.

Opcional, defensa en profundidad (PowerShell como administrador): bloquear la
salida del programa en el firewall.

```powershell
netsh advfirewall firewall add rule name="AutocorrectorES sin red" dir=out action=block program="$env:LOCALAPPDATA\autocorrector-es\autocorrector.exe"
```

## Configuración

`%APPDATA%\autocorrector-es\config.json`:

```json
{
  "exclude_processes": ["keepassxc.exe", "1password.exe", "mstsc.exe"],
  "correct_in_terminals": true,
  "capitalize_sentences": true,
  "sensitive_title_words": ["contraseña", "password", "iniciar sesión", "login"]
}
```

`exclude_processes`: programas donde nunca se corrige (añade tu editor de
código, por ejemplo `code.exe`, si te estorba el autocompletado).
`capitalize_sentences`: pon `false` si no quieres la mayúscula al empezar una
oración. Reinicia el programa tras editar el archivo.

## Limitaciones conocidas

- **Ventanas elevadas** (terminal como administrador): Windows impide que un
  programa normal vea o inyecte teclas ahí; no se corrige. Ejecutar el
  autocorrector como administrador lo resolvería, con el riesgo que implica.
- **Campos de contraseña**: depende de que la aplicación informe que el campo
  es de contraseña. Las que no lo hacen (algunos juegos, interfaces propias o
  la primera pulsación en una pestaña recién abierta de un navegador, mientras
  este activa su accesibilidad) quedan cubiertas solo por el título de la
  ventana y por la regla de «sin respuesta, no se corrige». Si dudas de alguna
  aplicación, añádela a `exclude_processes`.
- **Mayúscula de oración en editores con terminal integrada** (VS Code,
  GoLand…): solo se detectan como terminal las ventanas de consola, no las de
  un IDE. Si escribes comandos ahí, `alias` al inicio de línea pasaría a
  `Alias`. Añade el editor a `exclude_processes` o apaga `capitalize_sentences`.
- **Autocompletado de editores/IDE**: si aceptas una sugerencia con Enter
  mientras escribes un identificador, el programa verá una palabra a medias.
- **Antivirus**: cualquier programa con un hook global de teclado (aunque sea
  este, sin red y de código abierto) puede ser marcado por heurísticas. Compila
  tú mismo y, si hace falta, añade una exclusión.
- Escritorios remotos y VM pueden no aceptar la inyección Unicode de teclas.
- Teclados no latinos (IME de chino, japonés…) no están soportados.

## Desarrollo

```
cmd/autocorrector   punto de entrada (-install, -uninstall, -stop, -check)
internal/app        hook de teclado/ratón, inyección, bandeja, teclas muertas
internal/engine     máquina de estados: cuándo y cómo corregir (sin SO, con pruebas)
internal/dict       diccionario incrustado: búsqueda binaria + candidatos a 1 edición
internal/winapi     enlaces mínimos a Win32 con la biblioteca estándar
internal/uia        ¿el campo enfocado es de contraseña? (UI Automation, hilo aparte)
internal/hunspell   expansor de afijos (solo para generar el diccionario)
tools/mkdict        genera internal/dict/data/es.dict
tools/e2e           prueba extremo a extremo con el hook real (scripts/e2e.ps1)
```

- `scripts\fetch-data.ps1` descarga los diccionarios y regenera `es.dict`.
- `scripts\e2e.ps1` abre una ventana propia y teclea en ella con `SendInput`.
  **No toques el teclado ni el ratón mientras corre**: se mezclarían tus teclas
  con las de la prueba.
- El diccionario se lee directamente del ejecutable (sin copiarlo al montón),
  por eso el binario pesa ~17 MB pero la RAM en uso es de ~12 MB.

Avisos de licencia de los datos en [NOTICE.md](NOTICE.md).
