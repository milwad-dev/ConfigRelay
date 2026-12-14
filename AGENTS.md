# ConfigRelay

ConfigRelay is an open-source Go CLI that helps users find VLESS configurations that work from their own network and import them into an existing V2Ray-compatible client. Users can build it from source or run a local binary. The long-term goal is to automate collection, verification and client refresh on the user's device.

## Current implementation

Phase 1 runs offline. In main.go, validHost and valid check link structure, collect removes duplicates and run handles the CLI and file output. main_test.go covers collection. The module is github.com/milwad-dev/ConfigRelay. Use the Go version declared in go.mod.

Run the CLI with `go run . run -input configs.txt -output relay.txt`. Input contains one VLESS URI per line. Blank lines and comments beginning with # are skipped. Links that differ only by fragment keep the first label. Users copy the exported list into their client.

Preserve these behaviors when extending the CLI.

- Keep run offline. Structural validity alone says nothing about reachability or operator trust.
- Accept - for stdin or stdout. Keep exported links on stdout and diagnostics on stderr. Avoid printing credentials in logs or test failures.
- Preserve the previous export when processing fails or no links qualify. Write successful file exports through a temporary file and rename it.

## Next milestone — Phase 2

Add a separate check command that reuses the parser and deduplication logic. Send an HTTPS request through each supported proxy, verify the expected response and measure elapsed time. Bound concurrency and apply a deadline per candidate. Report unsupported transports separately from failed checks. Export only passing links, fastest first, to verified.txt by default.

Use local fixtures to test success, invalid responses, timeouts, ranking and preservation of earlier exports. Document the supported transports and test endpoint in README.md.

## Later milestones

3. Collect subscriptions and public Telegram posts, track each link's origin and preserve the last successful refresh.
4. Integrate with a desktop client through a loopback subscription or supported import mechanism. Publish cross-platform binaries.
5. Add a desktop interface for source selection, check progress and import.

## Working in this repository

Edit the checkout directly. Keep CLI behavior and README examples in sync. Format changed Go files with gofmt, then run `go test ./...`, `go vet ./...` and `go build -o configrelay .`. Use `go test -race ./...` for concurrency changes. Keep real configuration lists, credentials and generated binaries out of Git.
