#!/usr/bin/env bash
# Creates or completes the untracked .env.dev used by compose.yaml.
# Safe to re-run: existing values are never overwritten (changing DB_PASSWORD would lock
# you out of an existing database volume). Only missing keys are added.
set -euo pipefail
cd "$(dirname "$0")/.."

rand_hex() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }

umask 077
# The file was called .env.agent before DOC-002. Its values are kept, because a new DB_PASSWORD
# would lock an existing database volume out; the old file is left in place (it is git-ignored).
if [ ! -f .env.dev ] && [ -f .env.agent ]; then
  cp .env.agent .env.dev
  echo "Copied .env.agent to .env.dev (the file was renamed; .env.agent is no longer read)."
fi
if [ ! -f .env.dev ]; then
  cp .env.dev.example .env.dev
  echo "Created .env.dev (git-ignored)."
fi

# Appends KEY=value unless KEY already has a non-empty value in .env.dev.
ensure_key() {
  local key="$1" value="$2"
  if grep -qE "^${key}=.+" .env.dev; then
    return
  fi
  sed -i "/^${key}=\$/d" .env.dev
  # Make sure the file ends with a newline before appending.
  [ -z "$(tail -c1 .env.dev)" ] || echo >> .env.dev
  echo "${key}=${value}" >> .env.dev
  echo "Generated ${key}."
}

# Goravel expects APP_KEY as a 32-character string (16 random bytes -> 32 hex chars).
ensure_key APP_KEY "$(rand_hex 16)"
ensure_key DB_PASSWORD "$(rand_hex 24)"
# HS256 signing secret for access tokens (32 random bytes -> 64 hex chars).
ensure_key JWT_SECRET "$(rand_hex 32)"
# Shared password of the synthetic demo users. Read it from .env.dev when logging in.
ensure_key DEMO_USER_PASSWORD "$(rand_hex 12)"
# Host numeric UID/GID so compose.yaml runs the dev container without CAP_DAC_OVERRIDE.
# On Linux/macOS (including GitHub Actions) this runs non-root matching the checkout owner;
# on Windows Docker Desktop (Git Bash MSYS2), VirtioFS exposes NTFS mounts as 0:0 (0755).
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    ensure_key UID 0
    ensure_key GID 0
    ;;
  *)
    ensure_key UID "$(id -u)"
    ensure_key GID "$(id -g)"
    ;;
esac
