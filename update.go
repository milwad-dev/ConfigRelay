package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Set only by the release build. Development builds cannot replace themselves.
var version = "dev"
var updateKey string
var updateFlavor string // "desktop" for native Windows and Linux release archives
var updating atomic.Bool
var installed atomic.Bool

const releases = "https://github.com/milwad-dev/ConfigRelay/releases"
const latestAPI = "https://api.github.com/repos/milwad-dev/ConfigRelay/releases/latest"
const maxArchive = 64 << 20

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func newer(tag, current string) bool {
	a, b := stable.FindStringSubmatch(tag), stable.FindStringSubmatch(current)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

type updater struct {
	current, path string
	desktop       bool
	key           ed25519.PublicKey
	client        *http.Client
}
type updateStatus struct {
	Current, Latest, DownloadURL  string
	Enabled, Available, Installed bool
}

func localUpdater() updater {
	path, err := os.Executable()
	if err != nil {
		path = ""
	}
	key, err := base64.StdEncoding.Strict().DecodeString(updateKey)
	if err != nil {
		key = nil
	}
	return updater{current: version, path: path, desktop: updateFlavor == "desktop", key: key, client: &http.Client{CheckRedirect: releaseRedirect}}
}

func releaseRedirect(r *http.Request, via []*http.Request) error {
	if len(via) > 4 || r.URL.Scheme != "https" || r.URL.User != nil {
		return http.ErrUseLastResponse
	}
	switch r.URL.Host {
	case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return nil
	}
	return http.ErrUseLastResponse
}

func (u updater) macBundle() bool {
	return strings.Contains(strings.ToLower(filepath.ToSlash(u.path)), ".app/contents/")
}

func (u updater) packageName() string {
	if u.macBundle() {
		return "ConfigRelay-macOS.dmg"
	}
	prefix := "configrelay-"
	if u.desktop {
		prefix = "ConfigRelay-Desktop-"
	}
	return prefix + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
}

func (u updater) downloadURL() string {
	return releases + "/latest/download/" + u.packageName()
}

func (u updater) enabled() bool {
	return stable.MatchString(u.current) && len(u.key) == ed25519.PublicKeySize && filepath.IsAbs(u.path) && !u.macBundle()
}

func (u updater) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, errors.New("invalid update URL")
	}
	req.Header.Set("User-Agent", "ConfigRelay/"+u.current)
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, errors.New("GitHub update request failed or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("release request returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, errors.New("release file too large")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid release download")
	}
	return data, nil
}

func (u updater) check(ctx context.Context, apply bool) (updateStatus, error) {
	state := updateStatus{Current: u.current, Enabled: u.enabled()}
	if apply && !state.Enabled {
		return state, errors.New("automatic installation requires a supported build with a release signing key")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	lookup, stop := context.WithTimeout(ctx, 10*time.Second)
	meta, err := u.get(lookup, latestAPI, 1<<20)
	stop()
	if err != nil {
		return state, err
	}
	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
	}
	if json.Unmarshal(meta, &release) != nil || release.Draft || release.Prerelease || !stable.MatchString(release.Tag) {
		return state, errors.New("invalid stable release metadata")
	}
	state.Latest = release.Tag
	state.Available = newer(release.Tag, u.current)
	if state.Available {
		state.DownloadURL = u.downloadURL()
	}
	if !apply || !state.Available {
		return state, nil
	}
	base := releases + "/download/" + release.Tag + "/"
	name := u.packageName()
	sums, err := u.get(ctx, base+"SHA256SUMS", 16384)
	if err != nil {
		return state, err
	}
	sig, err := u.get(ctx, base+"SHA256SUMS.sig", ed25519.SignatureSize)
	if err != nil {
		return state, err
	}
	if !ed25519.Verify(u.key, append([]byte("ConfigRelay "+release.Tag+"\n"), sums...), sig) {
		return state, errors.New("release signature verification failed")
	}
	var digest string
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == name {
			if digest != "" {
				return state, errors.New("duplicate package checksum")
			}
			digest = fields[0]
		}
	}
	if len(digest) != 64 {
		return state, errors.New("missing platform checksum")
	}
	archive, err := u.get(ctx, base+name, maxArchive)
	if err != nil {
		return state, err
	}
	hash := sha256.Sum256(archive)
	if hex.EncodeToString(hash[:]) != digest {
		return state, errors.New("package checksum mismatch")
	}
	if ctx.Err() != nil {
		return state, ctx.Err()
	}
	if err := installArchive(u.path, archive, u.desktop); err != nil {
		return state, err
	}
	state.Installed = true
	return state, nil
}

// Only copy the expected regular file. Never extract paths supplied by the ZIP.
func installArchive(path string, data []byte, desktop bool) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 4 {
		return errors.New("invalid update archive")
	}
	name := "configrelay"
	extras := map[string]bool{"README.md": true}
	if desktop {
		name = "ConfigRelay"
		if runtime.GOOS == "windows" {
			extras["Windows-Licenses.txt"] = true
		} else {
			extras["icon.png"] = true
			extras["install.sh"] = true
		}
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var binary *zip.File
	const limit = 128 << 20
	for _, entry := range z.File {
		if extras[entry.Name] && entry.Mode().IsRegular() {
			delete(extras, entry.Name)
			continue
		}
		if entry.Name != name || binary != nil || !entry.Mode().IsRegular() || entry.UncompressedSize64 == 0 || entry.UncompressedSize64 > limit {
			return errors.New("unexpected update archive contents")
		}
		binary = entry
	}
	if binary == nil {
		return errors.New("missing executable")
	}
	in, err := binary.Open()
	if err != nil {
		return errors.New("cannot open update archive")
	}
	defer in.Close()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("invalid installation path")
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".configrelay-update-*")
	if err != nil {
		return errors.New("installation directory is not writable")
	}
	defer os.Remove(out.Name())
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if err == nil {
		err = out.Chmod(info.Mode().Perm() & 0755)
	}
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil || closeErr != nil || uint64(n) != binary.UncompressedSize64 {
		return errors.New("failed to stage update")
	}
	backup := path + ".previous"
	if runtime.GOOS == "windows" {
		if os.Rename(path, backup) != nil {
			return errors.New("could not back up executable")
		}
	} else {
		// Keep the original in place until the atomic rename succeeds.
		tmp := out.Name() + ".backup"
		if os.Link(path, tmp) != nil {
			return errors.New("could not back up executable")
		}
		defer os.Remove(tmp)
		if os.Rename(tmp, backup) != nil {
			return errors.New("could not save backup")
		}
	}
	if os.Rename(out.Name(), path) != nil {
		if runtime.GOOS == "windows" && os.Rename(backup, path) != nil {
			return errors.New("restore the .previous executable manually")
		}
		return errors.New("could not replace executable")
	}
	return nil
}

func update(ctx context.Context, apply bool) (updateStatus, error) {
	if !updating.CompareAndSwap(false, true) {
		return updateStatus{}, errors.New("update in progress")
	}
	defer updating.Store(false)
	if installed.Load() {
		return updateStatus{}, errors.New("restart ConfigRelay to finish updating")
	}
	if apply {
		dir, err := profileDir()
		if err != nil {
			return updateStatus{}, errors.New("cannot locate service configuration")
		}
		if _, err := contactService(dir, "status"); err == nil {
			return updateStatus{}, errors.New("stop the background service before updating")
		}
	}
	state, err := localUpdater().check(ctx, apply)
	if state.Installed {
		installed.Store(true)
	}
	return state, err
}

func updateCommand(args []string) error {
	if len(args) > 1 || len(args) == 1 && args[0] != "-check" {
		return errors.New("usage: configrelay update [-check]")
	}
	s, err := update(context.Background(), len(args) == 0)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Current %s · Latest %s\n", s.Current, s.Latest)
	if s.Available && !s.Installed {
		fmt.Fprintln(os.Stderr, "Update available:", s.DownloadURL)
	}
	if s.Installed {
		fmt.Fprintln(os.Stderr, "Update installed. Restart ConfigRelay.")
	}
	return nil
}

func (d *desktop) updateAPI(w http.ResponseWriter, r *http.Request) {
	u := localUpdater()
	s := updateStatus{Current: version, Enabled: u.enabled(), Installed: installed.Load()}
	if r.Method == "POST" {
		apply := r.URL.Path == "/api/update/install"
		if apply {
			if !d.busy.CompareAndSwap(false, true) {
				http.Error(w, "Check in progress.", 409)
				return
			}
			defer d.busy.Store(false)
		}
		var err error
		s, err = update(r.Context(), apply)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}
