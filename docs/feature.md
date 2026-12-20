# Una feature, paso a paso

`/nxy:feature <pedido>` convierte un pedido en un plan que aprobás vos, lotes que nxy verifica con un test, una review y los arreglos que elijas.

## Para qué sirve

Para los cambios con forma: varios archivos, algo nuevo, o más de un repo. En vez de que Claude edite directo en el chat, nxy conduce el flujo: nada se escribe hasta que aprobás el plan, y el veredicto de cada lote lo decide un test que corre nxy, no el modelo. Todo el estado vive en la base de nxy, así que un `/clear` no pierde nada.

## Qué ves

El recorrido completo, del pedido al cierre:

![Flujo de una feature: pedido, plan que aprobás, lotes con su Accept, tests afectados, review y cierre](assets/diagrams/flujo-feature.png)

## Qué camino se elige

Al arrancar, el hilo principal decide solo, sin preguntar, y avisa en una línea qué camino toma y por qué. Podés contestar **«completo»** o **«rápido»** para cambiarlo; lo registra con `nxy feature route small|large --why "<motivo>"`. Vale **«rápido»** hasta que aprobás el plan, y **«completo»** desde la elección o desde el camino rápido.

Son dos ejes independientes:

- **Tamaño.** Es chico si se cumplen las tres: se entiende con 3 lecturas o unos 10k tokens, no toca ningún ítem de riesgo, y se podría terminar sólo con el pedido y el `git diff`. La cantidad de archivos no decide.
- **Riesgo.** Al terminar, el modelo declara `Risk: item N (motivo)` o `Risk: none`. Ítems: 1) datos irreversibles, 2) seguridad, 3) contratos que otros usan (cambiar o sacar, no agregar), 4) concurrencia, 5) entrega o entorno (instaladores, release, CI, deploy, dependencias), 6) ningún test atraparía una regresión. nxy puede subir el riesgo mirando las rutas del diff (`route.riskPaths`, ver [Configuración](configuracion.md)), nunca bajarlo.

| Cambio | Camino | Qué pasa al final |
| --- | --- | --- |
| Chico, sin riesgo | Rápido: el hilo principal edita directo, sin planner ni lotes | Corren los tests afectados una vez; sin review, salvo que la evaluación dé completa (p. ej. un `.md` operativo como un prompt en `agents/`, ver [Review](review.md)) |
| Chico, con riesgo | Rápido | Review independiente (lentes; con los ítems 1 y 2, también refuter) |
| Chico y puramente visual (CSS, layout, estilos) | Rápido | Sin review: el cierre te avisa que ningún test lo cubre y te pide que lo mires |
| Grande, sin riesgo | Completo: planner, aprobación, lotes con test | Review rápida |
| Grande, con riesgo | Completo | Review de profundidad media o alta según el ítem |

En el camino rápido nxy arma un plan mínimo sin lotes (R1 = tu pedido) para que los afectados, la review y el cierre sigan igual. El hilo principal edita sólo para esa feature ([El freno](gate.md)); ve fallar el test si aplica y corre el test puntual y los afectados una vez. Si los afectados salen en rojo, un implementer arregla una vez y después elegís **Reintentar**, **Seguir** o **Parar**. No hay búsqueda de docs ni documenter: el hilo principal actualiza en el momento los docs que nombran el cambio. Cuando termina declara con `nxy feature done --risk "Risk: none"` (o `"Risk: item N (motivo)"`, con `--visual` si es visual). Si un cambio chico crece o aparece riesgo a mitad de camino, pasa al flujo completo y lo ya hecho queda como punto de partida del plan. En el camino completo declara el riesgo el implementer con una línea `risk:` al final; nxy las junta (unión, nunca baja). `/nxy:engineer` no pasa por el ruteo: siempre es flujo completo.

## Qué significa

```
/nxy:feature alta de clientes corporativos con validación de CUIT
```

1. **Planner.** nxy guarda tu pedido tal cual y despacha al *planner* (Opus, effort high). Busca en el repo con `nxy locate`, lee las reglas del repo y arma un plan por lotes: criterios `R1…Rn` (lo que tiene que cumplir esta feature) y, para cada lote, qué cambia, con qué test se prueba (el `Accept:`) y qué riesgo tiene. nxy valida el plan; si está mal, el planner ve los problemas y lo corrige. Si tiene preguntas que sólo vos sabés contestar, te las hace antes del plan. Si la feature es la primera de un repo sin reglas, antes te ofrece proponerlas ([Primer uso](primer-uso.md)).
2. **Aprobás el plan.** Claude te muestra el plan y te pregunta **«¿Aprobás el plan `<id>` r`<n>` de nxy?»** con **Aprobar**, **Cambiar** o **Ver completo**. Hasta que aprobás no se escribe una línea de código. **Ver completo** abre el plan entero en tu editor. **Cambiar** te pide una nota y el planner replanifica; cada replanificación sube la revisión (`r<n>`) y hay que aprobarla de nuevo. También podés aprobar escribiendo **Aprobar** en el chat (o **Ver completo**, **Cambiar**, que actúan como sus opciones; mayúsculas y punto final dan igual); cualquier otro texto no cuenta como aprobación. nxy verifica que la aprobación sea tuya: Claude puede hacer la pregunta, no contestarla por vos. **Los `Accept:` son comandos que nxy va a correr: leelos antes de aprobar.** Al aprobar te pregunta la rama (con varios repos, para todos) y, sólo si elegís una rama nueva, la base de cada repo; la última opción es **Seguir en la actual**, que no crea rama ni worktree y arranca el lote 1 donde estás. No aparece si la feature va en un worktree por carpeta ocupada ni si algún repo tiene el HEAD suelto. La propuesta viene prendida; con `branch.propose` en `false` ([Configuración](configuracion.md)) sigue en la actual sin preguntar, salvo en esos dos casos. La rama sugerida usa el prefijo que comparten varias ramas del repo (`feature/` si ninguno se repite) y `fix/` como segunda; un prefijo que usa una sola rama no cuenta.
3. **Lotes verificados.** nxy despacha un implementer por lote y le escribe el prompt. El implementer prueba con `nxy batch red` y `nxy batch green`, que corren el `Accept:` por él. Si un lote queda en rojo, nxy lo reintenta una vez solo; si falla de nuevo ves **«Lote n fallido»** con la causa y elegís **Reintentar**, **Seguir** (aceptarlo así) o **Parar**. Los lotes que no dependen entre sí (un repo de back y uno de front) corren en paralelo. Detalle: [Plan y lotes](plan-y-lotes.md).
4. **Tests afectados.** Con todos los lotes en verde, nxy calcula qué cambió desde que aprobaste, elige los tests afectados y los corre. Si salen en rojo, un implementer los arregla una vez; si sigue rojo (o no hay nada que correr) ves **Afectados fallidos** o **Afectados sin verificar**, con **Reintentar**, **Seguir** o **Parar**. «Sin verificar» nunca cuenta como verde.
5. **Review.** La profundidad depende de los ítems de riesgo, no del tamaño del cambio, y ante la duda es completa (ver [Review](review.md)). `nxy review assess` te muestra esa decisión. Por defecto cada lente la revisa un agente; con `review.engine = claude-p` ([Review](review.md)) las corre nxy con `claude -p`, aisladas, y si una no se guarda el resultado la nombra. Ves los hallazgos numerados `H1`, `H2`… con su escenario y su arreglo, y **elegís cuáles se arreglan**. Un único implementer arregla los elegidos y nxy vuelve a correr los afectados.
6. **Docs.** Si algún documento para usuarios (README, un `.md` en la raíz, o lo que esté en `docs/`, `doc/`, `documentation/` o `wiki/`) nombra lo que cambió (los que git ignora por `.gitignore` no cuentan), te ofrece **Actualizar docs** o **Dejar**.
7. **Cierre.** Ves `Listo · R1 ✔ <test> · …`: qué criterio quedó probado con qué test, y qué arreglos se aplicaron. `R2 ✔ arreglo H1` significa que el criterio falló en la review y lo dejó en verde el arreglo elegido (H1), con los afectados verificados en verde; si los afectados quedaron en rojo o sin verificar, sigue `R2 ✘`. Si algo quedó «sin verificar», lo dice: corré tus tests a mano. Después te ofrece guardar como reglas del repo las decisiones marcadas `[repo]` (de a 4 por pregunta); si no elegís nada, no se guarda nada. Vos mirás el diff, commiteás y abrís el PR: **nxy nunca commitea ni pushea**.

### Qué agente corre cada cosa

Cada uno se cambia por config con `roles.<rol>.model` y `roles.<rol>.effort` ([Configuración](configuracion.md)).

| Agente | Qué hace | Modelo | Effort |
| --- | --- | --- | --- |
| `planner` | Arma el plan por lotes | Opus | high |
| `implementer` | Escribe un lote o un arreglo y prueba con `nxy batch` | Sonnet | medium |
| `reviewer` | Revisa el cambio con una lente | Sonnet | high |
| `reviewer-quick` | La review completa de un cambio de riesgo bajo | Sonnet | medium |
| `refuter` | Intenta refutar los hallazgos graves de la review | Sonnet | high |
| `scout` | Encuentra dónde está algo y explora para el diseño | Sonnet | medium |
| `documenter` | Actualiza los docs que nombran lo cambiado | Sonnet | low |

### Mientras hay una feature sin terminar

El hilo principal tampoco escribe el repo: ni con `Edit` ni por consola (`echo > archivo`, `sed -i`, `tee`, `cp`, `mv`); escribe el implementer. No tenés que hacer nada. Fuera del repo no pasa nada, y tampoco con los archivos que git ignora (salvo `.git`, `.nxy`, `.claude` y `.env*`, que siguen frenados). Si ves un rechazo que empieza con `nxy: feature <id> is in progress`, es esto ([El freno](gate.md)).

### El estado de una feature

`nxy status` dice dónde está en cuatro estados:

| Estado | Quiere decir |
| --- | --- |
| **Trabajando** | nxy o un subagente hace algo (eligiendo camino, cambio rápido, planificando, ejecutando un lote, arreglando) |
| **Verificando** | Se corre una prueba (un lote, los afectados, la review) |
| **Necesita tu decisión** | Te toca a vos: responder, aprobar, reintentar o parar |
| **Listo** | Terminó (con éxito, o «Parada» si la cortaste) |

`/nxy:feature` (y `/nxy:engineer`) arranca **sólo escrito o pegado al principio del mensaje** (aceptan espacios, backticks o un bloque de código alrededor); Claude no puede arrancarla por vos: si lo intenta, nxy lo rechaza y te pide que la tipees. Si el comando está en una línea posterior, nxy te avisa que no arrancó ninguna feature. Para aprobar el plan podés usar el diálogo o escribir la aprobación en el chat (después de **Ver completo** también); nxy la toma igual. Ver los [mensajes](mensajes.md).

### Cambios extra después de los lotes

Cuando los lotes terminaron (desde la verificación de lo afectado hasta la documentación) y querés algo más, escribí `/nxy:change <qué cambiar>`. Sólo funciona tipeado por vos: Claude no puede dispararlo, nxy lo rechaza. El texto es la nota y vuelve al planner, que **agrega lotes nuevos sin rehacer los ya hechos**; los lotes nuevos van con TDD (`nxy batch red|green`) y después se repiten lo afectado, la review y la documentación. En otra fase se rechaza y el mensaje dice cuándo se puede; en la aprobación del plan usá **Cambiar**.

**Durante los lotes** también lo aceptás: con lotes corriendo, `/nxy:change` no se pierde, **queda en cola**. nxy te avisa el lugar en la cola, el texto y qué lotes se esperan, y que se anula con otro `/nxy:change` (por ejemplo «ignorá el pedido 2»; no se saca de la cola). `nxy status` muestra la cola numerada en orden de llegada. nxy deja de lanzar lotes nuevos; cuando terminan los lotes en curso replanifica **una sola vez con toda la cola** (ante un choque manda el pedido más nuevo) y avisa «nxy: replanificando con N cambios». Un pedido que llega mientras corre el planner del replan se encola para el siguiente. Con un lote fallido o en pausa no hay nada corriendo: `/nxy:change` replanifica ya, reemplaza la decisión pendiente y el planner recibe la causa del fallo.

Hay **una sola feature sin terminar por checkout**; si ya hay una, `/nxy:feature` la rechaza con `feature <id> in progress (<estado>); next step …; to end it: nxy feature stop`. Un `/clear`, una compactación o abrir otra sesión no pierden nada. Una sesión nueva puede tener su propia feature en la misma carpeta sólo si la que la ocupa pertenece a otra sesión viva.

## Qué hacer

- **Leé el plan como un diseño en un PR.** ¿Reusa lo que existe? ¿Cada `Accept:` prueba lo correcto? Si no, **Cambiar** con una nota.
- **Contestá las preguntas** del planner: son bifurcaciones reales que no pudo resolver mirando el repo (la opción recomendada va primera).
- **Elegí qué hallazgos arreglar.** Los preexistentes son informativos; marcá sólo los que querés antes del PR, o «Ninguno».
- **Para cortar en cualquier punto:** `nxy feature stop` (libera las ediciones y borra el plan `.md` y la review `.md`). La feature queda «Parada».
- **Si Claude Code muestra «Stop hook error»** cuando un paso pendiente llega justo al terminar el turno: es el rótulo de Claude Code, no un error. nxy usa ese camino para que Claude siga.
- **Si decidís el diseño vos**, usá `/nxy:engineer` en lugar de `/nxy:feature` (también aparece como la oferta **Pasar a engineer**, que viene sola, antes de las preguntas del planner).

### Notas para retomar

Una nota (`N3`) es algo que dejaste a medias en una carpeta, para retomar en otra sesión sin releer el chat. Sin feature activa y con notas en la carpeta, tu primer mensaje dispara la pregunta «¿Con cuál seguimos?» (elegí una, o «Ninguna, es otra cosa»). Una nota guardada en una rama que se mergeó en la base o ya no existe se conserva, marcada y al final de la lista, hasta que pasen 30 días sin cambios o hagas `note done`; si la actualizás estando en la base, deja de estar atada a esa rama. Las demás también vencen a los 30 días. No son lo mismo que los aprendizajes de la [memoria](memoria.md).

## Comandos y config

| Comando | Para qué |
| --- | --- |
| `/nxy:feature <pedido>` | Arranca la feature |
| `/nxy:engineer <pedido>` | Arranca la feature en modo ingeniero |
| `/nxy:change <qué cambiar>` | Agrega lotes nuevos; durante los lotes queda en cola y se aplica al terminar el lote (sólo tipeado por vos) |
| `nxy status` | Dónde está la feature de esta carpeta, con la cola de `/nxy:change` numerada |
| `nxy feature stop [--feature <id>]` | La termina en cualquier punto |
| `nxy feature rule "<texto>" --question "<qué resuelve>"` | Anota una regla candidata de la feature activa; se pregunta al cerrar, no se guarda ahora |
| `nxy note save "<título>"` · `list [--all]` · `done <id>` | Notas para retomar (el cuerpo va por stdin, hasta 2 KB) |
| `nxy feature route small\|large --why "<motivo>"` | Lo corre el hilo principal: registra el camino (también cuando contestás «completo» o «rápido») |
| `nxy feature done --risk "Risk: none"\|"Risk: item N (motivo)" [--visual]` | Lo corre el hilo principal al terminar un cambio rápido |
| `nxy batch red\|green --feature <id> [--batch <n>]` | Lo corre el implementer, no vos: ejecuta el `Accept:` del lote |

Config: `roles.<rol>.model` y `roles.<rol>.effort` para cada agente; en `nxy config set <clave> <valor> [--repo]` (ver [Configuración](configuracion.md)).

## Relacionados

- [Plan y lotes](plan-y-lotes.md): qué trae el plan y cómo se verifica cada lote.
- [Review](review.md): lentes, refuter y qué hacer con un hallazgo.
- [Memoria](memoria.md): las reglas que reciben los agentes.
- [Modo ingeniero](ingeniero.md): decidir el diseño antes de planificar.
- [Varios repos y worktrees](varios-repos.md): una feature que cruza repos.
- [Buscar](buscar.md): cómo el planner encuentra el código.
- [Primer uso](primer-uso.md)
