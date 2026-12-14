# ConfigRelay

## Roadmap

1. Local CLI (implemented) — validate VLESS link structure, deduplicate and export for clipboard import.
2. Connection checks (implemented) — verify HTTPS through supported VLESS proxies and rank passing links by latency.
3. Automated sources (implemented) — fetch subscriptions and public Telegram posts, track origins and preserve the last successful refresh.
4. Client integration (implemented) — serve verified links over loopback, refresh automatically and package desktop releases.
5. Desktop UI (implemented) — select sources, monitor checks and copy or save verified links.

## Desktop interface

Run `./configrelay gui` on macOS or Linux, `.\configrelay.exe gui` on Windows,
or `go run . gui` from the source directory. The binary includes the interface.
It opens a Chrome, Chromium or Edge app window where available, with a default
browser fallback. It uses a temporary port on 127.0.0.1 and a private session.
Keep the terminal open while using it. Press Ctrl+C there to stop the server.

1. Select names from `sources.txt` or specify a different list with
   `./configrelay gui -input my-sources.txt`. Without a sources file, choose
   **Add source** to enter an HTTPS subscription, public Telegram URL or pasted
   VLESS links. **Load links from file** reads plain text up to 4 MiB.
2. Choose the number of parallel checks and timeout, then **Run check**.
   The interface fetches selected sources and shows live results for supported
   links. Unsupported links are counted separately. Stop a check at any time.
3. Use **Copy** for one server or **Copy links** for the whole ranked list.
   Import from the clipboard in v2rayN and clear the clipboard afterward.
   **Save file** downloads a private list of links as `verified.txt`.

The interface keeps the last successful results in the current window if a
check fails or stops. Reloading clears those results and any temporary sources.
The GUI leaves your CLI exports and automatic subscription unchanged. For
periodic client updates, see [Connect a desktop client](#connect-a-desktop-client).

## Usage

Put one VLESS link per line in configs.txt. With Go 1.26.2 run

    go run . run -input configs.txt -output relay.txt

Or run the binary with ./configrelay run (same defaults).
Use - for stdin or stdout. After success, copy relay.txt into a client supporting VLESS clipboard import.
On macOS use pbcopy < relay.txt.

Blank lines and # comments are skipped. A UUID, host and explicit port are required.
Only labels are ignored when comparing links. The first label wins.
Transport options pass through unchecked. Reachability and operator trust are unverified.
Keep files private. A failed run preserves the previous export.

## Check connectivity

Run the online check directly on configs.txt or use the offline export as input.

    go run . check
    ./configrelay check -input relay.txt -output verified.txt -timeout 10s -concurrency 4
    ./configrelay check -input - -output - < configs.txt

The defaults are configs.txt, verified.txt, four simultaneous checks (range 1–128)
and a 10-second deadline per link. The deadline starts when a worker takes the link.
Only passing links are exported, fastest first. Timings and counts go to stderr.
If processing fails or no links pass, the command exits unsuccessfully and leaves
the previous export in place.

The built-in checker supports VLESS over TCP with `security=tls`. Use `type=tcp`,
`type=raw` or omit the type. Optional parameters are `sni` (defaults to the proxy
host), `encryption=none`, `headerType=none` and an empty `flow`. Other options,
repeated parameters, WebSocket, gRPC, REALITY and Vision are counted as unsupported
and skipped. The offline `run` command still passes transport options through.

Each check connects to the proxy and sends an HTTPS GET through it to
`https://connectivitycheck.gstatic.com/generate_204`. Both TLS certificates must
validate. Only HTTP 204 passes. Redirects are never followed. Latency includes
proxy connection setup, both TLS handshakes and receipt of the response headers.
The proxy sees your IP, VLESS credential and destination. Use links you trust.
A pass only confirms reachability from your network at the time of the check.

## Refresh from online sources

Create a private `sources.txt` with one unique name and HTTPS URL per line.
Replace these examples with your own trusted sources. Names can contain letters,
digits and internal hyphens. Blank lines and lines starting with `#` are ignored.

    personal https://example.org/subscription
    channel https://t.me/example_channel
    single-post https://t.me/another_channel/123

Run a refresh once, then check the collected links. Using `&&` skips the check
if the refresh fails.

    go run . refresh && go run . check -input collected.txt

The default output is `collected.txt`. Each link is preceded by `# source`
comments listing its source names and any public post URLs. The first label
wins across sources. Both `run` and `check` ignore these comments. To export
only the links or use custom paths, run either of these commands.

    ./configrelay refresh -input - -output - < sources.txt
    ./configrelay refresh -input sources.txt -output collected.txt -timeout 20s

Subscriptions can be plain text with one URI per line or a Base64 encoding
of that list (standard or URL-safe). Telegram channels use the latest public
preview page. A post URL selects only that post. Private channels, history
pagination and redirects are unsupported.

Each refresh reads up to 64 sources in order, with a default timeout of 15 seconds
per source, a 4 MiB limit per response and a 32 MiB total limit. Every source
must return HTTP 200 and at least one structurally valid VLESS link. Otherwise
the command exits unsuccessfully and preserves the previous file. Collection
doesn't connect to the proxies. Keep subscription URLs and exported credentials
private. The default source and output files are ignored by Git.

## Connect a desktop client

Configure `sources.txt` as above. From the same working directory each time, run

    ./configrelay serve

The server listens only on 127.0.0.1. It collects and verifies links immediately,
then waits one hour after each cycle before rereading the sources. Keep it running
while the client updates. Stop with Ctrl+C. To customize the defaults, use

    ./configrelay serve -input sources.txt -port 17890 -interval 30m -source-timeout 15s -timeout 10s -concurrency 4

### Set up v2rayN

1. Wait for `Verified subscription updated.` Copy the private URL from
   `.configrelay/subscription.url`. On macOS, use `pbcopy < .configrelay/subscription.url`.
2. In v2rayN's subscription group settings, add a group named ConfigRelay and
   paste the URL. Save it and update that group directly, without a proxy.
3. Enable periodic subscription updates in the client. ConfigRelay refreshes
   the feed independently. The client sees new links on its next fetch.

Clients that accept [Base64 subscriptions of VLESS links](https://github.com/2dust/v2rayN/wiki/Description-of-subscription)
can use the same URL. Keep the URL private. Anyone on the device who has it can
read the credentials. Use the same port and working directory to keep the URL
stable. To rotate it, stop the server, move the URL file aside and restart.

Only passing links are served, fastest first. Failed cycles leave the last
successful list available, including across restarts. Until the first success
the server returns HTTP 503. The private cache is `.configrelay/verified.txt`.
Use a separate working directory per feed to avoid sharing cached links.
The standalone `verified.txt` and `collected.txt` exports are left untouched.

## Release builds

Run `bash scripts/release.sh` from the repository root with Go, zip and shasum
installed. It writes six ZIP archives to `dist/` for macOS (darwin), Linux and
Windows on amd64 and arm64. Each contains the CLI and this README. Verify the
archives from inside `dist/` with `shasum -a 256 -c SHA256SUMS`.

Pushing a version tag matching `v*` triggers the GitHub Actions release workflow.
It runs race tests and vet before publishing the unsigned archives and checksums
to GitHub Releases.
