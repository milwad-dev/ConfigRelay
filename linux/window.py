"""Native GTK shell embedded by the Linux desktop build."""
import json
import os
import sys
import tempfile
from urllib.parse import urlsplit

import gi

gi.require_version("Gdk", "3.0")
gi.require_version("GdkPixbuf", "2.0")
gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import Gdk, GdkPixbuf, Gio, GLib, Gtk, WebKit2

try:
    gi.require_version("AyatanaAppIndicator3", "0.1")
    from gi.repository import AyatanaAppIndicator3 as Indicator
except (ImportError, ValueError):
    Indicator = None

address = sys.stdin.buffer.readline().decode().strip()
origin = urlsplit(address).netloc
icon_data = sys.stdin.buffer.read()
window = Gtk.Window(title="ConfigRelay")
try:
    # AppIndicator needs a file that stays available for the life of the tray.
    icon_dir = tempfile.TemporaryDirectory(prefix="configrelay-")
    icon_path = os.path.join(icon_dir.name, "configrelay.png")
    with open(icon_path, "wb") as icon:
        icon.write(icon_data)
    pixbuf = GdkPixbuf.Pixbuf.new_from_file_at_size(icon_path, 64, 64)
except (GLib.Error, OSError):
    pixbuf = None
    icon_path = "network-workgroup"
    window.set_icon_name(icon_path)
else:
    window.set_icon(pixbuf)
window.set_default_size(1120, 760)
window.set_size_request(460, 420)
window.set_position(Gtk.WindowPosition.CENTER)
window.connect("destroy", Gtk.main_quit)
view = WebKit2.WebView.new_with_context(WebKit2.WebContext.new_ephemeral())
window.add(view)


def local(url):
    parsed = urlsplit(url)
    return parsed.scheme == "http" and parsed.netloc == origin


def policy(_view, decision, kind):
    if kind == WebKit2.PolicyDecisionType.NEW_WINDOW_ACTION:
        decision.ignore()
        return True
    if kind == WebKit2.PolicyDecisionType.NAVIGATION_ACTION:
        if not local(decision.get_navigation_action().get_request().get_uri()):
            decision.ignore()
            return True
    return False


view.connect("decide-policy", policy)
view.connect("permission-request", lambda _, request: (request.deny(), True)[1])
menu = Gtk.Menu()


def item(title, callback=None):
    entry = Gtk.MenuItem.new_with_label(title)
    if callback:
        entry.connect("activate", lambda _: callback())
    else:
        entry.set_sensitive(False)
    menu.append(entry)
    return entry


def toggle():
    if window.get_visible():
        window.hide()
        visibility.set_label("Show ConfigRelay")
    else:
        window.present()
        visibility.set_label("Hide ConfigRelay")


def dispatch(action):
    if action == "updates" and not window.get_visible():
        toggle()
    if local(view.get_uri()):
        view.run_javascript("window.relayTray(" + json.dumps(action) + ")", None, None, None)


summary = item("Starting ConfigRelay…")
visibility = item("Hide ConfigRelay", toggle)
menu.append(Gtk.SeparatorMenuItem())
check = item("Run Check", lambda: dispatch("run"))
copy = item("Copy Verified Links", lambda: dispatch("copy"))
menu.append(Gtk.SeparatorMenuItem())
service = item("Start Saved Service", lambda: dispatch("service"))
subscription = item("Copy Subscription URL", lambda: dispatch("subscription"))
menu.append(Gtk.SeparatorMenuItem())
updates = item("Software Updates…", lambda: dispatch("updates"))
item("Quit ConfigRelay", window.destroy)
for entry in (check, copy, service, subscription, updates):
    entry.set_sensitive(False)
menu.show_all()

if Indicator:
    tray = Indicator.Indicator.new("configrelay", icon_path, Indicator.IndicatorCategory.APPLICATION_STATUS)
    tray.set_menu(menu)
    tray.set_status(Indicator.IndicatorStatus.ACTIVE)
else:
    if pixbuf is None:
        tray = Gtk.StatusIcon.new_from_icon_name(icon_path)
    else:
        tray = Gtk.StatusIcon.new_from_pixbuf(pixbuf)
    tray.set_tooltip_text("ConfigRelay")
    tray.connect("activate", lambda _: toggle())
    tray.connect("popup-menu", lambda _, button, time:
                 menu.popup(None, None, Gtk.StatusIcon.position_menu, tray, button, time))
    tray.set_visible(True)


def close_window(*_):
    # Never leave the user with a hidden window and no tray host.
    if Indicator:
        available = tray.get_property("connected")
    else:
        available = tray.is_embedded()
    if not available:
        return False
    toggle()
    return True


window.connect("delete-event", close_window)


def save(text, report):
    dialog = Gtk.FileChooserNative.new("Save diagnostics" if report else "Save verified links", window, Gtk.FileChooserAction.SAVE,
                                       "Save", "Cancel")
    dialog.set_current_name("diagnostics.json" if report else "verified.txt")
    dialog.set_do_overwrite_confirmation(True)
    try:
        if dialog.run() == Gtk.ResponseType.ACCEPT:
            path = dialog.get_filename()
            with tempfile.NamedTemporaryFile(dir=os.path.dirname(path), delete=False) as out:
                try:
                    out.write(text.encode())
                    out.flush()
                    os.replace(out.name, path)
                except OSError:
                    os.unlink(out.name)
                    raise
    except OSError:
        error = Gtk.MessageDialog(transient_for=window, message_type=Gtk.MessageType.ERROR,
                                  buttons=Gtk.ButtonsType.CLOSE, text="Could not save the file.")
        error.run()
        error.destroy()
    finally:
        dialog.destroy()


def message(_manager, result, name):
    if not local(view.get_uri()):
        return
    value = result.get_js_value()
    if name == "trayState":
        state = json.loads(value.to_json(0))
        summary.set_label("Checking links…" if state["checking"] else
                          f'{state["verified"]} verified in window')
        check.set_label("Stop Check" if state["checking"] else "Run Check")
        check.set_sensitive(state["canRun"])
        copy.set_sensitive(state["verified"] > 0)
        service.set_label("Stop Background Service" if state["running"] else "Start Saved Service")
        service.set_sensitive(state["canToggle"])
        subscription.set_sensitive(state["running"])
        updates.set_sensitive(True)
    elif name == "copyText":
        clipboard = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
        clipboard.set_text(value.to_string(), -1)
        clipboard.store()
    elif name in ("saveLinks", "saveReport"):
        save(value.to_string(), name == "saveReport")
    elif name == "downloadUpdate":
        arch = "arm64" if os.uname().machine in ("aarch64", "arm64") else "amd64"
        Gio.AppInfo.launch_default_for_uri(
            f"https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-Desktop-linux-{arch}.zip", None)
    elif name == "releases":
        Gio.AppInfo.launch_default_for_uri("https://github.com/milwad-dev/ConfigRelay/releases", None)


manager = view.get_user_content_manager()
for channel in ("trayState", "copyText", "saveLinks", "saveReport", "releases", "downloadUpdate"):
    manager.connect("script-message-received::" + channel, message, channel)
    manager.register_script_message_handler(channel)
window.show_all()
view.load_uri(address)
Gtk.main()
