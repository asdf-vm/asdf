#!/usr/bin/env bats

setup() {
  # shellcheck source=internal/completions/asdf.bash
  source "$BATS_TEST_DIRNAME/../internal/completions/asdf.bash"
}

# Stub the CLI, keeping the same installed-version markers as `asdf list`.
asdf() {
  case "$*" in
  "plugin list") printf '%s\n' dummy empty ;;
  "list dummy") printf '%s\n' '  1.0.0' ' *1.1.0' '  2.0.0' ;;
  "list empty") printf '%s\n' 'No compatible versions installed (empty)' >&2 ;;
  "list all dummy" | "list all empty") printf '%s\n' 1.0.0 1.1.0 1.2.0 2.0.0 ;;
  *) return 1 ;;
  esac
}

# The real builtin requires Bash to be running interactive completion.
compopt() { :; }

complete_asdf() {
  COMP_WORDS=(asdf "$@")
  COMP_CWORD=$((${#COMP_WORDS[@]} - 1))
  # Normal completion continues when compgen finds no matches.
  _asdf || return 1
}

@test "Bash completion for list offers only installed versions matching the prefix" {
  complete_asdf list dummy 1
  [ "${COMPREPLY[*]}" = "1.0.0 1.1.0" ]
}

@test "Bash completion for list offers no versions when none are installed" {
  complete_asdf list empty ""
  [ "${#COMPREPLY[@]}" -eq 0 ]
}

@test "Bash completion for list all still offers available versions matching the prefix" {
  complete_asdf list all dummy 1
  [ "${COMPREPLY[*]}" = "1.0.0 1.1.0 1.2.0" ]
}

@test "Bash completion for list all still offers plugin names" {
  complete_asdf list all d
  [ "${COMPREPLY[*]}" = "dummy" ]
}
