# Cómo funciona nxy por dentro

Para quien quiere tocar el código: cómo viaja un evento de Claude Code hasta el binario, cómo está organizado el código y qué reglas hace cumplir un test, dónde vive el estado, cómo se arma una pantalla para quien la dibuje, y cómo correr la suite y regenerar los diagramas de la documentación. Cómo usar cada cosa está en la documentación por feature, que arranca en el [README](../README.md).

## Para qué sirve

nxy decide con código, no con un modelo: reglas sobre números, SQLite y el transcript. Los únicos lugares donde un modelo decide algo son los subagentes, y cada uno devuelve un resumen corto. Esta página te ubica para encontrar *dónde* se decide cada cosa y *qué reglas* tenés que respetar al cambiarla.

## Qué ves

Un solo binario Go (`cmd/nxy`) más los archivos que Claude Code busca en la raíz del plugin:

```
.claude-plugin/          # plugin.json y marketplace.json
agents/  commands/  skills/  hooks/hooks.json   # lo que Claude Code carga del plugin
bin/nxy.cmd              # el lanzador (shim) que corre el binario
cmd/nxy/                 # el único lugar que conecta adaptadores con casos de uso: un archivo por comando
internal/                # todo el código, por capas (abajo)
testdata/                # golden files y datos de ejemplo de las pantallas
docs/                    # esta documentación y docs/assets (portada y diagramas)
```

## Qué significa

### De un hook al binario

Todos los eventos de Claude Code pasan por el mismo camino:

1. `hooks/hooks.json` registra, para cada evento, el comando `. "${CLAUDE_PLUGIN_ROOT}/bin/nxy.cmd"; exit $LASTEXITCODE`.
2. **`bin/nxy.cmd`** es un archivo que sirve a la vez para PowerShell/cmd y para `sh`. La primera vez que corre, baja el binario de la versión desde el release de GitHub (con un tope de 70 s en total: 60 s el binario, 10 s los checksums, por debajo del timeout de 90 s de cada hook), verifica su SHA-256 y lo deja en `~/.nxy/bin/<versión>/`. Sólo un hook descarga a la vez (una carpeta `nxy.exe.lock` al lado del destino); los otros imprimen una línea `nxy:` y no hacen nada. Un lock de más de dos minutos y los temporales de más de un día, de corridas muertas, se borran al próximo arranque. Tras bajar una versión, el lanzador borra las carpetas de versiones menores de `~/.nxy/bin/` (nunca la actual ni las mayores) y la carpeta huérfana `~/.nxy/run`; si no puede borrar alguna (un `nxy.exe` en uso por otra sesión), lo calla. Con `NXY_BIN` corre un binario tuyo en vez de bajar uno. **Límite conocido:** el SHA-256 de `checksums.txt` sale del mismo release que el binario: protege de corrupción y truncado, no de un release comprometido.
3. El shim ejecuta **`nxy hook`** (`runHook` en `cmd/nxy/main.go`). `internal/host/claudecode` decodifica el JSON del evento a un `app.HookEvent`; `internal/app` (`Hooks.Handle`) decide y devuelve una `HookResponse` (`Deny`, `AllowReason`, `Rewrite`, `Notice`, `Context`, `Ask`, `Next`); y el adaptador la codifica de vuelta al formato de Claude Code.
   Los slash commands (`/nxy:stats`, `/nxy:gate`, etc.) corren el mismo shim, pero con `sh "${CLAUDE_PLUGIN_ROOT}/bin/nxy.cmd" <comando>`: Claude Code rechaza el `.` en un bloque `!` ("evaluates arguments as shell code"). Los hooks siguen con `.`.
4. **Falla abierto**: ante cualquier error (un panic, un JSON que no entiende, la base ocupada) `nxy hook` sale con 0 y sin nada en stdout, así que Claude hace lo que iba a hacer. La causa sale por stderr (la ves con `claude --debug`).

Fuera de una feature y sin nada que filtrar no ves nada: ni salida de hook, ni herramienta bloqueada, ni texto extra.

| Evento | Qué hace |
| --- | --- |
| `SessionStart` | Importa los datos de la 1.x una vez por repo; resuelve el motor del filtro; re-inyecta el paso de la feature activa (sobrevive a `/clear`); ofrece las notas de la carpeta; avisa si quedó una feature de la 1.x a medias o si hay una 1.x activa; en auto mode, le pide a Claude que anteponga `rtk` |
| `UserPromptSubmit` | Arranca la feature de `/nxy:feature` (en «Eligiendo camino»: el hilo principal decide chico o grande con `nxy feature route`, y el riesgo se declara con `Risk:` o `nxy feature done`; nxy lo sube por las rutas del diff, nunca lo baja) y `/nxy:engineer` (siempre flujo completo) (guarda tu pedido tal cual); guarda tus mensajes como referencias del diseño; entrega un paso pendiente y la opción que elegiste en Ingeniero ([ingeniero](ingeniero.md)); cuando vuelve un subagente en segundo plano (implementer, planner o reviewer), espera hasta 5 segundos su veredicto y te trae el paso siguiente; si tarda más, le pide a Claude que corte el turno y el `Stop` lo entrega; el aviso de «siempre / nunca» para proponer una regla; la pregunta de las notas |
| `PreToolUse` Bash/PowerShell | Reescribe el comando por rtk ([rtk](rtk.md)); frena las escrituras por consola y las búsquedas amplias del hilo principal ([gate](gate.md)) |
| `PreToolUse` Grep/Glob | El freno de lectura |
| `PreToolUse` Edit/Write/NotebookEdit/MultiEdit | El freno de escritura; cuenta las escrituras del implementer y verifica que su lote nombre el archivo |
| `PreToolUse` Agent/Task | Escribe el prompt del implementer, del reviewer, etc. a partir del plan guardado; aplica el modelo y el effort por rol; inyecta las reglas |
| `PreToolUse` Skill | En el hilo principal rechaza `nxy:feature` y `nxy:engineer`, y `nxy:change` también en los subagentes: sólo arrancan tipeados por vos |
| `PreToolUse` AskUserQuestion | Rechaza las respuestas que el modelo dejó prellenadas en una pregunta de nxy; no retiene la pregunta ni espera: timeout de 90 s |
| `PostToolUse` Bash/PowerShell | Suma la llamada al resumen del filtro y, si un subagente en segundo plano terminó mientras corría el comando, entrega el paso pendiente (una sola vez, nunca en el Bash de un subagente) |
| `PostToolUse` Agent/Task | Decide el veredicto del lote cuando el subagente vuelve, y el paso siguiente |
| `PostToolUse` AskUserQuestion | Registra la respuesta (la aprobación del plan, las decisiones) |
| `SubagentStop` | El veredicto de un subagente en segundo plano, que se entrega una sola vez |
| `Stop` | Entrega un paso pendiente (un checkpoint) al terminar el turno; si trabajaste en una carpeta sin feature, ofrece dejar una nota |
| `SessionEnd` | Registra en la base cómo terminó la sesión |

Cuando un paso pendiente llega justo al terminar el turno, Claude Code lo rotula «Stop hook error»: el rótulo es de Claude Code, no es un error; nxy usa ese camino para que Claude siga.

### Las capas

```
cmd/nxy/                 # cablea adaptadores con casos de uso
internal/
  domain/ flow/ plan/    # el modelo (feature, plan, lote) y la máquina de estados del flujo
  review/ gate/ filter/  # review (lentes, riesgo, hallazgos), frenos, decisión del filtro
  affected/ design/ docs/ memory/ legacy/ ...  # tests afectados, modo ingeniero, docs, memoria, datos de la 1.x
  metrics/ pricing/ report/ promptcache/ format/  # costos y reportes de stats, trend y statusline
  scout/ repomap/ searchscope/ setup/ configedit/ worktree/ repos/ ask/  # búsqueda, instalación, config, worktrees
  app/                   # los casos de uso: hooks, stats, trend, memoria, review...
  sessionlog/            # los datos de una sesión (llamadas, subagentes, caché del statusline), sin host
  chat/                  # los eventos de una charla con un agente y la foto que suman, sin motor
  session/               # el formato de una charla guardada: registros, replay, resumen y nombre del proyecto
  app/conversation/      # une el motor con la charla guardada: empezar, retomar y seguirla
  app/shell/             # el ciclo de `nxy shell`, con sus propias interfaces
  picture/               # puro: reconoce una imagen, la mide y la achica
  shell/input/ render/   # puros: las teclas y la caja de texto; el dibujo en la terminal
  shell/canvas/ brand/   # puros: las celdas, los colores y el cuadro; el perro de la marca, con derechos reservados
  words/                 # puro: los textos de `nxy shell`, un archivo por idioma (locales/es.json y en.json)
  host/claudecode/       # lo específico de Claude Code: transcripts, settings, formato de los hooks
  host/pi/               # el adaptador de Pi (1.10.0 o mayor): lo busca en NXY_PI (su cli.js o el ejecutable pi) o en el PATH; lo usa `nxy shell`
  terminal/              # la consola: modo crudo y tamaño
  ptytest/               # terminales simuladas para las pruebas
  screentest/            # una terminal de mentira para las pruebas: lo que se ve, con sus colores
  store/sqlite/          # la base ~/.nxy/nxy.db y sus migraciones
  store/sessions/        # las charlas propias en ~/.nxy/sessions, un archivo por charla; las usa `nxy shell`
  platform/              # archivos, git, config, rutas, shell y árboles de procesos (sin dejar nietos)
  tools/                 # rtk, rg, codegraph, d2
  probe/                 # prueba que los comandos de un Accept existan en el shell que lo corre
  views/                 # las pantallas como datos, para quien las dibuje
  jscompat/              # semántica de JavaScript que el código portado de la 1.x necesita
  runner/                # corre `claude -p` aislado (review.engine = claude-p) con un job object; lo usa `nxy review lenses`
  update/                # la shell instalada: versiones publicadas, descarga, estado y lanzadores
  kit/                   # instala Node y paquetes de npm en ~/.nxy/shell/tools: Pi y el puente de Claude
  download/              # bajar un archivo y comprobar su suma; lo usan update y kit
  archtest/              # el test que hace cumplir las reglas de abajo
```

**Reglas de capas** (`internal/archtest/rules.go`; las verifica `go test ./...`):

- Los paquetes «puros» (el modelo, `flow`, `plan`, `review`, `gate`, `filter`, `memory`, `affected`, `metrics`, `report`...) sólo pueden depender de otros puros y de la biblioteca estándar, y nunca de `os/exec`, `net`, `net/http` ni `database/sql`: no hacen entrada/salida.
- `internal/memory` además no puede depender de ningún host: no sabe qué es Claude Code.
- `internal/app` (los casos de uso) sólo importa paquetes puros y la biblioteca estándar: habla con el mundo a través de interfaces que declara en `ports.go`. Lo mismo vale para cada `internal/app/...` (como `app/conversation`).
- Los adaptadores (`store/sqlite`, `host/claudecode`, `tools`...) y los de apoyo (`platform`, `views`) no se importan entre sí: sólo `cmd/nxy` los conecta. La excepción es un adaptador anidado en la ruta de otro: `host/claudecode/transcript` (el parser del transcript) es un adaptador que sólo usan `host/claudecode` y `cmd/nxy`; los demás consumen sus datos como tipos de `sessionlog`.

`internal/app` usa nombres neutros: los roles de agente (`planner`, `reviewer`...), los eventos (fin de turno, fin de agente), la herramienta de preguntas y los comandos (`feature`, `change`, `setup`...) no llevan nada de Claude Code. La traducción la hace el host (`internal/host/claudecode`): decodifica eventos, herramientas y roles a los nombres neutros, y le pasa a `app` los prefijos (`app.HostNames`) con los que se arman los textos visibles, como `/nxy:change`. Un host sin prefijo de comandos no reconoce ninguno.

**El motor de charlas** (base de una app propia; lo usa `nxy shell`, que no aparece en la ayuda; el plugin no lo usa, y nada de lo que hacés hoy cambia) son tres piezas. `internal/chat` define los eventos neutros de una charla (turno, texto, herramientas, preguntas, cola, resumen, gasto) y la foto que resulta de aplicarlos; no conoce ningún motor. `platform.StartTree` lanza un proceso que se puede matar con todos sus descendientes. En Windows los junta un job object. En Linux y macOS van en un grupo de procesos, y a los que se arman un grupo propio se los encuentra por sus padres; además cada árbol lleva en su entorno una marca única (`NXY_TREE_<azar>=1`) que heredan sus descendientes, y en Linux se la busca en `/proc`, así que alcanza también a un huérfano cuando el proceso raíz ya murió. Lo que queda afuera: en Linux, un proceso que borró la marca de su entorno (o cuyo entorno no se puede leer) y ya perdió a sus padres; en macOS no hay `/proc`, y un huérfano con grupo propio sigue sin alcanzarse. `internal/host/pi` corre Pi en modo RPC sobre eso y traduce sus registros a los eventos de `chat`; si Pi se cae, el mensaje siguiente lo relanza en la misma sesión. Una extensión de nxy dentro de Pi consulta antes de cada herramienta: leer y buscar no pregunta (los archivos con claves quedan bloqueados) y lo demás se decide según el modo de la charla (`chat.Mode`, en Go): en Manual espera tu permiso; en Dinámico corren solas las ediciones del proyecto y los comandos en los que `internal/filter` no ve riesgo; en Yolo, además, push, rebase, PR, servidores, lo que no se puede entender y las herramientas de otras extensiones; en Auto el modelo revisa cada acción antes ([tabla](shell.md#modos)). En los cuatro, un comando que borra, pisa un archivo que existe o descarta trabajo de git, publica un paquete o corre algo bajado de internet se pregunta cada vez, escribir fuera del proyecto se pregunta, un `git push` forzado se bloquea, y el mismo paso repetido sin avanzar se frena y pregunta cómo seguir. La extensión además le da al modelo `nxy_ask` (preguntarte con opciones) y `nxy_tasks` (la lista de tareas), declaradas en `extension/work.json`, que van también sin memoria y no piden permiso. Tampoco lo piden `nxy_locate` (ubicar código con el buscador de nxy) y `nxy_output` (leer entera, o un tramo, una salida que le llegó [recortada](shell.md)), declaradas en `extension/save.json`. Sacar un mensaje de la cola para modificarlo no frena el turno: se manda `clear_queue` y se vuelven a encolar los demás en su orden. Si la extensión no carga, no se abre ni se manda ningún mensaje. Al abrir, retomar o cambiar de charla, el control de si Claude está listo (`claude auth status`, con 5 s de plazo) corre a la vez que arranca Pi; sólo se lo espera si todos los modelos son de proveedores con control propio, y si hay algún otro se corta sin esperarlo. Cerrar la charla también lo corta, y un Pi relanzado no lo repite. El motor informa con un evento `session` con qué se retoma la charla (en Pi, la ruta de su archivo de sesión); es un valor opaco para el resto, y la foto lo guarda. Si al abrir la charla ese archivo ya no está, falla diciéndolo y no lanza Pi, que arrancaría callado una charla vacía en esa ruta. Frenar manda `clear_queue` y `abort` juntos y devuelve lo que estaba en la cola; si a los 5 s Pi no se asentó, mata el árbol y cierra el turno igual. Con un turno en curso, un mensaje se le dice ahora (`steer`) o queda para cuando termine (`followUp`). `/compact` manda `compact` sólo sin turno en curso, porque Pi lo cortaría, y frenar también corta el resumen. La extensión le cuenta además a nxy el ajuste de compactación de Pi del modelo en uso, para mostrar cuánto falta para resumir. Las pruebas usan un Pi falso; la prueba contra el real gasta tokens y sólo corre a pedido: con `NXY_PI_REAL=1` y el modelo en `NXY_PI_REAL_MODEL`, `go test ./internal/host/pi/ -run TestRealPi -v`. Hay otra contra el Pi real que no llama a ningún modelo ni usa cuenta, así que no gasta tokens: `NXY_PI_TREE=1 go test ./internal/host/pi/ -run TestPiTree -v`. Le pide a Pi, con su comando RPC `bash`, un `sleep 300`, y comprueba que no queda vivo al matar el árbol, al matarlo con Pi congelado (`SIGSTOP`) ni al morir Pi por `SIGKILL`; en Windows sólo corre el primer caso, y en macOS el último se saltea por el límite de arriba. Con la misma variable, y también sin modelo ni cuenta, `NXY_PI_TREE=1 go test ./internal/host/pi/ -run TestPiResume -v` siembra una sesión con dos mensajes y comprueba que el Pi real la abre, informa ese archivo y conserva los mensajes.

**La revisión de Auto** va y vuelve entre la extensión y Go. A la consulta de permiso, Go no contesta sí ni no sino con el pedido ya armado: las instrucciones (`review.md`) y un JSON con lo de la persona, la acción exacta y, marcado como información, lo demás, con las claves que reconoce tapadas ([qué se manda](shell.md#qué-revisa-auto)). La extensión sólo lo manda al modelo de la charla con `ctx.modelRegistry.streamSimple`, sin herramientas, sin reintentos, con `cacheRetention: "none"` y como un único mensaje de texto, que es lo que el puente de Claude corre aparte sin tocar la charla; a los 20 s lo corta. Lo que contestó vuelve a Go, que sólo acepta un JSON con `decision` (`allow` o `ask`) y `reason`: con un sí entero, de una acción y unos scripts que siguen siendo los revisados, la deja correr; si cambió el modo o dijiste algo nuevo, lo decide de nuevo; con cualquier otra cosa te pregunta. Lo que gastó, también si llega tarde, se suma al gasto de la charla marcado como revisión.

**La búsqueda en la web** de `nxy shell` es pi-web-access, instalada aparte en `~/.nxy/shell/tools/web-access/<versión>/`. Pi no la recibe directa: se le pasa `extension/web.ts`, un envoltorio de nxy que la importa dentro de `try`/`catch`, así que si está rota Pi arranca igual y nxy lo avisa (si tu Pi ya la tiene, la carga él). El sí para buscar es uno solo, queda en `~/.nxy/shell/web.json` y lo decide nxy, en Go: la extensión de permisos le dice a cuál iría primero la llamada, para decirlo en la pregunta. Con el sí, quita de la llamada el buscador, su modelo y la página de revisión que pida el modelo, así valen la configuración de la persona y el orden de pi-web-access, con su paso a otro; si en nxy hay un buscador fijo (`shell.searcher`, que no se toma del repo), pone ése en la llamada y no se prueba ningún otro. Su página para revisar resultados se abre sólo si la persona la prendió, y nunca sin una terminal. Una dirección se lee sin preguntar si ya salió, entera e igual, en un resultado, en una página o en un mensaje de la persona y, en Dinámico y Yolo, también una armada por el modelo que no parezca llevar datos. Se bloquea en Go todo lo que no sea `http` o `https`, lo de esta PC y la red local y un proxy pedido por el modelo; las redirecciones y los nombres que resuelven a la red local los frena pi-web-access. `NXY_PI_TREE=1 go test ./internal/host/pi/ -run TestPiWeb -v` lo comprueba con el Pi y la extensión reales sin salir a internet: un SearXNG y unas páginas de esta máquina, y en Pi una extensión de `testdata` que contesta los nombres y no deja salir nada. Usa la extensión de `NXY_WEB_ACCESS` y, sin esa variable, la instala con `npm` en una carpeta temporal.

**Las sesiones propias** (las usa `nxy shell`: `--continue`, `--resume` y `/sessions` las retoman, `/rename` les pone nombre y Supr en `/sessions` las borra) guardan cada charla por proyecto, sin depender del historial de Claude Code ni del de Pi. Se guardan los eventos de `chat`, uno por línea y sólo de agregado, en `~/.nxy/sessions/<proyecto>/<id>.jsonl`; el proyecto es la carpeta real donde se abrió la charla. `app/conversation` escribe cada evento antes de mostrarlo, juntando los pedazos cada 100 ms, así en vivo y en disco hay los mismos números; si no puede escribir, frena el turno. Abrir una charla es leer el archivo, aunque otro la tenga abierta; una línea cortada o dañada se salta. Retomar toma el candado, cierra como registros nuevos lo que quedó a medias y lanza el motor con su sesión, modelo y effort (si nunca hubo un mensaje, empieza de cero). Si el motor no puede (el archivo de Pi ya no está) o la charla es de otro motor, lo dice, suelta el candado y la charla se sigue leyendo. El candado es el del sistema sobre un archivo `.lock` aparte: mientras uno escribe, los demás sólo leen, y si el proceso muere se suelta solo. Listar usa el resumen que hay al lado de cada charla y lee sólo lo que le falta; es una cache que se rehace sola. Seguir una charla en vivo entrega los registros desde un número, sin huecos ni repetidos, y un lector lento no frena a nadie. Borrar una charla toma el mismo candado, así que no se borra la que alguien está escribiendo, y la abierta en esa shell tampoco. Primero se borra el archivo de Pi que la charla anotó, sólo si es un `.jsonl` común que empieza como una charla de Pi de esa carpeta (si no lo es, se deja y se avisa; si ya no está, no es error), y después lo de nxy; si el de Pi no se puede borrar, no se borra nada de nxy.

**Entrar a un proveedor** (`/login` en `nxy shell`): `/login` muestra los proveedores, con los que ya están listos primero, y `/login <proveedor>` va directo; donde hay más de una forma (cuenta con navegador, cuenta sin navegador, clave) se elige; Claude por el puente tiene una sola, con la cuenta y el navegador, así que no pregunta. Entrar sin abrir el navegador es sólo de los proveedores de Pi. Cuando la lista se ofrece sola (al abrir sin proveedor listo o al pasar a una charla sin proveedor) arranca en el proveedor del modelo pedido con `--model`, o sin él en el de la charla, y si no está en la lista, en el primero; `/login` escrito a mano arranca siempre en el primero. nxy no pide, no lee, no muestra ni guarda claves: la clave es del programa del proveedor, que la guarda donde él guarda las suyas. La shell le presta la terminal (sale del modo crudo y deja de leer teclas), lo corre en primer plano en la carpeta de nxy y no en la del proyecto, y al terminar vuelve a modo crudo y descarta lo que se tecleó de más. Ese programa no va en un árbol que se mate al final, para no cerrar el navegador que abrió; mientras corre, Ctrl+C le llega a él y no cierra la shell. Con Pi es `pi auth login <proveedor>` (con `--api-key` o `--no-browser`); con Claude por el puente es `claude auth login` con su `CLAUDE_CONFIG_DIR` aparte. Al volver, la extensión de nxy en Pi (comando oculto `nxy-providers`, que contesta id, nombre, si está listo y cómo se entra, nunca credenciales) hace que el Pi que ya corre relea ese proveedor: sus modelos aparecen en `/model` sin relanzarlo y la charla sigue donde estaba. Si el puente está listo lo dice el código de salida de `claude auth status`. Si se cancela, falla o falta el programa, se dice qué pasó y cómo probar de nuevo. Con un turno en curso no se abre. Lo propio de cada proveedor está en `internal/host/pi/providers.go`. Las pruebas no entran a ninguna cuenta: en `cmd/nxy` el binario de prueba hace de Pi, de `pi auth login` y de `claude`, y `TestShellLoginFlow` lo recorre por teclado en una terminal de verdad (`go test ./cmd/nxy/ -run TestShell`).

**Instalar lo que falta de un proveedor:** Claude necesita el puente (`pi-claude-bridge`, versión fija en `internal/host/pi/providers.go`). Sin él, `/login` lo lista aparte; con un sí escrito, `internal/kit` lo instala en `~/.nxy/shell/tools/claude-bridge/<versión>/` con el npm del Node de nxy (`--ignore-scripts` y `--legacy-peer-deps`, que evita que baje un segundo Pi), el motor se relanza en la misma charla y sigue a entrar. A Pi se le pasa con `--extension`, sin tocar `~/.pi`; si el Pi de la persona ya lo tiene, se usa el suyo. Para entrar y para el control se corre la copia del programa de Claude que trae el puente, y sólo si no está, el `claude` del PATH.

**`nxy shell` sin una terminal** (en un script, o con la entrada o la salida redirigida) es una charla de un solo mensaje: `echo "tu mensaje" | nxy shell`. El mensaje es todo lo que llega por la entrada. Por la salida sale sólo la última respuesta, sin secuencias ni colores; los avisos, lo bloqueado, los errores y cómo retomar la charla van por la salida de errores. Termina con 0 si hubo respuesta y con 1 si no llega ningún mensaje, falta un proveedor o el modelo, el turno falla o se corta (Ctrl+C lo frena y cierra la charla), o no se puede escribir la respuesta. Como no hay a quién preguntarle, lo que pide permiso queda bloqueado y las preguntas se cancelan. Lo que pide permiso es lo que pide el modo, que se elige con `--mode` (o `shell.mode`): con `--mode yolo` corre casi todo, y siguen bloqueados lo que se preguntaría (borrar o pisar, nombrar claves, publicar, correr algo bajado, escribir afuera), el `git push` forzado y el paso que se repite sin avanzar. `--continue` y `--resume <id>` andan; `--resume` sin id y los comandos de la shell (`/model` y demás) son un error. Con la entrada en una terminal y la salida redirigida no espera nada: dice cómo usarlo.

**La pantalla de `nxy shell`** ocupa toda la terminal (la pantalla aparte, con el ratón avisado y el pegado marcado): arriba el lugar principal, abajo lo que está pasando, la caja (o la lista abierta) y el renglón de estado. `render.Painter` arma cada cuadro entero y `canvas.Frame` manda sólo los renglones que cambiaron, sin borrar nunca la pantalla; la shell junta los cambios y dibuja a lo sumo 30 cuadros por segundo, y al cambiar el tamaño manda todo de nuevo. Al salir (`/exit`, Ctrl+C, un error o un panic, también de lo que corre aparte) la terminal vuelve a como estaba y la charla queda escrita en la pantalla normal, sin la caja; de una retomada, desde donde se mostraba. Al cambiar de charla se reemplaza la vista y la anterior no se escribe. `/login` presta la terminal en pantalla normal y al volver se dibuja todo de nuevo. Los colores son de 24 bits en Windows o si `COLORTERM` lo dice, y si no los de la tabla de 256; con `NO_COLOR` o `TERM=dumb` no hay color y todo se entiende por el texto. Sólo se dibujan símbolos vistos en cmd (`TestShellGlyphs` tiene la lista). Las pruebas de la pantalla la leen armada, no el chorro de lo escrito: `internal/ptytest` corre la shell en una terminal simulada (ConPTY en Windows) y `internal/screentest` arma lo que se ve; `TestShellScreen` recorre inicio, charla, permiso, rueda, cambio de tamaño, préstamo y salida, y `TestShellPlain` el uso sin terminal. El CI corre las dos en Linux y en Windows.

- **Agregar una vista** que abre la persona: un tipo que cumpla `render.Pane` (`Rows(ancho, alto)`, a lo sumo `alto` renglones de celdas) es el cuerpo de una ventana: va en `View.Pane`, y `paneRows` (`internal/shell/render/window.go`) le pone el título, lo que pregunta y las teclas; para que los tenga hay que sumar su caso en `chromeOf`, en el mismo archivo (y en `paneThrough` si tiene barra de desplazamiento). Sobre la charla es una ventana (`windowed`) y en el inicio va debajo de la marca.
- **Agregar una parte** (algo nuevo de la shell, con estado propio). El tipo `shell` sólo coordina: la charla, la caja, el dibujo y las partes (`outbox`, `questions`, `menu`, `remembering`, `clipboard`, `installs`, `notices`...). El bucle (`loop.go`) no se toca. Como ejemplo, un `/reloj` que muestra la hora que tarda en averiguarse:
  1. **El tipo y su prueba.** Un archivo de `internal/app/shell` (`reloj.go`) con `type reloj struct`, dueño de sus campos. No conoce a `shell` ni a otra parte: recibe datos y devuelve qué hay que hacer. Mismo paquete, sin subcarpetas ni interfaces. Su prueba (`reloj_test.go`) arma sólo el tipo, sin `Run`, como `TestNotices`.
  2. **Su campo en `shell`** (`reloj reloj`). Los métodos de `shell` que lo unen con el resto van en el mismo archivo.
  3. **Lo que tarda o espera, con `aside`.** `s.aside(func(ctx, back) {...})` corre aparte y no nombra a la shell: lee antes en variables lo que necesite, y con `back` devuelve una función que corre el bucle (`back(drawn(func(s *shell) { s.reloj.llego(hora) }))`). Una espera es `s.after(d, ...)`, que devuelve cómo anularla y vuelve igual. Ni canales ni goroutines nuevas.
  4. **Su comando:** una entrada en `own` (`commands.go`), su nombre en `listed` (`complete.go`) para la lista de `/`, y en el catálogo (abajo) su texto y su renglón en `shell.help` de `es.json` y `en.json`: la ayuda no sale de `listed`.
  5. **Sus teclas**, si las toma: un método `func(input.Key) bool` y su renglón en `takers` (`stop.go`). El orden es la prioridad: quien contesta `true` se queda la tecla.
  6. **Su lugar en la vista:** `view` (`shell.go`) pone en `render.View` lo que la parte tiene para mostrar, y `internal/shell/render` lo dibuja; si es una ventana, es una vista de las de arriba. `View` ya está en su tope de campos y su excepción no puede crecer: no le agregues uno suelto. Usá uno que ya sirva (un `/reloj` puede decir la hora con `s.say`, que va al renglón sobre la caja, sin tocar `View`) o juntá lo nuevo con campos afines en un tipo de `render`, como `FindView`.

  `internal/archtest` controla que nada que corra aparte nombre a la shell (lo que se le da a `aside` o `apart`, el `miss` de `open` y las funciones que devuelven sus métodos, como los `*Options`) ni que un método suyo abra goroutines (`TestShellAside`), y que ninguna función de la shell pase de 80 renglones ni ningún tipo de 30 campos (`TestShellSize`; las excepciones están a la vista, con su motivo).

**Los textos de `nxy shell`** (pantalla, ayuda, permisos, avisos y errores) salen de `internal/words`, un archivo por idioma; el código sólo nombra claves. El idioma es el primero que esté puesto entre `--lang`, `shell.lang` de la [config](configuracion.md) y el del sistema (en Windows el de la interfaz; en Linux `LC_ALL`, `LC_MESSAGES`, `LANG`; en macOS esas variables y, si no dicen nada, `AppleLanguages`); cualquier español es `es` y todo lo demás `en`. El catálogo se lee al abrir la shell, así que no pesa en los hooks. Los nombres de los comandos no se traducen, el modelo contesta en el idioma en que se le escribe y una charla guardada conserva el idioma en que se guardó. El aviso de que el puente de Claude es sólo para uso propio se ve al instalarlo (en `/login` y en `nxy shell --check`, antes de decir que sí) y en ninguna charla.

**Por dónde pasa una imagen** en `nxy shell` (la [guía de uso](shell.md#imágenes) dice cómo sumarla):

1. **Entra** por tres lados. Ctrl+V: `internal/terminal` lee el portapapeles (en Windows con la API del sistema, el PNG o si no el DIB; en Linux con `wl-paste` o `xclip`). `@`: se lee el archivo del proyecto. Arrastrada o pegada: `internal/shell/input` reconoce que son sólo rutas y `cmd/nxy` lee cada archivo, también de afuera, nunca uno con claves ni de la red.
2. **`internal/picture`** la reconoce por sus bytes, no por el nombre, y la achica si pasa de 2000 px de lado o 3 MB (PNG, JPEG y GIF; BMP pasa a PNG; WebP va como está o se rechaza). Corre aparte, con las teclas esperando.
3. **La caja** la guarda como un solo carácter del texto, que se ve como `[imagen N]`; `render` dibuja sobre la caja su tamaño y su nombre. Un mensaje lleva hasta 6 MB.
4. **`chat`** la lleva como dato neutro: `Image` son los bytes y el tipo, y `Picture` (nombre, tamaño y el que tenía) es lo que se muestra.
5. **`internal/host/pi`** la manda con el texto en el comando `prompt` (en base64, en el orden de las etiquetas). Si el modelo no ve imágenes, no manda nada. Cuando Pi entrega el mensaje, se le vuelven a poner el nombre y el tamaño de lo que se le dio.

Se **guarda** en el `.jsonl` de la charla sólo el nombre y el tamaño de cada una. Los datos **no**: quedan en la sesión de Pi, que es quien se los vuelve a dar al modelo, y en la memoria de la shell mientras está abierta (hasta 64 MB, para `↑` y Ctrl+R). El único **archivo temporal** es el de Ctrl+G: la imagen que se abre en el visor se escribe en una carpeta privada `nxy-shell-image-*` de la carpeta temporal, que se borra al salir; una que haya quedado se borra pasado un día, la próxima vez que se abre una imagen.

`TestShellImages` en `cmd/nxy` recorre el camino en una terminal simulada con un Pi falso. El CI lo corre en Linux y en Windows, y además manda una imagen al Pi real (`TestPiImages`, `TestShellRealPi`) y lee una del portapapeles de verdad de X11 (con Xvfb), de Wayland (con un sway sin pantalla) y de Windows.

- **Agregar un texto:** una clave en `locales/es.json` y en `en.json`, con los mismos datos (`{nombre}`), y en el código `words.Say("clave", "nombre", valor)`. Un texto que cambia con la cantidad va en dos claves, `clave.one` y `clave.many`, y recibe `n`. Un error que va a leer la persona viaja como `words.NewFault("clave", ...)` y se vuelve texto al mostrarlo o guardarlo.
- **Agregar un idioma:** su `locales/<idioma>.json` con todas las claves, y enseñarle a `words.Match` (`lang.go`) a elegirlo; además, sumarlo a las opciones de `shell.lang` (`internal/configedit`), a `--lang` en la ayuda y a las pruebas que recorren `es` y `en`.
- **El tono del inglés** es el de alguien que escribe en inglés, no el de una traducción: "secrets" para los archivos con claves, "for this chat" en los permisos, "continue" o "resume" para seguir una charla y comillas inglesas, nunca «».
- **Qué lo controla:** `TestCatalogs` (falta una traducción o un dato) y `TestEnglishTone` (frases calcadas del español) en `internal/words`; `TestShellTexts` en `internal/archtest` (un texto suelto en la shell o en su extensión, una clave que no existe o que nadie usa); `TestShellLang` en `cmd/nxy` (el orden del idioma y una charla en cada uno).

Consecuencia práctica: una regla de negocio nueva va en un paquete puro y se prueba sin tocar disco; la parte que toca archivos, git o la base va en un adaptador y se cablea en `cmd/nxy`. Soportar otro agente de código es escribir otro adaptador en `internal/host/`, sin tocar los casos de uso.

### Las dos instalaciones: el plugin y la shell

El plugin de Claude Code vive en `~/.nxy/bin/` y la shell instalada en `~/.nxy/shell/` (con `NXY_HOME`, dentro de esa carpeta): una carpeta por versión, el archivo `state` con la que está en uso y la anterior, y en `shell/bin/` el lanzador, `nxy.cmd` para CMD y PowerShell y `nxy` para sh. Ninguna necesita a la otra.

Qué corre `nxy` cuando el lanzador de la shell es el que responde:

| Comando | Con el plugin | Sin el plugin |
| --- | --- | --- |
| `shell`, `update`, `config`, `version` y `nxy` solo | la shell | la shell |
| `hook` y los demás | `~/.nxy/bin/nxy.cmd` (el plugin) | la shell contesta que el comando es del plugin y sale con error |

- El lanzador corre la versión en uso. Si falta o no contesta `version`, corre la anterior y ella lo dice; `nxy update --back` va primero a la anterior. Si ninguna arranca, muestra el comando para instalar de nuevo.
- Al revés, la copia del plugin (`~/.nxy/bin/<versión>/`) le pasa `shell` y `update` al lanzador de la shell si está instalada, sea cual sea la versión mayor. Un build propio no pasa nada.
- Ninguna cambia a la otra: el plugin sólo descarga y limpia dentro de `bin/`, la shell sólo dentro de `shell/`, y sus betas nunca llegan a los hooks. Borrar una carpeta deja la otra andando.
- La copia de la shell corre sólo sus cuatro comandos, pero abre `nxy.db` para la memoria, la misma que usa el plugin (`OpenShared`). Nunca migra una base que ya existe, así que una beta no puede dejarla en un formato que el plugin no entienda: con el esquema 16 o más la usa como está; si es más nueva que la shell o anterior a la 16, avisa y sigue sin memoria, sin escribirla. Sólo la crea, con el esquema de la shell, cuando no existe.

### La base y sus migraciones

El estado de nxy (features, plan, lotes, review, memoria, notas, resumen del filtro, costos por agente) vive en un solo archivo SQLite, `~/.nxy/nxy.db` (`NXY_HOME` lo mueve), con el driver `modernc.org/sqlite` (Go puro: no hace falta cgo). Se abre en modo WAL con espera de 5 s por bloqueo; los hooks que no deben demorar (el resumen del filtro en `PostToolUse`) usan una conexión con espera corta y descartan la fila antes que bloquear.

- **Gasto por sesión.** La tabla `session_usage` (migración 0017) guarda un resumen por sesión con la firma de su transcript, para que `trend` no relea todos los transcripts cada vez; `nxy view` la escribe y `trend` la lee en sólo lectura si está. `stats` y la statusline leen una sola sesión y no la usan. Ver [gasto](gasto.md).
- **Sesiones de una feature.** La tabla `session_features` (migración 0019) guarda los pares sesión/feature, para que una feature no pierda su sesión cuando la misma sesión se enlaza a otra; `sessions.feature_id` sigue siendo el enlace actual. Es local y se poda junto con la sesión.
- **Permisos de la sesión.** Tres columnas de `sessions` (migraciones 0021 a 0023) guardan si el último mensaje del usuario fue `/nxy:gate`, si el usuario permitió escribir código sin feature hasta su próximo mensaje, y la lista de archivos a adoptar que espera el OK de `/nxy:review run`.
- **Motor de cada corrida.** La migración 0024 agrega a `agent_runs` las columnas `engine` (`agent` o `claude-p`) y `cost_unknown` (la corrida no informó uso: costo desconocido, no cero). Las filas viejas quedan como `agent` con costo conocido, y una fila repetida sin llamadas conserva ambos valores.
- **Migraciones.** `internal/store/sqlite/migrations/NNNN_nombre.sql`, numeradas, embebidas en el binario. Al abrir, si la base está en una versión vieja, nxy hace un backup (`nxy.db.bak`, con `VACUUM INTO`) y aplica las que faltan en una transacción. Para cambiar el esquema agregás la siguiente migración (nunca editás una ya publicada) y su test.
- **Base más nueva que el binario.** Si la base tiene una versión que este binario no conoce, se niega a tocarla: `la base de datos es de un nxy más nuevo que este binario`.
- **Lo que no está en la base.** El registro del freno y los permisos `once` (`<repo>/.nxy/local/`), la cache del filtro (`~/.nxy/cache/`), el plan y la review en markdown (`~/.nxy/plans/`, `~/.nxy/reviews/`). La lista completa, en [Configuración](configuracion.md#dónde-guarda-nxy-sus-cosas).

### El contrato de pantallas (views)

`internal/views` es el contrato entre los datos y quien dibuje una pantalla: un struct por pantalla (`Cockpit`, `Agents`, `Decision`, `Memory`, `Stats`, `Trend`, `Config`, `Plan`, `File`, `Engineer`), con tags JSON en snake_case, y una interfaz `Source` que devuelve cada uno. Los constructores (`Build*`) son puros: reciben datos de dominio, memoria y reportes más la hora, y no leen base, archivos ni reloj.

- La fuente **real** vive en `cmd/nxy/viewsource.go` (y `viewplan.go`, `viewfile.go`, `viewengineer.go`): lee la base y arma cada pantalla.
- Los datos de ejemplo viven en `testdata/views/*.json`, que se decodifican de forma estricta y son la base de los tests de `views`.
- `nxy view <pantalla> --json` imprime esa misma estructura con tus datos reales (sólo lee); sirve para depurar y para escribir tests. Pantallas: `cockpit`, `agents`, `decision`, `memory`, `stats`, `trend`, `config`, `plan`, `file` (con `--path`) y `engineer`.

### Costos, métricas y transcripts

Cada respuesta de la API deja en el transcript (`~/.claude/projects/**/*.jsonl`) el `usage` que Anthropic factura. nxy sólo lo lee: `internal/host/claudecode/transcript` lo parsea (deriva del plugin `session-report` de Anthropic), `internal/metrics` lo suma, `internal/pricing` le pone precio con una tabla embebida (`pricing.json`; nxy nunca sale a internet para actualizarla) y `internal/report` imprime `stats`, `trend` y la statusline. Un modelo que no está en la tabla se estima por familia y se marca con `*`; nunca se inventa un precio. Los números tal como los ve el usuario: [Ver en qué se gasta](gasto.md).

## Qué hacer

### Desarrollo

nxy es Go (la versión de `go.mod`: 1.27). El plugin vive en la raíz del repo.

```
go build ./... && go vet ./... && go test ./...
```

Esa es la suite. Para probar el plugin entero sin esperar un release:

```
go build -o <carpeta>/nxy.exe ./cmd/nxy        # sin el .exe en Linux y macOS
NXY_BIN=<carpeta>/nxy.exe claude --plugin-dir .
```

`NXY_BIN` le dice al lanzador que corra ese binario en lugar de bajar el de la versión (en PowerShell: `$env:NXY_BIN = "<carpeta>/nxy.exe"`). Ojo: un `NXY_BIN` olvidado corre un build viejo sin avisar; para probar el camino de la descarga, sacalo. Con la 1.x instalada, desactivala mientras cargás el repo con `--plugin-dir`: las dos responderían a los mismos hooks.

- **Golden files.** Muchos tests comparan contra archivos de `testdata/golden/` (y de los `testdata` de cada paquete). `NXY_WRITE_GOLDEN=1 go test ./...` reescribe los que cambiaron; revisá el diff antes de commitear. `testdata/golden/prompts/roles.json` guarda el sha256 de cada `agents/<rol>.md` y de cada prompt que nxy le inyecta; si cambiás uno a propósito, corré `NXY_WRITE_GOLDEN=1 go test -run TestRolePromptsGolden ./internal/app/` y revisá el diff.
- **Agregar un comando.** Una entrada en el mapa `commands` de `cmd/nxy/main.go`, un archivo `cmd/nxy/<nombre>.go` con su `run<Nombre>` y, si es un comando de Claude Code, `commands/<nombre>.md`. El comando de chat sólo corre `nxy <nombre> $ARGUMENTS` y le pide a Claude que muestre el resultado tal cual, salvo que reciba texto libre (`/nxy:mem`, `/nxy:review`): ahí Claude lo corre con Bash y el texto entre comillas simples, porque Claude Code rechaza paréntesis en un bloque `!`.
- **El hook.** `nxy bench hook [-n 20] [-command "git status"] [-shim bin/nxy.cmd] [-bin <nxy>]` corre el hook real y muestra mínimo, mediana, p90 y máximo en ms contra un umbral de 50 ms, con el filtro apagado, prendido sin cache y prendido con cache. Siempre sale con 0.
- **CI** (`.github/workflows/ci.yml`), en Ubuntu y Windows: `go vet ./...`, `go test ./...`, instala Pi 1.11.0 y corre las pruebas con el Pi real con `NXY_PI_TREE=1` (sin modelo ni cuenta: entre otras cosas, nada de lo que arranca un comando de Pi sobrevive a su árbol, y el Pi real retoma una sesión y sostiene una conversación en la shell), repite la de la conversación con el mínimo aceptado (1.10.0), compila el binario en la carpeta versionada, imprime la tabla del bench en el resumen del job, y prueba que cada evento de hook, pasando por el shim (en Windows, también bajo Windows PowerShell), no responde nada ni imprime errores `nxy:`. Un job `fresh` parte, en los dos sistemas, de una máquina sin Pi ni Claude Code y con Node fuera del PATH (`TestShellFresh` con `NXY_FRESH_REAL=1`): `nxy shell --check` instala de verdad Node y Pi, la shell lista los proveedores, se instala el puente de Claude y su copia de `claude` dice su versión y que nadie entró; no entra a ninguna cuenta. La versión de Pi la fija el código (`TestedVersion`, en `internal/host/pi/own.go`): para subirla, cambiala ahí y corré `go test ./internal/archtest/ -run TestPins`, que nombra cada archivo de `ci.yml`, docs y textos que quedó con otra (la de Node es `NodeVersion`, con sus sumas en `internal/kit/node.go`). Un job `spanish` vuelve a correr, en Ubuntu y con el sistema en español, las pruebas de la shell que miran textos (`go test ./...` las corre en inglés). Otro job corre GoReleaser en modo `--snapshot` y verifica que los nombres de los binarios coincidan con lo que descarga el shim.
- **Releases.** Cada versión sale de un tag anotado (`git tag -a v2.10.0`) cuyo mensaje dice qué cambia, en palabras simples: se publica como las notas del release y es lo que muestran `nxy update` y `/update` (git descarta los renglones que empiezan con `#`). Con un tag simple el release sale sin notas y nxy muestra el enlace. Una beta (`v2.10.0-beta.1`) o una `-rc.N` no toca las versiones de `bin/nxy.cmd`, `plugin.json`, `marketplace.json` ni los docs: tiene que ser mayor que la estable fijada ahí, y sale marcada como prueba (prerelease). Un tag `v2.*` dispara `.github/workflows/release.yml` (para otra mayor hay que ampliar ese filtro): verifica que el tag sea la versión fijada en `bin/nxy.cmd` o una beta o rc mayor, corre `go vet` y `go test` y publica con GoReleaser los binarios `nxy_<versión>_<os>_<arch>[.exe]` (Windows, Linux y macOS, amd64 y arm64) y `checksums.txt`. La versión del binario sale del tag (`internal/version`). El dueño del repo en GitHub es `mananos/nxy.dev`: el módulo de Go, GoReleaser y las URLs del shim tienen que decir lo mismo, y un test (`internal/archtest`) lo verifica.

### Regenerar la portada y los diagramas de la documentación

Los visuales de `docs/` están en `docs/assets/` y se regeneran con un solo comando, que corre todo en Docker (no instala nada en tu máquina):

```
sh docs/assets/render.sh [--dry-run] [todo|portada|diagramas] [nombres...]
powershell -File docs/assets/render.ps1 [-DryRun] [todo|portada|diagramas] [nombres...]
```

Sin nombres regenera todo el grupo; con nombres, sólo esos (`sh docs/assets/render.sh diagramas gate`). **Conviene regenerar por nombre**: cada PNG regenerado agrega su tamaño completo al historial de git, aunque no haya cambiado nada visible. `--dry-run` imprime cada comando sin correr Docker.

| Qué | Fuente | Salida | Se commitea | Imagen de Docker |
| --- | --- | --- | --- | --- |
| Portada | `docs/assets/brand/banner.html` | `docs/assets/brand/banner.png` (2560×1440) | Sí (unos 1,5 MB) | `nxy-docs:1` |
| Diagramas (4) | `docs/assets/diagrams/*.html` (cajas y flechas con `brand/marca.css`) | `docs/assets/diagrams/*.png` (2560×1440) | Sí (unos 1 MB en total) | `nxy-docs:1` |

La imagen `nxy-docs:1` se construye con `docs/assets/docker/Dockerfile` (node 22, chromium, fuentes Noto y puppeteer-core; unos 700 MB en disco). El script **nunca baja ni construye una imagen por su cuenta**: si falta, imprime el comando exacto (`docker build -t nxy-docs:1 docs/assets/docker`) con su tamaño y sale con código 2; si Docker no responde, te pide que lo inicies. Chromium abre cada HTML y comprueba que las fuentes de la marca (Archivo y JetBrains Mono, de Google Fonts) hayan cargado: si no, falla en vez de sacar una fuente de reemplazo.

Un test de la raíz (`go test -run TestDoc .`) verifica sin Docker que cada enlace e imagen de `README.md` y `docs/*.md` apunte a un archivo que existe, que la portada y cada diagrama `.html` con su `.png` midan 2560×1440 (y al revés), que no queden capturas, videos ni enlaces a ellos, y que cada `/nxy:<comando>` nombrado exista en `commands/`.

## Comandos y config

| Comando | Qué hace |
| --- | --- |
| `go build ./... && go vet ./... && go test ./...` | La suite completa |
| `go test -run TestDoc .` | Sólo los enlaces, imágenes y comandos de la documentación |
| `NXY_WRITE_GOLDEN=1 go test ./...` | Reescribe los golden files que cambiaron |
| `nxy bench hook` | Mide cuánto tarda el hook real |
| `nxy view <pantalla> --json` | Una pantalla como JSON, con tus datos |
| `sh docs/assets/render.sh [--dry-run] …` · `render.ps1 [-DryRun] …` | Regenera la portada y los diagramas |

Las variables que afectan al desarrollo (`NXY_HOME`, `NXY_BIN`, `NXY_RELEASE_URL`, `NXY_DEBUG`, `NXY_WRITE_GOLDEN`): [Configuración](configuracion.md#variables-de-entorno).

## Relacionados

- [Configuración](configuracion.md): claves, variables de entorno y dónde guarda nxy sus cosas.
- [El freno](gate.md) · [El filtro](rtk.md) · [Memoria](memoria.md): las piezas que deciden dentro de los hooks.
- [Si venís de la 1.x](si-venis-de-la-1x.md): el código portado y los datos que importa.
