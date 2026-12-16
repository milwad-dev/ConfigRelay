package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

const dayMS = int64(24 * time.Hour / time.Millisecond)

func historyID(link string) string {
	h := sha256.Sum256([]byte(linkKey(link)))
	return hex.EncodeToString(h[:])
}

func networkName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "default"
	}
	return strings.ToLower(name)
}

func validNetwork(name string) bool {
	return len([]rune(name)) <= 64 && !strings.Contains(name, "://") && !strings.ContainsAny(name, "\r\n\x00")
}

// Server addresses help users recognize entries. Never persist full links,
// source names, query parameters, fragments, raw probe errors or credentials.
type linkHistory struct {
	ID, Host, Transport                          string
	Favorite, Pinned                             bool
	Checks, Passed, Streak, Day, Week, Score     int
	Last, LastSuccess, MeanMS                    int64
	Recent                                       []int64 // newest first, -1 marks a failed check
	dayChecks, dayPassed, weekChecks, weekPassed int
	totalMS                                      int64
}

func (h *linkHistory) add(now, at, ms int64) {
	if h.Checks == 0 {
		h.Last = at
	}
	h.Checks++
	if len(h.Recent) < 24 {
		h.Recent = append(h.Recent, ms)
	}
	if now-at < dayMS {
		h.dayChecks++
	}
	if now-at < 7*dayMS {
		h.weekChecks++
	}
	if ms < 0 {
		return
	}
	if h.LastSuccess == 0 {
		h.LastSuccess = at
	}
	if h.Streak == h.Checks-1 {
		h.Streak++
	}
	h.Passed++
	h.totalMS += ms
	if now-at < dayMS {
		h.dayPassed++
	}
	if now-at < 7*dayMS {
		h.weekPassed++
	}
}

func (h *linkHistory) finish(now int64) {
	h.Day, h.Week = -1, -1
	if h.dayChecks > 0 {
		h.Day = percent(h.dayPassed, h.dayChecks)
	}
	if h.weekChecks > 0 {
		h.Week = percent(h.weekPassed, h.weekChecks)
	}
	if h.Passed == 0 {
		return
	}
	h.MeanMS = h.totalMS / int64(h.Passed)
	// Weight the last day 4x and the rest of the week 2x. One success
	// and one failure as a prior keep a lone success from dominating.
	wins := h.Passed + h.weekPassed + 2*h.dayPassed
	trials := h.Checks + h.weekChecks + 2*h.dayChecks
	stability := float64(wins+1) / float64(trials+2)
	speed := 500 / (500 + float64(h.MeanMS))
	freshness := math.Exp2(-float64(max(0, now-h.LastSuccess)) / float64(dayMS))
	h.Score = int(math.Round(70*stability + 20*speed + 10*freshness))
}

const historySchema = `
CREATE TABLE IF NOT EXISTS links(
 network TEXT NOT NULL, id TEXT NOT NULL, host TEXT NOT NULL, transport TEXT NOT NULL,
 favorite INTEGER NOT NULL DEFAULT 0, pinned INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(network,id)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS samples(
 network TEXT NOT NULL, id TEXT NOT NULL, at INTEGER NOT NULL, ms INTEGER NOT NULL, expires INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS sample_link ON samples(network,id,at DESC);
CREATE INDEX IF NOT EXISTS sample_expiry ON samples(expires);
`

type historyChange struct {
	ID               string
	Favorite, Pinned *bool
}

type historyRequest struct {
	dir, network string
	now          time.Time
	days         int
	observations []result
	change       *historyChange
	clear        bool
}

// Serialize writes with SQLite across the desktop and background processes.
// A check, expiration and its ranking snapshot commit as one transaction.
func (q historyRequest) run(ctx context.Context) (map[string]*linkHistory, error) {
	if q.dir == "" || !validNetwork(q.network) || q.days < 0 || q.days > 365 {
		return nil, errors.New("invalid history settings")
	}
	if err := os.MkdirAll(q.dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(q.dir, "history.sqlite")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, "PRAGMA busy_timeout=5000"); err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, historySchema); err != nil {
		return nil, err
	}
	now := q.now.UnixMilli()
	network := networkName(q.network)
	if _, err = tx.ExecContext(ctx, "DELETE FROM samples WHERE expires<=?", now); err != nil {
		return nil, err
	}
	if q.clear {
		if _, err = tx.ExecContext(ctx, "DELETE FROM samples WHERE network=?", network); err != nil {
			return nil, err
		}
	}
	if q.days > 0 {
		if _, err = tx.ExecContext(ctx, "DELETE FROM samples WHERE network=? AND at<=?", network, now-int64(q.days)*dayMS); err != nil {
			return nil, err
		}
		link, err := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO links(network,id,host,transport) VALUES(?,?,?,?)")
		if err != nil {
			return nil, err
		}
		defer link.Close()
		sample, err := tx.PrepareContext(ctx, "INSERT INTO samples(network,id,at,ms,expires) VALUES(?,?,?,?,?)")
		if err != nil {
			return nil, err
		}
		defer sample.Close()
		for _, r := range q.observations {
			id := historyID(r.link)
			if _, err = link.ExecContext(ctx, network, id, r.proxy.Host, transportName(r.proxy)); err != nil {
				return nil, err
			}
			ms := int64(-1)
			if r.passed {
				ms = r.elapsed.Milliseconds()
			}
			if _, err = sample.ExecContext(ctx, network, id, now, ms, now+int64(q.days)*dayMS); err != nil {
				return nil, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE NOT EXISTS (SELECT 1 FROM samples WHERE samples.network=links.network AND samples.id=links.id)"); err != nil {
		return nil, err
	}
	if c := q.change; c != nil {
		res, err := tx.ExecContext(ctx, "UPDATE links SET favorite=coalesce(?,favorite),pinned=coalesce(?,pinned) WHERE network=? AND id=?", c.Favorite, c.Pinned, network, c.ID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, sql.ErrNoRows
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT l.id,l.host,l.transport,l.favorite,l.pinned,s.at,s.ms
 FROM samples s JOIN links l ON l.network=s.network AND l.id=s.id
 WHERE s.network=? ORDER BY s.id,s.at DESC,s.rowid DESC`, network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stats := map[string]*linkHistory{}
	for rows.Next() {
		var id, host, transport string
		var favorite, pinned bool
		var at, ms int64
		if err = rows.Scan(&id, &host, &transport, &favorite, &pinned, &at, &ms); err != nil {
			return nil, err
		}
		h := stats[id]
		if h == nil {
			h = &linkHistory{ID: id, Host: host, Transport: transport, Favorite: favorite, Pinned: pinned}
			stats[id] = h
		}
		h.add(now, at, ms)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, h := range stats {
		h.finish(now)
	}
	return stats, tx.Commit()
}

func (b *checkBatch) recordHistory(ctx context.Context) error {
	dir := b.historyDir
	if dir == "" {
		var err error
		dir, err = profileDir()
		if err != nil {
			return err
		}
	}
	q := historyRequest{dir: dir, network: b.Network, now: time.Now(), days: b.HistoryDays}
	for i := range b.results {
		r := &b.results[i]
		r.history = nil
		if r.observed {
			q.observations = append(q.observations, *r)
		}
	}
	stats, err := q.run(ctx)
	if err != nil {
		return err
	}
	for i := range b.results {
		r := &b.results[i]
		r.history = stats[historyID(r.link)]
	}
	return nil
}

func (d *desktop) historyAPI(w http.ResponseWriter, r *http.Request) {
	q := historyRequest{dir: d.dir, network: r.URL.Query().Get("network"), now: time.Now()}
	if !validNetwork(q.network) {
		http.Error(w, "Invalid network name.", 400)
		return
	}
	switch r.Method {
	case "PATCH":
		var c historyChange
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&c) != nil || len(c.ID) != 64 || c.Favorite == nil && c.Pinned == nil {
			http.Error(w, "Invalid history change.", 400)
			return
		}
		q.change = &c
	case "DELETE":
		q.clear = true
	}
	stats, err := q.run(r.Context())
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "History entry expired.", 404)
		return
	}
	if err != nil {
		http.Error(w, "Cannot access local history.", 500)
		return
	}
	entries := make([]*linkHistory, 0, len(stats))
	for _, h := range stats {
		entries = append(entries, h)
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if a.Last != b.Last {
			return a.Last > b.Last
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.ID < b.ID
	})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(entries)
}
