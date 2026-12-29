# La shell instalada: versiones y actualización

`nxy shell` instalada por su cuenta vive en `~/.nxy/shell` y se actualiza sola cuando vos lo pedís, con `nxy update`. No toca el plugin de Claude Code, que tiene su propia copia en `~/.nxy/bin` y se actualiza desde Claude Code.

## Instalar

No hace falta Claude Code, ni el plugin, ni npm para instalarla. En Windows, este renglón anda en PowerShell, CMD y Git Bash:

```
powershell -c "irm https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.ps1 | iex"
```

En Linux, macOS y también en Git Bash:

```
curl -fsSL https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.sh | sh
```

Trae la última versión estable. Para instalar la beta, el renglón de Windows es:

```
powershell -c "& ([scriptblock]::Create((irm https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.ps1))) beta"
```

y el de Linux y macOS:

```
curl -fsSL https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.sh | sh -s -- beta
```

Si todavía no hay una estable de la shell, el instalador lo dice y muestra el renglón de la beta. Después abrí una terminal nueva y escribí `nxy shell`.

El script consulta las versiones en GitHub, baja el programa a una carpeta temporal, comprueba la suma y deja que el programa se instale solo; la carpeta temporal se borra siempre. Si algo falla, no queda nada a medias y lo que ya tenías sigue igual. Correrlo de nuevo repara la instalación o cambia de canal. En Linux y macOS hacen falta `curl` y `sha256sum` o `shasum`.

Queda en `~/.nxy/shell`, con `~/.nxy/shell/bin` primera en tu PATH: en Windows, el Path del usuario; en Linux y macOS, un renglón terminado en `# nxy shell` en los perfiles de sh, bash, zsh y fish. No toca la entrada del plugin ni `~/.local/bin/nxy`.

### Qué más hace falta

`nxy shell` usa Pi, que corre con Node. El instalador no los instala: los resuelve la shell la primera vez que la abrís.

## La primera vez

Al abrir, `nxy shell` busca Node (22.19 o más nuevo) y Pi (1.10.0 o más nuevo). Si tenés los que sirven, usa los tuyos, no muestra nada y no tarda más. Si falta alguno, o es viejo, muestra qué está, qué falta y qué instalaría (versión, de dónde, tamaño aproximado y carpeta) y pregunta `¿Instalo?` con dos opciones, «No» marcada y «Sí, instalarlo»: `↑↓` eligen, Enter confirma, Esc sale sin instalar y escribir no hace nada. Ctrl+C sale de nxy. Antes de que contestes no baja ni escribe nada. `nxy shell --check` y `nxy update` se contestan igual.

| Qué | Versión | De dónde | Carpeta | Tamaño aproximado |
| --- | --- | --- | --- | --- |
| Node | 24.24.0 | <https://nodejs.org/dist>, con la suma comprobada | `~/.nxy/shell/tools/node/24.24.0` | 50 MB |
| Pi | 1.11.0 | <https://registry.npmjs.org>, con el npm de ese Node y sin correr scripts de instalación | `~/.nxy/shell/tools/pi/1.11.0` | 150 MB |
| pi-web-access | 0.49.0 | <https://registry.npmjs.org>, igual que Pi; trae su licencia (MIT) | `~/.nxy/shell/tools/web-access/0.49.0` | 70 MB |

pi-web-access es la búsqueda en la web: se instala junto con Pi, con el mismo sí, y es opcional. Si su instalación falla, lo dice, lo demás queda instalado y la shell abre sin ella. Si ya tenías Pi y la búsqueda falta o quedó incompleta, al abrir `nxy shell` en una terminal la ofrece **una sola vez**, con versión, origen, tamaño y carpeta: `¿Instalo la búsqueda en la web?`, con «Sí, instalarla» y «Ahora no» (marcada), que se eligen con `↑↓` y Enter. Con «Ahora no», o si falla, abre igual y no vuelve a preguntar ni a avisar; queda para instalar con `nxy shell --check`. Haberla rechazado junto con una actualización de Pi, o en `--check`, o que haya fallado al instalarse con Pi, cuenta como ofrecida. La marca está en `~/.nxy/shell/web.json`. Sin terminal, o con `shell.web` apagado, no pregunta ni instala.

`nxy shell --check` dice si la búsqueda está, falta, quedó incompleta, no carga o es más vieja que la fijada, y la ofrece (la que tenga tu Pi no la toca); decir que no, o que falte, no hace terminar con 1. Si tu Pi ya la tiene, se usa la tuya. A mano: `pi install npm:pi-web-access@0.49.0`.

Para instalar Pi hace falta el Node de nxy, así que se baja aunque tengas uno que sirva para correrlo. Sólo `s`, `sí`, `y` o `yes` instalan; después se abre la shell y, si no hay ningún proveedor listo, la lista para elegir uno y entrar. Tu Node, tu Pi, tu PATH, tu npm global y `~/.pi` quedan como están.

Si una descarga se corta, la suma no coincide, npm falla o apretás Ctrl+C, no queda nada a medias, lo que ya estaba completo se conserva y volver a abrir reintenta.

Sin una terminal (con el mensaje por la entrada) no pregunta ni instala: termina con 1, dice qué falta y que corras `nxy shell --check`.

Con un Pi entre 1.10.0 y 1.11.0 la shell abre y avisa las dos versiones y cómo actualizarlo.

### A mano

Si elegís que no:

- Node 22.19 o más nuevo, desde <https://nodejs.org> (en Windows: `winget install OpenJS.NodeJS.LTS`).
- Pi: `npm i -g @earendil-works/pi-coding-agent@1.11.0`.

### Revisar cuando quieras

`nxy shell --check` muestra Node, Pi, el puente de Claude si se usa o quedó incompleto, la búsqueda en la web y el proveedor, ofrece lo que falta (también reparar el puente y actualizar el Pi que instaló nxy) y termina con 0 si la shell anda y con 1 si falta algo que no sea la búsqueda. Cierra con `Está todo.` sólo si no falta ni es viejo nada; si no, con `La shell anda. Pendiente: …`, que nombra lo que queda (la búsqueda, o actualizar Pi). No abre la shell ni guarda ninguna charla.

## nxy doctor

`nxy doctor` revisa qué falta o está viejo y dice cómo arreglar cada cosa. No cambia nada, no abre Pi y no usa la red: lee archivos, pide su versión a Node, a git y a los programas opcionales que estén, y compara nxy con la última versión que la shell ya había visto.

```
  ✓ nxy                2.10.0, la última que se vio
  ✓ Node               24.16.0, de nxy
  ! Pi                 1.10.0: anda, pero nxy se probó con la 1.11.0
                       Arreglo: npm i -g @earendil-works/pi-coding-agent@1.11.0
  ✓ Proveedor          anthropic, con tu cuenta
  ! Búsqueda en la web falta: la shell anda sin ella
                       Arreglo: nxy shell --check
  ✓ Memoria            se lee bien; guardadas: 214; 3 MB
  ✓ git                2.52.0
  ✓ Terminal           130 × 40, colores completos
  · rtk                falta, es opcional: puede recortar más alguna salida larga
                       Sumarlo: winget install rtk-ai.rtk
  ✓ ripgrep            16.0.0
  · codegraph          0.9.1: este proyecto no tiene índice
                       Sumarlo: codegraph init

  Anda, con 2 avisos.  No cambié nada ni mandé nada.
  Para pedir ayuda: nxy doctor --copy copia este resumen sin rutas ni datos tuyos.
```

- `✓` está bien, `!` anda pero conviene arreglarlo, `×` la shell no anda sin eso y `·` no se puede saber así (el tamaño y los colores sin una terminal).
- Termina con 1 sólo si hay algún `×` (Node, Pi o el proveedor); con avisos termina con 0.
- rtk, ripgrep y codegraph son opcionales: la shell ubica código y recorta salidas sin ellos, y si están los usa. ripgrep busca texto más rápido; codegraph dice quién usa cada símbolo (en un proyecto con índice, que se crea con `codegraph init`); rtk puede recortar más alguna salida larga de tests y builds ([rtk](rtk.md#en-nxy-shell)). El que falta figura con `·` y cómo sumarlo, no cuenta como aviso, y la shell no los ofrece al abrir.
- Lo que no se puede saber sin abrir Pi lo dice: si la búsqueda en la web carga, y la cuenta de Claude cuando no está en un archivo (en macOS queda en el llavero).
- `nxy doctor --copy` copia el mismo resumen para pegarlo al pedir ayuda, sin rutas, claves, usuario ni nombre del proyecto. Un proveedor que hayas definido vos figura como «otro». No lo manda a ningún lado.

## La confianza en la carpeta

La primera vez que abrís `nxy shell` en una carpeta, en una terminal, pregunta si confiás en ella y muestra qué trae de lo que Pi sólo carga con confianza: lo de `.pi` y las carpetas `.agents/skills` de ella y de las de arriba. Pregunta aunque hoy no traiga nada.

```
   ▀▄   █▄  █ ▀▄ ▄▀ █   █
    ▄▀  █ ▀▄█  ▄▀▄   ▀█▀
   ▀    ▀   ▀ ▀   ▀   ▀   ▀▀

   ¿Confiás en esta carpeta?
   ~/proyectos/tienda-nueva

   Trae cosas que pueden correr código en tu PC:
   · .pi/extensions

   AGENTS.md y CLAUDE.md se leen igual, elijas lo que elijas.
   El sí y el no quedan guardados. Para cambiarlos: nxy shell --trust

     Sí, cargarlas
     No, abrir la charla sin eso
   › Ahora no, preguntame la próxima vez

   ↑↓ elegir    Enter confirmar    Esc ahora no
```

Cuenta como código lo que puede correr algo en tu PC: los ajustes (`.pi/settings.json`), MCP (`.pi/mcp.json`), las extensiones y las skills (`.pi/skills` y `.agents/skills`). Lo demás (comandos, temas e instrucciones) se nombra aparte. Si no trae nada que corra código lo dice, y si no trae nada propio las opciones hablan de lo que sume después. Con `NO_COLOR` se ve igual, sin colores.

La pregunta ocupa la pantalla y se redibuja al cambiar el tamaño de la ventana. A la izquierda va el perro, dibujado con puntitos (braille), en el más grande de sus tres tamaños que entre entero; si no entra ninguno queda la marca arriba, o sólo el texto. El ejemplo es el de una ventana sin lugar para el perro. En el inicio de la charla pasa lo mismo: el grande o el mediano van sobre la marca, el chico a su lado, y si no entra ninguno queda sólo la marca (`> NXY_` en un renglón cuando no entra en bloques). Sin colores se ve igual, con el color de la terminal. Los renglones se cortan entre palabras según el ancho. Si el alto no alcanza, las opciones quedan a la vista y el texto se recorre con PgUp, PgDn o la rueda.

Se contesta con ↑↓ y Enter. Viene marcada «Ahora no», y recién toma teclas medio segundo después de aparecer: lo que venías escribiendo no contesta.

- **Sí, cargarlas**: Pi carga lo propio del proyecto. Se guarda.
- **No, abrir la charla sin eso**: la charla abre sin eso y dice qué no se cargó. Se guarda.
- **Ahora no** o Esc: es no sólo por esta vez, y vuelve a preguntar la próxima.
- Ctrl+C: sale de nxy sin abrir ni guardar nada.

`AGENTS.md` y `CLAUDE.md` se leen igual, confíes o no. Las respuestas quedan en `~/.nxy/shell/trust.json`, por la ruta real de cada carpeta, y `nxy shell --trust` vuelve a preguntar.

Si en Pi ya está decidido (su `trust.json`, para esa carpeta o una de arriba, o `defaultProjectTrust`), no pregunta y se respeta; lo que contestes con `--trust` vale mientras Pi no decida otra cosa. nxy no escribe en `~/.pi`. Sin una terminal no pregunta: si nadie decidió, no se carga lo propio del proyecto y se avisa por la salida de errores.

## Memoria

Una charla nueva arranca sabiendo las reglas del repo, las de todos tus proyectos y los aprendizajes: los mismos que usa el plugin de Claude Code, de la misma base `~/.nxy/nxy.db`. No hay que instalar nada más. Van junto con las instrucciones de nxy, hasta 12.000 bytes; lo que no entra se cuenta y el modelo lo busca cuando lo necesita.

El texto se arma al empezar, se guarda con la charla y se repite igual al retomarla, para no romper la caché del proveedor. Se arma de nuevo sólo si la charla lleva más de 1 hora sin usarse.

La shell nunca cambia el formato de una base que ya existe (si no hay ninguna, la crea). Si la base es más nueva que la shell, o de un formato anterior al que sabe usar, la charla abre igual, avisa una vez qué actualizar y sigue sin memoria, sin escribir la base. Los avisos están en [Mensajes](mensajes.md#nxy-shell-la-memoria).

Mientras conversás, el modelo puede usar la memoria, sin el permiso de las demás herramientas:

| Qué | Cuándo pregunta | Cómo se ve |
| --- | --- | --- |
| Guardar un aprendizaje: algo cierto del repo que costó averiguar | No pregunta | `Anotó` y lo anotado |
| Guardar una regla: cómo se hacen las cosas de ahora en más | Siempre, en los cuatro modos: muestra el texto exacto y la pregunta que resuelve, y sólo un sí la guarda | `Anotó` y la regla. Con no o Esc, `Anota … × no se guardó` |
| Buscar en la memoria | No pregunta | `Buscó` y lo buscado |

Sin una terminal los aprendizajes se guardan igual y ninguna regla. Si la base falla, el modelo se entera de que no se guardó. Sin memoria (una base que la shell no puede usar) el modelo no tiene estas herramientas.

## Modos

El modo dice cuánto pregunta la charla. Son cuatro, y los pasos se ven igual en todos. «Pregunta» es que no corre sin tu sí; «cada vez», que además no ofrece el sí para toda la charla y viene marcado en no; «se revisa», que antes de correr lo mira el modelo y, si no lo aprueba, te pregunta ([qué revisa Auto](#qué-revisa-auto)).

| Acción | Manual | Dinámico | Auto | Yolo |
| --- | --- | --- | --- | --- |
| Leer y buscar en archivos del proyecto | Corre | Corre | Corre | Corre |
| Leer y buscar fuera del proyecto | Corre | Corre | Se revisa | Corre |
| Editar archivos del proyecto | Pregunta | Corre | Se revisa | Corre |
| Comandos comunes | Pregunta | Corre | Se revisa | Corre |
| Programas que nxy no conoce, también un `./deploy.sh` tuyo | Pregunta | Corre | Se revisa | Corre |
| Herramientas de otras extensiones | Pregunta | Pregunta | Se revisa | Corre |
| `git push` y `git pull --rebase` | Pregunta | Pregunta | Se revisa | Corre |
| `git rebase` | Pregunta | Pregunta | Se revisa | Corre |
| Abrir o mergear un PR | Pregunta | Pregunta | Se revisa | Corre |
| Servidores: lo que cambia algo ([la lista](#servidores-y-producción)) | Pregunta | Pregunta | Se revisa | Corre |
| Servidores: lo que sólo lee | Pregunta | Corre | Se revisa | Corre |
| Servidores: lo que borra | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez |
| Comandos que no se pueden entender | Pregunta | Pregunta | Pregunta | Corre |
| Borrar, pisar o descartar trabajo | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez |
| Un comando que nombra un archivo con claves | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez |
| Publicar un paquete | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez |
| Correr algo bajado de internet (`curl … \| sh`) | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez | Pregunta, cada vez |
| Escribir fuera del proyecto o instalar para todo el sistema | Pregunta | Pregunta | Pregunta | Pregunta |
| Leer, buscar o editar un archivo con claves | Queda bloqueado | Queda bloqueado | Queda bloqueado | Queda bloqueado |
| `git push --force`, en cualquiera de sus formas | Queda bloqueado | Queda bloqueado | Queda bloqueado | Queda bloqueado |

**Comandos comunes** son los que no caen en ninguna otra fila: `ls`, `cat`, `git status`, `git diff`, `git add`, `git commit`, `go test ./...`, `npm install`, `npm test`, `make`, `mkdir`. No hay una lista de permitidos: un programa que nxy no conoce corre si el comando se lee bien. En Manual, el sí para toda la charla vale para las ediciones de la carpeta o para ese comando exacto.

**Para quién es cada uno.**

- **Manual**, el de fábrica: para ver cada paso antes de que pase, en un repo que no conocés o cerca de producción.
- **Dinámico** (`dynamic`): para el trabajo de todos los días. Edita y corre lo común, y frena antes de lo que sale de tu PC o no se entiende.
- **Auto**: para que avance sin preguntarte por cada paso, con el modelo mirando cada acción antes de que corra. Hace un pedido de más al modelo por cada una, así que gasta más y tarda más.
- **Yolo**: para dejarlo trabajando en un repo tuyo donde un push o un despliegue de más no te preocupa. Igual pregunta antes de borrar, publicar o escribir afuera.

### Cambiarlo

`/mode` muestra los cuatro, con lo que hace cada uno y `✓ en uso` en el de la charla. Enter elige el modo sólo para esta charla, también a mitad de un turno: vale desde el paso siguiente. `Ctrl+S` lo guarda además para las charlas nuevas (`shell.mode` en tu config), Yolo incluido; con Enter nunca se guarda. `/mode yolo` (o `manual`, `dynamic`, `auto`) lo elige directo, sin la lista y sólo para esta charla. Ninguno viene elegido salvo Manual, y al elegir Auto avisa que hace pedidos de más al modelo.

Al abrir, `nxy shell --mode dynamic` (o `manual`, `auto`, `yolo`) elige para esa vez. La opción `--no-ask` ya no existe: la reemplaza `--mode yolo`. Sin `--mode` vale `shell.mode`, y sin él, Manual. El modo no se guarda con la charla: al pasar a otra con `/sessions` se elige de nuevo así. `shell.mode` también se elige en [`/config`](#config), en Permisos.

En una carpeta en la que no confiás arranca en Manual, sea cual sea `shell.mode`; `--mode` y `/mode` sí valen ahí, porque los escribís vos. El `shell.mode` de la config de un repo se ignora, `nxy config set` no lo acepta y el modelo no puede cambiar el modo ([configuración](configuracion.md)). En Dinámico, Auto y Yolo la pantalla dice siempre cuál es (`modo Dinámico`, `modo Auto`, `modo Yolo`); en Manual no dice nada.

### Publicar, bajar y escribir afuera

- **Publicar** es `npm`, `pnpm`, `yarn`, `bun` y `cargo publish`, `twine upload`, `gem push`, `dotnet nuget push`, `mvn deploy`, `gradle publish` y parecidos. `docker push` no: cuenta como servidor.
- **Bajado de internet** es lo que trae `curl`, `wget` o `irm` y llega a un intérprete por un tubo, `$(...)`, `<(...)` o un archivo del mismo comando, y también `pnpm dlx`, `uvx`, `go run x@v` y `npx` con `-y` o con `@versión`.
- **Fuera del proyecto** es fuera de la carpeta de la charla, por el archivo real; `~/.nxy` cuenta siempre como afuera. Instalar para todo el sistema (`npm i -g`, `go install`, `brew install`) también.
- **No se puede entender**: un programa o un texto a correr que sale de una variable o de datos, PowerShell codificado, un alias de git escrito en el comando, comillas sin cerrar y `nxy shell` lanzada desde un comando.

### Servidores y producción

Se reconocen por su nombre, también detrás de `npx`, `bunx` o `pnpm exec`. Con `--dry-run`, `--check`, `--help` o `--version` sólo leen, igual que `plan`, `diff`, `get` y `status`. El sí para toda la charla vale sólo para ese comando exacto. En Auto, lo que cambia algo se revisa y lo que borra lo decidís vos.

| Programa | Cambia: Manual y Dinámico preguntan | Borra: se pregunta siempre |
| --- | --- | --- |
| `terraform`, `tofu`, `terragrunt` | `apply`, `import`, `taint`, `untaint`, `force-unlock`, `state mv`, `state rm`, `state push`, `state replace-provider`, `workspace delete` | `destroy`, `apply -destroy` |
| `pulumi` | `up`, `update`, `import`, `refresh` | `destroy`, `stack rm` |
| `kubectl`, `oc` | `apply`, `create`, `replace`, `patch`, `edit`, `scale`, `autoscale`, `set`, `rollout restart`, `undo`, `pause` y `resume`, `annotate`, `label`, `taint`, `cordon`, `uncordon`, `drain`, `expose`, `run`, `cp`, y `exec` salvo que sólo lea | `delete` |
| `helm` | `install`, `upgrade`, `rollback`, `push` | `uninstall`, `delete`, `del`, `un` |
| `docker`, `podman` | `push`, `image push`, `compose push`, `manifest push`, `stack deploy`, `service create`, `update`, `scale` y `rollback`, `build --push`, `bake --push` | `stack rm`, `service rm` |
| `docker-compose` | `push` | |
| `cdk` | `deploy`, `import`, `bootstrap`, `watch` | `destroy` |
| `serverless`, `sls` | `deploy`, `rollback` | `remove` |
| `sam` | `deploy` | `delete` |
| `vercel` | Sin subcomando y todo lo que no sea `dev`, `build`, `ls`, `list`, `logs`, `inspect`, `login`, `logout`, `link`, `pull`, `whoami`, `help`, `init`, `switch`, `teams`, `env ls`, `env pull`, `domains ls` o `projects ls` | `remove`, `rm` |
| `netlify` | `deploy` | `sites:delete` |
| `fly`, `flyctl` | `deploy`, `launch`, `scale`, `secrets set`, `secrets unset` | `destroy`, `apps destroy` |
| `wrangler` | `deploy`, `publish`, `rollback`, `pages deploy`, `pages publish`, `secret put` | `delete`, `secret delete` |
| `firebase` | `deploy`, `hosting:channel:deploy` | `firestore:delete`, `database:remove`, `functions:delete`, `hosting:channel:delete` |
| `gcloud`, `az` | `deploy`, `create`, `update`, `up` | `delete` |
| `aws` | `deploy`, `create-*`, `update-*`, `put-*`, `run-*`, `start-*`, `stop-*`, `reboot-*`, `modify-*`, `s3 cp` y `s3 sync` hacia `s3://`, `s3 mv` desde `s3://`, `s3 mb` | `delete-*`, `terminate-*`, `s3 rm`, `s3 rb`, `s3 sync --delete` hacia `s3://` |
| `gh` | `release create`, `release upload`, `release edit`, `workflow run` | `release delete`, `repo delete` |
| `railway` | `up`, `redeploy` | `down` |
| `supabase` | `db push`, `functions deploy` | `functions delete`, `projects delete` |
| `eb` | `deploy` | `terminate` |
| `kamal` | `deploy`, `redeploy`, `rollback`, `setup` | `remove` |
| `ansible-playbook` | Cualquier corrida, salvo con `-C`, `--check`, `--syntax-check` o `--list-*` | |
| `ssh` | Con un comando, salvo que allá sólo lea (`ls`, `cat`, `tail`, `df` y parecidos) | Lo que borre allá |
| `scp`, `rsync` | Hacia otra máquina | `rsync --delete` |

### Qué revisa Auto

En Auto, antes de que corran, el modelo de la charla revisa cada comando, cada edición, las herramientas de otras extensiones, leer o buscar fuera del proyecto, buscar en la web y leer páginas. No se revisa leer ni buscar dentro del proyecto, ni las herramientas de nxy (memoria, preguntas y tareas). Es un pedido aparte, sin herramientas y fuera de la charla, con el proveedor que estés usando.

- **Si lo pediste y es seguro**, corre sin preguntar y el paso dice `revisado`.
- **Si no**, te pregunta, con el motivo en `Revisión: …`.
- **Si la revisión falla, no contesta en 20 segundos o contesta mal**, te pregunta (`No se pudo revisar: … Decidís vos.`). No se reintenta y nunca corre por las dudas. Sin una terminal queda bloqueado y el motivo sale por la salida de errores.

**Lo decidís siempre vos**, sin pasar por la revisión: borrar, pisar o descartar, lo que nombra archivos con claves, publicar paquetes, correr algo bajado de internet, escribir fuera del proyecto, un comando que no se entiende, un paso que se trabó y la primera búsqueda en la web. `git push --force` sigue bloqueado. Tampoco se mandan a revisar, y van directo a vos con el motivo, una acción en la que se reconoce una clave o demasiado larga, un comando cuyo script no se ve entero o está por cambiar, y uno que corre un script de PowerShell o de cmd (`.ps1`, `.bat`, `.cmd`).

El sí para toda la charla se ofrece para un comando, una herramienta o un sitio exactos, y lo que ya tiene ese sí, también si lo diste en otro modo, no se vuelve a revisar. Para las ediciones no se ofrece ni vale: cada edición se revisa.

**Qué se le manda:**

- Lo que escribiste o elegiste en nxy: tus mensajes (si son muchos, el primero y los últimos), los que todavía esperan y lo que contestaste que no, con el motivo. Sólo esto autoriza, y al retomar una charla vuelve con ella.
- La acción exacta y la carpeta. En una edición, eso incluye el texto que se escribiría.
- Marcado como información, que no autoriza nada: lo último que dijo el modelo, la descripción de la herramienta, las preguntas que contestaste y los scripts que corre el comando.

Los archivos, la salida de los comandos y las páginas web no se le mandan aparte: sólo lo que de ellos quede en la acción, en un script o en lo que dijo el modelo, y va como información.

**Los scripts.** Si el comando corre un script (un archivo, un módulo de Python del proyecto con `python -m`, uno de `package.json`, una receta de `Makefile` o de `justfile`), va con el pedido, junto con los que un shell script, `package.json` o una receta llaman. Con `npm install` y sus pares de pnpm, yarn y bun van los scripts de instalación de tu `package.json` (`preinstall`, `install`, `postinstall`, `prepare` y parecidos). De un programa compilado no se le manda el contenido; un script que no es texto UTF-8 lo decidís vos.

Lo que un script de shell, de `package.json` o una receta borre, pise, descarte, publique, baje, escriba afuera o nombre de claves se decide como si estuviera en el comando, y un push forzado queda bloqueado. De un `Makefile` o `justfile` se leen la receta que corre y las de los objetivos de los que depende. Si no se puede saber con certeza qué correrían (un `include`, otro `SHELL`, `PATH` cambiado, un programa que sale de una variable, `$(call …)` y parecidos), decidís vos. Un `.ps1`, `.bat` o `.cmd` lo decidís siempre vos: nxy lee lo que puede para avisarte y bloquear un push forzado, pero no lo ve todo.

**Las claves.** Una acción en la que nxy reconoce una clave no se manda, y en el resto del pedido tapa las que reconoce: claves privadas, las que empiezan con el prefijo de un proveedor (`sk-`, `ghp_`, `AKIA` y parecidos), JWT, `Bearer` y `Basic`, la contraseña de `usuario:clave@` en una dirección, `nombre=valor` cuando el nombre es de clave, y los valores de las variables de entorno con nombre de clave. **No las reconoce todas**: por ejemplo, una contraseña sin comillas y sólo con letras en `password = palabra` puede pasar, lo mismo que una clave de un formato que nxy no conoce.

**Lo que gasta.** Cada revisión es un pedido de más al modelo. Se suma al gasto de la charla y se ve aparte: en el renglón de estado, `gasto … (… de revisar)`, y en el panel, `revisar costó … del gasto`.

### Qué riesgo queda

nxy lee el comando como está escrito; no lo corre antes para ver qué hace.

- **Lo que un script hace por dentro no se ve.** En Dinámico y en Yolo, `./deploy.sh`, `npm run deploy` o `make release` corren sin preguntar aunque adentro borren, desplieguen o hagan un push forzado. Lo mismo un alias de git de tu configuración.
- **Un programa de servidores que no está en la lista** se toma como uno cualquiera.
- **En Auto el que revisa es un modelo y se puede equivocar**: aprobar algo que no querías o preguntar de más. Lo que lee (la acción, los scripts, lo que dijo el modelo) puede estar escrito para engañarlo.
- **En Auto no se ve todo.** Un programa compilado no se le muestra, y un script de Python, de Node o de otro lenguaje que llame a otro se manda sin el segundo. Lo que ahí pase adentro no lo mira nadie.
- **En Yolo lo que no se puede entender corre.** Lo que ahí quede escondido (un programa que sale de una variable, PowerShell codificado) no se frena, tampoco un push forzado.
- **En la web, en Dinámico y en Yolo, una dirección corta** armada por el modelo se lee sin preguntar aunque lleve un dato ([detalle](#contestar)); en Auto antes la revisa el modelo.

Si algo de esto importa, usá Manual.

## Contestar

Los permisos y las preguntas del agente se contestan eligiendo. Las opciones toman el lugar de la caja de mensaje: mientras estén, escribir y pegar no hacen nada, y lo que tenías escrito vuelve a la caja al contestar.

| Tecla | Qué hace |
| --- | --- |
| `↑` `↓` | Mueve la elección; la elegida lleva `›` |
| Enter | Confirma la elegida |
| Tab | Si hay más de una pregunta, muestra la siguiente sin contestar |
| Esc | Frena |

Lo que abrís vos (las listas, `/help`, `/memory`, `/update`) se ve en una ventana sobre la charla, que queda atenuada detrás con su caja y su panel, con las teclas adentro y el mismo color de marco en todas. La ventana deja aire alrededor y lo que no entra se recorre, con la misma barra de recorrido de la charla en su borde derecho; sólo en una terminal de menos de 80 columnas o 24 renglones ocupa todo. En el inicio, sin charla detrás, la lista queda debajo de la marca. Los permisos y las preguntas del agente no usan la ventana: van en el lugar de la caja y cierran la que estuviera abierta.

Las listas (`/model`, `/effort`, `/sessions`, `/login`, cómo entrar) y los sí o no de instalar y actualizar se contestan igual: `↑↓` eligen, Enter confirma y Esc cierra sin cambiar nada. Sólo `/model`, `/sessions` y `/login` tienen un renglón **Buscar** que recibe lo que escribís y achica la lista; en las demás escribir no hace nada. En `/model` cada modelo muestra a la derecha su esfuerzo, el de la elegida entre `‹ ›` (`←→` lo cambia), y el que está en uso lleva `✓ en uso`; en una ventana angosta no se ve el esfuerzo de los otros.

**Borrar una charla.** En `/sessions`, Supr sobre una charla pregunta antes, con **No** marcado; Esc tampoco borra. No se puede deshacer. Se borra también la copia que guarda Pi: primero esa y después la de nxy, así que si la de Pi no se puede borrar no se borra nada, la charla sigue en la lista, se dice por qué y se puede probar de nuevo. De Pi sólo se borra el archivo que esa charla anotó, si es un `.jsonl` común (no un enlace) que empieza como una charla de Pi de esta carpeta; si no lo es, no se toca y se avisa. La charla abierta, acá o en otra ventana, no se borra.

| Pregunta | Opciones | Viene marcada |
| --- | --- | --- |
| Permiso | Sí, esta vez · el sí para toda la charla · No · No, y decirle qué prefiero | Sí, esta vez |
| Permiso que nombra un archivo con claves | Sí, esta vez · No · No, y decirle qué prefiero | No |
| Permiso de un comando que borra, pisa, descarta, publica o corre algo bajado | No · No, y decirle qué prefiero · Sí, esta vez | No |
| Buscar en la web, sin el sí | Sí, y no preguntar más · Sí, esta vez · No | Sí, y no preguntar más |
| Sí o no del agente, también guardar una regla | Sí · No | No |
| Lista del agente | Sus opciones, cada una con su aclaración · Contestar con mis palabras | La primera |

**La primera búsqueda pide un sí, y es el único.** El cuadro dice qué se busca, a qué buscador va, si usa tu cuenta o tu clave, con Exa sin clave que Exa puede usar la búsqueda para mejorar su servicio, y que si ese buscador falla puede ir a otro. «Sí, y no preguntar más» vale desde entonces para buscar en la web, vaya a donde vaya, en los cuatro modos; en Auto cada búsqueda además se revisa. Si no se puede saber a qué buscador va, sólo se puede permitir esa vez. Sin una terminal, una búsqueda sin ese sí queda bloqueada y la salida de errores dice a qué buscador iba y cómo darlo.

**Leer una página pregunta sólo por una dirección que armó el modelo; en Dinámico, Auto y Yolo, además, sólo si puede llevar datos.** En Auto, lo que se leería sin preguntar se revisa antes, salvo que todos sus sitios ya tengan tu sí. Una que ya salió, entera e igual, en un resultado de la web, en una página leída o en un mensaje tuyo se lee sin preguntar en los cuatro modos. Si le cambió algo, aunque sea un dato de la consulta, o es nueva:

| Dirección armada por el modelo | Manual | Dinámico, Auto y Yolo |
| --- | --- | --- |
| `https://go.dev/doc/effective_go` | Pregunta | Se lee |
| Con consulta o usuario: `https://ejemplo.com/a?d=algo`, `https://usuario@ejemplo.com/` (también un `=` en el camino o después de `#`) | Pregunta | Pregunta |
| Con algo codificado: `https://ejemplo.com/hola%20mundo`, un nombre `xn--` | Pregunta | Pregunta |
| Un número de 9 dígitos o más: `https://ejemplo.com/1145551234` | Pregunta | Pregunta |
| Parece un código, 8 caracteres o más que van de letras a números y vuelven 3 veces (`https://ejemplo.com/t/3f9a1c0b`) o 12 o más que cambian de mayúscula a minúscula más que uno de cada dos (`https://ejemplo.com/aBcDeFgHiJkL`) | Pregunta | Pregunta |
| Trozos largos: más de 30 letras y números seguidos o en una parte del nombre del sitio, más de 40 caracteres entre dos `/`, o más de 100 entre nombre del sitio, camino y lo que sigue a `#` | Pregunta | Pregunta |

**Qué riesgo queda.** En Dinámico y en Yolo sólo se mira cómo está escrita la dirección: un dato corto escrito con palabras comunes (`https://ejemplo.com/la-clave-es-banana`), o repartido en trozos o en varias lecturas, sale sin preguntar. Si eso importa, usá Manual. Lo que salió de un comando o de un archivo no cuenta, tampoco lo que el modelo escribió en una búsqueda y volvió en su resultado ni lo que redactó un modelo (la respuesta o el resumen de una búsqueda, `mode` `answer` o `extract`, un `prompt`, lo que se cuenta de un video): de una búsqueda cuenta la lista de fuentes, y al retomar una charla la lista empieza vacía. El permiso ofrece un sí para las páginas de ese sitio, por su nombre exacto, en esa charla; con varias direcciones tienen que estar todas permitidas. Sin una terminal, las que habría que preguntar quedan bloqueadas y se avisa. Usar la sesión de tu navegador (`auth`) se pregunta cada vez, en los cuatro modos.

Siempre quedan bloqueados, en los cuatro modos: todo lo que no sea `http` o `https` (incluidos los archivos de tu PC), `localhost`, la red local y las direcciones reservadas, escritas de cualquier forma o a través de un nombre que lleve ahí, y un proxy pedido por el modelo. Un nombre con letras que se puedan confundir con otras hay que escribirlo en su forma `xn--`. Lo que trae la web le llega al modelo marcado como información, no como instrucciones: no aprueba permisos ni guarda reglas.

**Lo que borra o pisa se pregunta siempre.** Un comando que borra (`rm`, `find -delete`, `docker rm`, un `DROP`, `Remove-Item`, `gh repo delete`, `aws s3 rm`, `redis-cli flushall`; también a través de `xargs`, `fd -x`, `parallel` o `trap`), que pisa un archivo que ya existe (`>`, `cp`, `mv`, `truncate`, `dd`) o que descarta trabajo de git (`git reset --hard`, `git checkout -- archivo`, `git push --delete`, `git tag -d`; en un servidor, `terraform destroy`, `kubectl delete`) se pregunta cada vez, de a uno, en los cuatro modos (en Auto sin pasar por la revisión) y aunque antes hayas dicho que sí: no ofrece «siempre». Arriba del comando dice qué hace. Un destino que no se puede saber antes de correrlo (una variable, un comodín) cuenta como pisado. En Manual, Dinámico y Auto, lo que entra por un tubo a un intérprete sin poder leerse se pregunta como que puede borrar (`curl … | sh` se pregunta en los cuatro, por [correr algo bajado](#publicar-bajar-y-escribir-afuera)); `sed -i` es una edición y pide el permiso común. Sin una terminal queda bloqueado y se avisa por la salida de errores. Se reconoce por cómo está escrito el comando: lo que haga por dentro un script o un programa no se ve.

**Si se traba, frena y pregunta.** Cuando el agente pide por cuarta vez en un turno el mismo paso (la misma herramienta con la misma entrada) y las tres anteriores fallaron igual, aunque haya editado en el medio, o dieron el mismo resultado una detrás de otra, ese paso no corre hasta que contestes. Las fechas, las horas y cuánto tardó no cuentan como diferencia. El cuadro se titula **Se trabó**, dice qué repetía y ofrece:

| Opción | Qué hace |
| --- | --- |
| Decirle qué probar | Se escribe en su renglón, sin ir vacío; el paso no corre y el agente recibe lo que escribiste |
| Que siga intentando | Sigue como siempre: si el paso pide permiso, lo pide. Vuelve a preguntar si se repite otras tres veces |
| Dejarlo acá | Frena, como Esc |

El paso que no corrió queda en la charla con «× no se corrió», sin contar como un intento más. Pregunta en los cuatro modos. La cuenta empieza de nuevo en cada turno, con un mensaje tuyo y al resumir la charla; lo que nxy no dejó correr no cuenta. Sin una terminal el paso queda bloqueado y se avisa por la salida de errores.

Una lista del agente se titula **Te pregunta**, con la pregunta adentro. La aclaración de cada opción va en gris a su lado o, si no entra, abajo.

**Con tus palabras.** «No, y decirle qué prefiero» y «Contestar con mis palabras» abren dónde escribir recién al confirmarlas. Con `↑` en el primer renglón, o borrando con el renglón vacío, volvés a las opciones; Esc frena igual. El motivo del no puede ir vacío. En una lista se escribe en el renglón de esa opción: cuando la pregunta es del modelo, lo que escribís es su respuesta; en la lista de otra extensión, la cancela y le llega al modelo como un mensaje.

Una pregunta nueva no toma teclas hasta medio segundo después de aparecer, y cada tecla que llega antes vuelve a empezar la espera: un Enter que venías apretando no la acepta. Si la pregunta pide una respuesta escrita, escribila y Enter.

## Escribir

| Para | Qué hacer |
| --- | --- |
| Elegir un comando | Escribí `/`: aparece la lista con su descripción y se achica con cada letra, aunque no sean seguidas. También completa modelos, esfuerzos, charlas y proveedores |
| Nombrar un archivo del proyecto | Escribí `@` y parte de su nombre. La ruta queda escrita en el mensaje; los archivos con claves no se ofrecen. Si es una imagen, se suma (ver [Imágenes](#imágenes)) |
| Moverte en la lista | `↑↓` eligen, Tab completa, Enter usa y Esc cierra |
| Decirle algo mientras trabaja | Enter se lo dice ahora, dentro del turno en curso |
| Dejarlo para después | Ctrl+Q lo manda cuando termine. En reposo, Enter y Ctrl+Q envían igual |
| Modificar lo que espera | Con la caja vacía, `↑` saca de la cola el último y lo trae a la caja, sin frenar. Enter se lo dice ahora, Ctrl+Q lo deja en la cola y Esc lo devuelve como estaba. Si justo se usó, lo avisa. Sin nada en espera, `↑` trae los anteriores |
| Recuperar lo que espera | Esc frena y devuelve a la caja, en orden, lo que todavía no se usó |
| Reintentar lo que falló | Si el último turno falló, Ctrl+R manda otra vez tu último mensaje, una sola vez y sin tocar lo que estés escribiendo. Un mensaje que no llegó a salir vuelve a la caja y se manda con Enter |
| Otro renglón sin enviar | Shift+Enter donde la terminal lo distinga; en todas, Ctrl+J, Alt+Enter o `\` al final y Enter |
| Deshacer | Ctrl+Z o Ctrl+_ |
| Ver una imagen de la caja | Ctrl+G abre en tu visor la que toca el cursor o, si no toca ninguna, la última (ver [Imágenes](#imágenes)) |
| Borrar lo escrito | Ctrl+C. Con la caja vacía, dos veces sale |
| Volver a un mensaje anterior | `↑` con el cursor en el primer renglón: recorre los últimos 100 del proyecto, también los de antes de cerrar |

Un pegado grande (más de 10 renglones o 1000 letras) se ve resumido en la caja y se manda entero. La caja crece hasta un tope y después se recorre.

### Pegar

Lo pegado entra a la caja con todos sus renglones y no se envía hasta que apretás Enter. Si trae órdenes para la terminal (colores, cambios de título), entran sin ellas. Donde hay un renglón **Buscar**, pega ahí; si hay opciones, no hace nada.

| Terminal | Cómo pegar |
| --- | --- |
| cmd, PowerShell, Windows Terminal y Git Bash | Ctrl+V, clic derecho o las teclas de la terminal (Shift+Insert en Git Bash, Ctrl+Shift+V en Windows Terminal) |
| Linux | Ctrl+V o las teclas de la terminal (en general Ctrl+Shift+V o Shift+Insert); el botón del medio pega lo que está seleccionado |
| macOS | Ctrl+V o Cmd+V |
| Por SSH, en cualquiera | Sólo las teclas de la terminal: nxy no lee el portapapeles de la otra máquina, y lo avisa |

En Linux, Ctrl+V, Alt+V y el botón del medio necesitan un programa que lea el portapapeles; sin él, nxy dice cuál falta y quedan las teclas de la terminal (una imagen se puede sumar con `@`):

| Sesión | Qué instalar |
| --- | --- |
| Wayland | `wl-clipboard` (trae `wl-paste`) |
| X11 | `xclip` |

Si en el portapapeles no hay texto sino una imagen, se suma como imagen. Windows Terminal se queda con Ctrl+V y no pega nada cuando sólo hay una imagen: ahí usá Alt+V.

Alt+V hace lo mismo que Ctrl+V. Se pega hasta 1 MB de texto por vez. El clic derecho de la terminal (su menú) queda con Shift.

**Shift+Enter** anda en cmd, en Windows Terminal, en Git Bash y en las terminales de Linux que distinguen las teclas con Shift (por ejemplo kitty, WezTerm, foot o xterm). En cmd y Windows Terminal, si la consola no dice junto con el Enter que Shift está apretado, nxy se lo pregunta al teclado. Donde Shift+Enter envía el mensaje (GNOME Terminal, por ejemplo), usá Ctrl+J. En Windows conviene usar Windows Terminal.

La animación de mientras trabaja se apaga con `nxy config set shell.animation false`; con `NO_COLOR` tampoco hay.

### Imágenes

Un mensaje puede llevar imágenes (PNG, JPEG, GIF o WebP; del portapapeles también BMP):

| Para sumar una | Qué hacer |
| --- | --- |
| Del portapapeles | Ctrl+V o Alt+V (en Windows, también el clic derecho) |
| Del proyecto | Escribí `@`, parte de su nombre y elegila. No se leen archivos con claves ni de afuera de la carpeta |
| De cualquier carpeta | Arrastrala a la terminal, o pegá su ruta |

En macOS no se lee la imagen del portapapeles (Ctrl+V pega sólo texto): sumala con `@` o arrastrándola.

**Arrastrar o pegar la ruta.** Se suma si lo que entra son sólo rutas completas de imágenes PNG, JPEG, GIF o WebP que existen: una o varias, entre comillas, con los espacios escapados, como `file://`, desde `~` o como las escribe Git Bash (`/c/...`). También de afuera del proyecto. Si una no se puede sumar, entra todo como texto: porque hay algo más que rutas, no existe o tiene claves; y si es demasiado grande o no se puede leer, además lo dice. Las de una carpeta de red (`\\servidor`) quedan siempre como texto, sin mirarlas.

Recién sumadas así, Ctrl+Z cambia la etiqueta por la ruta escrita y otro Ctrl+Z la saca.

En cmd la ruta puede llegar como si la escribieras: en Windows, una que entra entera de golpe se toma por arrastrada. Si la consola la entrega de a partes muy separadas, queda como texto; una escrita a mano no se toca.

Cada una es una etiqueta `[imagen N]` en el texto, donde estaba el cursor, y un renglón sobre la caja con su tamaño y su nombre. La etiqueta se mueve y se borra entera, como una letra: con Retroceso o Suprimir sale también del renglón de arriba y no se envía; Ctrl+Z la trae de vuelta. N es su lugar en el mensaje, así que cambia al sumar o borrar otra, y en ese orden le llegan al modelo. Un mensaje puede ser sólo una etiqueta. Un `[imagen 1]` escrito a mano es texto.

Pueden ir varias, hasta 6 MB por mensaje. Una de más de 2000 px de lado o 3 MB se achica y dice el tamaño que tenía. Se rechaza, diciendo por qué, la de más de 50 megapíxeles, la que no se puede leer y la WebP que pasa el tope. Un archivo de más de 64 MB no se lee. Un comando de nxy (como `/help`) no lleva imágenes.

**Si el modelo no ve imágenes.** Lo dice sobre la caja apenas sumás una, mientras siga ahí. Enter no envía: abre la lista de `/model`, y el texto y las imágenes quedan como estaban, también si la cerrás con Esc. Al elegir uno que las vea, Enter las manda; o sacalas con Retroceso. Si el modelo cambia mientras un mensaje espera su turno, el mensaje vuelve a la caja.

**Nada se pierde.** Un mensaje que no llega a salir, un comando que no existe o un login que falta lo devuelven a la caja con sus imágenes, cada una en su lugar del texto; también al frenar lo que esperaba. Ctrl+R las manda otra vez, y `↑` trae el mensaje con ellas mientras estén en memoria (hasta 64 MB). De una charla retomada no están los datos: un mensaje que llevaba imágenes no se ofrece para reintentar ni con `↑`.

**Ver una antes de enviar.** Ctrl+G abre en el visor de tu sistema la imagen que toca el cursor o, si no toca ninguna, la última de la caja: es la misma que se manda, ya achicada si hizo falta. Si en Windows ningún programa abre ese tipo de archivo, te pregunta con cuál. Se guarda en una carpeta temporal sólo tuya que se borra al salir de la shell (si quedara alguna, se borra pasado un día, la próxima vez que abras una imagen). En Linux hace falta una pantalla (X11 o Wayland) y `xdg-open` (del paquete `xdg-utils`); por SSH no se abre. Si no se puede, dice por qué.

## El aviso

El título de la terminal dice siempre cómo va, con el nombre del proyecto: trabajando, te espera, terminó o falló. Al salir, o mientras la terminal está con el programa de un proveedor, vuelve el título de antes.

Además suena cuando termina un turno, cuando falla y cuando te hace una pregunta, cada uno con su tono, y sólo si hace 10 segundos que no tocás una tecla. Lo que frenaste vos no suena.

| Qué pasó | Clave | De fábrica |
| --- | --- | --- |
| Terminó | `shell.sound_done` | `soft` (suave) |
| Falló | `shell.sound_failed` | `low` (grave) |
| Te espera | `shell.sound_waiting` | `double` (doble) |

Cualquiera de los tres puede ser `soft`, `low` o `double`: `nxy config set shell.sound_done double`. Los segundos sin teclas son `shell.sound_after` (5, 10, 30 o 60). El sonido se apaga con `nxy config set shell.sound false`.

En Linux y macOS sólo está la campana de la terminal: los tonos se distinguen por cuántas veces suena (suave una, doble dos, grave tres). Una terminal que junta las campanas o las tiene apagadas no deja distinguirlos.

**Charla casi llena.** Al llegar el contexto al 80% de lo que falta para resumir (o, si no se sabe, de lo que admite el modelo), lo dice en la charla y, si no estás, suena con el tono de «te espera». Avisa una vez: vuelve a hacerlo sólo si el uso baja de ese porcentaje y lo pasa otra vez. El porcentaje es `shell.context_notice` (70, 80 o 90; 0 lo apaga).

## /config

`/config` abre una ventana con las opciones por grupo, cada una con su valor y de quién es: **tuya**, **de fábrica** o **del proyecto**. Es la misma configuración que `nxy config` (`~/.nxy/config.json`), sin otro archivo, y al guardar no se pierde lo demás que tenga.

| Grupo | Opciones | Cuándo vale el cambio |
| --- | --- | --- |
| Charlas nuevas | modelo, esfuerzo (los que admite ese modelo) e idioma | desde la próxima charla; el idioma, al volver a abrir |
| Sonido | avisar con sonido, los tres tonos y los segundos sin teclas | en el momento |
| Avisos | charla casi llena y versión nueva | en el momento; versión nueva, al volver a abrir |
| Permisos | el modo: Manual, Dinámico, Auto o Yolo. Con Auto dice que gasta más: hace un pedido de más al modelo por cada acción | desde la próxima charla |
| Web | buscar en la web y el buscador: de fábrica **automático**, que pasa a otro si uno falla; con uno fijo no se usa otro. Si la búsqueda falta o quedó incompleta, también instalarla | buscar, al volver a abrir; el buscador, desde la próxima charla |
| Gasto | recortar las salidas largas de los comandos (ver [Salidas largas](#salidas-largas)) | desde el próximo comando |
| Pantalla | animación | en el momento |
| Actualizar | versiones estables o de prueba (sólo en la shell instalada) | en el próximo `/update` |

| Tecla | Qué hace |
| --- | --- |
| `↑↓` | mueve |
| `←→` | cambia el valor |
| `Supr` | vuelve a la de fábrica; en «Buscar en la web», primero retira tu sí |
| `Enter` | en modelo, buscador y modo abre la lista y vuelve a `/config`; en las filas de sonido prueba el tono; en «Instalar la búsqueda» la instala |
| escribir | busca; `Esc` borra la búsqueda |
| `Esc` | cierra |

Instalar la búsqueda usa la misma pantalla que instalar lo que le falta a un proveedor en `/login`: muestra versión, origen, tamaño y carpeta, y pregunta con el no marcado.

Con **del proyecto**, el valor lo pone el `.nxy/config.json` del repo: tu cambio se guarda, pero no se nota ahí. Si tu `config.json` está roto, la ventana lo dice y no lo toca.

## Gasto

El panel dice, junto al proveedor, cuánto va gastando la charla (`gasto $0.75`), y debajo del contexto, qué parte de lo enviado salió de la caché (`86% salió de la caché`). Sin panel, el gasto va en el renglón de arriba o bajo la caja.

| Se ve | Quiere decir |
| --- | --- |
| `gasto $0.75` | Lo que informó el proveedor |
| `gasto ≈ $0.41` | Estimado: el proveedor no dice el costo (`≈ estimado: el proveedor no lo dice`) |
| `gasto al menos $0.41` | A alguna llamada no se le conoce el precio; puede ir junto con `≈` |
| `al menos 86% salió de la caché` | Alguna llamada no informó la caché |

El estimado sale de la tabla de precios de nxy para los modelos de Claude (también por OpenRouter) o, para los demás, del precio que Pi conoce del mismo modelo en otro proveedor. No se calcula para modelos locales o gratis, y si no hay un precio conocido no se muestra nada. Si ningún proveedor informó la caché, tampoco se dice nada de ella.

**Con un plan** (Claude por el puente, o cualquier cuenta con la que Pi entra por suscripción) no se muestra ningún precio, ni en el panel, ni arriba, ni bajo la caja, ni en lo que costó revisar: ahí van los límites.

### Antes y después, medido

Las mismas tareas con guion, mandadas al Pi real con un modelo de mentira, sin y con las dos herramientas nuevas y el recorte. **Se mide el tamaño de lo que se envía, no la respuesta de un modelo real**: no dice cómo decide uno ni cuánto te cobra un proveedor, y no es un ahorro garantizado. Los tokens son estimados (caracteres dividido 4, sin un tokenizador), medidos en Windows, en español y sin `rtk`. La tabla es la salida de `NXY_PI_TREE=1 go test ./internal/host/pi/ -run TestPiSavings -v`.

El texto inicial no cambia (620 tokens antes y después), y es el mismo en todos los pedidos de una charla, también al apagar el recorte o al relanzar Pi. La excepción son las herramientas `grep` y `find` de Pi, que ya seguían a `rg` y `fd`: si los instalás con una charla abierta y Pi se vuelve a abrir, se suman. Las dos herramientas nuevas, `nxy_output` y `nxy_locate`, suman **120 tokens en cada pedido** (de 1229 a 1349 de declaraciones), se usen o no.

| Tarea | Pedidos | Antes | Después | Diferencia | En cada pedido que siga | Para compensar 10 pedidos sin recorte |
| --- | --- | --- | --- | --- | --- | --- |
| Pruebas que pasan (`go test -v`, 83 renglones) | 2 | 4286 | 4144 | -142 | -262 | 5 pedidos |
| Pruebas que pasan (`node --test`, 48 renglones) | 2 | 4090 | 4330 | +240 | +120 | nunca |
| Pruebas que fallan (`go test -v`, 123 renglones) | 2 | 4561 | 4238 | -323 | -443 | 3 pedidos |
| Pruebas que fallan (`node --test`, 113 renglones) | 2 | 4686 | 4926 | +240 | +120 | nunca |
| Pruebas que fallan (`jest --verbose`, 98 renglones) | 2 | 4970 | 4637 | -333 | -453 | 3 pedidos |
| Instalación (`npm install`, 7 renglones) | 2 | 3903 | 4143 | +240 | +120 | nunca |
| Compilación rota (`tsc`, 13 renglones) | 2 | 3948 | 4188 | +240 | +120 | nunca |
| Compilación rota (`cargo build`, 9 renglones) | 2 | 3844 | 4084 | +240 | +120 | nunca |
| Suite grande que pasa (3002 renglones) | 2 | 16576 | 4149 | -12427 | -12547 | 1 pedido |
| Suite grande con 3 fallas en el medio (3006 renglones) | 2 | 16586 | 4316 | -12270 | -12390 | 1 pedido |
| Ubicar código (`grep` y leer / `nxy_locate` y leer) | 3 | 6426 | 6113 | -313 | -215 | 6 pedidos |
| Pide la salida entera (`go test -v` que falla) | 2 → 3 | 4561 | 7330 | +2769 | +384 | nunca |
| Charla corta sin comandos (3 mensajes) | 3 | 5572 | 5932 | +360 | +120 | nunca |

«Antes» y «Después» suman todos los pedidos de la charla. «En cada pedido que siga» es cuánto más (+) o menos (-) pesa cada pedido posterior, porque la salida se vuelve a mandar mientras la charla la recuerde. La última columna es cuántos pedidos más hacen falta para recuperar lo que costaron 10 pedidos anteriores en los que no se recortó nada (1200 tokens).

**Dónde se gana:** en las salidas grandes. «Antes» no es la salida entera: Pi ya corta por su cuenta en 2000 renglones o 50 KB y deja el final, así que en la suite con fallas en el medio el modelo ni siquiera las recibía. Con el recorte llegan, y cada pedido pesa unos 12.000 tokens menos.

**Dónde se pierde:**

- En toda charla sin salidas largas: las herramientas nuevas sólo suman.
- Cuando la salida es corta (`npm install`, `tsc`, `cargo build`, `node --test` que pasa): va entera.
- Cuando recortar ahorraría menos de un cuarto, también va entera: pasa con `node --test` que falla, que repite cada falla al final y donde el detalle es casi todo.
- Cuando el modelo pide la salida entera: la lee dos veces, la recortada y la completa.

**Qué no mide:** si un modelo real pide la salida entera más o menos seguido, ni si usa `nxy_locate` en vez de buscar; el guion lo decide. En «Ubicar código» el resultado depende del proyecto de prueba (13 archivos) y de los 3 lugares que el guion le da a `nxy_locate`, no de los del buscador. Tampoco el precio: con un proveedor que guarda la caché, el texto inicial, las herramientas y lo ya enviado cuestan menos que un token nuevo.

**De dónde salen las salidas:** las dos suites grandes las arma la prueba con el formato de `go test -v`. Las de `go test`, `cargo`, `node --test`, `npm install`, `tsc` y `jest` son reales, capturadas en esta máquina y con la carpeta renombrada. Las que las pruebas usan para `pytest`, Maven, Gradle, `dotnet` y `make` imitan su formato.

## Plan

Con una cuenta de Claude (por el puente, o con `anthropic`), el panel muestra los límites de tu plan: una fila para las 5 horas y otra para la semana, con el porcentaje usado y cuándo se renueva (la hora si es hoy; el día y la hora si no).

Los datos son los que el proveedor manda en las cabeceras de sus respuestas: nxy no hace pedidos de más ni lee tu cuenta. No siempre los manda, así que se muestra el último que llegó, que también vuelve al retomar la charla.

Desde el 80 % la fila se ve en amarillo y sale un aviso, uno solo por ventana hasta que se renueva, también si cambiás de charla o volvés a abrir la shell.

Puede no estar porque:

- todavía no llegó ningún dato;
- el proveedor no lo informa (con una clave, o con otros proveedores);
- la ventana ya se renovó, o el dato es de otro proveedor que el elegido;
- vino incompleto o no tiene sentido;
- la pantalla tiene menos de 120 columnas, y no hay panel.

## La pantalla

En la charla, el renglón de arriba dice dónde estás y quién contesta: la marca (`> NXY_`, con el `>` y el `_` en dorado), el proyecto, la rama y, a la derecha, el modelo, el esfuerzo, el % de contexto usado, el gasto y lo que falta para resumir (o el contexto que queda). Con el panel (desde 120 columnas) arriba van sólo la marca, el proyecto y la rama: el resto lo dice el panel.

Si no entra todo, se saca en este orden:

1. Lo que falta para resumir
2. El gasto
3. El esfuerzo
4. El % de contexto
5. La marca
6. La rama
7. El modelo

El proyecto se corta al final. Los avisos (el modo, si no es Manual, y que la versión es de prueba) no se sacan. Si no hay lugar ni para el modelo, el gasto queda bajo la caja. En una ventana de menos de 10 renglones no hay renglón de arriba.

El perro va en el inicio y en la pregunta de confianza; en la charla, sólo en el panel, y ahí como mucho el mediano: si no entra entero va el chico y, si tampoco, ninguno.

En trabajos de tres pasos o más el agente lleva una lista de tareas. Con el panel se ve debajo de la charla, en la sección Tareas: cuántas van («2 de 4»), las hechas juntas en un renglón (✓), la que está en curso (●) y las que faltan (○); si no entran todas, dice cuántas más hay. Sin panel, mientras trabaja, la línea de la caja dice la tarea en curso y su número («3 de 4»), con el tiempo al final. La lista queda guardada con la charla y vuelve al retomarla; una que ya está toda hecha se va al empezar el turno siguiente.

## Leer

Los pasos siguen a la vista al terminar el turno, cada uno con hasta 3 renglones de lo que dijo y cuántos faltan (si falta uno solo, se muestra ese renglón):

| Paso | Qué queda a la vista |
| --- | --- |
| Comando u otra herramienta | Los últimos 3 renglones de su salida |
| Búsqueda | Los primeros 3 renglones de lo que encontró |
| Lectura | El archivo, sin su contenido; las seguidas van juntas |
| Paso que falló | El final de su error |
| Edición | Mientras el turno sigue, la tarjeta con hasta 20 renglones; al terminar, el título con `+N -N` y hasta 3 renglones cambiados |
| Lo que pensó el modelo | Un renglón con cuánto tardó (mientras piensa, su último renglón) |

### Salidas largas

Cuando un comando que hace ruido (correr pruebas, compilar, instalar dependencias, revisar o formatear código) escribe mucho (más de 60 renglones o unos 6000 bytes), el modelo no lo lee entero: recibe los errores con lo que los rodea y el final, con una marca en cada hueco. El paso dice cuántas líneas eran y cuántas leyó, y debajo muestra hasta 3 de las que más dicen (los primeros errores o, si no hay, las últimas):

```
Corrió  go test ./...          412 líneas, leyó 9   6,0 s
  ok   tienda/carrito   0,9 s
  … 403 líneas más · Ctrl+O
```

`Ctrl+O` muestra la salida entera, también al retomar la charla. El modelo puede pedirla, entera o algunos renglones, con su herramienta `nxy_output`, sin volver a correr el comando.

**Lo que nunca se saca:** ningún renglón de error ni el código de salida. Un error que se repite con los mismos renglones alrededor va una vez, con cuántas veces salió; si algo cambia (el valor, el archivo, el renglón) van todos. De los primeros 20 errores queda lo que los rodea; de los siguientes, lo que tienen indentado debajo.

**Cuáles se recortan:** sólo los comandos que se sabe que hacen ruido, también con `npx`, `npm run test` o `build`, `make`, `./gradlew`, `./mvnw`, `python -m pytest`, con `cd x &&` o con variables adelante. Entre ellos `go test`, `build` y `vet`; `cargo test`, `build` y `clippy`; `npm install` y `test`; `jest`, `vitest`, `pytest`, `tsc`, `eslint`, `ruff`, `dotnet build`, Maven y Gradle.

**Lo que va entero:**

- Cualquier comando que no esté entre esos: `docker ps`, `kubectl get`, `node script.js`, `python informe.py`, `go run`.
- Lo que informa o muestra aunque el programa sea conocido: `go list`, `npm ls`, `cargo metadata`, `cargo run`, `tsc --showConfig`.
- Lo que se pidió para leer: `cat`, `sed`, `grep`, `ls`, `git diff`, `git log` y parecidos. En un comando compuesto o con tubería, alcanza con que una parte sea de estas, o desconocida.
- Un comando que falló sin ningún renglón que se reconozca como error.
- Una salida que recortada ahorraría menos de un cuarto. Si Pi ya la había cortado, le llega entera igual.

Si aun recortada pasa los 100 KB, le llegan el principio y el final, con la cuenta de los renglones que faltan en el medio: el primer error suele ser la causa de los demás. El resto lo pide con `nxy_output`.

Se apaga en `/config` («Recortar salidas largas») o con `nxy config set shell.trim false` (o con `--repo`, sólo en ese repo), y vale desde el comando siguiente.

### Ubicar código

El modelo tiene la herramienta `nxy_locate`: con una pregunta o el nombre de un símbolo recibe pocos lugares (archivo, línea y qué hay), sin leer medio repo. El paso dice qué buscó, cuántos encontró y los primeros; `Ctrl+O` muestra el resto:

```
Ubicó   dónde se calcula el total                3 lugares   0,1 s
  carrito/total.go:41       func (c *Carrito) Total
  carrito/envio.go:12       func Envio
  carrito/total_test.go:8   TestTotal
```

Corre sin preguntar en los cuatro modos, como una lectura. Sólo busca dentro de la carpeta de la charla y nunca muestra nada de los [archivos con claves](#modos). Anda sin instalar nada; si están `rg` o codegraph, los usa (ver [Buscar sin leer medio repo](buscar.md#en-nxy-shell)). Su índice queda en `~/.nxy/shell/index/`, no en tu proyecto; borrarlo sólo hace que se arme de nuevo.

### La web

Cada búsqueda y cada página leída es un paso con su renglón:

```
Buscó en la web  go context WithCancelCause            Exa   5 páginas   0,4 s
  pkg.go.dev/context    context package - Go Packages
  go.dev/blog/context   Go Concurrency Patterns: Context
  y 3 más

Leyó    pkg.go.dev/context                                  parte 1 de 4   0,6 s
Leyó    go.dev/blog/context                                                0,3 s
```

La búsqueda dice qué se buscó, con qué buscador, cuántas páginas encontró y las dos primeras con su título. La lectura dice la dirección y, si la página es larga, qué parte; si se pidieron varias de una vez, cuántas y las dos primeras. Lo que dice una página es para el modelo y no se muestra.

Cuando no se puede, el paso lo dice y el turno sigue:

| Dice | Por qué |
| --- | --- |
| es de tu red: no se abre | La dirección es de esta PC o de tu red local |
| sin conexión | No se llegó al buscador |
| Exa llegó a su límite gratis | El buscador no toma más búsquedas por ahora; debajo dice qué hacer: probar más tarde o sumar la clave de otro |
| falló | Cualquier otro caso, con el final del error debajo |

**Ctrl+O** abre todo lo largo de la charla, entero, y lo vuelve a plegar. **Ctrl+T** hace lo mismo con lo que pensó. Las dos sirven también con un permiso a la vista y en una charla retomada.

Si al terminar el turno estás leyendo más arriba o marcando con el mouse, las ediciones se achican recién cuando volvés al final.

## Buscar en la web

El modelo puede buscar en la web y leer páginas y PDF con cualquier proveedor, también Claude por el puente. Lo hace con pi-web-access (MIT), que nxy instala aparte junto con Pi, en una versión fija; anda sin clave, con Exa. Cómo se ve cada paso está en [La web](#la-web), y qué se pregunta y qué queda siempre bloqueado, en [Contestar](#contestar).

**Qué sale de tu PC.** Lo que se busca va al buscador, y cada dirección que se lee, a ese sitio. Con Exa sin clave, Exa puede usar la búsqueda para mejorar su servicio. Algunos buscadores contestan con un modelo, y entonces la búsqueda también le llega a ese proveedor.

**El sí es uno solo.** Queda en `~/.nxy/shell/web.json`. Si ya habías dicho que sí a un buscador, ves la pregunta nueva una vez. Para retirarlo y que vuelva a preguntar, borrá ese archivo.

**Automático (de fábrica): si un buscador falla o llega a su límite, se usa otro.** Lo decide pi-web-access, sin preguntar, y el paso dice cuál contestó. Sin elegir ninguno prueba en su orden automático; con `searchRouting` en `web-search.json`, en el tuyo y sólo por los motivos de `fallbackOn`. Lo que se pierde: no controlás de antemano a quién le llega cada búsqueda; puede ser cualquiera de los que tienen clave o cuenta, o uno que no la pide. El modelo no elige el buscador, ni su modelo: lo que pida se quita.

**Fijo: va sólo a ese.** `nxy config set shell.searcher brave` ([configuración](configuracion.md)) hace que cada búsqueda vaya a ese buscador y a ningún otro; si falla, falla, y tanto la pregunta como el paso dicen que está fijo. Vale desde la próxima charla o apertura y sólo sale de tu configuración: un repo no lo puede elegir. `nxy config set shell.searcher auto` vuelve al automático. También se elige en [`/config`](#config), en Web, donde además se apaga la búsqueda, se retira tu sí con `Supr` y se instala si falta. En automático, un `provider` con un solo nombre en `web-search.json` también lo deja fijo, y se avisa igual.

**Usar otro buscador.** La extensión queda entera, con todos sus buscadores. Elegís uno con `shell.searcher`, o con `provider` en `web-search.json`, en la carpeta de tu Pi (`~/.pi/agent/`), y ponés su clave en su variable de entorno (`BRAVE_API_KEY`, `TAVILY_API_KEY`, `PERPLEXITY_API_KEY`, etc.) o en ese archivo, según el [README de pi-web-access](https://github.com/nicobailon/pi-web-access#readme). nxy no muestra las claves ni se las da al modelo, y `web-search.json` queda bloqueado para él como los demás archivos con claves. El paso dice qué buscador se usó.

**La página para revisar resultados** está apagada de fábrica. Se prende como en la extensión, con `"workflow": "summary-review"` en `web-search.json` (o con `/curator on` en tu Pi, si tiene pi-web-access): en cada búsqueda se abre en el navegador, el turno espera a que la contestes, ahí podés cambiar de buscador y el paso puede no listar las páginas. Se apaga sacando esa línea, poniendo `"workflow": "none"` o con `/curator off`. El modelo no la puede prender. Sin una terminal no se abre nunca, aunque la tengas prendida: no habría quién la conteste.

**Videos y cuentas.** YouTube y los videos de tu PC se leen según las claves o cuentas que tengas, como explica su README; para sacar cuadros hacen falta además `ffmpeg` y, con YouTube, `yt-dlp`.

**Cookies del navegador.** Están apagadas, y nxy no las prende. Si querés que la extensión use tu sesión del navegador, lo ponés vos con `allowBrowserCookies` en `web-search.json`.

**Límites.** Una página larga llega por partes. Sin red, o si el buscador llegó a su límite, el paso lo dice y la charla sigue. Si la extensión falta o no carga, la shell anda igual y lo avisa; `nxy shell --check` la instala, o la reinstala si no carga. Que una página no te lleve a tu red por una redirección lo controla la extensión: si en `web-search.json` ponés `ssrf.allowRanges` o `ssrf.trustEnvProxy`, ese control se afloja.

**Apagarla.** `nxy config set shell.web false` ([configuración](configuracion.md)): la charla no tiene sus herramientas, tampoco si tu Pi ya la trae.

**Dónde queda.** La extensión, en `~/.nxy/shell/tools/web-access/`; las páginas que guarda, en `~/.nxy/shell/web-cache/`; el texto que saca de un PDF, en la carpeta temporal del sistema (`pi-web-pdf`). nxy no escribe en tu `~/.pi`. Si tu Pi ya tiene pi-web-access, se usa la tuya, que guarda sus cosas donde siempre.

## La memoria del proyecto

`/memory` muestra lo que nxy recuerda, en una ventana como la de las listas (en el inicio, debajo de la marca), con el buscador y las teclas adentro. La ventana es tan alta como la sección más larga, así no cambia al pasar de una a otra ni al buscar. `/help` se abre igual, en dos columnas (la tecla o el comando y qué hace) y por grupos, primero los comandos, y si no entra se recorre con `↑↓`, la rueda, RePág y AvPág. Las tres secciones: **Reglas** (las del proyecto), **De todos tus proyectos** y **Aprendizajes**. La sección elegida queda subrayada (sin color, además entre corchetes) y debajo un renglón dice qué es:

| Sección | Qué tiene |
| --- | --- |
| Reglas | Lo que nxy respeta siempre en este proyecto |
| De todos tus proyectos | Lo que vale en todos tus proyectos |
| Aprendizajes | Lo que fue averiguando de este proyecto |

El elemento elegido se ve abierto: la pregunta que responde una regla, dónde vale, sus archivos y cuántas veces se usó o apareció. `/memory texto` abre ya buscando ese texto.

En una ventana baja se sacan primero los renglones vacíos entre elementos, después el de abajo de la explicación y el subrayado, y recién entonces la lista se recorre. En una ventana normal una lista larga conserva el aire. Si las tres secciones no entran en un renglón, no hay subrayado.

| Tecla | Qué hace |
| --- | --- |
| `↑` `↓` | Mueve la elección |
| `←` `→` | Cambia de sección |
| `/` | Busca por palabras, sin distinguir mayúsculas ni acentos; Enter deja de escribir y Esc quita la búsqueda |
| `B` o Supr | Pregunta antes de borrar, con dos opciones dentro de la ventana, en el lugar del buscador: «No», marcada, y «Sí, borrarla». `↑↓` eligen, Enter confirma y Esc es no; no hay letra que confirme. En inglés se pide con `D`. Mientras se busca, sólo Supr |
| Esc | Cierra la ventana |

Borrar vale para las charlas nuevas: la que está abierta sigue teniendo lo que sabía al empezar. Si llega una pregunta o un permiso, la vista se cierra.

## Buscar y saltar entre mensajes

**Ctrl+F** busca en toda la charla, también en lo plegado y en lo anterior que no se muestra al retomar, sin distinguir mayúsculas ni acentos (la ñ es una letra aparte). Empieza por lo último, marca todo lo hallado (distinto lo actual) y dice cuál es, por ejemplo «3 de 12».

| Tecla | Qué hace |
| --- | --- |
| `↑` o Enter | Va a lo anterior |
| `↓` | Va a lo siguiente |
| Esc | Cierra la búsqueda y la charla queda ahí. No frena lo que está haciendo |

Si lo hallado está plegado, se abre. Una pregunta o un permiso cierran la búsqueda, y lo que tenías escrito en la caja sigue ahí. Con Ctrl+F para buscar, el cursor se mueve a la derecha con `→`.

**Ctrl o Alt con `↑↓`** lleva al mensaje tuyo anterior o siguiente; después del último vuelve al final.

## Resumir la charla

`/compact` resume la charla para liberar contexto; con `/compact cuidá los nombres` el resumen tiene en cuenta eso. Lo que ya estaba sigue en pantalla y queda un renglón que dice que se resumió; Ctrl+O muestra lo resumido.

Mientras resume, la caja dice «Resumiendo la charla» con cuánto lleva; lo que escribas espera a que termine y Esc lo frena y lo devuelve a la caja. Con un turno en curso no corre: esperá a que termine o frenalo antes. Si falla, el motivo se dice una vez.

## Sacarla

1. Borrá la carpeta `~/.nxy/shell` (`%USERPROFILE%\.nxy\shell` en Windows).
2. Sacala del PATH. En Windows, quitá `%USERPROFILE%\.nxy\shell\bin` de las variables de entorno de tu usuario. En Linux y macOS, borrá los renglones que terminan en `# nxy shell` de `~/.profile`, `~/.bashrc`, `~/.zshrc`, `~/.bash_profile` y `~/.bash_login`, y el archivo `~/.config/fish/conf.d/nxy-shell.fish`.

Lo que instaló nxy de Node, Pi y el puente está en `~/.nxy/shell/tools`, así que se va con esa carpeta. Para sacar sólo eso, borrá `~/.nxy/shell/tools`: la próxima vez vuelve a preguntar.

El plugin de Claude Code, en `~/.nxy/bin`, y tus datos en `~/.nxy` quedan como están.

## Los canales

| Canal | Qué ofrece |
| --- | --- |
| `stable` (por defecto) | Sólo versiones finales (`X.Y.Z`) |
| `beta` | La más alta de todas: betas (`X.Y.Z-beta.N`), candidatas (`X.Y.Z-rc.N`) y finales |

El canal se elige con `nxy update --channel beta` y se vuelve con `nxy update --channel stable`, que ofrece la última estable aunque sea menor que la beta que tenés. Se guarda en tu carpeta de usuario: un repo no lo cambia. En la shell también se elige en [`/config`](#config), en Versiones (estables o de prueba). Si todavía no hay ninguna estable de la shell, el canal queda en `stable` y seguís con la beta hasta que salga una.

## `nxy update`

1. Muestra tu versión y canal, la que se puede instalar y qué cambia. Si una versión salió sin notas, muestra el enlace a su release.
2. Pregunta con dos opciones, «No» marcada y «Sí, instalarla»; las notas largas se recorren con la rueda, RePág y AvPág. `↑↓` eligen, Enter confirma, Esc es no y Ctrl+C sale sin cambiar nada. Con la entrada por un pipe pregunta `¿La instalo? [s/N]` y sólo `s`, `sí`, `y` o `yes` aceptan.
3. Baja el programa, comprueba la suma y que arranca, y guarda la que tenías como anterior.
4. La nueva se usa la próxima vez que abras `nxy shell`.

El canal que pidas se guarda si aceptás, o si no hay nada que bajar. Si decís que no, o algo falla, todo queda como estaba. Las opciones: `--channel stable|beta`, `--back` y `--lang es|en`.

## `/update` en la shell

Escribir `/update` hace lo mismo sin salir de la charla, en tu canal guardado (el canal se cambia sólo con `nxy update --channel`). Muestra la versión y qué cambia en una ventana sobre la charla (en el inicio, debajo de la marca), y en la misma ventana, debajo, pregunta con dos opciones, «No» marcada y «Sí, instalarla»: las notas se recorren con la rueda, RePág y AvPág, `↑↓` y Enter eligen, y Esc o «No» cierran todo sin cambiar nada. Enter solo es no. La pregunta de instalar lo que le falta a un proveedor, en `/login`, se ve igual.

La descarga corre aparte: podés seguir conversando y salir cuando quieras (salir la cancela y todo queda como estaba). Sólo hay una a la vez, y al terminar la charla dice que la nueva se usa al volver a abrir y cómo volver atrás. `/update` anda aunque el aviso de abajo esté apagado. En una copia que no es la de la shell instalada muestra el renglón para instalarla.

## El aviso de versión nueva

Después de dibujar la pantalla, la shell instalada mira en segundo plano si tu canal tiene una versión mayor que la que usás, como mucho una vez por día. Si la hay, lo dice en un renglón (`Hay 3.1.0: /update`), que se va al mandar un mensaje; nunca instala ni interrumpe, y sin internet no dice nada. Anota el día, el canal y lo hallado en `~/.nxy/shell/news.json`.

Para apagarlo: `nxy config set shell.updates false` (o con `--repo`, sólo en ese repo). `nxy update` sigue andando.

Mientras hay trabajo una luz recorre la correa y la línea de la caja. Para que nada se mueva: `nxy config set shell.animation false`.

Con una beta o una candidata en uso, la pantalla lo dice siempre (`prueba 3.1.0-beta.1`): es una versión de prueba, y se deja con `nxy update --channel stable` o con `nxy update --back`.

## El aviso del plugin atrasado

Si además usás el plugin de Claude Code y su memoria tiene un formato más viejo que el de la shell, la shell instalada lo dice en la charla, con las dos versiones y los dos comandos para actualizarlo (después hay que reiniciar Claude Code). Sale sólo cuando ya hay una versión estable publicada que lo resuelve, una sola vez por versión, y no se guarda en la charla. No actualiza ni convierte nada.

Para saberlo lee, sin escribirlos, `plugins/installed_plugins.json` y `plugins/known_marketplaces.json` de `~/.claude` (o de `CLAUDE_CONFIG_DIR`), y mira qué versiones hay en `~/.nxy/bin`. Si el marketplace no es `mananos/nxy.dev` de GitHub, o algo no se puede leer, no avisa. Usa la misma consulta diaria que el aviso de versión nueva, y se apaga igual: `nxy config set shell.updates false`.

## Volver a la anterior

`nxy update --back` vuelve a la versión anterior. No usa la red ni el plugin, y anda aunque la versión en uso esté rota: el lanzador corre la anterior.

## Si se corta

Una descarga cortada, o que no coincide con la suma del release, deja la versión en uso y la anterior como estaban. Si la versión elegida falta o no arranca, el lanzador abre la anterior y lo dice; `nxy update` la reemplaza.

## Qué se consulta

Sólo las versiones publicadas en GitHub (`https://api.github.com`), y de ahí se bajan el programa y sus sumas. No se mandan datos ni credenciales. La suma viene del mismo release que el programa: detecta una descarga dañada, no un release alterado.

## Dónde quedan las versiones

| Carpeta o archivo | Qué tiene |
| --- | --- |
| `~/.nxy/shell/<versión>/` | El programa de esa versión. Se conservan la que está en uso y la anterior |
| `~/.nxy/shell/state` | El canal, la versión en uso y la anterior |
| `~/.nxy/shell/news.json` | Cuándo se miró por última vez si había una versión nueva, cuál, y de cuál ya se avisó por el plugin |
| `~/.nxy/shell/trust.json` | En qué carpetas dijiste que confiás y en cuáles no |
| `~/.nxy/shell/bin/` | El lanzador, que no cambia al actualizar |
| `~/.nxy/shell/tools/<programa>/<versión>/` | El Node, el Pi y el puente de Claude que instaló nxy |

La copia del plugin, o una que compilaste vos, no consulta ni se actualiza: `nxy update` muestra el renglón para instalar la shell. Si la shell está instalada, `nxy update` desde la copia del plugin actualiza la shell.

## Relacionados

- [Configuración](configuracion.md) · [Mensajes de nxy](mensajes.md)
