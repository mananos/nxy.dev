# Review

Cuando los lotes están en verde, nxy revisa lo que cambió, te muestra los hallazgos y vos elegís cuáles se arreglan antes del PR.

## Para qué sirve

Una segunda mirada, con la profundidad que pide el riesgo del cambio, sobre lo que realmente quedó en el diff (no sobre lo que el plan decía que iba a pasar). Los hallazgos llegan numerados, con su escenario y su arreglo, y la decisión de qué arreglar es tuya. También sirve para avisar de lo que la review no vio (`escape`) y para actualizar los docs que nombran lo cambiado.

## Qué ves

Después de los tests afectados, la feature pasa a **Revisando** y, si hay hallazgos, a **Necesita tu decisión**: una pregunta (hasta 4 grupos de 4 hallazgos) con `H1`, `H2`… y su severidad y ubicación.

Al final de la feature, `/nxy:review show` te muestra la última review completa, y `/nxy:review status` cuántos hallazgos eligió o ignoró cada lente en los últimos 30 días.

## Qué significa

### Cuánta review hay

La profundidad depende del riesgo del plan, que nxy vuelve a calcular con los archivos reales del diff (sube, nunca baja):

| Riesgo | Qué corre |
| --- | --- |
| **Bajo** | Un `reviewer-quick`: una pasada con la lente base |
| **Medio** | Un `reviewer` por cada lente que aplica a los archivos cambiados |
| **Alto** | Lo mismo, y además un `refuter`: intenta refutar con el código cada hallazgo de severidad alta antes de ofrecértelo |

Una lente es una lista de cosas a mirar que se activa según qué archivos cambiaron (por ruta o por contenido). Las que trae nxy:

| Lente | Se activa con |
| --- | --- |
| `base` | Siempre: que el cambio sirva al plan, que cada `Accept:` pruebe lo que dice, que no se reimplemente lo que ya existe, que se respeten las reglas del repo, que haya tests, que no queden restos |
| `persistence` | Repositorios y entidades (JPA, ORM, DAO) |
| `api` | Controllers, rutas, DTO |
| `frontend` | Componentes Angular, React, Solid |
| `database` | SQL y migraciones |
| `security` | Auth, tokens, pagos, criptografía, contraseñas |
| `contract` | Cuando la feature toca **dos o más repos**: compara lo que expone un lado con lo que consume el otro y cita ambos |

Las lentes `security` y `database` suben el riesgo a **alto**; `api` y `contract`, a **medio**. Si en el plan ves «subido por nxy», es esto. También lo suben los ítems de riesgo declarados en la feature (los 1 y 2, a alto; cualquier otro que no sea sólo visual, a medio) y las rutas de `route.riskPaths`.

### Quick o completa: por riesgo, no por tamaño

El tier de la review (quick o completa) lo deciden los **ítems de riesgo** del cambio, nunca su tamaño: un diff chico con un ítem de riesgo se revisa completo. Si hay duda, la review es completa. `nxy review assess` muestra esa decisión, la misma que toma el flujo. El riesgo medio o alto del lote del planner sigue subiendo la review a completa (motivo `plan_risk`).

Falla cerrado: pasa a review completa cuando

- el implementer no declaró riesgo (`risk_undeclared`);
- un archivo del cambio no se pudo leer;
- no hay diff (`diff_unavailable`): sólo cuando la feature tiene una base registrada y git no puede dar el diff; sin base, nxy usa las rutas del plan como en 2.8 y no sube por esto;
- el archivo es binario o está vacío;
- hay un `.md` en rutas operativas (agents, commands, prompts, lenses, hooks, internal, cmd…): `active_doc`.

En el camino rápido, `Risk: none` cierra sin review sólo si la evaluación también da quick. Si da completa (por ejemplo, tocaste un prompt en `agents/` o quedó un archivo vacío), hay review aunque hayas declarado `Risk: none`; y si no se declaró el riesgo, también.

### Los hallazgos

- Cada hallazgo trae severidad (alta, media o baja), lugar, escenario concreto y arreglo propuesto. Si cita una regla del repo (`K3`) o tuya (`G2`), sube a media como mínimo.
- Los que **no causó el cambio** (preexistentes) son informativos: no se ofrecen para arreglar.
- Los que el refuter refutó no se ofrecen. Si la refutación es dudosa, el hallazgo queda.
- Un hallazgo sin `path:línea` o sin un escenario «entrada → resultado» se descarta antes de que lo veas.
- «Lo causó el cambio» quiere decir que cae a 3 líneas o menos de un tramo modificado.
- Con más de 16 hallazgos, ves los más graves y nxy dice cuántos quedaron afuera.
- Una lente que no se guardó se nombra siempre («Lentes sin revisar: ...»), con cualquier motor. Si falta la base, los criterios figuran como «sin revisar» y no como un `?` suelto.

### El reviewer aislado (opcional)

Por defecto cada lente la revisa un agente (`review.engine = agent`). Con `review.engine = claude-p` las lentes las corre nxy mismo con `claude -p`, aisladas. Se activa en `/nxy:config`, global o por repo; un valor inválido vale `agent` y la review te avisa. Un cambio de motor vale para las lentes que todavía faltan.

- **Cómo corre.** Al entrar en review, el hilo principal recibe un solo comando, `nxy review lenses --feature <id>`, en primer plano (timeout de 10 minutos). Go corre en paralelo todas las lentes pendientes, incluidas `base`, quick y `contract`, cada una con su timeout, y guarda cada una al terminar. Repetirlo corre sólo las que faltan. El `refuter` sigue siendo un agente.
- **Qué aísla.** El diff va en el prompt. El reviewer sólo tiene Read, Grep y Glob, limitados a los repos de la feature, y arranca desde una carpeta temporal vacía: sin Bash, sin editar, sin settings ni `CLAUDE.md`. Al terminar nxy mata todo el árbol de procesos (job object en Windows, grupo de procesos en Linux y Mac, que también muere con Ctrl+C o SIGTERM).
- **Límites por lente.** Cada lente tiene su timeout y un tope de tiempo total; la review exige lo mismo que con agentes.
- **Fallback.** Si el JSON es inválido, nxy reintenta una vez con los errores. Si vuelve a fallar, hay timeout, no hay `claude` o no hay login, esa lente pasa a `nxy:reviewer` (o `reviewer-quick`) y se te avisa cuál y por qué. Sin cuota, nxy te pregunta qué hacer. Toda lente que falte se nombra; sin la base, los criterios quedan «sin revisar».
- **Costo.** Cada corrida se guarda como las de un agente, con su motor y los reintentos, a precios de nxy; `stats` separa los motores. Si `claude` no informó el uso, el costo figura como desconocido. No hay tope en dólares. El modelo y el esfuerzo salen de los roles `reviewer` y `reviewer-quick`.

### Docs

Al final, nxy busca (por código, sin gastar tokens) documentos para usuarios que nombren lo que cambió: un `.md` en la raíz, un README, o lo que esté en `docs/`, `doc/`, `documentation/` o `wiki/`. Nombrar significa que aparece el nombre de un archivo cambiado, sin extensión, como palabra entera; si el nombre es una sola palabra simple (`branch`, `prompt`), sólo cuenta entre backticks, con extensión (`branch.go`) o como llamada (`branch(`), y los compuestos (`ClienteService`, `cliente.component`) siguen contando como palabra entera (nombres genéricos como `index` o `utils` no cuentan). Si encuentra alguno, te ofrece **Actualizar docs** o **Dejar**; con lo primero, un `documenter` actualiza sólo esos archivos y te cuenta qué cambió y qué dejó igual. Si no hay ninguno, no te pregunta.

## Qué hacer

- **Elegí qué arreglar.** Marcá los hallazgos que querés antes del PR, o **Ninguno**. Si escribís un texto propio en **Otra**, un `H3` dentro de ese texto no cuenta como hallazgo marcado. Un único implementer los arregla y nxy vuelve a correr los tests afectados. Si no quedan en verde ves **Arreglos fallidos**: **Reintentar**, **Seguir** o **Parar**.
- **Revisá cambios sueltos.** Si ya editaste (vos o el hilo principal, por ejemplo tras un arreglo chico) y no hay ninguna feature activa:

  ```
  /nxy:review run "arreglar el parser de fechas"
  ```

  nxy te muestra los archivos sin commitear (los borrados y los nuevos cuentan; si son muchos, corta la lista y dice cuántos quedan) y te pregunta. Con el **sí** crea una feature rápida con base en `HEAD`, corre los tests afectados y sigue con la review. Como nadie declaró el riesgo, la review es **completa**. Con el **no**, o si escribís otro mensaje antes de contestar, no crea nada. Si los archivos cambiaron entre la pregunta y el sí, pregunta de nuevo con la lista nueva; si ya no queda nada, para. Sin texto, sin commits, sin cambios o con otra feature activa, lo explica y no crea nada; nunca abre un worktree. Se escribe en el chat: `nxy review run` desde la terminal sólo explica esto y sale con error.
- **Reportá lo que la review no vio.** Si después encontrás un problema que ningún lente marcó:

  ```
  /nxy:review escape "falta validar el CUIT vacío" --question "¿Qué pasa con un CUIT vacío?"
  ```

  El texto puede llevar paréntesis y comillas. Siempre lleva la pregunta que la regla resuelve (`--question`). Con una feature activa, queda como candidato para la pregunta de cierre; sin feature, se guarda ya como regla del repo. `--lens base` dice qué lente tendría que haberlo visto, y `/nxy:review status` lo cuenta como «escape» de esa lente.
- **Lentes propias.** Un `.md` en `.nxy/lenses/` del repo (se commitea) o en `~/.nxy/lenses/` suma o pisa una lente. Si un archivo es inválido, nxy te avisa y lo ignora.
- **Mirar la review completa:** **Ver completo** en la pregunta, o `/nxy:review show`.

## Comandos y config

| Comando | Qué hace |
| --- | --- |
| `/nxy:review run "<qué buscabas>"` | Adopta lo no commiteado en una feature rápida (previo OK a la lista de archivos) y entra a tests afectados y review completa; sólo en el chat |
| `/nxy:review assess [--json] [--feature <id>]` | Qué review le toca a la feature: tier, riesgo, motivos y si está pendiente (sólo lectura) |
| `/nxy:review show` | La última review; `todavía no hay review` si no hubo |
| `/nxy:review status` | Elegidos, ignorados y escapes por lente, últimos 30 días |
| `/nxy:review escape "<texto>" --question "<q>" [--lens base]` | Reporta algo que se le escapó |
| `nxy review assess\|show\|status\|escape` | Lo mismo desde la terminal |

Qué modelo usa cada reviewer se cambia con `roles.reviewer.model`, `roles.reviewer-quick.model`, `roles.refuter.model` y sus `effort` ([Configuración](configuracion.md)).

## Relacionados

- [Una feature, paso a paso](feature.md)
- [Plan y lotes](plan-y-lotes.md)
- [Varios repos y worktrees](varios-repos.md): la lente de contrato entre repos.
- [Memoria](memoria.md): las reglas que citan los hallazgos y los escapes que se vuelven reglas.
