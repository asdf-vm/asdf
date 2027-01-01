#!/usr/bin/env bats

load test_helpers

setup() {
  export BASE_DIR="$BATS_TEST_TMPDIR"
  setup_asdf_dir
  asdf completion bash >"$BATS_TEST_TMPDIR/completion.bash"
  # shellcheck source=internal/completions/asdf.bash
  . "$BATS_TEST_TMPDIR/completion.bash"
}

complete_shim() {
  COMP_WORDS=(asdf "$1" "$2")
  COMP_CWORD=2
  # compgen returns nonzero when there are no matches.
  _asdf || return 1
}

@test "Bash completes only matching shims from ASDF_DATA_DIR" {
  # setup_asdf_dir put the default shims directory on PATH.
  touch "$HOME/.asdf/shims/demo-default"
  chmod +x "$HOME/.asdf/shims/demo-default"
  ASDF_DATA_DIR="$HOME/custom data"
  mkdir -p "$ASDF_DATA_DIR/shims"
  touch "$ASDF_DATA_DIR/shims/demo-custom" "$ASDF_DATA_DIR/shims/other"
  chmod +x "$ASDF_DATA_DIR/shims/demo-custom" "$ASDF_DATA_DIR/shims/other"

  for cmd in exec env which shimversions; do
    complete_shim "$cmd" demo
    [ "${COMPREPLY[*]}" = "demo-custom" ]
  done
}

@test "Bash looks for shims under HOME when ASDF_DATA_DIR is unset" {
  unset ASDF_DATA_DIR
  touch "$HOME/.asdf/shims/demo"
  chmod +x "$HOME/.asdf/shims/demo"
  complete_shim which ""
  [ "${COMPREPLY[*]}" = "demo" ]
}

@test "Bash returns no candidates for an empty shims directory with failglob enabled" {
  shopt -s failglob
  complete_shim exec "" 2>"$BATS_TEST_TMPDIR/stderr"
  [ ! -s "$BATS_TEST_TMPDIR/stderr" ]
  [ "${#COMPREPLY[@]}" -eq 0 ]
  shopt -q failglob
}
