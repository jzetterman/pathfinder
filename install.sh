#!/bin/sh
# Installs pf, and starts `pf install`:
#
#   curl -fsSL https://github.com/jzetterman/pathfinder/releases/latest/download/install.sh | sh
#
# Options go to `pf install`:  curl ... | sh -s -- --yes --harness claude
#
# It puts one file in ~/.local/bin, and needs no root. Each release has its own copy of this script,
# which installs that release.
set -eu

version= # bin/release fills this in

fail() {
  printf 'install.sh: %s\n' "$1" >&2
  exit 1
}

# free stops the script if something else is at the place of pf. Go writes this line in each program it
# builds, so there is no need to run a program that could be anything.
free() {
  if [ -e "$pf" ] || [ -L "$pf" ]; then
    if [ ! -f "$pf" ] || ! LC_ALL=C grep -a -q "path	github.com/jzetterman/pathfinder/cmd/pf" "$pf"; then
      fail "$pf is another program. The hooks of your agents need that place. Move it away, and run this again."
    fi
  fi
}

# path tells how to make the shell find pf. It comes last, so a long plan does not push it off the screen.
path() {
  first="$(command -v pf || true)"
  if [ -n "$first" ] && [ "$first" != "$pf" ]; then
    printf '\nWhen you type pf, your shell runs another program, %s. Put %s earlier on your PATH.\n' "$first" "$folder"
  fi
  [ -z "$first" ] || return 0
  printf '\nYour shell does not find pf yet, since %s is not on your PATH. ' "$folder"
  add="echo 'export PATH=\"\$HOME/.local/bin:\$PATH\"' >>"
  case "${SHELL:-}" in
    */zsh) add="$add ~/.zshrc" ;;
    */bash)
      file=.bashrc
      if [ "$os" = darwin ]; then # bash reads only the first of these there, so a new one would hide the others
        for file in .bash_profile .bash_login .profile .bash_profile; do
          [ ! -e "$HOME/$file" ] || break
        done
      fi
      add="$add ~/$file"
      ;;
    */fish) add='fish_add_path ~/.local/bin' ;;
    *) add= ;;
  esac
  if [ -n "$add" ]; then
    printf 'To add it, run this and open a new terminal:\n  %s\n' "$add"
  else
    printf 'Add it in the settings of your shell, and open a new terminal.\n'
  fi
}

main() {
  [ -n "$version" ] || fail "this copy has no version. Take the one from a release: https://github.com/jzetterman/pathfinder/releases"
  [ -n "${HOME:-}" ] || fail "HOME is not set."

  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) fail "pf runs on Linux and macOS. On Windows, run this in WSL2." ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "there is no pf for this processor: $(uname -m)." ;;
  esac
  if [ "$os" = darwin ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
    arch=arm64 # an Apple silicon Mac that runs this shell as an Intel program
  fi

  folder="$HOME/.local/bin"
  pf="$folder/pf"
  free

  from="${PF_RELEASES:-https://github.com/jzetterman/pathfinder/releases}/download/v$version" # a test sets the variable
  file="pf-$os-$arch.gz"
  temp="$(mktemp -d)"
  new=
  trap 'rm -rf "$temp" ${new:+"$new"}' EXIT
  trap 'exit 1' HUP INT TERM

  if [ -e "$pf" ]; then
    printf 'This replaces the pf that is there, and pf rollback cannot bring it back. Next time, use pf upgrade, which it can undo.\n'
  fi
  printf 'Downloading pf %s for %s-%s\n' "$version" "$os" "$arch"
  for name in "$file" checksums.txt; do
    curl -fsSL --proto-redir '=https' -o "$temp/$name" "$from/$name" || fail "could not download $from/$name"
  done
  want="$(awk -v name="$file" '$2 == name { print $1 }' "$temp/checksums.txt")"
  if command -v sha256sum >/dev/null 2>&1; then
    have="$(sha256sum <"$temp/$file")"
  else
    have="$(shasum -a 256 <"$temp/$file")"
  fi
  if [ -z "$want" ] || [ "${have%% *}" != "$want" ]; then
    fail "the download does not match its checksum, so nothing was installed. Try again."
  fi

  mkdir -p "$folder"
  new="$(mktemp "$folder/.pf.XXXXXX")"
  gzip -dc "$temp/$file" >"$new"
  chmod 755 "$new"
  [ "$("$new" version)" = "pf $version" ] || fail "pf does not run on this computer, so nothing was installed."
  free # the download took a while
  mv -f "$new" "$pf" # in one step, so an open session never calls half a program
  new=
  rm -rf "$temp"
  printf 'Installed %s\n' "$pf"

  printf '\n'
  status=0
  "$pf" install "$@" || status=$?
  path
  exit "$status"
}

# With half a download, a shell runs nothing: the last brace is missing.
{
  main "$@"
}
