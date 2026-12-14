package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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

func collect(input io.Reader) ([]byte, error) {
	scanner := bufio.NewScanner(input)
	seen := map[string]bool{}
	var output bytes.Buffer
	rejected, duplicates := 0, 0
	for scanner.Scan() {
		link := strings.TrimSpace(scanner.Text())
		key, _, _ := strings.Cut(link, "#")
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
		fmt.Fprintln(&output, link)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	fmt.Fprintf(os.Stderr, "%d structurally valid, %d rejected, %d duplicates. Connectivity untested.\n", len(seen), rejected, duplicates)
	if output.Len() == 0 {
		return nil, errors.New("no usable VLESS links")
	}

	return output.Bytes(), nil
}

func run() error {
	flags := flag.NewFlagSet("configrelay run", flag.ContinueOnError)
	source := flags.String("input", "configs.txt", "input file or - for stdin")
	target := flags.String("output", "relay.txt", "output file or - for stdout")
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "run" {
		args = args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: configrelay run [-input file] [-output file]")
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

	data, err := collect(input)
	if err != nil {
		return err
	}
	if *target == "-" {
		_, err = os.Stdout.Write(data)
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(*target), ".relay-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}

	return os.Rename(tmp.Name(), *target)
}

func main() {
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
