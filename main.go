package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var uuid = regexp.MustCompile("(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
var label = regexp.MustCompile("(?i)^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func validHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	if len(host) > 253 || strings.Trim(host, "0123456789.") == "" {
		return false
	}
	for part := range strings.SplitSeq(host, ".") {
		if !label.MatchString(part) {
			return false
		}
	}

	return true
}

func valid(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "vless" || u.User == nil || !uuid.MatchString(u.User.String()) || !validHost(u.Hostname()) {
		return false
	}

	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 || (u.Path != "" && u.Path != "/") {
		return false
	}

	_, err = url.ParseQuery(u.RawQuery)

	return err == nil
}

// Some messaging clients escape punctuation in copied Markdown links.
// Only repair explicit escaped schemes, leaving regular URIs untouched.
func normalizeLink(link string) string {
	if strings.HasPrefix(link, `vless\://`) {
		link = "vless://" + strings.TrimPrefix(link, `vless\://`)
		link = strings.ReplaceAll(link, `\.`, ".")
		link = strings.TrimSuffix(link, `\`)
	}

	return link
}

func linkKey(link string) string {
	key, _, _ := strings.Cut(link, "#")

	return key
}

func readLinks(input io.Reader) ([]string, error) {
	return scanLinks(input, os.Stderr)
}

func scanLinks(input io.Reader, diagnostics io.Writer) ([]string, error) {
	scanner := bufio.NewScanner(input)
	seen := map[string]bool{}
	var links []string
	rejected, duplicates := 0, 0
	for scanner.Scan() {
		link := normalizeLink(strings.TrimSpace(scanner.Text()))
		key := linkKey(link)
		if key == "" {
			continue
		}
		if !valid(link) {
			rejected++
			continue
		}
		if seen[key] {
			duplicates++
			continue
		}
		seen[key] = true
		links = append(links, link)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	fmt.Fprintf(diagnostics, "%d structurally valid, %d rejected, %d duplicates.\n", len(links), rejected, duplicates)
	if len(links) == 0 {
		return nil, errors.New("no usable VLESS links")
	}

	return links, nil
}

func collect(input io.Reader) ([]byte, error) {
	links, err := readLinks(input)
	if err != nil {
		return nil, err
	}

	fmt.Fprintln(os.Stderr, "Connectivity untested.")

	return []byte(strings.Join(links, "\n") + "\n"), nil
}

func run() error {
	return execute(os.Args[1:], defaultProbe)
}

func execute(args []string, probe httpsProbe) error {
	return executeWithTransport(args, probe, http.DefaultTransport)
}

func executeWithTransport(args []string, probe httpsProbe, transport http.RoundTripper) error {
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		fmt.Println("ConfigRelay", version)
		return nil
	}
	if len(args) > 0 && args[0] == "update" {
		return updateCommand(args[1:])
	}
	if len(args) > 0 && args[0] == "service" {
		return service(args[1:], probe, transport)
	}
	if len(args) > 0 && args[0] == "gui" {
		return gui(args[1:], probe, transport)
	}
	if len(args) > 0 && args[0] == "serve" {
		return serve(args[1:], probe, transport)
	}
	command, output := "run", "relay.txt"
	if len(args) > 0 && (args[0] == "run" || args[0] == "check" || args[0] == "refresh") {
		command = args[0]
		args = args[1:]
	}
	flags := flag.NewFlagSet("configrelay "+command, flag.ContinueOnError)
	var timeout time.Duration
	var concurrency int
	var options checkOptions
	var collection collectionOptions
	var report string
	defaultInput := "configs.txt"
	if command == "refresh" {
		collection.flags(flags)
		defaultInput, output = "sources.txt", "collected.txt"
		flags.DurationVar(&timeout, "timeout", 15*time.Second, "deadline per source")
	}
	if command == "check" {
		options.flags(flags)
		flags.StringVar(&report, "report", "", "write a redacted JSON diagnostic report to a separate file")
		output = "verified.txt"
		flags.DurationVar(&timeout, "timeout", 10*time.Second, "deadline per link")
		flags.IntVar(&concurrency, "concurrency", 4, "maximum parallel checks (1-128)")
	}
	source := flags.String("input", defaultInput, "input file or - for stdin")
	target := flags.String("output", output, "output file or - for stdout")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument, see configrelay %s -help", command)
	}
	if command == "check" && (timeout <= 0 || concurrency < 1 || concurrency > 128) {
		return errors.New("timeout must be positive and concurrency must be between 1 and 128")
	}
	if command == "refresh" && (!collection.validCollection() || collection.TelegramLimit == 0) {
		return errors.New("telegram-limit must be 10, 25, 50 or 100")
	}
	if command == "refresh" && timeout <= 0 {
		return errors.New("timeout must be positive")
	}

	input := os.Stdin
	if *source != "-" {
		file, err := os.Open(*source)
		if err != nil {
			return err
		}
		defer file.Close()
		input = file
		if dest, err := os.Stat(*target); err == nil && *target != "-" {
			info, err := file.Stat()
			if err != nil {
				return err
			}
			if os.SameFile(info, dest) {
				return errors.New("choose a separate output file")
			}
		}
	}

	var data []byte
	var err error
	switch command {
	case "refresh":
		data, err = collection.refresh(input, transport, timeout, *target != "-", nil)
	case "check":
		if report != "" && (report == "-" || samePath(report, *source) || samePath(report, *target)) {
			return errors.New("choose a separate report file")
		}
		batch, e := options.prepare(input)
		if e != nil {
			return e
		}
		data, err = batch.execute(context.Background(), timeout, concurrency, probe.verify, nil, 0)
		if report != "" {
			encoded, e := json.MarshalIndent(batch.diagnostics(), "", "  ")
			if e != nil {
				return e
			}
			if e = writeAtomic(report, append(encoded, '\n')); e != nil {
				return e
			}
		}
	default:
		data, err = collect(input)
	}
	if err != nil {
		return err
	}
	if *target == "-" {
		_, err = os.Stdout.Write(data)
		return err
	}

	return writeAtomic(*target, data)
}

func samePath(a, b string) bool {
	if b == "-" {
		return false
	}
	x, _ := filepath.Abs(a)
	y, _ := filepath.Abs(b)
	if x == y {
		return true
	}
	ai, ae := os.Stat(a)
	bi, be := os.Stat(b)
	return ae == nil && be == nil && os.SameFile(ai, bi)
}

func writeAtomic(target string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".relay-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}

	return os.Rename(tmp.Name(), target)
}

// Desktop builds supply a native window entry point. Worker and
// service processes always dispatch through the normal command line.
var bundleMain func()

func main() {
	if bundleMain != nil && len(os.Args) == 1 {
		bundleMain()
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "internal-xray-check" {
		os.Exit(runXrayWorker(os.Stdin))
	}
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
