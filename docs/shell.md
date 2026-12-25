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

Al abrir, `nxy shell` busca Node (22.19 o más nuevo) y Pi (1.10.0 o más nuevo). Si tenés los que sirven, usa los tuyos, no muestra nada y no tarda más. Si falta alguno, o es viejo, muestra qué está, qué falta y qué instalaría (versión, de dónde, tamaño aproximado y carpeta) y pregunta `¿Instalo? [s/N]`. Antes de que contestes no baja ni escribe nada.

| Qué | Versión | De dónde | Carpeta | Tamaño aproximado |
| --- | --- | --- | --- | --- |
| Node | 24.24.0 | <https://nodejs.org/dist>, con la suma comprobada | `~/.nxy/shell/tools/node/24.24.0` | 50 MB |
| Pi | 1.11.0 | <https://registry.npmjs.org>, con el npm de ese Node y sin correr scripts de instalación | `~/.nxy/shell/tools/pi/1.11.0` | 150 MB |

Para instalar Pi hace falta el Node de nxy, así que se baja aunque tengas uno que sirva para correrlo. Sólo `s`, `sí`, `y` o `yes` instalan; después se abre la shell y, si no hay ningún proveedor listo, la lista para elegir uno y entrar. Tu Node, tu Pi, tu PATH, tu npm global y `~/.pi` quedan como están.

Si una descarga se corta, la suma no coincide, npm falla o apretás Ctrl+C, no queda nada a medias, lo que ya estaba completo se conserva y volver a abrir reintenta.

Sin una terminal (con el mensaje por la entrada) no pregunta ni instala: termina con 1, dice qué falta y que corras `nxy shell --check`.

Con un Pi entre 1.10.0 y 1.11.0 la shell abre y avisa las dos versiones y cómo actualizarlo.

### A mano

Si decís que no:

- Node 22.19 o más nuevo, desde <https://nodejs.org> (en Windows: `winget install OpenJS.NodeJS.LTS`).
- Pi: `npm i -g @earendil-works/pi-coding-agent@1.11.0`.

### Revisar cuando quieras

`nxy shell --check` muestra Node, Pi, el puente de Claude si se usa o quedó incompleto y el proveedor, ofrece lo que falta (también reparar el puente y actualizar el Pi que instaló nxy) y termina con 0 si está todo y con 1 si falta algo. No abre la shell ni guarda ninguna charla.

## Escribir

| Para | Qué hacer |
| --- | --- |
| Elegir un comando | Escribí `/`: aparece la lista con su descripción y se achica con cada letra, aunque no sean seguidas. También completa modelos, esfuerzos, charlas y proveedores |
| Nombrar un archivo del proyecto | Escribí `@` y parte de su nombre. La ruta queda escrita en el mensaje; los archivos con claves no se ofrecen |
| Moverte en la lista | `↑↓` eligen, Tab completa, Enter usa y Esc cierra |
| Decirle algo mientras trabaja | Enter se lo dice ahora, dentro del turno en curso |
| Dejarlo para después | Ctrl+Q lo manda cuando termine. En reposo, Enter y Ctrl+Q envían igual |
| Recuperar lo que espera | Esc frena y devuelve a la caja, en orden, lo que todavía no se usó |
| Reintentar lo que falló | Si el último turno falló, Ctrl+R manda otra vez tu último mensaje, una sola vez y sin tocar lo que estés escribiendo. Un mensaje que no llegó a salir vuelve a la caja y se manda con Enter |
| Otro renglón sin enviar | Shift+Enter donde la terminal lo distinga; en todas, Ctrl+J, Alt+Enter o `\` al final y Enter |
| Deshacer | Ctrl+Z o Ctrl+_ |
| Borrar lo escrito | Ctrl+C. Con la caja vacía, dos veces sale |
| Volver a un mensaje anterior | `↑` con el cursor en el primer renglón: recorre los últimos 100 del proyecto, también los de antes de cerrar |

Un pegado grande (más de 10 renglones o 1000 letras) se ve resumido en la caja y se manda entero. La caja crece hasta un tope y después se recorre.

**Shift+Enter** anda en cmd, en Windows Terminal, en Git Bash y en las terminales de Linux que distinguen las teclas con Shift (por ejemplo kitty, WezTerm, foot o xterm). En cmd y Windows Terminal, si la consola no dice junto con el Enter que Shift está apretado, nxy se lo pregunta al teclado. Donde Shift+Enter envía el mensaje (GNOME Terminal, por ejemplo), usá Ctrl+J. En Windows conviene usar Windows Terminal.

La animación de mientras trabaja se apaga con `nxy config set shell.animation false`; con `NO_COLOR` tampoco hay.

## El aviso

El título de la terminal dice siempre cómo va, con el nombre del proyecto: trabajando, te espera, terminó o falló. Al salir, o mientras la terminal está con el programa de un proveedor, vuelve el título de antes.

Además suena una vez cuando termina un turno o te hace una pregunta, sólo si hace 10 segundos que no tocás una tecla: un tono bajo y corto en Windows y la campana de la terminal en el resto. Lo que frenaste vos no suena. Se apaga con `nxy config set shell.sound false`.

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

**Ctrl+O** abre todo lo largo de la charla, entero, y lo vuelve a plegar. **Ctrl+T** hace lo mismo con lo que pensó. Las dos sirven también con un permiso a la vista y en una charla retomada.

Si al terminar el turno estás leyendo más arriba o marcando con el mouse, las ediciones se achican recién cuando volvés al final.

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

El canal se elige con `nxy update --channel beta` y se vuelve con `nxy update --channel stable`, que ofrece la última estable aunque sea menor que la beta que tenés. Se guarda en tu carpeta de usuario: un repo no lo cambia. Si todavía no hay ninguna estable de la shell, el canal queda en `stable` y seguís con la beta hasta que salga una.

## `nxy update`

1. Muestra tu versión y canal, la que se puede instalar y qué cambia. Si una versión salió sin notas, muestra el enlace a su release.
2. Pregunta. Sólo `s`, `sí`, `y` o `yes` aceptan; Enter solo es no.
3. Baja el programa, comprueba la suma y que arranca, y guarda la que tenías como anterior.
4. La nueva se usa la próxima vez que abras `nxy shell`.

El canal que pidas se guarda si aceptás, o si no hay nada que bajar. Si decís que no, o algo falla, todo queda como estaba. Las opciones: `--channel stable|beta`, `--back` y `--lang es|en`.

## `/update` en la shell

Escribir `/update` hace lo mismo sin salir de la charla, en tu canal guardado (el canal se cambia sólo con `nxy update --channel`). Muestra la versión y qué cambia en el lugar de la charla, y pregunta sí o no en la caja: las notas se recorren con la rueda, RePág y AvPág, `↑↓` y Enter eligen, y Esc o «No» cierran las dos sin cambiar nada. Enter solo es no.

La descarga corre aparte: podés seguir conversando y salir cuando quieras (salir la cancela y todo queda como estaba). Sólo hay una a la vez, y al terminar la charla dice que la nueva se usa al volver a abrir y cómo volver atrás. `/update` anda aunque el aviso de abajo esté apagado. En una copia que no es la de la shell instalada muestra el renglón para instalarla.

## El aviso de versión nueva

Después de dibujar la pantalla, la shell instalada mira en segundo plano si tu canal tiene una versión mayor que la que usás, como mucho una vez por día. Si la hay, lo dice en un renglón (`Hay 3.1.0: /update`), que se va al mandar un mensaje; nunca instala ni interrumpe, y sin internet no dice nada. Anota el día, el canal y lo hallado en `~/.nxy/shell/news.json`.

Para apagarlo: `nxy config set shell.updates false` (o con `--repo`, sólo en ese repo). `nxy update` sigue andando.

Mientras hay trabajo una luz recorre la correa y la línea de la caja. Para que nada se mueva: `nxy config set shell.animation false`.

Con una beta o una candidata en uso, la pantalla lo dice siempre (`prueba 3.1.0-beta.1`): es una versión de prueba, y se deja con `nxy update --channel stable` o con `nxy update --back`.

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
| `~/.nxy/shell/news.json` | Cuándo se miró por última vez si había una versión nueva, y cuál |
| `~/.nxy/shell/bin/` | El lanzador, que no cambia al actualizar |
| `~/.nxy/shell/tools/<programa>/<versión>/` | El Node, el Pi y el puente de Claude que instaló nxy |

La copia del plugin, o una que compilaste vos, no consulta ni se actualiza: `nxy update` muestra el renglón para instalar la shell. Si la shell está instalada, `nxy update` desde la copia del plugin actualiza la shell.

## Relacionados

- [Configuración](configuracion.md) · [Mensajes de nxy](mensajes.md)
