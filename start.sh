#!/usr/bin/env bash
# j0k3r-pi — inicia Pi con el HUD de j0k3r dentro de herdr.
#
# El HUD lo abre y lo cierra la extensión de Pi (/hud open, /hud close).
# Este comando solo prepara el entorno: nunca divide paneles por su cuenta.
#
# Uso:
#   j0k3r-pi                  # dentro o fuera de herdr
#   j0k3r-pi --help
#
# Variables:
#   PIHUD_BIN    ruta al binario (default: j0k3r-pi-hud junto a este comando)
#   PIHUD_SHELL  comando del panel grande (default: pi)
#   PIHUD_RATIO  proporción del panel grande (default: 0.80)
set -euo pipefail

SELF="$(readlink -f "${BASH_SOURCE[0]}")"
DIR="$(cd "$(dirname "$SELF")" && pwd)"
HUD="${PIHUD_BIN:-}"
if [ -z "$HUD" ]; then
  for candidate in "$DIR/j0k3r-pi-hud" "$DIR/pihud-hud"; do
    if [ -x "$candidate" ]; then
      HUD="$candidate"
      break
    fi
  done
  if [ -z "$HUD" ] && [ -x "$DIR/pihud" ] && [ "$DIR/pihud" != "$SELF" ]; then
    HUD="$DIR/pihud"
  fi
  [ -n "$HUD" ] || HUD="$(command -v j0k3r-pi-hud || command -v pihud-hud || true)"
fi
SHELL_CMD="${PIHUD_SHELL:-$(command -v pi || true)}"
RATIO="${PIHUD_RATIO:-0.80}"
HERDR="${HERDR_BIN_PATH:-$(command -v herdr || true)}"
EXTENSION="$HOME/.pi/agent/extensions/pihud/index.ts"

die() { printf 'j0k3r-pi: %s\n' "$*" >&2; exit 1; }
quote() { printf '%q' "$1"; }

case "${1:-}" in
  -h|--help)
    sed -n '2,15p' "$SELF" | sed 's/^# \{0,1\}//'
    exit 0
    ;;
esac

[ -n "$HERDR" ] || die "herdr no está en PATH"
[ -n "$HUD" ] || die "no encontré el binario j0k3r-pi-hud; definí PIHUD_BIN"
[ -x "$HUD" ] || die "el binario $HUD no es ejecutable (compilá con: go build -o pihud ./cmd/pihud)"
[ -n "$SHELL_CMD" ] || die "no encontré pi; definí PIHUD_SHELL"
[ -f "$EXTENSION" ] || printf 'j0k3r-pi: falta la extensión %s; /hud no va a existir\n' "$EXTENSION" >&2

export PIHUD_AUTO=1
export PIHUD_BIN="$HUD"
export PIHUD_RATIO="$RATIO"

inside_herdr() {
  exec "$SHELL_CMD" "$@"
}

outside_herdr() {
  command -v jq >/dev/null || die "falta jq"
  if ! "$HERDR" status server >/dev/null 2>&1; then
    setsid "$HERDR" server >/dev/null 2>&1 &
    for _ in $(seq 50); do
      "$HERDR" status server >/dev/null 2>&1 && break
      sleep 0.1
    done
  fi
  "$HERDR" status server >/dev/null 2>&1 || die "el server de herdr no arrancó"

  local label ws root argstr="" env_prefix
  [ $# -gt 0 ] && argstr="$(printf ' %q' "$@")"
  env_prefix="PIHUD_AUTO=1 PIHUD_BIN=$(quote "$HUD") PIHUD_RATIO=$(quote "$RATIO") "
  [ -n "${PIHUD_SHELL:-}" ] && env_prefix+="PIHUD_SHELL=$(quote "$PIHUD_SHELL") "
  label="$(basename "$(git -C "$PWD" rev-parse --show-toplevel 2>/dev/null || printf '%s' "$PWD")")"
  ws="$("$HERDR" workspace create --cwd "$PWD" --label "j0k3r-pi · $label" --focus)" || die "workspace create falló"
  root="$(printf '%s' "$ws" | jq -r '.result.root_pane.pane_id // empty')"
  [ -n "$root" ] || die "el workspace no devolvió un pane raíz"

  # Leading space respects the shell's existing ignore-space history option.
  "$HERDR" pane run "$root" " ${env_prefix}exec $(quote "$SELF")$argstr" >/dev/null \
    || die "no pude lanzar Pi en $root"
  exec "$HERDR"
}

if [ "${HERDR_ENV:-}" = 1 ] && [ -n "${HERDR_PANE_ID:-}" ]; then
  inside_herdr "$@"
else
  outside_herdr "$@"
fi
