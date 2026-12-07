# j0k3r-hub

HUD de solo lectura para Pi dentro de herdr. Cinco pestañas: `main`,
`quota`, `mem`, `subs`, `sup`, sin números y con celdas del mismo ancho. La marca `◆ j0k3r-hub ◆` y las pestañas
quedan fijas; la rueda desplaza solo el contenido. Main muestra metadatos compactos, sin actividad ni listado de archivos.

| Pestaña | Contenido y actualización |
| --- | --- |
| main | Directorio, repo/rama si existen, modelo + effort, contexto + TPS e in/out/caché en una sola línea. Cuota del modelo activo mediante el tema: una ventana por fila, barra corta, porcentaje y tiempo `HH:mm` / `NdHHh`. Eventos de Pi agrupados cada 100 ms. |
| quota | Una fila por cuenta, priorizando disponibilidad de 5 h. Clic para abrir/cerrar su detalle; solo una cuenta expandida. Detalle agrupado por familia de modelos y ventana; DeepRelay separa mes/semana con tokens completos. Si falta ancho, redistribuye en filas sin cortar valores. DeepSeek muestra saldo sin reset. Caché de `/usage`, precargada al iniciar Pi y renovada cada 30 s, sin peticiones solapadas; conserva el último resultado si falla un refresco. |
| mem | Memorias activas del proyecto. Panel superior fijo con proyecto, total, indexadas/pendientes/con error y salud de E5; lista compacta de ID y título (una fila por memoria) debajo con scroll, sin cargar cuerpos. Salud de E5 en segundo plano cada 30 s. |
| subs | Subpestañas fijas `sesión` e `histórico`: ejecuciones de la sesión actual o de todas las sesiones del mismo cwd. Icono/nombre/tokens juntos, modelo/effort y actividad solo si aporta información (sin repetir completed/failed). Sin límite artificial de 30 registros. |
| sup | Subpestañas fijas `orquestador` y `subagentes`, cada una con su scroll: estado/reglas/pool del orquestador o asignación/pools de subagentes de `/supervisor`. Solo lectura; se edita desde Pi. |

Los puentes opcionales de main/quota/mem/sup/todo se consultan cada 700 ms y publican
un snapshot para la TUI, incluso mientras Pi está inactivo; la publicación está
deduplicada, así que el archivo se reescribe solo cuando cambia algún dato real y
no hay escrituras en reposo. No importan módulos
ni dependencias de las otras extensiones. Sin un proveedor se muestra
«extensión no disponible» (TODO simplemente no muestra tarjeta). No se modifica ninguna configuración.

El comando es `j0k3r-pi`; el binario TUI es `j0k3r-pi-hud`.

## Compilar

```sh
cd ~/projects/pihud
go build -trimpath -ldflags="-s -w" -o pihud ./cmd/pihud
```

## Instalar

```sh
install -m 0755 pihud     ~/.local/bin/j0k3r-pi-hud
install -m 0755 start.sh  ~/.local/bin/j0k3r-pi
mkdir -p ~/.pi/agent/extensions
cp -r extension ~/.pi/agent/extensions/pihud
j0k3r-pi --help
```

El comando es `j0k3r-pi`; el binario TUI queda como `j0k3r-pi-hud` y la
extensión de Pi como `pihud`. Si `~/.local/bin` no está en tu `PATH`,
agregalo. Después de instalar o actualizar la extensión, ejecutá `/reload`
dentro de Pi.

Para snapshots sin TUI usá el binario directo:

```sh
j0k3r-pi-hud --once --pane "$HERDR_PANE_ID" --cwd "$PWD"
```

## Usar

Dentro de herdr:

```sh
j0k3r-pi
```

En el repo también podés usar `./start.sh`.

`j0k3r-pi` inicia Pi y deja que la extensión abra el HUD: divide el panel
actual, Pi a la izquierda (~80 %) y `j0k3r-pi-hud` a la derecha (~20 %).
El layout se adapta: las pestañas se reparten en varias filas si no caben,
con navegación de celdas iguales y separación antes del contenido. Se recupera
el estilo original: tarjetas con bordes redondeados y títulos de color. Main reúne
modelo y métricas agrupadas en una sola tarjeta, sin una barra de contexto de ancho completo.
Todos los títulos están integrados en el borde superior de su tarjeta, sin gastar una fila interna.
Main indica el proyecto de Memory según su puente (no lo deduce del cwd). Debajo solo aparece
una tarjeta de subagentes si hay ejecuciones `running` de la sesión Pi actual:
nombre, modelo y actividad breve, sin historial ni otras sesiones. Desaparece al terminar la última.
Si `agent-todo` está activo, Main añade TODO con título, progreso y pasos (sin cuerpo).
Clic en TODO o Subagentes pliega/expande su detalle de forma independiente; TODO
mantiene título y progreso plegado. El widget TODO de Pi se oculta con el HUD abierto
y se restaura al cerrarlo conservando su plegado previo; sin HUD funciona normalmente.
Textos y métricas se distribuyen por todo el ancho: directorio con `~` para home,
modelo/effort en extremos, contexto/TPS juntos cuando caben e in/out/caché en una fila.
Las barras de cuota llenan el espacio libre, dejando valores y tiempos alineados.
Quota agrupa cuentas por proveedor y solo expande la seleccionada; subs usa bloques compactos con estado,
modelo y actividad breve; sup agrupa estado, reglas y pools. El resumen de memoria
permanece en una tarjeta fija; debajo, cada ID y título ocupa una sola fila.
Cada pestaña y subpestaña conserva su desplazamiento; cabecera y pestañas no
se desplazan. En mem, el resumen del proyecto también permanece fijo.
Con el HUD abierto, `j0k3r-theme` oculta su footer pero sigue publicando TPS.
Al cerrar el HUD vuelve a mostrarlo; la extensión comprueba cada 2 s que el panel
siga existiendo (también si se cerró desde herdr). La cuota de main reutiliza la
selección exacta del modelo activo del tema; sin coincidencia no inventa una cuota.
Fuera de herdr crea el workspace `j0k3r-pi · <repo>`, se re-ejecuta dentro y se
attachea.

### Ciclo de vida

| Comando | Efecto |
| --- | --- |
| `/hud open` | Abre el HUD si no está abierto. No roba foco. |
| `/hud close` | Cierra el HUD durante esta sesión de Pi. |

Al salir de Pi (`quit`) el HUD se cierra. En `/reload`, `/new` y `/resume` se
mantiene, y la extensión conserva el monitor de presencia y publica la
sesión activa para no quedarse leyendo la anterior. Si cerraste el HUD, esos
cambios respetan el cierre. Un nuevo arranque con `j0k3r-pi` lo abre
automáticamente (`PIHUD_AUTO=1`); `pi` normal no lo abre solo.
`/hud open` permite abrirlo manualmente en ambos casos.

Los comandos internos de arranque llevan un espacio inicial para que no se
guarden en shells con `HIST_IGNORE_SPACE` (zsh) o `HISTCONTROL=ignorespace` /
`ignoreboth` (bash). No se modifica la configuración de la shell ni se borran
entradas existentes; el comando que escribís manualmente sigue las reglas de
tu terminal.

Variables: `PIHUD_BIN`, `PIHUD_SHELL`, `PIHUD_RATIO`; la extensión además
respeta `PIHUD_AUTO=1` y `PIHUD_RATIO`.

## Foco

El HUD es de solo lectura y al abrirse con `/hud open` o `PIHUD_AUTO=1` no roba
el foco de Pi. La extensión no escucha `pane.focused` ni emite `pane.focus`: al
hacer clic o usar la rueda, herdr mueve el foco al panel del HUD de forma nativa
y el HUD lo acepta tal cual, sin devolución automática por ratón ni por
inactividad. Eso no cambia el comportamiento interno de herdr ni promete
eliminar parpadeos ajenos de renderizado del terminal.

Si el HUD tiene el foco y recibís entrada de teclado (cualquier tecla que no sea
un evento de ratón), el binario en Go reenvía los bytes de forma literal a Pi
mediante `pane.send_text` seguido de `pane.focus`, en orden estricto FIFO sobre
`HERDR_SOCKET_PATH`: primero se entrega el texto y recién después vuelve el foco
a Pi. La entrada de teclado nunca cierra el HUD ni ejecuta acciones: el cierre
real solo ocurre con `/hud close` o al salir de Pi. El reenvío requiere un panel
objetivo de Pi y un socket de herdr válidos (`--pane` y `HERDR_SOCKET_PATH`);
sin ellos la tecla se descarta y el HUD sigue abierto.

## Teclas

El HUD no procesa atajos de teclado ni se cierra con el teclado: toda tecla que
llega con el HUD enfocado se reenvía literalmente a Pi y después el foco vuelve
a Pi (ver Foco). El mouse sigue siendo la única entrada que manipula el HUD.

| Acción | Cómo |
| --- | --- |
| Cambiar de pestaña | Clic en la celda de `main` / `quota` / `mem` / `subs` / `sup` |
| Cambiar ámbito en subs | Clic en `sesión` / `histórico` |
| Desplazar contenido | Rueda del mouse, con cabecera fija |
| Refrescar | Métricas por eventos (100 ms); `.live.json` por inotify; subagentes con `stat` cada 2 s; quota/E5 cada 30 s |
| Abrir / cerrar | `/hud open` · `/hud close` desde Pi |

## Actualización en vivo

En Linux el HUD escucha el directorio de caché mediante inotify, para soportar
los reemplazos atómicos del archivo `.live.json`. Agrupa ráfagas y lee el último
estado como máximo unas 10 veces por segundo, sin consultar herdr ni
SQLite por cada evento. La extensión agrupa las métricas de streaming cada
100 ms y conserva la última actualización aunque el stream se pause; además
deduplica la publicación, así que un periodo inactivo no reescribe `.live.json`.

El renderizado es un bucle de eventos en Go puro con doble buffer de celdas: cada
frame se compara contra el anterior y se escribe en un solo `write` únicamente
las celdas cambiadas, o nada si no hubo cambios. No hay ticker de FPS ni refresco
periódico incondicional, así que sin eventos no hay escrituras ni consultas.

Los subagentes se refrescan con un chequeo `stat` del SQLite y su `-wal` cada 2 s
(y ante cambios de sesión o cwd): si nada cambió, se ejecutan cero consultas;
cuando cambia, lee como máximo 200 filas por ámbito y conserva los conteos
exactos de `running`/`completed`/`failed`/otros.

La latencia habitual de esas dos etapas es de unos 100–200 ms, más el trabajo
de Pi y el renderizado; no es una garantía de tiempo real estricto. Los tokens
exactos solo cambian cuando Pi/proveedor dispone de su consumo, no se estiman.
Si la escucha no está disponible (incluido fuera de Linux), continúa el
refresco periódico como respaldo. La escucha termina al cerrar el HUD.

Tras actualizar, ejecutá `/reload` y reabrí el HUD con `/hud close` y `/hud open`
para cargar el módulo y el binario nuevos.

## Snapshot sin TUI

```sh
./pihud --once --pane "$HERDR_PANE_ID" --cwd "$PWD"
./pihud --once --json --pane "$HERDR_PANE_ID" --cwd "$PWD"
```

## Fuentes (todas de solo lectura)

- `~/.cache/j0k3r-pihud/<sha256>.live.json`: estado, sesión activa, modelo,
  esfuerzo, contexto/límite/porcentaje y tokens de la rama activa publicados
  por la extensión de Pi. `tps Pi` refleja el TPS del footer de `j0k3r-theme`
  cuando lo publica; sin él, `tps resp` identifica una medición distinta
  (salida / duración total de respuesta). Los datos de quota, mem y sup se
  transportan solo para la TUI; no se publican como mensajes ni herramientas.
- `herdr pane get <pane>`: respaldo si la extensión aún no publicó la sesión.
- JSONL de Pi: tail incremental por offset, solo bytes nuevos; respaldo para
  métricas que aún no publicó la extensión.
- `models-store.json`: ventana de contexto del modelo activo.
- `~/.local/share/pi/subagents/subagents-history.sqlite`: `subagent_tasks`
  filtrado por cwd y, en la subpestaña sesión, por `session_id`; `running` primero.
  Cada ámbito se limita a 200 filas con conteos agregados exactos.
- `pihud:main:read:v1`, `pihud:quota:read:v1`, `pihud:mem:read:v1`, `pihud:sup:read:v1`:
  consultas opcionales en `pi.events`, vinculadas al cwd y sesión TUI confiable.
  Cada extensión mantiene sus reglas de acceso y su independencia. Mem no crea
  almacenamiento ni activa sesiones; usa SQLite en modo de solo lectura.
  E5 reutiliza `E5Client.health()` y muestra disponible/no preparado/incompatible/
  no disponible; nunca genera embeddings desde el HUD.

El HUD no escribe archivos ni modifica la sesión de Pi. La extensión guarda
su estado y la última actualización en `~/.cache/j0k3r-pihud/`, de forma
atómica y con permisos `0600`. El snapshot contiene datos privados para ti:
no compartas sus archivos. `--once --json` excluye los paneles privados; la salida
textual de `--once` mantiene solo métricas y subagentes, no cuotas ni memorias.

## Validar

```sh
go test ./...
go test -race ./...
go build -o /dev/null ./cmd/pihud
node --test start.test.ts extension/*.test.ts
bash -n start.sh
go list -f '{{.ImportPath}}: {{.Imports}} {{.TestImports}}' ./...
```

La última orden no debe mostrar importaciones de `charm.land/bubbletea/v2` ni de
`charm.land/lipgloss/v2`. La prueba de historial usa zsh y archivos temporales,
no tu historial real.
