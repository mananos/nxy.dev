# Mensajes de nxy y qué hacer con cada uno

Cuando nxy frena algo o necesita algo tuyo, lo dice con un mensaje. Casi todos se resuelven solos: el texto le dice a Claude exactamente qué hacer. Esta página lista lo que vas a ver, qué significa y cuándo te toca actuar.

Los mensajes están citados tal cual salen. Los que empiezan con `nxy:` en inglés los lee Claude (llegan como rechazo de una herramienta o como contexto); los que están en español los ves vos. Cuando el texto lleva algo que cambia (`<id>`, `<archivo>`), va entre `<…>`.

## Dónde buscar

- [El freno](#el-freno)
- [El filtro de comandos](#el-filtro-de-comandos)
- [Una feature y sus preguntas](#una-feature-y-sus-preguntas)
- [Memoria y notas](#memoria-y-notas)
- [Datos de la 1.x](#datos-de-la-1x)
- [Instalación y arranque](#instalación-y-arranque)
- [Comandos de terminal](#comandos-de-terminal)

## El freno

Más en [El freno](gate.md).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `nxy: no feature is active — the main thread does not edit code <archivo> itself.` | Sin una feature activa, el hilo principal no edita código | Nada: nxy te pregunta «¿esto es un arreglo chico o abrimos una feature?». **Arreglo chico** deja editar al hilo principal hasta tu próximo mensaje; **Abrir una feature** te pide escribir `/nxy:feature`. Para **una** edición: `/nxy:gate once` |
| `nxy: feature <id> is in progress — the main thread and its subagents do not write code; …` | Hay una feature sin terminar: escribe el implementer, ni el hilo principal ni un subagente que no es de nxy (`general-purpose`, `Plan`…) escriben el repo (también por consola). Dice el motivo (lo que se mergea tiene que ser lo que se probó y revisó), el próximo paso y sólo las salidas que sirven en esa fase | Nada, o una de las salidas del mensaje: `nxy feature route small` si todavía no corrió ningún lote; en la aprobación del plan, el botón Cambiar; `/nxy:change <qué cambiar>` donde se acepta (desde los lotes hasta la documentación); los archivos que git ignora (el hilo principal); y siempre `nxy feature stop` |
| `nxy: feature <id> works in a worktree — edit in <ruta>` | La feature trabaja en un worktree y se intentó editar el checkout original | Nada: Claude edita en el worktree |
| `nxy read gate: main thread context is 150k > 100k — a broad grep for <patrón> would pull its results into every later call.` | Una búsqueda amplia con la sesión cargada: la hace un scout | Nada. Para dejar pasar una: `/nxy:gate once search`; para apagar el freno de búsquedas: `/nxy:gate reads off` |
| `nxy: gate once y gate reads off solo valen si el último mensaje del usuario fue /nxy:gate.` | Claude intentó armar un permiso o apagar el freno de búsquedas por su cuenta | Nada: si lo querés, escribí `/nxy:gate once` o `/nxy:gate reads off` vos |
| `gate: la próxima edición de un archivo de código del hilo principal pasa sin bloquearse (vence en 5 min, <hora>).` | Armaste `/nxy:gate once` | Hacé la edición; se usa una sola vez |
| `gate: la próxima búsqueda amplia del hilo principal pasa sin frenarse (vence en 5 min, <hora>).` | Armaste `/nxy:gate once search` | Idem |
| `<ruta> está roto; no se toca` | El `config.json` donde iba a escribir (`gate reads`, `filter on/off`, `config set`) no es un JSON válido | Arreglalo a mano y repetí: nxy nunca reemplaza un archivo roto |

## El filtro de comandos

Más en [El filtro de comandos](rtk.md).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `nxy: auto mode — nxy filters this command through rtk but cannot rewrite it for you here; run exactly this instead: rtk <comando>` | En auto mode nxy no puede reescribir el comando | Nada: Claude repite el comando con `rtk` adelante |
| `nxy: the permission mode is auto and nxy filters shell output through rtk. Start the Bash/PowerShell commands rtk filters …` | Al abrir una sesión en auto mode, nxy le pide a Claude que empiece esos comandos con `rtk` | Nada |
| `módulo de filtros: DESACTIVADO` | `modules.filter` está en `false` | `/nxy:filter on` si querés el filtro |
| `motor:  off (auto-no-rtk; config=auto)` | No hay rtk | `/nxy:setup` muestra el comando de instalación |
| `hook de rtk:   INSTALADO — nxy le cede la reescritura; corré rtk init --uninstall (o sacá el hook) …` | Corriste `rtk init -g` y rtk tiene su propio hook | Sacalo (`rtk init --uninstall`) para que lo maneje nxy |
| `[rtk] /!\ No hook installed — run rtk init -g` | Aviso de rtk, no de nxy | Ignoralo y **no** corras `rtk init -g`; nxy lo silencia solo |

## Una feature y sus preguntas

Más en [Una feature, paso a paso](feature.md), [Plan y lotes](plan-y-lotes.md) y [Review](review.md). Las preguntas aparecen en el chat; el encabezado es la etiqueta corta que ves arriba de cada una.

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `feature <id> in progress (<estado>); next step …; to end it: nxy feature stop` | Ya hay una feature sin terminar en esta carpeta (hay una sola por checkout) | Seguí esa feature, o terminala con `nxy feature stop` |
| **nxy: ¿reviso estos cambios sin commitear como una feature rápida?** y la lista de archivos | Escribiste `/nxy:review run "<qué buscabas>"` ([Review](review.md)) | **Sí, revisarlos** crea la feature (base `HEAD`) y sigue con los tests afectados y la review; **No** no crea nada |
| `uso: /nxy:review run "<qué buscabas con estos cambios>"` / `nxy: no hay cambios sin commitear para revisar.` / `nxy: el repo todavía no tiene ningún commit …` / `nxy: la feature <id> está en curso …` | `/nxy:review run` sin texto, sin cambios, sin commits o con otra feature activa | Completá lo que falta (o terminá la feature) y repetí; no se creó nada |
| **¿Aprobás el plan `<id>` r`<n>` de nxy?** | Hay un plan esperando tu aprobación | Leelo (**Ver completo** lo abre entero) y elegí **Aprobar** o **Cambiar** |
| **nxy feature `<id>`: repo ocupado — ¿qué hacemos?** (encabezado «Repo ocupado») | Un repo que el plan necesita lo tiene otra feature | **Abrir en un worktree**, sacarlo del plan, o **Parar esta feature** |
| **nxy feature `<id>`: ¿en qué rama trabajamos?** / **¿desde qué base se crea la rama?** | Al aprobar, nxy pregunta la rama (con **Seguir en la actual** al final) y, sólo si es nueva, la base de cada repo | Elegí; nxy crea la rama o el worktree, o no toca nada si seguís en la actual |
| `nxy: la feature <id> corre en otra sesión; esta no la toca (para seguirla, cerrá la otra)` | Abriste otra terminal de Claude Code en una carpeta cuya feature corre en otra sesión viva. nxy no relanza ni toca sus lotes | Nada: seguí en la sesión que la corre, o cerrala para retomar la feature desde esta |
| `batch <n> closed (its implementer was lost); next step …` (al correr `nxy batch green`) | Un lote con su verde guardado se había trabado porque su implementer se perdió (por ejemplo, tras reabrir Claude Code); el verde lo cierra y el flujo avanza | Nada: seguí con el paso siguiente que muestra |
| **Lote `<n>` fallido** (pregunta: «el lote `<n>` falló dos veces — ¿qué hacemos?») | El lote falló después del reintento automático | **Reintentar** si es del cambio; **Seguir** si ya fallaba antes; **Parar** para mirarlo vos |
| **Afectados fallidos** / **Afectados sin verificar** | Los tests afectados fallaron dos veces, o no hubo ninguno que correr | **Reintentar**; **Seguir** (queda marcado «sin verificar», nunca como verde); **Parar** |
| **nxy feature `<id>`: ¿qué hallazgos arreglamos?** | Hallazgos `H1`, `H2`… de la review | Marcá los que querés arreglar antes del PR, o ninguno. Los preexistentes son informativos |
| **Arreglos fallidos** | Los arreglos elegidos no quedaron en verde | **Reintentar**, **Seguir** o **Parar** |
| **nxy feature `<id>`: se acabó la cuota de claude en la review — ¿qué hacemos?** | Con la review aislada (`review.engine` en `claude-p`), a una lente se le acabó la cuota; las lentes ya guardadas se conservan | **Reintentar** corre sólo las lentes que faltan; **Seguir** cierra la review sin ellas y las nombra (sin la base, los criterios quedan sin revisar); **Parar** termina la feature |
| **nxy feature `<id>`: el planner no guardó un plan — ¿qué hacemos?** | El planner terminó sin guardar un plan | **Reintentar** o **Parar** |
| **nxy feature `<id>`: ¿actualizar los docs que nombran este cambio?** (**Actualizar docs** / **Dejar**) | Hay docs de usuario que nombran lo que cambió | **Actualizar docs** si querés que viajen en el mismo PR |
| **nxy feature `<id>`: ¿qué guardar como regla del repo? (1/2)** | Las decisiones `[repo]` del plan o del diseño pueden quedar como reglas | Marcá sólo las que valen para todo el repo; **Ninguna** no guarda nada |
| **nxy feature `<id>`: ¿pasar a engineer para decidir esto con vos?** (encabezado «Engineer») | El planner dejó preguntas abiertas | **Decidirlas con Claude** te pasa al [modo ingeniero](ingeniero.md), bifurcación por bifurcación; **Contestar las preguntas acá** las responde ahí mismo |
| **nxy feature `<id>`: ¿guardar la decisión D`<n>`?** / **¿cerrar el diseño y planificar?** | Preguntas del modo ingeniero | Contestá en el chat |
| **nxy feature `<id>`: ¿qué opción elegís para `<bifurcación>`?** | Una bifurcación del diseño | Elegí en el chat |
| El título `● nxy: decisión pendiente` | Hay una pregunta de nxy esperando tu respuesta en el chat | Contestá en el chat |
| `nxy: feature <id> pendiente (…) — escribí cualquier cosa para seguir` | Hiciste `/clear` con una feature a medias | Escribí cualquier cosa y nxy retoma |
| `nxy: feature <id> — los reviewers siguen corriendo; su resultado llega cuando terminan` (o `… el implementer sigue corriendo …`) | Un agente trabaja en segundo plano | Nada: el resultado llega solo, una sola vez |
| `nxy: el veredicto del subagente tarda; cortá el turno sin correr nada, ni nxy status: nxy trae el Next al terminar.` | Volvió un agente en segundo plano y nxy todavía no tiene su veredicto (esperó 5 segundos) | Nada: Claude corta el turno y el paso siguiente llega solo al terminar, sin que escribas ni corras `nxy status` |
| `nxy: feature <id> — 2 de 4 lentes listas; esperá al resto, nxy trae el resultado cuando terminen.` | La review va por lentes en paralelo | Nada |
| `nxy: no arrancó ninguna feature. /nxy:feature (o /nxy:engineer) solo arranca si va al principio del mensaje …` | Escribiste el comando en una línea que no es la primera de tu mensaje | Mandalo de nuevo con el comando al principio |
| `Solo arranca tipeado por el usuario, no por un Skill. Decile … que escriba /nxy:feature <pedido> …` | Claude intentó arrancar la feature por su cuenta (Skill) y nxy lo rechazó | Escribí `/nxy:feature <pedido>` vos |
| `Solo arranca tipeado por el usuario, no por un Skill. Decile … que escriba /nxy:change <qué cambiar> …` | Claude intentó disparar `/nxy:change` por su cuenta (Skill) | Escribí `/nxy:change <qué cambiar>` vos |
| `/nxy:change anda desde los lotes …` | Escribiste `/nxy:change` con la feature en otra fase (o sin feature) | En la aprobación del plan usá **Cambiar**; desde los lotes se acepta |
| `nxy: cambio en cola, lugar <n>: <texto>. Se aplica cuando terminen los lotes en curso (<lotes>) …` | Escribiste `/nxy:change` con lotes corriendo (o con el planner del replan en curso): quedó en cola | Nada; se aplica solo al terminar el lote. Para anularlo mandá otro `/nxy:change` («ignorá el pedido <n>») |
| `nxy: replanificando con N cambios` | Terminaron los lotes en curso (o había un lote fallido o en pausa) y la cola se aplica en un solo replan | Nada: el planner agrega lotes sin rehacer los hechos |
| `uso: /nxy:change <qué cambiar>` | Escribiste `/nxy:change` sin texto | Agregá qué querés cambiar |
| **Aprobación escrita en el chat** | Si en vez de usar el diálogo respondés «aprobado» en el chat, nxy lo toma como aprobación del plan | Nada; si querés cambios, decilos en el chat |
| **Afectados fallidos**: una línea por paquete que falló | nxy muestra cada paquete de los tests afectados que falló, no solo el total | Leelas antes de elegir **Reintentar**, **Seguir** o **Parar** |
| `✔ arreglo` en la línea «Listo» | Un criterio que falló al principio y lo arregló un fix de la review | Nada: cuenta como verde |
| `nxy: no hay una feature activa en este repo` · `no hay una feature activa` | `nxy feature stop` (o `pause`) y `nxy status` sin una feature en la carpeta | Nada, o arrancá una con `/nxy:feature` |

Los estados que muestran `nxy status`: **Trabajando** (un agente hace su parte), **Verificando** (corre un test o una review), **Necesita tu decisión** (te toca) y **Listo** (terminó, o la paraste).

Si un `Accept:` de un lote falla en Windows con algo como `test -f …`: el planner escribe esos comandos para `sh`; sin `sh` en el PATH se usa `cmd`, donde ese comando no existe. Lo ves como una falla con la salida, no escondida. Usá Git Bash (con `sh` en el PATH) o pedí cambiar el `Accept:` del plan.

`falta X; hay Y` (con `red`/`green` o al guardar el plan): el comando del `Accept:` no existe en tu máquina y `Y` es la variante que sí. El lote queda bloqueado y se te pregunta qué hacer; ver [Plan y lotes](plan-y-lotes.md).

## Memoria y notas

Más en [Memoria](memoria.md).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| **Este repo no tiene reglas guardadas. ¿Las propongo ahora? (~30–60k tokens, 1–2 min, una sola vez)** | Es la primera feature de un repo sin reglas | **Sí**: un scout lee el build, los linters y el CI y te propone hasta 10 reglas para elegir. **No**: sigue la feature sin reglas |
| **nxy: ¿Con cuál seguimos?** (encabezado «Notas») | Dejaste notas a medias en esta carpeta | Elegí una, o **Ninguna, es otra cosa** |
| `nxy: that message sounds like a repo rule. Ask the user whether to save it; …` | Con una feature activa escribiste «siempre», «nunca» o «de ahora en adelante» | Contestá la pregunta de Claude; nxy nunca guarda una regla sin que confirmes |
| **Stop hook error** (rótulo de Claude Code) | Claude Code lo pone cuando nxy te entrega un paso al terminar el turno (un checkpoint del planner o de un implementer en segundo plano) | No es un error y no hacés nada: es el rótulo de Claude Code y nxy no puede cambiarlo |
| `no hay nada que cambiar: pasá --text, --question, --paths o --roles` | `nxy mem edit` de una regla sin ningún cambio | Agregá lo que querés cambiar |

## Datos de la 1.x

Más en [Si venís de la 1.x](si-venis-de-la-1x.md).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `nxy: datos de la 1.x importados — 12 convenciones → aprendizajes A1..A12 · …` | Primera sesión de un repo con datos de la 1.x: nxy los copió | Nada; revisá los aprendizajes y promové los que sigan valiendo |
| `nxy: la importación de la 1.x falló (…); probá nxy legacy import` | La copia falló | `nxy legacy import` la reintenta; `nxy legacy status` muestra el último error |
| `nxy: quedó a medias una feature de la 1.x en este repo: «<objetivo>» (…)` | La 1.x dejó un plan aprobado sin terminar | Elegí **Planificarla de nuevo** o **Ignorarla** |
| `nxy: la 1.x de nxy sigue activada: desactivala mientras probás la v2 (las dos responden a los mismos hooks)` | Hay una instalación de nxy 1.x habilitada además de esta | Desactivala con `/plugin` |

## Instalación y arranque

Más en [Instalación](instalacion.md#si-algo-no-anda).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `nxy: el plugin cargado es 2.2.2, lo atiende nxy 2.3.0; reiniciá Claude Code` (al abrir la sesión) | Actualizaste nxy, pero Claude Code sigue con el plugin viejo cargado: los hooks llamaban al binario viejo y nxy los pasó al más nuevo instalado | Reiniciá Claude Code para que cargue el plugin nuevo; mientras tanto todo lo atiende la versión nueva |
| `nxy: <causa> - nxy hooks do nothing until this is fixed` | El lanzador no pudo bajar o correr el binario | Mirá la causa en [Si algo no anda](instalacion.md#si-algo-no-anda) |
| `nxy: curl not found, cannot download the binary` · `nxy: download of nxy_… failed` | Sin `curl`, sin red, o el release todavía no existe | Instalá `curl` o revisá la red y abrí una sesión nueva; o compilalo vos |
| `nxy: checksum mismatch for …` | El archivo bajado no coincide con el SHA-256 del release | Probá de nuevo; si sigue, compilalo |
| `nxy: downloading its binary in another hook - this hook was skipped` | Otro hook se está bajando el binario; baja uno solo | Nada: es de una sola vez |
| `nxy: could not run <ruta> (exit …)` · `nxy: binary not found at <ruta>` | El binario no está o no corre; en Windows suele ser el antivirus | [Windows Defender](instalacion.md#windows-defender) |
| `nxy ?` en la statusline | La statusline no pudo leer algo | Reintentá; con `NXY_DEBUG=1` ves la causa por stderr |

## Comandos de terminal

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `no conozco la acción "<x>". Usá: status \| once [search] \| reads on\|off [--repo]` | Una acción de `nxy gate` que no existe | Usá una de la lista |
| `no conozco la acción "<x>". Usá: status \| on \| off` | Lo mismo para `nxy filter` | Idem |
| `uso: nxy config [show] \| set <clave> <valor\|default> [--repo] \| cache-ttl 1h\|off` | Argumentos de `nxy config` incorrectos | Mirá [Configuración](configuracion.md) |
| `campo desconocido: <clave>` · `valor inválido para <clave>: <valor>` | `nxy config set` con una clave o un valor que no acepta | `nxy config show` lista las claves válidas |
| `nxy: no encontré la sesión (<selector>) para <carpeta>. Probá con --all o --session <id>.` | `nxy stats` no halló esa sesión | Probá `--all` o pasá el id |
| `nxy: --by tiene que ser day \| week \| session \| model \| agent` | `nxy trend --by` con otro valor | Usá uno de los cinco |
| `nada que importar: la 1.x no dejó memoria ni archivos de review o filtro para <carpeta>` | `nxy legacy import` en un repo sin datos de la 1.x | Nada |

### `nxy doctor`

Más en [La shell instalada](shell.md#nxy-doctor). Cada renglón dice qué revisó, qué encontró y, si hace falta, el arreglo.

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `Todo en orden.` · `Anda, con <n> avisos.` | La shell anda; los avisos (`!`) conviene arreglarlos | Seguí el renglón `Arreglo:` de cada uno |
| `No anda todavía: arreglá lo marcado con ×.` | Falta Node, Pi o el proveedor; termina con 1 | Seguí el arreglo de cada `×` |
| `no se pudo copiar el resumen: <causa>` | `--copy` no encontró cómo copiar | Copiá lo que quedó en la pantalla |
| `uso: nxy doctor [--copy]` | Otra opción | Usá `nxy doctor` o `nxy doctor --copy` |

### `nxy shell`: la memoria

Más en [La shell instalada](shell.md#memoria). Se muestran una vez al abrir o cambiar de charla; sin una terminal, por la salida de errores. Si abrís `/memory` así, muestra el mismo aviso en el lugar de la lista.

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `La memoria tiene un formato más nuevo. Actualizá la shell para seguir usándola: nxy update. …` | El plugin de Claude Code guardó la base con un formato que esta shell no conoce; la charla sigue sin memoria | Corré `nxy update` y volvé a abrir la shell |
| `La memoria tiene un formato anterior. Actualizá el plugin de Claude Code para seguir usándola. …` | La base es de un plugin viejo; la shell no la cambia y la charla sigue sin memoria | Actualizá el plugin desde Claude Code y usalo una vez |
| `No pude leer la memoria, así que esta charla sigue sin memoria: <causa>` | La base no se pudo abrir o leer | Mirá la causa; por lo general son los permisos, el disco o una base dañada |

### `nxy shell`: el plugin atrasado

Más en [La shell instalada](shell.md#el-aviso-del-plugin-atrasado).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `El plugin de Claude Code sigue en la <versión> y ya está la <versión>. …` | El plugin usa un formato de memoria más viejo que el de esta shell, y la última estable lo resuelve. Sale una sola vez por versión | Corré los dos comandos que muestra, `claude plugin marketplace update <marketplace>` y `claude plugin update nxy@<marketplace>`, y reiniciá Claude Code |

### `nxy shell`: el límite de uso y los créditos

Salen en el idioma elegido, no en las palabras del proveedor, y una sola vez: si el turno falló, en el fin del turno; si no, como aviso.

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `Llevás el <n> % del límite <de 5 horas \| semanal>. Se renueva <a las … \| el … a las …>.` | Desde el 80 % del límite de tu plan, una vez por ventana hasta que se renueva | Nada; para estirarlo, elegí un modelo más chico con `/model` |
| `Llevás usado el <n> % del límite <de 5 horas \| semanal \| …>.` | Lo mismo, si el proveedor avisa sin decir cuándo se renueva; por debajo del 80 % no se avisa | Nada; para estirarlo, elegí un modelo más chico con `/model` |
| `Límite de uso` y `Se llegó al límite <…> de tu plan. Se repone: <hora>.` | El proveedor no toma más pedidos hasta esa hora | Esperá o elegí otro modelo con `/model` |
| `Se llegó al límite <…> de tu plan: los pedidos ahora se cobran como uso extra.` | La charla sigue, pagando aparte | Si no querés pagarlo, elegí otro modelo con `/model` |
| `Se llegó al límite de uso o de saldo del proveedor.` | El proveedor no dijo cuál ni hasta cuándo | Esperá, revisá tu saldo o elegí otro modelo con `/model` |
| `Faltan créditos` y `El proveedor pide créditos o uso extra para usar este modelo.` | Ese modelo no entra en tu plan o no queda saldo | Elegí otro modelo con `/model` |
| `El pedido se cobró como uso extra sin haber llegado a un límite: …` | Claude cobró aparte; puede que el modelo pida créditos | Revisá el uso de tu cuenta o elegí otro modelo con `/model` |

### `nxy shell`: las imágenes

Más en [La shell instalada](shell.md#imágenes).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `<modelo> no ve imágenes: cambiá con /model o sacala.` · `el modelo en uso no ve imágenes: elegí otro con /model` | El modelo en uso sólo toma texto; no se envió nada y la caja queda como estaba | Elegí con `/model` uno que las vea, o sacala con Retroceso |
| `falta wl-clipboard para leer el portapapeles: …` · `falta xclip para leer el portapapeles: …` | En Linux falta el programa que lee el portapapeles de tu sesión (Wayland o X11) | Instalá el que nombra, o sumá la imagen con `@` |
| `no encontré con qué leer el portapapeles: …` | No hay sesión gráfica ni programa con qué leerlo | Pegá con las teclas de tu terminal |
| `por SSH no se lee el portapapeles de tu máquina: …` | El portapapeles a mano es el de la otra máquina | Pegá el texto con las teclas de tu terminal; una imagen, copiá el archivo allá y sumalo con `@` |
| `la imagen es demasiado grande para pegarla: más de <n> MB` · `es demasiado largo para pegarlo: más de 1 MB` | Lo del portapapeles pasa el tope | Guardala en un archivo más chico, o pegá en partes |
| `La imagen es demasiado grande: <ancho> x <alto>, más de <n> megapíxeles.` | No se achica algo tan grande | Achicala antes de sumarla |
| `La imagen WebP es demasiado grande y no se puede achicar: …` | nxy no achica WebP | Guardala como PNG o JPEG |
| `No se puede leer la imagen: está incompleta, dañada o en una variante que no se lee.` | El archivo no se puede decodificar | Volvé a guardarla |
| `No es una imagen de un formato que se acepte: PNG, JPEG, GIF, WebP o BMP.` | El contenido no es de ninguno de esos, diga lo que diga el nombre | Convertila |
| `Quedó como texto. <motivo>` | La ruta pegada o arrastrada no se pudo sumar y quedó escrita | Mirá el motivo |
| `No entra otra imagen: un mensaje lleva hasta <n> MB.` | La suma de las imágenes pasa el tope del mensaje | Mandala en otro mensaje |
| `No se puede sumar: el archivo tiene claves.` · `No se puede sumar: no es un archivo de la carpeta del proyecto.` · `No se puede sumar: el archivo pesa más de <n> MB.` | Con `@` sólo se leen archivos comunes de la carpeta, sin claves y de hasta 64 MB | Para una de afuera, arrastrala a la terminal |
| `Acá no se puede sumar una imagen.` | Hay una pregunta, una lista o una ventana sobre la caja | Cerrala y pegá de nuevo |
| `/<comando> no lleva imágenes: sacala para usarlo.` | Los comandos de nxy sólo toman texto | Sacala con Retroceso |
| `Por SSH no se puede abrir la imagen: …` · `No se puede abrir la imagen: no hay pantalla.` · `No se puede abrir la imagen: falta <programa>.` · `No se pudo abrir la imagen: <causa>` | Ctrl+G no pudo abrir el visor; la imagen sigue en la caja y se manda igual | Instalá el programa que nombra (`xdg-utils`), o mandala sin verla |

### `nxy shell`: la web

Más en [La shell instalada](shell.md#buscar-en-la-web).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `Buscar en la web` y `Va a <buscador>, <con tu cuenta, tu clave o sin ninguna>.` … `Si falla, puede ir a otro buscador: el paso dice a cuál fue.` · `No se puede saber a qué buscador va.` | La primera búsqueda pide tu sí; es uno solo para la web | **Sí, y no preguntar más** vale para cualquier buscador; si no se sabe a cuál va, sólo podés permitirla esa vez |
| `No está la búsqueda en la web y la shell anda sin ella. …` · `La búsqueda en la web quedó incompleta …` | Al abrir sin terminal y sin haberla ofrecido: no está instalada o quedó a medias | `nxy shell --check`; o `nxy config set shell.web false` para no ver más el aviso |
| `Bloqueada la búsqueda en la web (<qué>): …` | Sin una terminal y sin el sí guardado | Abrí `nxy shell` en una terminal; si dice a qué buscador iba, elegí **Sí, y no preguntar más** |
| `es de tu red: no se abre` | La dirección es de esta PC o de tu red local | Nada: siempre queda bloqueada |
| `sin conexión` | No se llegó al buscador | Revisá la red; la charla sigue |
| `<buscador> llegó a su límite` (o `… límite gratis`) · `el buscador llegó a su límite` | El buscador no toma más búsquedas por ahora | Probá más tarde, o sumá la clave de otro buscador |

### `nxy shell`: `/config`

Más en [La shell instalada](shell.md#config).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `del proyecto` · `tu cambio no se nota acá` | El valor lo pone el `.nxy/config.json` del repo | Cambialo en ese archivo si querés que se note |
| `sin elegir` · `el del modelo` | No hay modelo o esfuerzo guardado para las charlas nuevas | Elegilo si querés fijarlo |
| `gasta más` | El modo de las charlas nuevas es Auto, que hace un pedido de más por cada acción | Elegí otro modo si no querés pagarlo |
| `Supr retira tu sí` | Diste el sí a la búsqueda en la web | `Supr` lo retira: la próxima búsqueda vuelve a preguntar |
| `si falla, usa otro` · `fijo: si falla no usa otro` | Buscador automático o fijo | Elegí `automático` para que pase a otro |
| `pide clave` · `pide clave o cuenta` · `pide tu servidor` | Lo que necesita ese buscador para andar | Ver [Usar otro buscador](shell.md#buscar-en-la-web) |
| `falta` · `incompleta`, en `Instalar la búsqueda` | La búsqueda en la web no está o quedó a medias | Enter la instala |
| `La búsqueda en la web quedó instalada.` | Terminó la instalación | Nada |
| `<ruta> está roto` | Tu `config.json` no es un JSON válido y no se toca | Arreglalo a mano |

### `nxy shell`: los modos

Más en [La configuración](configuracion.md).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `«<valor>» no es un modo: manual, dynamic, auto o yolo.` | `--mode` o `/mode` con otra cosa | Usá uno de los cuatro |
| `--no-ask ya no existe: …` | La opción se sacó | `nxy shell --mode yolo` |
| `nxy bloqueó este comando: un git push forzado puede borrar commits del servidor. …` | El push forzado queda bloqueado en los cuatro modos, sin opción de permitirlo | Si lo querés, corrélo vos en tu terminal |
| `Este comando cambia un servidor o producción` | El comando toca un servidor: en Manual y Dinámico se pregunta, en Yolo corre salvo que borre | Leé el comando antes de decir que sí |
| `Bloqueado, sin una terminal no hay a quién pedirle permiso: …` | Sin una terminal, lo que pide permiso no corre | Abrí `nxy shell` en una terminal |
| `Bloqueado, sin una terminal no hay a quién preguntarle: … Con --mode yolo corre.` · `Bloqueado: … Sin terminal no se confirma; con --mode yolo corre.` | Lo mismo, con algo que Yolo corre sin preguntar | `--mode yolo`, si querés que corra |
| `Bloqueado: … sin una terminal no se puede confirmar, en ningún modo.` | Borra, pisa o descarta trabajo, publica, corre algo bajado o escribe fuera del proyecto | Abrí `nxy shell` en una terminal |
| `En Auto se hace un pedido de más al modelo por cada acción que revisa.` | Elegiste Auto: cada revisión gasta, y se suma al gasto de la charla | Si no querés pagarlo, elegí otro modo con `/mode` |
| `revisado`, en un paso | El modelo lo revisó y corrió sin preguntarte. La revisión se puede equivocar | Leé qué corrió |
| `Revisión: <motivo>` | La revisión no lo aprobó; el motivo lo escribe el modelo | Leé la acción y decidí vos |
| `No se pudo revisar: <motivo> Decidís vos.` | No hubo un sí válido: el pedido falló, tardó demasiado o contestó mal, o la acción no se puede mandar (lleva una clave, es muy larga, no se entiende o corre un script que no se ve entero o está por cambiar) | Leé la acción y decidí vos |
| `Bloqueado, sin una terminal no hay a quién pedirle permiso: … Revisión: <motivo>` · `… No se pudo revisar: <motivo>` | Sin una terminal, lo que la revisión no aprueba no corre | Abrí `nxy shell` en una terminal |
| `revisar costó <costo> del gasto` · `(<costo> de revisar)` | La parte del gasto de la charla que fue de revisar | Nada |
| `shell.mode no se cambia con config set: …` | El modo sólo lo cambia la persona desde `nxy shell` | `/mode` y Ctrl+S, o `--mode` |

### `nxy shell`: la confianza en la carpeta

Más en [La shell instalada](shell.md#la-confianza-en-la-carpeta).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `¿Confiás en esta carpeta?` | La primera vez en esa carpeta, o con `--trust`. Debajo dice qué trae que puede correr código, o que no trae nada de eso | Elegí con ↑↓ y Enter: el sí y el no se guardan; «Ahora no» (viene marcada) y Esc son no sólo por esta vez; Ctrl+C sale sin abrir |
| `Sin confianza en esta carpeta no se cargó: <qué>. …` | La charla abrió sin eso | Si confiás, `nxy shell --trust` |
| `No pude guardar la respuesta, así que vale solo por esta vez: <causa>` | No se pudo escribir en `~/.nxy/shell` | Revisá los permisos y el espacio en disco |

### `nxy shell`: la primera vez y `--check`

Más en [La shell instalada](shell.md).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `Node: falta` · `Pi: falta` · `… : es viejo` · `… : está` | Lo que halló de Node y Pi | Si instalaría algo, lo muestra abajo |
| `¿Instalo?` | Espera tu respuesta; no bajó ni escribió nada | Elegí «Sí, instalarlo» con `↑` y Enter; Enter solo o Esc es no |
| `No se instaló nada. Para hacerlo a mano:` | No elegiste que sí | Corré lo que muestra |
| `Cancelado: no quedó nada a medias. …` | Apretaste Ctrl+C mientras instalaba | Corré otra vez el mismo comando |
| `La descarga no se completó: <causa>` · `La suma de la descarga de Node no coincide. …` · `npm no pudo instalar el paquete: <causa>` · `Lo que se bajó no arranca: <causa>` | Falló un paso; no quedó nada a medias | Revisá la red y el disco y corré otra vez el mismo comando |
| `No pude instalar en la carpeta de nxy: <causa>` | No se pudo escribir en `~/.nxy/shell/tools` | Revisá los permisos y el espacio en disco |
| `Hay otra instalación en curso. …` | Otra shell está instalando | Esperá y probá de nuevo |
| `nxy no tiene una versión de Node para este sistema (<sistema>).` | No hay un Node para bajar | Instalá Node y Pi a mano |
| `Sin una terminal no se pregunta ni se instala: …` | Falta algo y no hay a quién preguntarle | Corré `nxy shell --check` en una terminal |
| `Tu Pi es la <versión> y nxy se probó con la <versión>. …` · `El Pi de nxy es la <versión> …` | La shell abre igual con un Pi más viejo que el probado | Corré el comando que muestra |
| `Proveedor: listo (<proveedores>)` · `Proveedor: falta` · `Puente de Claude: instalado` · `Está todo.` | Lo que halló `--check` | Sin proveedor: entrá con `/login` en `nxy shell` |
| `La shell anda. Pendiente: <qué>.` | La shell anda, pero falta la búsqueda en la web o hay algo viejo | Si la ofrece, aceptala; para Pi, corré el comando que muestra |
| `¿Instalo la búsqueda en la web?` | Al abrir, una sola vez: falta o quedó incompleta | «Sí, instalarla» con `↑` y Enter; Enter solo o Esc es «Ahora no» |
| `Podés instalarla cuando quieras con: nxy shell --check` | Elegiste «Ahora no»; no vuelve a preguntar | Nada, o `nxy shell --check` |
| `Búsqueda en la web: instalada` · `… falta` · `… incompleta` · `… es vieja (…)` · `… no carga (<por qué>)` | Lo que halló `--check` de la búsqueda, que es opcional | Si la ofrece, podés instalarla; que falte no hace terminar con 1 |
| `No se pudo instalar la búsqueda en la web: <causa>` · `No se instaló la búsqueda en la web …` | Falló la instalación o no la elegiste; la shell anda sin ella | Para reintentar, `nxy shell --check` |

### `nxy update`

Más en [La shell instalada](shell.md).

| Ves | Qué significa | Qué hacés |
| --- | --- | --- |
| `Tenés la <versión>, canal <canal>.` y `Se puede instalar la <versión>.` | Hay otra versión en tu canal | Leé qué cambia y elegí en `¿La instalo?`: «Sí, instalarla» o «No», que viene marcada |
| `Listo: la <versión> se usa la próxima vez que abras nxy shell. …` | Quedó instalada | Cerrá y volvé a abrir la shell |
| `No se cambió nada.` | No elegiste que sí | Nada |
| `No hay nada que bajar: tenés la última de tu canal.` | No hay una más nueva | Nada |
| `Todavía no hay una versión estable de la shell. …` | Pediste `stable` y sólo hay betas | Nada: seguís con la beta hasta que salga una estable |
| `Volviste a la <versión>: …` | `--back` anduvo | Cerrá y volvé a abrir la shell |
| `Esta copia de nxy no es la de la shell instalada: …` | Corriste la copia del plugin o una compilada por vos | Corré el renglón que muestra para instalar la shell |
| `No hay una versión anterior a la que volver.` | `--back` sin una anterior | Nada |
| `Hay otra actualización en curso. …` | Otro `nxy update` está corriendo | Esperá y probá de nuevo |
| `No pude consultar las versiones en GitHub: <causa>` · `La respuesta de GitHub no se entiende: <causa>` | Sin red, o GitHub contestó otra cosa | Revisá la red y probá de nuevo |
| `Se llegó al límite de consultas por hora de GitHub. …` | Muchas consultas desde tu red | Probá más tarde |
| `La descarga no se completó: <causa>` · `No pude comprobar la suma de la descarga: …` | La descarga se cortó o no coincide; la versión en uso quedó como estaba | Probá de nuevo |
| `La versión nueva no arranca: <causa>` | El programa bajado no corre; en Windows suele ser el antivirus | [Windows Defender](instalacion.md#windows-defender) |
| `No pude guardar la actualización: <causa>` | No se pudo escribir en `~/.nxy/shell` | Revisá los permisos y el espacio en disco |
| `«<canal>» no es un canal: …` · `<opción> no es una opción de nxy update` · `a <opción> le falta el valor` | Argumentos incorrectos | `nxy update [--channel stable\|beta \| --back] [--lang es\|en]` |

## Relacionados

- [Instalación](instalacion.md) · [El freno](gate.md) · [El filtro](rtk.md) · [Memoria](memoria.md)
- [Si venís de la 1.x](si-venis-de-la-1x.md) · [Configuración](configuracion.md)
