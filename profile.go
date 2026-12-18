package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type savedSource struct {
	Minutes  int    `json:"minutes,omitempty"`
	Name     string `json:"name,omitempty"`
	Title    string `json:"title"`
	Address  string `json:"address,omitempty"`
	Links    string `json:"links,omitempty"`
	Selected bool   `json:"selected"`
}

type profile struct {
	collectionOptions
	checkOptions
	Timeout, Concurrency, Minutes int
	Auto                          bool
	AutoUpdate                    bool
	DisableUpdateChecks           bool
	Sources                       []savedSource
	// Snapshot named sources for a service that can run outside the GUI's working directory.
	Resolved map[string]string `json:",omitempty"`
}

func profileDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "ConfigRelay", "desktop"), nil
}

func (p profile) selection() selection {
	s := selection{collectionOptions: p.collectionOptions, checkOptions: p.checkOptions, Timeout: p.Timeout, Concurrency: p.Concurrency}
	var links []string
	for _, src := range p.Sources {
		if !src.Selected {
			continue
		}
		if src.Name != "" || src.Address != "" {
			s.Intervals = append(s.Intervals, src.Minutes)
		}
		switch {
		case src.Name != "":
			s.Extra = append(s.Extra, p.Resolved[src.Name])
		case src.Address != "":
			s.Extra = append(s.Extra, src.Address)
		default:
			links = append(links, src.Links)
		}
	}
	s.Links = strings.Join(links, "\n")
	return s
}

func (p profile) validate() error {
	if !p.validCollection() || !p.valid() || p.Minutes < 1 || p.Minutes > 10080 || p.Timeout < 1 || p.Timeout > 120 || p.Concurrency < 1 || p.Concurrency > 128 || len(p.Sources) > 64 {
		return errors.New("invalid settings or more than 64 sources")
	}
	seen := map[string]bool{}
	for _, src := range p.Sources {
		if src.Minutes < 0 || src.Minutes > 10080 {
			return errors.New("source interval must be 0-10080 minutes")
		}
		address := src.Address
		if src.Name != "" {
			if seen[src.Name] || address != "" || src.Links != "" || p.Resolved[src.Name] == "" {
				return errors.New("invalid named source")
			}
			seen[src.Name] = true
			address = p.Resolved[src.Name]
		}
		if address != "" {
			if src.Links != "" || len(strings.Fields(address)) != 1 || strings.ContainsAny(address, "\r\n") {
				return errors.New("invalid saved URL")
			}
			if _, err := parseSources(strings.NewReader("saved " + address)); err != nil {
				return errors.New("invalid saved URL")
			}
		} else if _, err := scanLinks(strings.NewReader(src.Links), io.Discard); err != nil {
			return errors.New("a source contains no usable VLESS links")
		}
	}
	if p.Auto {
		if _, err := (&desktop{}).selected(p.selection()); err != nil {
			return err
		}
	}
	return nil
}

func loadProfile(dir string) (*profile, error) {
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var p profile
	if err != nil || json.Unmarshal(data, &p) != nil || p.validate() != nil {
		return nil, errors.New("cannot read saved settings")
	}
	return &p, nil
}

func (d *desktop) settings(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(d.dir, "settings.json")
	switch r.Method {
	case "GET":
		p, err := loadProfile(d.dir)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if p != nil {
			p.Resolved = nil
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p)
	case "PUT", "DELETE":
		if !d.busy.CompareAndSwap(false, true) {
			http.Error(w, "Check in progress.", 409)
			return
		}
		defer d.busy.Store(false)
		if _, err := contactService(d.dir, "status"); err == nil {
			http.Error(w, "Stop the background service before changing saved settings.", 409)
			return
		}
		if r.Method == "DELETE" {
			d.cache = nil
			d.health = nil
			d.last = nil
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				http.Error(w, "Could not clear settings.", 500)
				return
			}
		} else {
			var p profile
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&p) != nil {
				http.Error(w, "Invalid settings or request exceeds 8 MiB.", 400)
				return
			}
			p.Resolved = map[string]string{}
			for _, src := range d.sources {
				for i, item := range p.Sources {
					if item.Name == src.name {
						p.Resolved[src.name] = src.address
						if item.Minutes == 0 {
							p.Sources[i].Minutes = src.minutes
						}
					}
				}
			}
			if err := p.validate(); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			data, err := json.Marshal(p)
			if err != nil || os.MkdirAll(d.dir, 0700) != nil || writeAtomic(path, data) != nil {
				http.Error(w, "Could not save settings.", 500)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "Method not allowed.", 405)
	}
}
