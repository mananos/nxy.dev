#!/bin/sh
# Installs the shell of nxy on Linux, macOS and Git Bash:
#   curl -fsSL https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.sh | sh
# For the beta: ... | sh -s -- beta
# It downloads the binary of the release, checks its sum and lets it install
# itself. All of it is inside braces: a script cut on the way runs nothing.
{

# The same texts as the catalog of nxy, which is not here yet.
nxy_text() {
  case "$lang:$1" in
    es:install.system) echo 'Este sistema ({system}) no tiene una versión de nxy.' ;;
    es:install.tools) echo 'Hacen falta curl, y sha256sum o shasum, y no están.' ;;
    es:install.channel) echo '{channel} no es una opción: usá stable o beta' ;;
    es:install.offline) echo 'No pude consultar las versiones en GitHub: revisá la conexión y probá de nuevo.' ;;
    es:install.none) echo 'Todavía no hay ninguna versión de la shell para este sistema.' ;;
    es:install.no_stable) echo 'Todavía no hay una versión estable de la shell. Para instalar la beta, corré:' ;;
    es:install.downloading) echo 'Bajando nxy {version}...' ;;
    es:install.cut) echo 'La descarga no se completó. No se cambió nada.' ;;
    es:install.sum) echo 'No pude comprobar la suma de la descarga: no coincide o no se publicó. No se cambió nada.' ;;
    es:install.run) echo 'El programa bajado no arranca. No se cambió nada.' ;;
    en:install.system) echo 'nxy has no version for this system ({system}).' ;;
    en:install.tools) echo 'curl, and sha256sum or shasum, are needed and missing.' ;;
    en:install.channel) echo '{channel} is not an option: use stable or beta' ;;
    en:install.offline) echo 'Could not ask GitHub for the versions: check the connection and try again.' ;;
    en:install.none) echo 'There is no version of the shell for this system yet.' ;;
    en:install.no_stable) echo 'There is no stable version of the shell yet. To install the beta, run:' ;;
    en:install.downloading) echo 'Downloading nxy {version}...' ;;
    en:install.cut) echo 'The download did not complete. Nothing was changed.' ;;
    en:install.sum) echo 'Could not check the checksum of the download: it does not match or was not published. Nothing was changed.' ;;
    en:install.run) echo 'The downloaded program does not start. Nothing was changed.' ;;
  esac
}

# nxy_say KEY [VALUE]: VALUE takes the place of the {name} of the text.
nxy_say() {
  text=$(nxy_text "$1")
  case $text in
    *'{'*'}'*) text=${text%%\{*}${2-}${text#*\}} ;;
  esac
  printf '%s\n' "$text"
}

nxy_fail() {
  nxy_say "$@" >&2
  return 1
}

# A GET of what is public, saying nothing of who asks. -q leaves out ~/.curlrc.
nxy_get() {
  curl -q -fsSL --proto-redir =https -A nxy --connect-timeout 15 --max-time 600 "$@" </dev/null
}

# The highest version of the channel that has a binary for this system, and its
# address, out of the addresses on the input.
nxy_pick() {
  awk -v suffix="$1" -v channel="$2" -v min="$3" '
    function key(v,   n, p, rank, num) {
      if (v !~ /^[0-9]+\.[0-9]+\.[0-9]+(-(beta|rc)\.[0-9]+)?$/) return ""
      n = split(v, p, /[.-]/)
      rank = 2
      num = 0
      if (n == 5) { rank = (p[4] == "beta") ? 0 : 1; num = p[5] }
      return sprintf("%09d%09d%09d%d%09d", p[1], p[2], p[3], rank, num)
    }
    BEGIN { floor = key(min); best = "" }
    {
      name = $0
      sub(/.*\//, "", name)
      if (substr(name, 1, 4) != "nxy_" || substr(name, length(name) - length(suffix) + 1) != suffix) next
      v = substr(name, 5, length(name) - 4 - length(suffix))
      k = key(v)
      if (k == "" || k "" <= floor "" || (channel == "stable" && index(v, "-"))) next
      if (k "" > best "") { best = k; found = v " " $0 }
    }
    END { if (found != "") print found }'
}

# nxy_clean removes a folder. Windows may hold a program for a moment after it
# ends: it insists for a few seconds, and what still stays is a temporary.
nxy_clean() {
  tries=0
  while rm -rf "$1" 2>/dev/null; [ -e "$1" ] && [ "$tries" -lt 10 ]; do
    tries=$((tries + 1))
    sleep 1
  done
}

nxy_install() {
  # releases up to this one bring no shell
  min='2.9.0'

  tag=${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}
  if [ -z "$tag" ] && [ -x /usr/bin/defaults ]; then
    tag=$(/usr/bin/defaults read -g AppleLanguages 2>/dev/null | sed -n '2s/[ ",]//gp')
  fi
  # on Windows the binary speaks the language of the interface, whatever the
  # variables say, and Git Bash may set none
  case $(uname -s) in
    MINGW*|MSYS*|CYGWIN*) tag=$(locale -uU 2>/dev/null) ;;
  esac
  case $tag in
    es|es[-_.]*) lang=es ;;
    *) lang=en ;;
  esac

  channel=stable
  no_path=
  for arg in "$@"; do
    case $arg in
      stable|beta) channel=$arg ;;
      --no-path) no_path=--no-path ;;
      *) nxy_fail install.channel "$arg"; return ;;
    esac
  done

  ext=
  case $(uname -s) in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    MINGW*|MSYS*|CYGWIN*) os=windows; ext=.exe ;;
    *) nxy_fail install.system "$(uname -s)"; return ;;
  esac
  case $(uname -m) in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) nxy_fail install.system "$(uname -m)"; return ;;
  esac
  command -v curl >/dev/null 2>&1 || { nxy_fail install.tools; return; }
  if command -v sha256sum >/dev/null 2>&1; then
    sum=sha256sum
  elif command -v shasum >/dev/null 2>&1; then
    sum='shasum -a 256'
  else
    nxy_fail install.tools; return
  fi

  origin=${NXY_UPDATE_URL:-https://api.github.com}
  list=$(nxy_get "${origin%/}/repos/mananos/nxy.dev/releases?per_page=100") || { nxy_fail install.offline; return; }
  found=$(printf '%s\n' "$list" |
    grep -o '"browser_download_url": *"[^"]*"' |
    sed 's/^"browser_download_url": *"//; s/"$//' |
    nxy_pick "_${os}_${arch}${ext}" "$channel" "$min")
  if [ -z "$found" ]; then
    [ "$channel" = beta ] && { nxy_fail install.none; return; }
    nxy_say install.no_stable >&2
    echo 'curl -fsSL https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.sh | sh -s -- beta' >&2
    return 1
  fi
  version=${found%% *}
  url=${found#* }

  tmp=$(mktemp -d "${TMPDIR:-/tmp}/nxy-install.XXXXXX") || return 1
  trap 'nxy_clean "$tmp"' EXIT
  trap 'exit 1' HUP INT TERM
  program=$tmp/nxy$ext

  nxy_say install.downloading "$version"
  nxy_get -o "$program" "$url" || { nxy_fail install.cut; return; }
  nxy_get -o "$tmp/checksums.txt" "${url%/*}/checksums.txt" || { nxy_fail install.sum; return; }
  # The sum comes from the same release as the binary: it catches a damaged
  # download, not a release tampered with.
  want=$(awk -v asset="${url##*/}" '{ sub(/\r$/, "") } $2 == asset { print tolower($1) }' "$tmp/checksums.txt")
  got=$($sum < "$program")
  if [ -z "$want" ] || [ "${got%% *}" != "$want" ]; then
    nxy_fail install.sum; return
  fi
  chmod +x "$program" 2>/dev/null
  "$program" version </dev/null >/dev/null 2>&1 || { nxy_fail install.run; return; }
  # it says by itself why it could not
  "$program" update --setup --channel "$channel" $no_path </dev/null
}

nxy_install "$@"
}
