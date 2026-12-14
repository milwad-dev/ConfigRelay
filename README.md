# ConfigRelay

## Roadmap

1. Local CLI (implemented) — validate VLESS link structure, deduplicate and export for clipboard import.
2. Connection checks — test HTTPS responses through a local proxy core with timeouts and limited concurrency. Export only passing links.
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
