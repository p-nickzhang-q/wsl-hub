# wsl-hub shell wrapper — makes `wh` cd the calling shell to the directory
# chosen in the TUI when you quit.
#
# Install:
#   cp wh ~/.local/bin/wh
#   echo 'source /path/to/wsl-hub/shell/wh.sh' >> ~/.bashrc   # or ~/.zshrc
#
# Usage:
#   wh          # open wsl-hub; on exit the shell cds to the current directory
#   wslh        # alias for wh
#
# Set WH_BIN to point at a binary installed under a different name/path:
#   export WH_BIN="$HOME/.local/bin/wh"

wh() {
  local bin="${WH_BIN:-wh}"
  local tmp rc dir
  tmp="$(mktemp 2>/dev/null || mktemp -t wh)" || return 1
  # `command` bypasses this shell function so we reach the real binary.
  command "$bin" --cwd-file "$tmp" "$@"
  rc=$?
  if [ -s "$tmp" ]; then
    IFS= read -r dir < "$tmp"
    if [ -n "$dir" ] && [ -d "$dir" ]; then
      cd "$dir" || true
    fi
  fi
  command rm -f "$tmp"
  return $rc
}

alias wslh='wh'
