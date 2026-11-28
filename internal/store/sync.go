package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Sync between desks reads events in the order this store inserted them:
// the events table's rowid. Events are never updated or deleted, so rowids
// only grow, and "every event after rowid N" is exactly what a peer that has
// read up to N lacks. An event's id cannot serve: ids are minted on each
// machine's clock, and an event imported late can carry an older one.
//
// The peers table is per machine, like drafts: what this desk has sent each
// peer and read from it. deskmeta holds the desk's id, which a peer keeps
// beside its cursors, so a desk rebuilt from scratch (new id, rowids from 1)
// is read again from the start instead of from a cursor that no longer means
// anything.
const syncSchema = `
CREATE TABLE IF NOT EXISTS deskmeta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS peers (
  host      TEXT PRIMARY KEY,
  desk      TEXT NOT NULL DEFAULT '', -- the peer's desk id when last seen
  pushed    INTEGER NOT NULL DEFAULT 0, -- our rowid the peer has taken in
  pulled    INTEGER NOT NULL DEFAULT 0, -- the peer's rowid we have taken in
  ok        TEXT NOT NULL DEFAULT '', -- last exchange that worked (RFC 3339)
  error     TEXT NOT NULL DEFAULT '', -- why the last one failed; '' once one works
  failing   TEXT NOT NULL DEFAULT ''  -- when the current run of failures began
);
`

// DeskID is this desk's id, made on first use.
func (s *Store) DeskID() (string, error) {
	var id string
	err := s.DB.QueryRow("SELECT value FROM deskmeta WHERE key = 'desk'").Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	if _, err := s.DB.Exec("INSERT OR IGNORE INTO deskmeta (key, value) VALUES ('desk', ?)", hex.EncodeToString(b)); err != nil {
		return "", err
	}
	err = s.DB.QueryRow("SELECT value FROM deskmeta WHERE key = 'desk'").Scan(&id)
	return id, err
}

// MaxSeq is the rowid of the newest event inserted here (0 when empty).
func (s *Store) MaxSeq() (int64, error) {
	var n int64
	err := s.DB.QueryRow("SELECT coalesce(max(rowid), 0) FROM events").Scan(&n)
	return n, err
}

// EventsAfter returns at most limit events inserted after rowid seq, in
// insertion order, and the rowid of the last one returned (seq when none).
func (s *Store) EventsAfter(seq int64, limit int) ([]Event, int64, error) {
	rows, err := s.DB.Query("SELECT rowid, "+cols+" FROM events WHERE rowid > ? ORDER BY rowid LIMIT ?", seq, limit)
	if err != nil {
		return nil, seq, err
	}
	defer rows.Close()
	var out []Event
	last := seq
	for rows.Next() {
		var e Event
		var meta string
		if err := rows.Scan(&last, &e.ID, &e.TS, &e.Host, &e.Kind, &e.Path, &e.Ref, &e.Level,
			&e.Title, &e.Body, &meta); err != nil {
			return nil, seq, err
		}
		e.Meta = []byte(meta)
		out = append(out, e)
	}
	return out, last, rows.Err()
}

// ImportEvents inserts the events whose ids are new, in one transaction,
// and returns those actually added. Events of kinds this version does not
// know are left out and counted in Skipped, as Import does.
func (s *Store) ImportEvents(in []Event) ([]Event, error) {
	known := make([]Event, 0, len(in))
	for _, e := range in {
		if err := Validate(e); errors.Is(err, ErrUnknownKind) {
			s.Skipped++
			continue
		} else if err != nil {
			return nil, err
		}
		known = append(known, e)
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var added []Event
	for _, e := range known {
		res, err := tx.Exec(strings.Replace(insertSQL, "INSERT", "INSERT OR IGNORE", 1),
			e.ID, e.TS, e.Host, e.Kind, e.Path, null(e.Ref), null(e.Level), null(e.Title),
			null(e.Body), string(e.Meta))
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added = append(added, e)
		}
	}
	return added, tx.Commit()
}

// Peer is what this desk knows of syncing with one other desk.
type Peer struct {
	Host    string `json:"host"`
	Desk    string `json:"desk"`
	Pushed  int64  `json:"pushed"`
	Pulled  int64  `json:"pulled"`
	OK      string `json:"ok,omitempty"`
	Error   string `json:"error,omitempty"`
	Failing string `json:"failing,omitempty"`
}

// Peers returns every peer this desk has synced with, by host.
func (s *Store) Peers() ([]Peer, error) {
	rows, err := s.DB.Query("SELECT host, desk, pushed, pulled, ok, error, failing FROM peers ORDER BY host")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Peer
	for rows.Next() {
		var p Peer
		if err := rows.Scan(&p.Host, &p.Desk, &p.Pushed, &p.Pulled, &p.OK, &p.Error, &p.Failing); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PeerState returns what this desk knows of syncing with host (zero values
// for a peer never synced).
func (s *Store) PeerState(host string) (Peer, error) {
	p := Peer{Host: host}
	err := s.DB.QueryRow("SELECT desk, pushed, pulled, ok, error, failing FROM peers WHERE host = ?", host).
		Scan(&p.Desk, &p.Pushed, &p.Pulled, &p.OK, &p.Error, &p.Failing)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	return p, err
}

// AdoptPeerDesk records key as what host's cursors are relative to (its
// desk id and the kinds both sides know). When it differs from the key
// recorded before, both cursors start over and reset is true; a first key
// is adopted without a reset, the cursors being 0 already.
func (s *Store) AdoptPeerDesk(host, key string) (reset bool, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var old string
	err = tx.QueryRow("SELECT desk FROM peers WHERE host = ?", host).Scan(&old)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.Exec("INSERT INTO peers (host, desk) VALUES (?, ?)", host, key)
	case err != nil:
		return false, err
	case old == key:
		return false, nil
	case old == "":
		_, err = tx.Exec("UPDATE peers SET desk = ? WHERE host = ?", key, host)
	default:
		reset = true
		_, err = tx.Exec("UPDATE peers SET desk = ?, pushed = 0, pulled = 0 WHERE host = ?", key, host)
	}
	if err != nil {
		return false, err
	}
	return reset, tx.Commit()
}

// SetPeerCursor moves one of host's cursors (pushed or pulled) to value,
// only while its key is still key: a cursor read from a desk that has since
// been replaced must not land on the new one's.
func (s *Store) SetPeerCursor(host, field string, value int64, key string) error {
	if field != "pushed" && field != "pulled" {
		return fmt.Errorf("no peer cursor %q", field)
	}
	_, err := s.DB.Exec("UPDATE peers SET "+field+" = ? WHERE host = ? AND desk = ?", value, host, key)
	return err
}

// MetaSwap stores value under key in deskmeta and reports whether it
// changed (a first value counts as a change only when one was stored).
func (s *Store) MetaSwap(key, value string) (changed bool, err error) {
	var old string
	err = s.DB.QueryRow("SELECT value FROM deskmeta WHERE key = ?", key).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	had := err == nil
	if had && old == value {
		return false, nil
	}
	_, err = s.DB.Exec("INSERT INTO deskmeta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	return had, err
}

// PeerResult records how an exchange with host ended: at is when, and err
// is empty when it worked.
func (s *Store) PeerResult(host, at, errText string) error {
	if errText == "" {
		_, err := s.DB.Exec(`INSERT INTO peers (host, ok) VALUES (?, ?)
ON CONFLICT(host) DO UPDATE SET ok = excluded.ok, error = '', failing = ''`, host, at)
		return err
	}
	_, err := s.DB.Exec(`INSERT INTO peers (host, error, failing) VALUES (?, ?, ?)
ON CONFLICT(host) DO UPDATE SET error = excluded.error,
  failing = CASE WHEN peers.failing = '' THEN excluded.failing ELSE peers.failing END`, host, errText, at)
	return err
}

// ResetPeer forgets both cursors for host, so the next exchange sends and
// reads everything again (a union, so nothing is duplicated).
func (s *Store) ResetPeer(host string) error {
	_, err := s.DB.Exec("UPDATE peers SET pushed = 0, pulled = 0, desk = '' WHERE host = ?", host)
	return err
}
