# Configuración de nxy

Casi nada de esto hace falta tocarlo: los defaults están elegidos para que nxy funcione sin calibrar nada. Esta página es la referencia completa para cuando querés cambiar algo puntual, y dice dónde guarda nxy cada cosa.

## Para qué sirve

La config de nxy son dos archivos JSON opcionales (uno tuyo y uno del repo) que se combinan con los defaults que trae el binario. Ahí elegís qué modelo usa cada agente, si el filtro y los frenos están prendidos y cómo se ve la statusline. Si no existe ninguno, rige todo por defecto.

## Qué ves

Con `nxy config` (o `/nxy:config`) ves cada clave que se puede cambiar, su valor y su origen entre paréntesis (`predeterminado`, `usuario`, `repo` o `env`), y al final los dos archivos con su estado (`existe`, `no existe` o `roto`).

## Qué significa

### Dónde vive

| Archivo | Alcance |
| --- | --- |
| `internal/platform/defaults.json` (va dentro del binario) | Los defaults. No se editan |
| `~/.nxy/config.json` | Vos, en todos tus proyectos. Es donde guarda `nxy config set` si no le pedís otra cosa |
| `<repo>/.nxy/config.json` | El repo. Se elige a propósito (`--repo`), y se puede commitear: quien lo clone hereda lo mismo |

Se combinan en ese orden con *deep-merge*: los objetos se mezclan; las listas y los valores sueltos se reemplazan. Después se aplican las variables `NXY_FILTER` y `NXY_ENGINE` (abajo), que ganan sobre todo.

`.nxy/` vive en la **raíz del repo git**, desde cualquier subcarpeta donde arranques un comando. Un `.nxy/config.json` dentro de una subcarpeta no se lee: movelo a la raíz. Fuera de un repo git se usa la carpeta donde estás.

Un cambio de config aplica «al próximo agente que se lance» y, para el filtro, en el comando siguiente. Si un archivo tiene un JSON roto, nxy lo ignora al leer y se niega a escribir en él (`<ruta> está roto; no se toca`): arreglalo a mano.

### Variables de entorno

| Variable | Efecto |
| --- | --- |
| `NXY_FILTER=0\|1` | Apaga o prende el filtro (pisa `modules.filter`) |
| `NXY_ENGINE=rtk\|off` | Fuerza el motor del filtro (pisa `filter.engine`) |
| `NXY_RTK_PATH` | Ruta a `rtk` si no está en el PATH |
| `NXY_CODEGRAPH_PATH` | Ruta a `codegraph` si no está en el PATH |
| `NXY_D2_PATH` | Ruta a `d2` si no está en el PATH |
| `NXY_REWRITE_CACHE=0` | Apaga la cache de reescrituras del filtro (`~/.nxy/cache/rewrite-v2.json`) |
| `NXY_RAW=1` | Como prefijo de un comando (en cualquier segmento de una cadena), ese comando no se filtra |
| `NXY_DEBUG=1` | Si la statusline falla, imprime la causa en stderr en vez de sólo `nxy ?` |
| `NXY_HOME` | Mueve `~/.nxy` a otra carpeta |
| `NXY_BIN` | Ruta a un binario de nxy para que el lanzador (`bin/nxy.cmd`) corra ése en vez de bajar el de la versión. Para desarrollo: un `NXY_BIN` olvidado corre un build viejo sin avisar |
| `NXY_RELEASE_URL` | Carpeta de la que el lanzador baja el binario y `checksums.txt` (por defecto, el release de GitHub de la versión) |
| `NXY_NODE_URL` | Otro origen para el Node que instala `nxy shell` (por defecto, `https://nodejs.org/dist`); la suma se comprueba igual. Lo instalado (Node, Pi y el puente de Claude) queda en `~/.nxy/shell/tools`. Ver [La shell instalada](shell.md) |
| `NXY_UPDATE_URL` | Otro origen (esquema y host) para la lista de versiones que consulta `nxy update` (por defecto, `https://api.github.com`). Ver [La shell instalada](shell.md) |

Las variables que usan los tests por dentro (`NXY_WRITE_GOLDEN`, …) no son para vos.

### Los defaults

```json
{
  "modules": { "filter": true, "metrics": true },
  "batches": { "pause": false },
  "branch": { "propose": true },
  "review": { "engine": "agent" },
  "filter": { "engine": "auto", "excludeCommands": [], "onlyCommands": [], "autoAllowWhenOriginalAllowed": true },
  "metrics": {
    "projectsDir": null,
    "subscription": true,
    "statusline": {
      "color": true, "preset": "vivid", "layout": "line", "brand": "◆ nxy",
      "ctxWarnTokens": 100000, "ctxCritTokens": 200000, "turnWarnUsd": 1, "turnCritUsd": 3,
      "promptCacheTtlMin": 5, "theme": {}
    },
    "cacheBreakThreshold": 100000
  },
  "gate": { "enabled": true, "contextTokens": 100000, "escapeMinutes": 5, "reads": true }
}
```

`scout.codegraph` no está en el archivo: se lee, y vale `true` si no está. Los roles tampoco: sin clave rige lo que dice el encabezado de cada agente.

### Cada sección

#### `modules`

`metrics` y `filter` se prenden y apagan por separado. Con `filter: false` los comandos pasan intactos; con `metrics: false` el filtro no registra una fila por comando. Más en [El filtro de comandos](rtk.md).

#### `filter`

| Clave | Qué hace |
| --- | --- |
| `engine` | `auto` (usa rtk si está), `rtk` o `off` |
| `excludeCommands` | Comandos que nunca se filtran (por el primer token, ej. `["kubectl"]`) |
| `onlyCommands` | Si no está vacía, sólo se filtran estos |
| `autoAllowWhenOriginalAllowed` | Si el comando original estaba permitido por tus reglas `permissions.allow`, el reescrito hereda el permiso y no aparece un prompt nuevo |

#### `metrics`

| Clave | Qué hace |
| --- | --- |
| `projectsDir` | Dónde están los transcripts de Claude Code (`null` = `~/.claude/projects`) |
| `subscription` | `true` muestra los montos como *equivalente* (`$1.20~`) |
| `cacheBreakThreshold` | Desde cuántos tokens una reescritura de cache cuenta como «reconstrucción» en `stats` y `trend` |

#### `metrics.statusline`

| Clave | Qué hace |
| --- | --- |
| `preset` | `vivid` (default: cada dato con su color), `classic` (sobrio) o `powerline` (bloques con fondo). Un nombre desconocido cae en `classic` |
| `layout` | `line` o `two-line` (la barra de contexto al doble de ancho) |
| `separator` | Reemplaza el separador entre datos |
| `color` | `false` = sin colores ANSI |
| `brand` | Texto inicial; `""` lo oculta |
| `ctxWarnTokens` / `ctxCritTokens` | Naranja y rojo del contexto, en tokens |
| `turnWarnUsd` / `turnCritUsd` | Naranja y rojo del turno, en USD |
| `promptCacheTtlMin` | Minutos de inactividad desde los que la statusline marca la cache como fría, cuando Claude Code no informa su estado |
| `theme` | Colores por rol (ver abajo) |

`theme` sobreescribe cualquier rol del preset: `brand`, `separator`, `path`, `branch`, `model`, `effort`, `where`, `ctx`, `turn`, `session`, `cache`, `limits`, `label`, `value`, `gauge`, `gaugeEmpty`, `warn`, `crit`. Cada valor son tokens separados por espacio: nombres (`red`, `cyan`, `muted`, `bold`, `dim`…), un índice 0–255 de la paleta, `#rrggbb`, o `bg:<color>` para el fondo.

```json
{ "metrics": { "statusline": { "theme": { "brand": "bold magenta", "gauge": "#ff79c6" } } } }
```

Los cambios se ven en el próximo refresco, sin reiniciar. Qué significa cada segmento: [Ver en qué se gasta](gasto.md).

#### `scout`

`codegraph: false` desactiva el índice de codegraph en `nxy locate` aunque esté instalado ([Buscar](buscar.md)).

#### `gate`

| Clave | Qué hace |
| --- | --- |
| `enabled` | `false` apaga el freno de escritura y también el de búsquedas amplias |
| `reads` | `false` deja el freno de búsquedas amplias del hilo principal sólo observando (por defecto `true`). También: `/nxy:gate reads off\|on` (guarda en tu usuario; con `--repo`, en el repo) |
| `contextTokens` | Desde cuánto contexto del hilo principal se frena una búsqueda amplia |
| `escapeMinutes` | Cuánto vale un `/nxy:gate once` o `/nxy:gate once search` antes de vencer solo (mínimo 1) |

Más en [El freno](gate.md).

#### `roles`

Qué modelo y effort usa cada rol de nxy. nxy lo aplica al despachar cada agente: `"planner": { "model": "sonnet", "effort": "medium" }` hace que el planner corra en Sonnet con effort medio (más barato que el default, Opus high).

| Rol | Modelo por defecto | Effort por defecto |
| --- | --- | --- |
| `planner` | opus | high |
| `implementer` | sonnet | medium |
| `reviewer` | sonnet | high |
| `reviewer-quick` | sonnet | medium |
| `refuter` | sonnet | high |
| `scout` | sonnet | medium |
| `documenter` | sonnet | low |

Los defaults salen del encabezado de cada `agents/*.md`. Valores que acepta la config: `roles.<rol>.model` = `haiku`, `sonnet`, `opus` o `fable`; `roles.<rol>.effort` = `low`, `medium`, `high`, `xhigh` o `max`. Sin clave queda lo del agente. Un valor inválido en la config (por ejemplo `"effort": "extreme"`) no se descarta en silencio: `nxy config show`, la pestaña Config y el despacho de ese rol lo avisan, y el rol sigue con lo de su agente. Si el despacho ya trae modelo o effort explícito, gana el del despacho. Editar los `.md` del plugin se pisa al actualizar: usá la config.

```
nxy config set roles.planner.model sonnet
nxy config set roles.planner.effort default --repo
```

#### Lentes de review

Cada `.md` en `<repo>/.nxy/lenses/` (o en `~/.nxy/lenses/` para todos tus repos) suma una lente propia. Con el mismo nombre que una de nxy la reemplaza, y con `enabled: false` en el frontmatter la apaga. Las lentes de nxy están en [`internal/review/lenses/`](../internal/review/lenses). Más en [Review](review.md).

#### Runners de tests afectados

`<repo>/.nxy/runners.json` suma filas a la tabla de runners que trae nxy, para que los tests afectados corran con tu propio comando ([Plan y lotes](plan-y-lotes.md)). Una fila que no estaba en el plan aprobado no se usa, y nxy lo avisa.

#### Claves de la 1.x que la v2 ignora

Ver [Si venís de la 1.x](si-venis-de-la-1x.md#claves-de-la-1x-que-la-v2-ignora): no hacen nada, pero no dan error.

## Qué hacer

Cómo se cambia, de lo más cómodo a lo más manual:

- **`nxy config set <clave> <valor|default> [--repo]`** (o `/nxy:config set …` desde el chat): guarda en `~/.nxy/config.json`; con `--repo`, en `<repo>/.nxy/config.json`, conservando las otras claves. `default` borra la clave.
- **A mano**, en el JSON, para todo lo demás.

`nxy config set` sólo acepta las claves que lista `nxy config show`:

| Clave | Valores |
| --- | --- |
| `modules.filter` | `true` o `false` |
| `filter.engine` | `auto`, `rtk` u `off` |
| `batches.pause` | `true` o `false` (por defecto `false`): frena entre tandas de lotes, ver [Plan y lotes](plan-y-lotes.md#frenar-entre-lotes). Aparece en la pestaña Config como «Frenar entre lotes» |
| `branch.propose` | `true` o `false` (por defecto `true`): al aprobar el plan, nxy pregunta la rama con la opción **Seguir en la actual**. En `false` sigue en la rama actual sin preguntar, también con varios repos. Pregunta igual si la feature va en un worktree por carpeta ocupada o si algún repo tiene el HEAD suelto. Con varios repos rige la config de la carpeta de la sesión. Aparece en la pestaña Config como «Proponer rama al aprobar» |
| `review.engine` | `agent` o `claude-p` (por defecto `agent`): con `agent` las lentes de la review corren como el agente `nxy:reviewer`; con `claude-p` corren aisladas con `claude -p`. Se cambia global (`nxy config set review.engine claude-p`) o por repo (con `--repo`), y vale para las lentes pendientes. Un valor inválido equivale a `agent` y `nxy config show` y la pestaña Config lo avisan. Aparece en la pestaña Config como «Motor de la review» |
| `shell.lang` | `es` o `en`: idioma de los textos de `nxy shell`. Decide el primero que esté puesto: `--lang` al abrir, esta clave (global o, con `--repo`, del repo) y el idioma del sistema (Windows: el de la interfaz; Linux: `LC_ALL`, `LC_MESSAGES`, `LANG`; macOS: esas variables y, si no dicen nada, `AppleLanguages`). Sin la clave decide el sistema: cualquier español es `es`, y todo lo demás `en`. Aparece en la pestaña Config como «Idioma de nxy shell» |
| `shell.updates` | `true` o `false` (por defecto `true`): la shell instalada mira como mucho una vez por día, en segundo plano, si hay una versión nueva y lo dice en un renglón; nunca instala. En `false` no consulta ni avisa; alcanza con que lo diga la config del usuario o la del repo (con `--repo`). Tampoco sale el aviso de que el plugin de Claude Code quedó atrás. `nxy update` sigue andando. Anda también sin el plugin. Aparece en la pestaña Config como «Buscar versiones nuevas de nxy shell» |
| `shell.animation` | `true` o `false` (por defecto `true`): mientras hay trabajo, una luz recorre la correa del panel y la línea de la caja, y el texto del modelo sale parejo. En `false` nada se mueve; con `NO_COLOR` tampoco. En reposo no se dibuja nada. Aparece en la pestaña Config como «Animación de nxy shell» |
| `shell.trim` | `true` o `false` (por defecto `true`): las salidas largas de pruebas, builds, instalaciones y linters le llegan al modelo de `nxy shell` recortadas a los errores y el final; la entera queda para vos (`Ctrl+O`). En `false` le llegan enteras, desde el comando siguiente. Ver [Salidas largas](shell.md#salidas-largas). Aparece en la pestaña Config como «Recortar salidas largas en nxy shell» |
| `shell.sound` | `true` o `false` (por defecto `true`): `nxy shell` hace sonar un tono bajo y corto (en Windows) o la campana de la terminal (en Linux y macOS) cuando termina un turno o te hace una pregunta y hace 10 segundos que no tocás una tecla; no suena si lo frenaste vos. En `false` no suena; el título de la terminal sigue diciendo cómo va. Aparece en la pestaña Config como «Sonido de nxy shell» |
| `shell.web` | `true` o `false` (por defecto `true`): `nxy shell` le da al modelo la búsqueda en la web (pi-web-access). En `false` la charla no tiene sus herramientas, tampoco si tu Pi ya la tiene, y no avisa que falta. Si está en `true` y falta, quedó incompleta o no carga, la shell anda igual y lo avisa. La config de un repo sólo puede apagarla: su `true` se ignora. Aparece en la pestaña Config como «Búsqueda en la web de nxy shell» |
| `shell.sound_done`, `shell.sound_failed` y `shell.sound_waiting` | `soft`, `low` o `double`: el tono de `nxy shell` cuando termina, cuando falla y cuando te espera. De fábrica `soft`, `low` y `double`. En la pestaña Config: «Tono al terminar en nxy shell», «Tono al fallar en nxy shell» y «Tono cuando nxy shell te espera» |
| `shell.sound_after` | `5`, `10`, `30` o `60` (por defecto `10`): segundos sin tocar una tecla para que suene. En la pestaña Config: «Segundos sin teclas antes del sonido» |
| `shell.context_notice` | `0`, `70`, `80` o `90` (por defecto `80`): porcentaje de charla ocupada desde el que avisa que está casi llena; `0` apaga el aviso. En la pestaña Config: «Aviso de charla casi llena (%)» |
| `shell.searcher` | `auto` (por defecto) o el nombre de un buscador (`exa`, `brave`, `tavily`, `duckduckgo`…, los de [`searchers.json`](../internal/host/pi/searchers.json)). Con `auto`, si uno falla se pasa a otro; con uno fijo, no. Vive en la config del usuario y no va por repo: `--repo` no lo acepta y el de la config de un repo se ignora. En la pestaña Config: «Buscador de nxy shell» |
| `shell.model` y `shell.effort` | Modelo (`proveedor/modelo`) y esfuerzo con los que arranca una charla nueva de `nxy shell`. Se guardan con **Ctrl+S** en `/model`; **Enter** (o `/model proveedor/modelo`) cambia sólo la charla abierta, salvo cuando todavía no hay un modelo guardado, que también lo guarda. Al elegir, la charla dice dónde quedó. Viven en la config del usuario (`~/.nxy/config.json`) y no van por repo: `nxy config set` no los acepta. Mandan `--model` y `--effort`; sin ellos, lo guardado; sin nada, lo que diga Pi. Una charla retomada conserva los suyos |
| `shell.mode` | `manual`, `dynamic`, `auto` o `yolo` (por defecto `manual`): cuánto pregunta una charla de `nxy shell`. Con `auto` el modelo de la charla revisa cada acción antes de que corra, con un pedido de más por cada una, que se suma al gasto. Se guarda con **Ctrl+S** en `/mode`, en la config del usuario (`~/.nxy/config.json`); **Enter** cambia sólo la charla abierta. No va por repo: el de la config de un repo se ignora y `nxy config set` no lo acepta; `nxy config show` muestra el guardado. Decide `--mode` (`manual`, `dynamic`, `auto` o `yolo`) si se escribió al abrir; si no, esta clave, sólo en una carpeta en la que confiás; si no, `manual`. En una carpeta sin confianza (dijiste que no o «Ahora no», o no hay terminal y nadie lo decidió) arranca en `manual` aunque lo guardado sea otro; `--mode` y `/mode` sí valen ahí, porque los escribís vos. Un valor que no es ninguno de los cuatro cuenta como `manual`. Se elige de nuevo al pasar a otra charla con `/sessions` |
| `route.riskPaths` | Mapa glob -> ítem de riesgo (1 a 6) que sube el riesgo si el diff toca esa ruta; sólo a mano en el JSON. Un repo agrega globs o saca uno poniéndole `0`. Por defecto: `.github/**`, `go.mod`, `go.sum`, lockfiles (`package.json`, `package-lock.json`, `yarn.lock`, `pnpm-lock.yaml`, `Cargo.lock`, `poetry.lock`, `Gemfile.lock`, `composer.lock`), `Dockerfile`, `docker-compose*`, `compose*`, `.goreleaser.yaml`, `deploy/**`, `k8s/**` y `**/*.tf` → 5; `**/migrations/**` → 1; `**/auth/**` → 2. Ver [Una feature](feature.md) |
| `roles.<rol>.model` | `haiku`, `sonnet`, `opus` o `fable` |
| `roles.<rol>.effort` | `low`, `medium`, `high`, `xhigh` o `max` |

con `<rol>` = `planner`, `implementer`, `reviewer`, `reviewer-quick`, `refuter`, `scout` o `documenter`. Con otra clave responde `campo desconocido: <clave>`, y con un valor que no está en la lista, `valor inválido para <clave>: <valor>`. Las demás claves de esta página (el `gate`, la `statusline`, `metrics`…) se editan a mano en el JSON; hay atajos para algunas: `/nxy:gate reads on|off`, `/nxy:filter on|off`.

Las recetas más pedidas:

| Querés | Hacé |
| --- | --- |
| Ver cada clave, su valor y de dónde viene | `/nxy:config` (o `nxy config show`) |
| Que el planner de este repo use Sonnet (más barato) | `nxy config set roles.planner.model sonnet --repo` |
| Apagar los dos frenos | En el JSON: `"gate": { "enabled": false }` |
| Apagar sólo el freno de búsquedas amplias | `/nxy:gate reads off` |
| Apagar el filtro | `/nxy:filter off` (o `nxy config set modules.filter false`) |
| Probar la cache de 1 hora | `nxy config cache-ttl 1h` |
| Lentes de review propias del repo | Un `.md` en `.nxy/lenses/` |
| Tests afectados con tu propio runner | Un `.nxy/runners.json` en el repo |

`nxy config cache-ttl 1h|off` no toca la config de nxy: escribe o quita `promptCacheTtl` en `~/.claude/settings.json` (deja un backup `settings.json.bak-nxy-<ms>` al lado; se conservan los 3 últimos), y Claude Code lo toma en la próxima sesión. Cuándo conviene: [Ver en qué se gasta](gasto.md).

## Dónde guarda nxy sus cosas

Igual que `.claude`, hay una carpeta tuya y una por repo. `NXY_HOME` mueve `~/.nxy` a otra carpeta.

| Carpeta o archivo | Qué tiene | ¿Se commitea? |
| --- | --- | --- |
| `~/.nxy/nxy.db` | La base SQLite: features, memoria, notas, resumen del filtro, costos por agente | No: es de tu máquina |
| `~/.nxy/sessions/` | Las charlas propias de nxy, una por archivo (`<proyecto>/<id>.jsonl`, con su `.lock` y su resumen `<id>.summary.json` al lado; el resumen se puede borrar: se rehace). Las escribe `nxy shell` | No: es de tu máquina |
| `~/.nxy/config.json` | Tu config global | No |
| `~/.nxy/bin/<versión>/` | El binario de esa versión (el lanzador lo baja la primera vez; al bajar una nueva, borra las carpetas de versiones menores y `~/.nxy/run`) y, si instalaste la statusline o la fila del PATH, una copia estable del lanzador (`~/.nxy/bin/nxy.cmd`, unos 13 KB) | No |
| `~/.nxy/shell/` | La shell instalada: una carpeta por versión (la que está en uso y la anterior), el canal elegido, el lanzador y en qué carpetas confiás (`trust.json`). Ver [La shell instalada](shell.md) | No |
| `~/.nxy/plans/` y `~/.nxy/reviews/` | El plan y la review de cada feature (`<id>.md`, 5 a 15 KB el plan), para **Ver completo**. Se borran al cerrar con éxito o al parar la feature | No |
| `~/.nxy/cache/` | Lo que nxy puede rehacer: el motor del filtro (`engine-v2.json`), la cache de reescrituras de rtk (`rewrite-v2.json`, hasta 500 comandos, unos 75 KB) y el estado de la statusline (`statusline-v2/`, unos 7 KB por sesión; los de más de 7 días se borran) | No |
| `~/.nxy/lenses/` | Tus lentes de review | No |
| `<repo>/.nxy/config.json`, `<repo>/.nxy/lenses/`, `<repo>/.nxy/runners.json` | Lo que el equipo comparte: config, lentes y runners de tests | **Sí**, si querés compartirlos |
| `<repo>/.nxy/local/` | Lo de tu checkout: el índice de búsqueda (`index/`), el registro del freno (`metrics/gate.jsonl`, tope 256 KB), los permisos `once` (`gate-escape*.json`) y la marca de pausa de un worktree (`features/paused.json`) | No: ignoralo en tu `.gitignore`; nxy no lo agrega solo |

Regla: `.nxy/` se comparte, `.nxy/local/` es de tu checkout. Borrar `.nxy/local/` de un repo descarta sólo esos datos del checkout (el índice se rehace solo): el estado de las features vive en `nxy.db`, no ahí. Si codegraph está instalado, nxy también crea en cada repo donde lo necesita un `.codegraph/` (el índice de codegraph, ignorado en `.git/info/exclude`; no toca tu `.gitignore`).

Lo que viaja a otra máquina no es la base sino la memoria exportada (`/nxy:mem export`, [Memoria](memoria.md)). El costo por agente de cada feature vive sólo en tu máquina y se borra a los 90 días.

## Comandos y config

| Comando | Qué hace |
| --- | --- |
| `nxy doctor [--copy]` | En la shell instalada: qué falta o está viejo y cómo arreglarlo, sin cambiar nada. Ver [la shell](shell.md#nxy-doctor) |
| `nxy config [show]` · `/nxy:config` | Cada clave que se puede cambiar, su valor efectivo y su origen, más los dos archivos |
| `nxy config set <clave> <valor\|default> [--repo]` | Cambia una clave; `default` la borra |
| `nxy config cache-ttl 1h\|off` | Escribe o quita `promptCacheTtl` en `~/.claude/settings.json` |
| `/nxy:filter [status\|on\|off] [--repo]` | Ver o prender/apagar el filtro ([rtk](rtk.md)) |
| `/nxy:gate reads on\|off [--repo]` | Prender o apagar el freno de búsquedas ([gate](gate.md)) |
| `/nxy:statusline [install\|remove]` | Mostrar, instalar o sacar la statusline; el bloque que escribe va a `~/.claude/settings.json` con backup |
| `/nxy:setup` | Estado de rtk, rg, codegraph y d2; instala lo que digas que sí |

`/nxy:statusline install` además deja una copia estable del lanzador en `~/.nxy/bin/nxy.cmd`, que se actualiza al abrir sesión; `remove` la borra. `/nxy:setup` no instala nada solo: sin `--yes` muestra los pasos, con `--dry-run` los lista. El detalle de cada herramienta, por sistema, está en [Instalación](instalacion.md).

## Relacionados

- [El filtro de comandos](rtk.md) · [El freno](gate.md) · [Ver en qué se gasta](gasto.md): las secciones que más se tocan.
- [Instalación](instalacion.md): rtk, rg, codegraph y d2, y la statusline.
- [Cómo funciona por dentro](como-funciona.md) · [Mensajes de nxy](mensajes.md)
