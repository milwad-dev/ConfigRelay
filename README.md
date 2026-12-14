# ConfigRelay

## Roadmap

1. Local CLI (implemented) — validate VLESS link structure, deduplicate and export for clipboard import.
2. Connection checks (implemented) — verify HTTPS through supported VLESS proxies and rank passing links by latency.
3. Automated sources — fetch subscriptions and public Telegram posts, track origins and preserve the last successful refresh.
4. Client integration — verify loopback subscription refresh with a desktop client, add direct import where supported and publish cross-platform binaries.
5. Desktop UI — source selection, test progress and import controls.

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
