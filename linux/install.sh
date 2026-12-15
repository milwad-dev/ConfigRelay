#!/bin/sh
set -eu
cd "$(dirname "$0")"
/usr/bin/python3 -I -c 'import gi; gi.require_version("Gtk","3.0"); gi.require_version("WebKit2","4.1"); from gi.repository import Gtk, WebKit2' || {
  echo "Install the GTK and WebKitGTK dependencies listed in README.md first." >&2
  exit 1
}
data=${XDG_DATA_HOME:-"$HOME/.local/share"}
mkdir -p "$HOME/.local/bin" "$data/applications" "$data/icons/hicolor/scalable/apps"
install -m 755 ConfigRelay "$HOME/.local/bin/ConfigRelay"
install -m 644 icon.svg "$data/icons/hicolor/scalable/apps/configrelay.svg"
cat > "$data/applications/dev.milwad.ConfigRelay.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=ConfigRelay
Exec="$HOME/.local/bin/ConfigRelay"
Icon=configrelay
Terminal=false
Categories=Network;
EOF
echo "ConfigRelay installed for the current user."
