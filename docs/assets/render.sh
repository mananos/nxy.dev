#!/bin/sh
# Regenera los visuales de la documentacion: la portada y los diagramas (HTML de docs/assets/ -> PNG con Chromium).
#
#   sh docs/assets/render.sh [--dry-run] [todo|portada|diagramas] [nombres...]
#
# Sin nombres regenera todo el grupo; con nombres, solo esos (un diagrama que cambia no reescribe los
# otros en el historial de git). Todo corre en Docker: nunca baja ni construye una imagen por su cuenta.
# Si falta, imprime el comando exacto y sale con 2.
# Hay un equivalente para Windows PowerShell en docs/assets/render.ps1.

IMAGE="nxy-docs:1"
IMAGE_SIZE="unos 700 MB en disco (node, chromium, fuentes y puppeteer-core)"
IMAGE_BUILD="docker build -t nxy-docs:1 docs/assets/docker"

DRY=0
if [ "$1" = "--dry-run" ]; then
	DRY=1
	shift
fi
GROUP="${1:-todo}"
[ $# -gt 0 ] && shift
NAMES="$*"

case "$GROUP" in
todo | portada | diagramas) ;;
*)
	echo "Grupo desconocido: $GROUP. Opciones: todo, portada, diagramas." >&2
	exit 1
	;;
esac

# Raiz del repo a partir de la ubicacion del script, sin depender del cwd.
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$SCRIPT_DIR/../.." && pwd)
cd "$ROOT" || exit 1

# Git Bash en Windows: sin esto reescribe las rutas de docker; el montaje usa la ruta de Windows.
MOUNT="$ROOT"
case "$(uname -s)" in
MINGW* | MSYS*)
	export MSYS_NO_PATHCONV=1
	MOUNT=$(pwd -W)
	;;
esac

# Lista de lo que existe en disco (un nombre por linea).
list_names() { # dir ext
	for f in "$1"/*."$2"; do
		[ -e "$f" ] || continue
		basename "$f" ".$2"
	done
}
DIAGRAMS=$(list_names docs/assets/diagrams html)

# Valida los nombres pedidos contra lo que existe para el grupo.
case "$GROUP" in
portada) VALID="banner" ;;
diagramas) VALID="$DIAGRAMS" ;;
*) VALID=$(printf 'banner\n%s\n' "$DIAGRAMS") ;;
esac
for n in $NAMES; do
	if ! printf '%s\n' "$VALID" | grep -qx "$n"; then
		echo "No existe '$n' en el grupo $GROUP. Nombres validos:" >&2
		printf '%s\n' "$VALID" | grep -v '^$' | sed 's/^/  /' >&2
		exit 1
	fi
done

wanted() { # nombre -> 0 si hay que regenerarlo
	[ -z "$NAMES" ] && return 0
	for n in $NAMES; do [ "$n" = "$1" ] && return 0; done
	return 1
}

run() { # imprime el comando; lo ejecuta salvo en --dry-run
	echo "+ $*"
	[ "$DRY" = 1 ] && return 0
	"$@"
}

check_docker() {
	[ "$DRY" = 1 ] && return 0
	if ! docker info >/dev/null 2>&1; then
		echo "Docker no responde: abrí Docker Desktop (o iniciá el servicio docker) y volvé a correr este comando." >&2
		exit 2
	fi
}

need_image() { # imagen tamano comando-para-conseguirla
	[ "$DRY" = 1 ] && return 0
	if ! docker image inspect "$1" >/dev/null 2>&1; then
		echo "Falta la imagen $1 (pesa $2). Este script no la baja solo; conseguila con:" >&2
		echo "  $3" >&2
		exit 2
	fi
}

step_portada() {
	echo "== Portada =="
	wanted banner || return 0
	check_docker
	need_image "$IMAGE" "$IMAGE_SIZE" "$IMAGE_BUILD"
	run docker run --rm --shm-size=1g -v "$MOUNT:/work" -w /work "$IMAGE" node docs/assets/brand/captura.cjs banner || exit 1
}

step_diagramas() {
	echo "== Diagramas (HTML -> PNG) =="
	if [ -z "$DIAGRAMS" ]; then
		echo "No hay diagramas en docs/assets/diagrams/*.html: nada que dibujar."
		return 0
	fi
	WANTED=""
	for n in $DIAGRAMS; do
		wanted "$n" && WANTED="$WANTED $n"
	done
	[ -z "$WANTED" ] && return 0
	check_docker
	need_image "$IMAGE" "$IMAGE_SIZE" "$IMAGE_BUILD"
	# shellcheck disable=SC2086
	run docker run --rm --shm-size=1g -v "$MOUNT:/work" -w /work "$IMAGE" node docs/assets/brand/captura.cjs diagrama $WANTED || exit 1
}

case "$GROUP" in
todo)
	step_portada
	step_diagramas
	;;
portada) step_portada ;;
diagramas) step_diagramas ;;
esac
