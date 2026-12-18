<p align="center">
  <a href="https://milwad-dev.github.io/ConfigRelay/">
    <img src="website/public/icon.svg" width="104" height="104" alt="ConfigRelay logo">
  </a>
</p>

<h1 align="center">ConfigRelay</h1>

<p align="center">
  Find VLESS servers that work on your network and keep your client up to date.<br>
  Desktop app and CLI for macOS, Windows and Linux.
</p>

<p align="center">
  <a href="https://github.com/milwad-dev/ConfigRelay/releases/latest"><img src="https://img.shields.io/github/v/release/milwad-dev/ConfigRelay?color=087869" alt="Latest stable release"></a>
  <a href="https://github.com/milwad-dev/ConfigRelay/actions/workflows/desktop.yml"><img src="https://github.com/milwad-dev/ConfigRelay/actions/workflows/desktop.yml/badge.svg?branch=main" alt="Native desktop smoke tests"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/milwad-dev/ConfigRelay?logo=go&amp;logoColor=white" alt="Go version"></a>
  <a href="https://github.com/milwad-dev/ConfigRelay/stargazers"><img src="https://img.shields.io/github/stars/milwad-dev/ConfigRelay?logo=github&amp;color=087869" alt="GitHub stars"></a>
</p>

<p align="center">
  <a href="#quick-start"><strong>Download</strong></a> ·
  <a href="https://milwad-dev.github.io/ConfigRelay/">Interactive demo</a> ·
  <a href="#command-reference">CLI reference</a> ·
  <a href="#software-updates">Updates</a> ·
  <a href="#privacy">Privacy</a>
</p>

## Demo

Select sources, run a connection check, then copy the fastest passing links into v2rayN or another compatible client.

<p align="center">
  <a href="https://milwad-dev.github.io/ConfigRelay/">
    <img src="docs/demo.gif" width="800" alt="ConfigRelay checks six sample links, flags one unsupported link and ranks five passing servers by latency.">
  </a>
</p>

**[Try the interactive demo](https://milwad-dev.github.io/ConfigRelay/)** — click **Run check** to simulate a check with sample data. On desktop, change **Rank by** to compare latency and reliability.

Screenshots · [Source selection](website/public/sources.jpg) · [Ranked results](website/public/results.jpg) · [Refresh schedule](website/public/schedule.jpg)

## Features

- **Collect links.** Combine HTTPS subscriptions, public Telegram channels, pasted links and local files. ConfigRelay removes duplicates before checking.
- **Compare servers.** Sort by latency or use past results to favor reliable connections.
- **Diagnose failures.** See which checks timed out, failed or used unsupported options.
- **Keep a client updated.** Schedule checks and [serve a local subscription](#connect-a-desktop-client) that preserves the last successful refresh.

The desktop app and CLI include [Xray-core](https://github.com/XTLS/Xray-core/tree/eef6e63bc16d). See [supported VLESS options](#supported-vless-options) for transport and encryption details.

## Quick start

Download a desktop package for your system. Choose x64 for Intel or AMD processors and ARM64 for Windows on Arm or ARM Linux. The macOS package supports Apple silicon and Intel.

| Platform | Latest stable download | Setup |
| --- | --- | --- |
| macOS 13+ | [Universal DMG](https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-macOS.dmg) | [Install in Applications](#native-macos-app-and-menu-bar) |
| Windows | [x64 ZIP](https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-Desktop-windows-amd64.zip) · [ARM64 ZIP](https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-Desktop-windows-arm64.zip) | Extract and launch `ConfigRelay.exe`. |
| Linux | [x64 ZIP](https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-Desktop-linux-amd64.zip) · [ARM64 ZIP](https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-Desktop-linux-arm64.zip) | [Install dependencies](#native-windows-and-linux-apps), extract and run `./ConfigRelay`. |

[Checksums](https://github.com/milwad-dev/ConfigRelay/releases/latest/download/SHA256SUMS) · [Portable and CLI packages](https://github.com/milwad-dev/ConfigRelay/releases/latest) · [Build from source](#build-from-source)

### Run your first check

1. Start with the default Telegram channels or choose **Add source** to paste VLESS links or enter an HTTPS subscription or public Telegram URL. Use **Load links from file** for a plain-text list up to 4 MiB.
2. Select the sources you trust and click **Run check**. Watch the progress or stop the check at any time.
3. Choose **Copy links** to copy all passing links in ranked order, or **Copy** beside one server. In v2rayN, import the links from the clipboard. **Save file** downloads `verified.txt`.

> A passing check confirms connectivity. It cannot establish whether a proxy operator is trustworthy. The desktop app allows unencrypted VLESS by default. To exclude those links, uncheck **Allow unencrypted VLESS** and save your settings.

### Native Windows and Linux apps

Choose the **Desktop** ZIP for your system and processor. The desktop builds open an embedded window without a separate browser. Use the portable CLI archives for terminal commands. For upgrades, see [Software updates](#software-updates).

| System | Archive | How to start |
| --- | --- | --- |
| Windows x64 or ARM64 | `ConfigRelay-Desktop-windows-amd64.zip` or `ConfigRelay-Desktop-windows-arm64.zip` | Extract and double-click `ConfigRelay.exe`. Install the Microsoft Edge WebView2 Runtime if prompted. |
| Linux x64 or ARM64 | `ConfigRelay-Desktop-linux-amd64.zip` or `ConfigRelay-Desktop-linux-arm64.zip` | Extract and run `./ConfigRelay`. Run `sh install.sh` from the extracted folder to install the executable and application launcher for your user. |

On Windows, click the notification area icon to restore the window or right-click it for the menu. Linux uses Ayatana AppIndicator with a GTK status icon fallback. On GNOME, enable a status indicator extension if your desktop hides tray icons. Closing the window hides it when a tray is available. If no host is detected, closing exits the app. **Quit ConfigRelay** leaves a separately started background service running.

The menu can show or hide the window, run or stop checks, copy verified links, control the saved background service, copy the private subscription URL, and open software updates. Save a selected source in Manual mode to enable **Start Saved Service**. The verified count refers to the current window. Both apps use the same local settings as the portable GUI. Optional named sources come from `%AppData%\ConfigRelay\sources.txt` or `$XDG_CONFIG_HOME/ConfigRelay/sources.txt` (normally `~/.config/ConfigRelay/sources.txt`).

The Linux executable embeds the GTK shell and needs system Python 3 at `/usr/bin/python3`, PyGObject, GTK 3 and WebKitGTK 4.1. On Ubuntu 24.04, install the runtime dependencies with

```sh
sudo apt install python3-gi gir1.2-gtk-3.0 gir1.2-webkit2-4.1 gir1.2-ayatanaappindicator3-0.1
```

### Native macOS app and menu bar

On macOS 13 or later, open `ConfigRelay-macOS.dmg`, drag **ConfigRelay** into Applications and launch it. The universal app runs on Apple silicon and Intel Macs. It uses a Cocoa window with an embedded WebKit interface, native file dialogs and the system clipboard. You can also extract `ConfigRelay-macOS.zip`.

Closing the window or pressing **⌘W** keeps ConfigRelay in the menu bar. Click the stacked layers icon to show or hide the window, run or stop a check, copy the last verified links, open software updates or control the background subscription. Click the Dock icon to reopen the window. **⌘Q** quits the app. A separately started background service keeps running until you stop it.

**Start Saved Service** uses the last saved selection. Save at least one selected source in Manual mode to enable it. Changes in the window only reach the service after saving. **Copy Subscription URL** is available while the service runs. The menu's verified count refers to checks in the window. For scheduled checks with the window hidden, prefer the background service because macOS may throttle WebKit timers.

The app reads optional named sources from `~/Library/Application Support/ConfigRelay/sources.txt`. It shares saved settings with the portable GUI. When a new version is available, open **Updates → Download update** to get the universal DMG. Local and default CI builds are ad hoc signed, so macOS may warn that Apple cannot verify the app.

### Portable desktop interface

Extract the ZIP for your system from [GitHub Releases](https://github.com/milwad-dev/ConfigRelay/releases) if available, or [build from source](#build-from-source). Choose `arm64` for Apple silicon or other ARM64 devices and `amd64` for Intel or AMD x86-64 devices.

Open a terminal in the folder containing the executable.

| Platform | Launch the desktop interface |
| --- | --- |
| macOS or Linux | `./configrelay gui` |
| Windows PowerShell | `.\configrelay.exe gui` |

The interface opens in a Chrome, Chromium, or Edge app window when available, with a browser fallback. It uses a private session on `127.0.0.1`. Keep the terminal open and press Ctrl+C there to stop the server.

A failed or stopped check leaves the previous results available in the window. Reloading clears those results and unsaved edits. You can also load [a source list](#collect-from-subscriptions-and-telegram) with `./configrelay gui -input my-sources.txt`.

### Manage sources and compare reliability

With no saved profile or source file, the desktop app starts with [FreakConfig](https://t.me/FreakConfig), [ZibaNabz](https://t.me/ZibaNabz), [VmessProtocol](https://t.me/VmessProtocol) and [v2rayngvpn](https://t.me/v2rayngvpn) selected. Review these third-party sources before choosing **Run check**. ConfigRelay extracts VLESS links only.

For an existing profile, choose **Add default channels** under **Sources** to add missing channels without changing existing selections. Choose **Save settings** to keep additions or removals. CLI collection still uses your own source file.

Give each subscription, Telegram channel or pasted list a display name. **Edit** changes a name, URL or pasted contents. **Remove** drops the source from the window. Choose **Save settings** to keep changes. For sources defined in `sources.txt`, edit the file and reopen the GUI. **Check only** runs a single source without changing the selected checkboxes.

- **Source pass rate** is the percentage of unique checked links that passed the last GUI check for that source. Unsupported and filtered links count toward links found but stay out of the denominator. A shared link is checked once and credited to every source that supplied it. The verified table lists those sources under the server.
- **Link reliability** is the percentage of scheduled probes that passed. In Reliability mode, 3/3 scores 100% and 2/3 scores 67%. Fewer than two successes exclude the link. Ties use mean successful latency. Latency mode runs just one probe.

Source pass rates and three-probe reliability percentages describe the current check. Use the same filter and ranking mode when comparing sources.

### Persistent history and Smart ranking

Choose **Keep history** in **Check settings**. New desktop setups start with 30 days. Existing profiles without a history setting start with recording off. Select 7, 30, 90 or 365 days, or choose **Off** to stop recording. Choose **Save settings** to reuse your choices in the window or background service.

Enter a **Network profile** such as Home or Work before checking. Profiles are case-insensitive, and a blank name uses the default profile. ConfigRelay does not detect network changes. Use the same name when returning to a network.

- Open **History** to search by server or link ID, view current and average successful latency, 24-hour and 7-day pass rates, consecutive passes and the last success time. Each chart shows up to 24 checks in time order. Click the score under a verified server to open its history.
- **Favorite** bookmarks a link for filtering. **Pin** promotes it on the next Smart check. Neither action can make a failed or missing link eligible for export.
- **Smart** runs one scheduled probe per link and enables history if needed. Among current passes, pins come first, then higher scores, then lower current latency. Latency and Reliability retain their existing ordering. If the database is unavailable, the checker warns and uses the current results.
- Each completed link check contributes one observation, including failures. Automatic retries and the three probes in Reliability mode still count as one check. Manual retries record only the links checked again. Unsupported and filtered links are excluded.

The score out of 100 gives up to 70 points for stability, 20 for mean successful latency and 10 for freshness. Checks in the last day carry four times the weight of older checks, and the rest of the last week carries double weight. One prior success and one prior failure temper small samples. A 500 ms mean earns 10 latency points. Freshness halves each day since the last success. A link with no successes scores zero.

The desktop app, background service and CLI share `history.sqlite` in the desktop settings directory. The database stores network profile names, server addresses, transport, a SHA-256 identifier of the link without its label, check times, outcomes, latency, favorites and pins. It omits VLESS credentials, subscription URLs, labels and raw errors. Treat the local database as private. Expired samples are removed on the next history access. Entries and their preferences disappear when their last sample expires. **Clear this network’s history** deletes records for the selected profile. **Forget settings** leaves history intact.

The CLI records history only when requested. Both `check` and `serve` accept `-history-days` (1–365), `-network` and `-smart`. Smart defaults to 30 days and cannot be combined with `-reliability`.

```sh
./configrelay check -input configs.txt -smart -network Home -history-days 30
./configrelay serve -input sources.txt -smart -network Home
```

### Save sources and schedule checks

Choose sources and check settings, then use **Refresh schedule**. Saving explicitly stores the current selection, URLs, pasted links, imported file contents, transport, ranking, plaintext permission, concurrency, timeout and interval. The interval defaults to 60 minutes and accepts 1–10,080 minutes. Each interval starts after the previous check finishes.

| Mode | What happens when you save |
| --- | --- |
| Manual | Restore your settings next time. Use **Run check** when needed. |
| While open | Run immediately, repeat while the window stays open and run again on reopening. Editing pauses automatic checks until you save. Browser timers can be delayed in inactive windows. |
| In background | **Save and start service** runs a separate process that refreshes a private subscription even after the GUI closes. Use **Copy subscription URL** in the schedule panel and add it to your client. |

The background service runs immediately and then on schedule until stopped, logout or restart. It does not install a login item. Use **Stop service** before changing saved settings. Manual checks in the GUI update its results table and any enabled history. They leave the background subscription unchanged. The service uses the saved snapshot independently, including URLs resolved from named sources at save time. Reopen the GUI with the same source file to restore those names. Save again to update the snapshot after editing the file.

You can also manage the saved profile from the CLI. Use a built binary for background runs so Xray workers can still launch after closing the GUI.

```sh
./configrelay service start
./configrelay service status
./configrelay service stop
```

`service run` runs in the foreground for a process supervisor. The service needs a saved selection with **While open** disabled. It binds to `127.0.0.1:17891` and serves a Base64 subscription on a private path. Before the first success it returns HTTP 503. Failed cycles and restarts retain the last successful list. The existing `serve` command uses its own files and port.

**Local storage contains plaintext credentials.** ConfigRelay stores `settings.json` in the current user's configuration directory under `ConfigRelay/desktop`. On macOS this is `~/Library/Application Support/ConfigRelay/desktop`, on Linux it is typically `~/.config/ConfigRelay/desktop`, and on Windows it is under `%AppData%\ConfigRelay\desktop`. **Forget settings** removes the saved profile and leaves the current window unchanged. The separate `background` folder contains the subscription URL, control token and last verified list. To clear that cache and rotate the URL, stop the service and move the folder aside.

## Command reference

Examples below use macOS and Linux syntax. In PowerShell, replace `./configrelay` with `.\configrelay.exe`. Add `-help` after any command to see its options.

| Command | Default input | Result |
| --- | --- | --- |
| `gui` | Optional `sources.txt` | Interactive checks, clipboard import, and downloads |
| `run` | `configs.txt` | `relay.txt` with structurally valid, unique links |
| `check` | `configs.txt` | `verified.txt` with passing links ranked by latency |
| `refresh` | `sources.txt` | `collected.txt` with links and their origins |
| `serve` | `sources.txt` | A private subscription that refreshes hourly |
| `service` | Saved desktop settings | Start, inspect or stop the background subscription |
| `version` | Local binary | Print the embedded release tag or `dev` |
| `update -check` | GitHub Releases | Check the latest stable version without installing |
| `update` | Signed GitHub release | Verify and replace an eligible portable binary |

### Software updates

Stable desktop releases check GitHub at launch and every 24 hours while the app stays open. When a newer stable release is available, the **Updates** button shows its version. Open it to see the current and latest versions, read the release notes or download the package for your system. **Check now** also works on demand.

To turn off scheduled checks, clear **Check GitHub on launch and daily** in the refresh settings and save. This also turns off automatic installation. Development builds skip automatic checks. The headless background service and offline `run` command never check for app updates.

| Build | How to update |
| --- | --- |
| Windows or Linux desktop and portable builds with an embedded update key | Choose **Install update** and restart ConfigRelay. To install on future launches, enable **Install signed updates on launch** and save settings. This is off by default. |
| Native macOS app | Choose **Download update**, open the DMG, quit ConfigRelay with **⌘Q**, then drag the new app into Applications and choose **Replace**. |
| Releases without an update key | Choose **Download update**, quit the app and replace the old files with the extracted ZIP. |

The CLI checks for updates only when requested. The `update -check` command prints a download URL if a newer version is available.

```sh
./configrelay version
./configrelay update -check
./configrelay update
```

Stop the background service before installation. Automatic startup installation is skipped while it runs. The updater accepts only a higher stable `vX.Y.Z` release. It verifies an Ed25519 signature covering the tag and checksums, then checks the SHA-256 digest of the platform ZIP before staging its executable. Restart the GUI after installation. To roll back, exit ConfigRelay, stop its service and restore the sibling `.previous` executable to its original name.

Existing installations without an embedded key need one manual upgrade to a [signing-enabled release](#enable-signed-updates-for-releases). In-app installation replaces only the executable and preserves the desktop or portable edition. Reinstall the full ZIP to update companion files such as the Linux launcher icon.

`run`, `check`, and `refresh` accept `-input -` for stdin and `-output -` for stdout. Diagnostics go to stderr. File exports replace the destination atomically only after success. If processing fails or no links qualify, the previous file stays intact.

### Check a local list

Put one VLESS URI per line in `configs.txt`. To test the links directly, run

```sh
./configrelay check
```

To clean up the list offline first, then test the exported links with custom settings, run

```sh
./configrelay run -input configs.txt -output relay.txt
./configrelay check -input relay.txt -output verified.txt -timeout 8s -concurrency 6
```

Both commands skip blank lines and `#` comments. Each link needs a UUID, host, and explicit port. Links that differ only by their `#label` keep the first label. The offline `run` command preserves transport options without testing them.

By default, `check` runs four checks at a time (range 1–128). Each link gets 10 seconds starting when a worker picks it up.

For a stability check, select **Reliability** under **Rank by** in the GUI, or use

```sh
./configrelay check -transport tcp -reliability -timeout 30s
```

Both `check` and `serve` accept `-transport tcp`, `xhttp`, `ws`, `httpupgrade` or `grpc`. Omit the filter to test all supported links. Reliability mode splits the per-link timeout across three probes. In automatic mode the middle probe uses `https://www.gstatic.com/generate_204`. Links must pass at least twice. Three successes rank above two, then lower mean latency wins. The default remains a single probe. Results describe the current run only.

### Diagnose failures and retry links

The desktop **Check results** panel separates **Passed**, **Failed** and **Unsupported** links. Failed links show a reason such as DNS lookup failure, TCP refusal, proxy handshake failure, TLS certificate rejection, timeout or an unexpected HTTP response. Xray can close a tunnel without exposing the underlying failure. In that case the result gives the last observable stage. Unsupported links show the option that prevented a check.

- Use **Retry** on one failed row or **Retry failed** for the whole failed set. The app keeps the latest retryable check in memory, reuses its settings without fetching sources again and recomputes rankings and source scores. Passing links stay in the results. After changing sources or settings, run a new check.
- **Test endpoint** lets you choose automatic selection or pin every probe to one of the two HTTPS hosts below. The checker always requests `/generate_204` on port 443. Both hosts belong to Google. A network that blocks both can cause every check to fail.
- **Retries per probe** defaults to off. Choose one or two to retry timeouts, DNS and TCP errors and interrupted connections. Retries wait 100 ms then 200 ms and share the original deadline. A scheduled probe counts at most once toward reliability. Latency measures successful attempts only. Longer timeouts may help when using both retries and reliability mode.
- **Save redacted report** exports the latest completed check as JSON, even when nothing passed. The report uses one-based positions in the deduplicated list and omits credentials, server addresses, source names, URLs, labels and raw errors. Transport-filtered links are excluded. **Save file** and **Copy links** still use the most recent successful result.

Both `check` and `serve` accept `-retries 0` through `2` and `-endpoint auto`, `connectivitycheck.gstatic.com` or `www.gstatic.com`. Use `-report` with `check` to write a separate JSON file. If no links pass, the command still exits with an error and preserves the previous verified export.

```sh
./configrelay check -input configs.txt -endpoint www.gstatic.com -retries 1 -timeout 20s -report diagnostics.json
```

### What a passing check means

By default, ConfigRelay sends an HTTPS GET through the proxy to `https://connectivitycheck.gstatic.com/generate_204`. The destination certificate must validate and the endpoint must return HTTP 204. The checker never follows redirects. Latency includes worker startup where applicable, proxy setup, handshakes and receipt of response headers.

| Result | Meaning |
| --- | --- |
| Passed | The endpoint was reachable through this proxy from your network at check time. |
| Failed | A supported link timed out, failed to connect, or returned an unexpected response. |
| Unsupported | The checker skipped the link because of its transport or options. |

### Supported VLESS options

| Profile | Options |
| --- | --- |
| TCP | `type=tcp`, `type=raw` or omitted type. TLS validates the proxy certificate against `sni` or the server host. |
| Xray VLESS encryption | TCP with `security=none` or `tls` and `encryption=mlkem768x25519plus.native.0rtt.<key>` or the `1rtt` variant. Use one unpadded Base64URL X25519 or ML-KEM-768 public key. |
| TCP HTTP header | `headerType=http` with a single `host` and optional `path` (default `/`). Can be combined with Xray VLESS encryption. The header host does not replace the proxy address. |
| XHTTP | `type=xhttp` or `splithttp` with TLS or REALITY. Supports `mode=auto` (default), `packet-up`, `stream-up` and `stream-one`, plus native VLESS encryption. The optional JSON `extra` accepts only `mode` and an `xPaddingBytes` range such as `100-1000` (1–4096 bytes). |
| WebSocket | `type=ws&security=tls`, optional `host` and `path`. |
| HTTPUpgrade | `type=httpupgrade&security=tls`, optional `host` and `path`. |
| gRPC | `type=grpc` with TLS or REALITY, optional `serviceName`, `authority` and `mode=gun` or `multi`. |
| REALITY | `security=reality` requires `sni` and `pbk`. Accepts `fp`, `sid` and `spx`. |
| Vision | `flow=xtls-rprx-vision` on TCP with TLS or REALITY. |

Keep the original encryption and header settings when pasting links. ConfigRelay repairs copied Markdown links starting with `vless\://`, including escaped dots and a trailing backslash. The CLI and GUI report reasons for unsupported combinations without printing credentials.

**Allow unencrypted VLESS** is checked by default in the desktop app. Saved preferences take priority. Uncheck it and choose **Save settings** to exclude unencrypted links. The CLI requires `-allow-plaintext` for `check` and `serve`. This setting applies to TCP, WebSocket and HTTPUpgrade links with empty, omitted or `none` security and no VLESS encryption. Network observers can read the VLESS credential and destination. The HTTPS probe still verifies the destination certificate and requires HTTP 204. Passing links are included in exports and subscriptions. ConfigRelay never retries a failed TLS connection in plaintext.

For XHTTP, choose **All** or **XHTTP** in the GUI, or run `./configrelay check -transport xhttp`. Keep the original `sni`, HTTP `host`, `path`, fingerprint (`fp`) and ALPN settings. The checker accepts `insecure=0` and `allowInsecure=0` and rejects requests to disable verification. TLS certificate pins (`pcs` or `pinSHA256`) must be 64 hexadecimal digits and must agree if both appear. Xray checks the pin against the proxy certificate chain. A mismatch fails the check.

XHTTP, WebSocket, HTTPUpgrade, gRPC, REALITY, Vision and custom TLS fingerprint or ALPN settings run in short-lived Xray workers with no inbound listener. TCP and XHTTP support native VLESS encryption, including TCP with REALITY and Vision. Checks use fresh connections without retaining session tickets. The offline `run` command still accepts other structurally valid VLESS links.

### Collect from subscriptions and Telegram

Create a private `sources.txt` with one unique name and HTTPS URL per line. An optional third field sets the minimum minutes between fetches in a running collector. Replace these examples with your own trusted sources.

```text
personal https://example.org/subscription
channel https://t.me/example_channel 120
single-post https://t.me/another_channel/123
```

Names can contain letters, digits, and internal hyphens. Blank lines and lines starting with `#` are ignored.

```sh
./configrelay refresh && ./configrelay check -input collected.txt
```

The second command runs only if collection succeeds. In `collected.txt`, each link has `# source` comments listing its origins. Both `run` and `check` ignore these comments. Use `./configrelay refresh -output -` for links alone.

- **Subscriptions** can be plain text with one URI per line or a standard or URL-safe Base64 encoding of that list.
- **Telegram** uses the latest 10 public messages by default. Choose 10, 25, 50 or 100 under **Sources → Collection settings** or pass `-telegram-limit` to `refresh` or `serve`. The collector follows older public preview pages on the same channel, up to 10 pages within the source budget. Telegram may expose fewer messages. Overlapping messages count once, including posts without links. A post URL reads only that post. Private channels are unsupported.
- The source URL is visible while you type. The source list shows Telegram channel paths and hides private subscription paths. Progress counts unique links found, then tracks checks separately from unsupported and filtered links.
- If Telegram times out, check that you can open `https://t.me/s/CHANNEL` in a browser. On macOS, ConfigRelay automatically uses an enabled loopback Secure Web Proxy or SOCKS proxy for Telegram previews. `HTTPS_PROXY` takes precedence and `NO_PROXY` exclusions apply. Other subscriptions and VLESS checks keep their existing network settings.
- **Refresh limits** are 64 sources, four concurrent fetches, 4 MiB per source across preview pages and 32 MiB combined. The default 15-second deadline per source includes its pages and up to two retries of temporary network errors, HTTP 408, 429 and 5xx responses. Retry delays are 200 ms and 400 ms. Redirects are rejected.

#### Partial refreshes and source health

By default, ConfigRelay continues with usable sources and pasted lists when another source fails. The order of configured sources determines the first label kept for a duplicate link, even when downloads finish out of order. All contributing origins receive credit. If nothing qualifies, the previous export or verified subscription remains available. Invalid source files and aggregate size violations still stop the entire refresh.

Select **Require all sources** or pass `-strict-sources` to stop a refresh when any due source fails. For example, to collect up to 50 messages per channel with strict source checks, run

```sh
./configrelay refresh -telegram-limit 50 -strict-sources
```

The desktop source list, background status and CLI diagnostics show the last successful fetch time, duplicate count, retries and any collection error. These describe collection separately from the proxy pass rate.

| Source state | Meaning |
| --- | --- |
| Fresh | The source supplied at least one valid link this cycle. |
| Scheduled | The previous result is still within its fetch interval. |
| Partial | An older Telegram page failed. Newer messages were usable. |
| Cached | A temporary failure occurred and the app reused an unexpired result. |
| Failed | No usable result was available or strict mode prevented fallback. |

**Fetch interval (min)** is a minimum between successful fetches, evaluated on each refresh cycle. Set the global schedule to the shortest interval you need. A value of 0 uses the file setting or fetches every cycle. **Check only** bypasses the interval. For example, the channel above is fetched every two hours when running the following hourly schedule.

```sh
./configrelay serve -interval 1h -telegram-limit 25 -cache-minutes 180
```

The desktop app, background service and `serve` each keep a separate in-memory cache. New desktop setups and `serve` default to 180 minutes. Existing profiles without a cache setting start with fallback disabled. Set **Cache lifetime (min)** or `-cache-minutes` to 0 to disable outage fallback. A positive lifetime also caps scheduled reuse. A failed fetch never extends the lifetime. Empty responses, invalid links and permanent errors such as HTTP 401 invalidate the previous source result. Cached links must still pass connectivity checks before publication. Restarting clears the source cache. One-shot `refresh` always downloads from scratch.

### Connect a desktop client

To keep a client updated automatically, configure `sources.txt` and start the local subscription server from the same working directory each time.

```sh
./configrelay serve
```

1. Wait for `Verified subscription updated.` Copy the private URL from `.configrelay/subscription.url`. On macOS, use `pbcopy < .configrelay/subscription.url`.
2. In v2rayN, create a subscription group, paste the URL, and update that group directly without a proxy. Other clients that accept [Base64 subscriptions of VLESS links](https://github.com/2dust/v2rayN/wiki/Description-of-subscription) can use the same URL.
3. Enable periodic updates in the client. ConfigRelay refreshes the feed independently. The client sees new links on its next fetch.

The server listens on `127.0.0.1:17890`. It checks links immediately and waits one hour after each cycle. Keep it running while the client updates. Press Ctrl+C to stop. To refresh every 30 minutes instead, use

```sh
./configrelay serve -interval 30m -source-timeout 15s -timeout 10s -concurrency 4
```

Until the first success, the server returns HTTP 503. After that, failed cycles keep the last successful list available across restarts in `.configrelay/verified.txt`. The GUI and standalone CLI exports are independent of this cache. Use a separate working directory per feed.

## Privacy

- Desktop update checks contact GitHub with the current app version in the user agent. They send no source lists, tokens or VLESS links. See [Software updates](#software-updates) to disable automatic checks.
- A passing check cannot establish operator trust. The proxy sees your IP address, VLESS credential, and test destination.
- Keep source URLs, exported files, and clipboard contents private. The repository ignores the default data files and `.configrelay/`. Protect custom filenames separately.
- Anyone on the device with the private subscription URL can read the credentials. To rotate the URL, stop the server, move `.configrelay/subscription.url` aside, restart, and update your client.

## Build from source

Use Go 1.26.2 as declared in `go.mod`. From the repository root, run

```sh
go build -o configrelay .
./configrelay gui
```

On Windows, build with `go build -o configrelay.exe .`. You can also launch directly from source on any platform with `go run . gui`.

### Tests and releases

```sh
go test ./...
go test -race ./...
go vet ./...
```

Run `bash scripts/release.sh` with Go, zip, and shasum installed to build six portable ZIP archives and four Linux and Windows desktop ZIPs in `dist/` for amd64 and arm64. On macOS the script also builds the app ZIP and DMG. Verify the files from inside `dist/` with `shasum -a 256 -c SHA256SUMS`.

To build the native interface directly on Linux or Windows, use the matching command below. Keep the executable in a stable location so workers and background services can start it again.

```sh
# Linux
go build -tags desktop -o ConfigRelay .
# Windows PowerShell
go build -tags desktop -ldflags "-H=windowsgui" -o ConfigRelay.exe .
```

For the native app alone, use macOS with Xcode command line tools and Swift installed.

```sh
go test -tags macapp ./...
bash scripts/macos.sh
open dist/ConfigRelay-macOS.dmg
```

Use `go run -tags macapp .` for a development window. Use an installed app for background work so its executable remains available to Xray workers. To sign and notarize the app and DMG locally, configure `MAC_SIGN_IDENTITY` with a Developer ID Application identity, `MAC_KEYCHAIN` with its keychain path and `MAC_NOTARY_PROFILE` with a stored notarytool profile. Then run `bash scripts/macos.sh v1.2.3 release` with the actual version. This Apple signing step is separate from updater signatures.

The release workflow accepts stable `vX.Y.Z` tags. Linux, Windows and macOS builds run in parallel. Each runner verifies modules and builds its own amd64 and arm64 archives. Linux runs race tests, vet and tray tests. macOS tests the native app and packages the universal ZIP and DMG. Once all three jobs pass, a separate Ubuntu job checks for all 12 files, generates one checksum manifest, optionally signs it and publishes the release. Without a configured signing key it publishes checksums and manual-download builds only.

#### Enable signed updates for releases

Generate one long-lived key pair outside the checkout on a trusted machine.

```sh
go run ./scripts/sign generate "$HOME/.configrelay-signing-seed"
```

Save the printed public key as the GitHub Actions repository variable `UPDATE_PUBLIC_KEY`. Store the contents of the private seed file as the Actions secret `UPDATE_SIGNING_SEED`. Keep a secure backup and never commit the seed. Protect release tags and review workflow changes before tagging. Replacing the key requires a manual upgrade for clients trusting the old key.

With the public key set, a missing or mismatched secret fails the release. The signing step publishes `SHA256SUMS.sig` alongside `SHA256SUMS`. This signature authenticates updater packages and is separate from Apple code signing and notarization.

## Website

The [release dashboard](https://milwad-dev.github.io/ConfigRelay/#releases) shows GitHub stars, the latest stable version, and downloads by OS and release. Counts include desktop and CLI packages, including repeat downloads and prereleases. They do not measure installations or unique users.

See the [website guide](website/README.md) to preview the landing page, update screenshots, or configure GitHub Pages deployment.
