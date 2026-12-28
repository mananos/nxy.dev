#!/bin/sh
# nxy: lanzador de la shell instalada (Linux, macOS y Git Bash). Se instala como
# nxy; lo escribe el instalador y no cambia al actualizar. Lee ../state y corre
# la version en uso.
unset NXY_SHELL_FAILED
dir=$(cd "$(dirname "$0")/.." && pwd) || exit 1

# Los demas comandos son del plugin, si esta.
case "${1-}" in
  ''|shell|update|config|doctor|version) ;;
  *)
    plugin=$(dirname "$dir")/bin/nxy.cmd
    [ -f "$plugin" ] && exec sh "$plugin" "$@"
    ;;
esac

cur=
prev=
if [ -f "$dir/state" ]; then
  while IFS='=' read -r key value; do
    case $key in
      current) cur=$value ;;
      previous) prev=$value ;;
    esac
  done < "$dir/state"
fi

# Una version arranca si contesta version.
starts() {
  [ -n "$1" ] && out=$("$dir/$1/nxy" version </dev/null 2>/dev/null) && [ -n "$out" ]
}

back=
if [ "${1-}" = update ]; then
  for arg in "$@"; do
    [ "$arg" = --back ] && back=1
  done
fi

# Con update --back va primero la anterior.
run=
if [ -n "$back" ] && starts "$prev"; then
  run=$prev
elif starts "$cur"; then
  run=$cur
elif starts "$prev"; then
  run=$prev
fi

if [ -z "$run" ]; then
  echo '{none}' >&2
  echo 'curl -fsSL https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.sh | sh' >&2
  exit 1
fi
if [ -z "$back" ] && [ -n "$cur" ] && [ "$run" != "$cur" ]; then
  NXY_SHELL_FAILED=$cur
  export NXY_SHELL_FAILED
fi
exec "$dir/$run/nxy" "$@"
