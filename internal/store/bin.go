package store

// The recycle bin. Deleting a path (a role with the roles nested under it,
// a run, or a project) is an event like any other, kind "bin" at BinPath,
// so it reaches every desk through sync. Each store applies it as it
// arrives: the events under the path (and the marks naming them) move out
// of the events table into this desk's bin table, so no view sees them,
// and wait there until they are purged, by the age the user sets or by a
// purge event ("delete now"). A restore event moves them back.
//
// A bin event's meta.action says which:
//
//   - delete: meta.target is the path. It takes every event at or under the
//     path that is older than the delete (an event written there later
//     starts the path afresh), then every mark naming one of those. Or
//     meta.ids names single events by their full ids (agent-desk delete
//     --item), taken with the marks naming them. With meta.thread, so is
//     what refers to one of them and is older than the delete: a reply or a
//     step written on a desk that had not caught up. The event names no
//     title, so a purge leaves none behind.
//   - restore: ref is the delete; its events return.
//   - purge: ref is the delete; its events are erased. What stays of them is
//     their ids and paths, so a copy arriving later from a desk that has not
//     caught up is refused rather than brought back.
//   - forget: meta.hashes names the events, by HashID, instead of a path
//     (agent-desk forget, which erases a session): the event that every desk
//     receives says nothing of what it took, no path, title or reason. Each
//     desk hashes its own events' ids to find them, takes the marks naming
//     them as a delete does, and on purge keeps only their ids.
//
// The events table is otherwise append-only: its delete trigger lets rows
// out only while bin_permit has a row, which only this file writes, inside
// the transaction that moves them. Sync reads events by rowid, so a rowid
// must never be handed out twice: seq_floor in deskmeta keeps the highest
// rowid ever used, and every insert takes a rowid above it (insertSQL).

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// BinPath is where bin events live.
const BinPath = "_desk/bin"

// Bin actions.
const (
	BinDelete  = "delete"
	BinRestore = "restore"
	BinPurge   = "purge"
	BinForget  = "forget"
)

// HashID is how a forget names an event: the first 16 hex digits of the
// SHA-256 of its id.
func HashID(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:8])
}

const binSchema = `
CREATE TABLE IF NOT EXISTS bin (
  id     TEXT PRIMARY KEY,
  tomb   TEXT NOT NULL,              -- the delete that took it
  purged INTEGER NOT NULL DEFAULT 0, -- erased: only id, kind, path and ref stay
  ts     TEXT,
  host   TEXT,
  kind   TEXT NOT NULL,
  path   TEXT NOT NULL,
  ref    TEXT,
  level  TEXT,
  title  TEXT,
  body   TEXT,
  meta   TEXT
) STRICT;
CREATE INDEX IF NOT EXISTS bin_tomb ON bin(tomb);
CREATE TABLE IF NOT EXISTS bin_permit (n INTEGER) STRICT;
`

// deleteTrigger replaces the plain append-only delete trigger of stores
// made before the bin (deleteTriggerMarker tells them apart).
const deleteTriggerMarker = "-- bin v1"

const deleteTrigger = `CREATE TRIGGER events_no_delete BEFORE DELETE ON events ` + deleteTriggerMarker + `
WHEN NOT EXISTS (SELECT 1 FROM bin_permit)
BEGIN SELECT RAISE(ABORT, 'events are append-only: DELETE is not allowed'); END`

// markKinds are the kinds that only annotate the event their ref names: a
// delete takes them with it, wherever they live. Content that merely
// answers to a deleted item from elsewhere (a tell --re in another role)
// stays.
var markKinds = []string{"read", "pin", "defer", "notified", "retracted", "answer", "delivered", "undelivered",
	"delivery-state", "taskstate", "recording-used", "filestep"}

// BinMeta is a bin event's meta.
type BinMeta struct {
	Action string   `json:"action"`
	Target string   `json:"target,omitempty"`
	Why    string   `json:"why,omitempty"`
	IDs    []string `json:"ids,omitempty"`    // a delete of single events: their full ids, no Target
	Thread bool     `json:"thread,omitempty"` // with IDs: also what refers to them
	Hashes []string `json:"hashes,omitempty"` // a forget's events, by HashID
}

// IsMarkKind reports whether a delete takes events of kind k along with the
// event they name (markKinds).
func IsMarkKind(k string) bool { return slices.Contains(markKinds, k) }

// BinMetaOf reads e's bin meta.
func BinMetaOf(e Event) BinMeta {
	var m BinMeta
	_ = json.Unmarshal(e.Meta, &m)
	return m
}

// q is what both a transaction and a connection offer.
type q interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func maxRowid(ctx context.Context, x q) (int64, error) {
	var n int64
	err := x.QueryRowContext(ctx, "SELECT coalesce(max(rowid), 0) FROM events").Scan(&n)
	return n, err
}

// tomb is one delete and what followed it.
type tomb struct {
	Event    Event
	Rowid    int64
	Target   string
	IDs      []string        // a delete of single events
	Thread   bool            // with IDs: also what refers to them
	Hashes   map[string]bool // a forget's events, by HashID; nil for a delete
	Restored bool
	Purged   bool // a purge event names it
}

// tombs reads every bin event: the deletes in id order, and the rowids of
// restores and purges by the delete they name.
func tombs(ctx context.Context, x q) ([]*tomb, map[string]int64, map[string]int64, error) {
	rows, err := x.QueryContext(ctx, "SELECT rowid, "+cols+" FROM events WHERE kind = 'bin' ORDER BY id")
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	var out []*tomb
	restores, purges := map[string]int64{}, map[string]int64{}
	for rows.Next() {
		var e Event
		var rowid int64
		var meta string
		if err := rows.Scan(&rowid, &e.ID, &e.TS, &e.Host, &e.Kind, &e.Path, &e.Ref, &e.Level, &e.Title, &e.Body, &meta); err != nil {
			return nil, nil, nil, err
		}
		e.Meta = []byte(meta)
		m := BinMetaOf(e)
		switch m.Action {
		case BinDelete:
			if m.Target != "" {
				out = append(out, &tomb{Event: e, Rowid: rowid, Target: m.Target})
			} else if len(m.IDs) > 0 {
				out = append(out, &tomb{Event: e, Rowid: rowid, IDs: m.IDs, Thread: m.Thread})
			}
		case BinForget:
			// One with no hashes took only files (agent-desk forget's own
			// bin); it is listed all the same.
			t := &tomb{Event: e, Rowid: rowid, Hashes: map[string]bool{}}
			for _, h := range m.Hashes {
				t.Hashes[h] = true
			}
			out = append(out, t)
		case BinRestore:
			if restores[e.Ref] < rowid {
				restores[e.Ref] = rowid
			}
		case BinPurge:
			if purges[e.Ref] < rowid {
				purges[e.Ref] = rowid
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	for _, t := range out {
		_, t.Restored = restores[t.Event.ID]
		_, t.Purged = purges[t.Event.ID]
	}
	return out, restores, purges, nil
}

// applyBin brings the bin up to date with the events inserted after rowid
// before: it carries out the bin events among them, and moves into the bin
// any of them that a standing delete covers.
func applyBin(ctx context.Context, x q, before int64) error {
	var n int
	if err := x.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE kind = 'bin'").Scan(&n); err != nil || n == 0 {
		return err
	}
	ts, restores, _, err := tombs(ctx, x)
	if err != nil {
		return err
	}
	for _, t := range ts {
		if r := restores[t.Event.ID]; r > before && !t.Purged {
			if err := restoreRows(ctx, x, t.Event.ID); err != nil {
				return err
			}
		}
	}
	for _, t := range ts {
		if t.Restored {
			continue
		}
		after := before
		if t.Rowid > before {
			after = 0 // a new delete looks at everything
		} else if live, err := anyLive(ctx, x, t.IDs); err != nil {
			return err
		} else if live {
			// A version without item deletes took this one in and did
			// nothing with it: carry it out now.
			after = 0
		}
		if err := binMove(ctx, x, t, after); err != nil {
			return err
		}
		if t.Purged {
			if err := purgeRows(ctx, x, t.Event.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// inChunks calls f with ids in pieces SQLite takes as parameters, and the
// placeholders for each.
func inChunks(ids []string, f func(marks string, args []any) error) error {
	for len(ids) > 0 {
		chunk := ids[:min(len(ids), 400)]
		ids = ids[len(chunk):]
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		if err := f(strings.TrimSuffix(strings.Repeat("?, ", len(chunk)), ", "), args); err != nil {
			return err
		}
	}
	return nil
}

// anyLive reports whether the events table holds one of ids.
func anyLive(ctx context.Context, x q, ids []string) (bool, error) {
	live := false
	err := inChunks(ids, func(marks string, args []any) error {
		if live {
			return nil
		}
		return x.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM events WHERE kind != 'bin' AND id IN ("+marks+"))", args...).Scan(&live)
	})
	return live, err
}

const binCols = "id, ts, host, kind, path, ref, level, title, body, meta"

// binMove moves into t's bin the events inserted after rowid after that it
// covers: those at or under its target older than it (or those it names),
// then the marks naming anything in its bin, and for a thread's delete what
// else refers to it.
func binMove(ctx context.Context, x q, t *tomb, after int64) error {
	var moved int64
	if t.Hashes != nil {
		n, err := binMoveHashed(ctx, x, t, after)
		if err != nil {
			return err
		}
		moved = n
	} else if t.Target == "" {
		n, err := binMoveIDs(ctx, x, t.Event.ID, t.IDs)
		if err != nil {
			return err
		}
		moved = n
	} else {
		target := t.Target
		res, err := x.ExecContext(ctx, "INSERT OR IGNORE INTO bin (tomb, "+binCols+") SELECT ?, "+binCols+
			" FROM events WHERE rowid > ? AND id < ? AND kind != 'bin' AND (path = ? OR (path >= ? AND path < ?))",
			t.Event.ID, after, t.Event.ID, target, target+"/", target+"0")
		if err != nil {
			return err
		}
		moved, _ = res.RowsAffected()
	}
	refers := "kind IN ('" + strings.Join(markKinds, "', '") + "') AND ref IN (SELECT id FROM bin WHERE tomb = ?)"
	args := []any{t.Event.ID, after, t.Event.ID}
	if t.Thread {
		refers = "(" + refers + " OR kind != 'bin' AND id < ? AND ref IN (SELECT id FROM bin WHERE tomb = ?)" +
			" OR kind = 'task' AND id < ? AND json_extract(meta, '$.parent') IN (SELECT id FROM bin WHERE tomb = ?))"
		args = append(args, t.Event.ID, t.Event.ID, t.Event.ID, t.Event.ID)
	}
	for {
		res, err := x.ExecContext(ctx, "INSERT OR IGNORE INTO bin (tomb, "+binCols+") SELECT ?, "+binCols+
			" FROM events WHERE rowid > ? AND "+refers+" AND id NOT IN (SELECT id FROM bin)", args...)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			break
		}
		moved += n
	}
	if moved == 0 {
		// Nothing new for the bin, but a copy of what it already holds
		// (erased, say) may have arrived again.
		var again bool
		if err := x.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM events WHERE rowid > ? AND id IN (SELECT id FROM bin WHERE tomb = ?))",
			after, t.Event.ID).Scan(&again); err != nil || !again {
			return err
		}
	}
	return deleteEvents(ctx, x, "id IN (SELECT id FROM bin WHERE tomb = ?)", t.Event.ID)
}

// binMoveHashed moves into a forget's bin the events inserted after rowid
// after whose ids hash to one it names.
func binMoveHashed(ctx context.Context, x q, t *tomb, after int64) (int64, error) {
	if len(t.Hashes) == 0 {
		return 0, nil
	}
	rows, err := x.QueryContext(ctx, "SELECT id FROM events WHERE rowid > ? AND kind != 'bin'", after)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		if t.Hashes[HashID(id)] {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return binMoveIDs(ctx, x, t.Event.ID, ids)
}

// binMoveIDs moves the events ids into tombID's bin.
func binMoveIDs(ctx context.Context, x q, tombID string, ids []string) (int64, error) {
	var moved int64
	err := inChunks(ids, func(marks string, args []any) error {
		res, err := x.ExecContext(ctx, "INSERT OR IGNORE INTO bin (tomb, "+binCols+") SELECT ?, "+binCols+
			" FROM events WHERE kind != 'bin' AND id IN ("+marks+")", append([]any{tombID}, args...)...)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		moved += n
		return nil
	})
	return moved, err
}

// forgetTombs is the SQL naming the forgets' bin events.
const forgetTombs = "SELECT id FROM events WHERE kind = 'bin' AND json_extract(meta, '$.action') = 'forget'"

// deleteEvents lets the rows matching where out of the events table, first
// raising seq_floor so their rowids are never handed out again.
func deleteEvents(ctx context.Context, x q, where string, args ...any) error {
	if _, err := x.ExecContext(ctx, `INSERT INTO deskmeta (key, value) VALUES ('seq_floor', (SELECT coalesce(max(rowid), 0) FROM events))
ON CONFLICT(key) DO UPDATE SET value = max(CAST(value AS INTEGER), CAST(excluded.value AS INTEGER))`); err != nil {
		return err
	}
	if _, err := x.ExecContext(ctx, "INSERT INTO bin_permit (n) VALUES (1)"); err != nil {
		return err
	}
	if _, err := x.ExecContext(ctx, "DELETE FROM events WHERE "+where, args...); err != nil {
		return err
	}
	_, err := x.ExecContext(ctx, "DELETE FROM bin_permit")
	return err
}

// restoreRows moves tomb's events back into the events table, in id order,
// each with a new rowid: a peer reading by rowid gets them again, which is
// harmless (it has them, or restores them itself).
func restoreRows(ctx context.Context, x q, tombID string) error {
	rows, err := x.QueryContext(ctx, "SELECT "+cols+" FROM bin WHERE tomb = ? AND purged = 0 ORDER BY id", tombID)
	if err != nil {
		return err
	}
	evs, err := scanEvents(rows)
	if err != nil {
		return err
	}
	for _, e := range evs {
		if err := insertEvent(ctx, x, e, true); err != nil {
			return err
		}
	}
	_, err = x.ExecContext(ctx, "DELETE FROM bin WHERE tomb = ? AND purged = 0", tombID)
	return err
}

// purgeRows erases tomb's events, keeping what refuses a late copy.
func purgeRows(ctx context.Context, x q, tombID string) error {
	_, err := x.ExecContext(ctx, `UPDATE bin SET purged = 1, ts = NULL, host = NULL, level = NULL, title = NULL,
body = NULL, meta = NULL, path = CASE WHEN tomb IN (`+forgetTombs+`) THEN '' ELSE path END
WHERE tomb = ? AND (purged = 0 OR (path != '' AND tomb IN (`+forgetTombs+`)))`, tombID)
	return err
}

// insertEvent inserts one event (ignoring an id already there when ignore
// is set).
func insertEvent(ctx context.Context, x q, e Event, ignore bool) error {
	_, err := insertEventN(ctx, x, e, ignore)
	return err
}

func insertEventN(ctx context.Context, x q, e Event, ignore bool) (bool, error) {
	stmt := insertSQL
	if ignore {
		stmt = strings.Replace(stmt, "INSERT", "INSERT OR IGNORE", 1)
	}
	res, err := x.ExecContext(ctx, stmt, e.ID, e.TS, e.Host, e.Kind, e.Path,
		null(e.Ref), null(e.Level), null(e.Title), null(e.Body), string(e.Meta))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// BinEntry is one delete as the bin shows it.
type BinEntry struct {
	Event    Event    `json:"-"`
	ID       string   `json:"id"`
	Target   string   `json:"target"`           // empty for a forget and for single events
	IDs      []string `json:"ids,omitempty"`    // a delete of single events
	Thread   bool     `json:"thread,omitempty"` // of them, with what refers to them
	Forget   bool     `json:"forget,omitempty"`
	At       string   `json:"at"`
	Why      string   `json:"why,omitempty"`
	Restored bool     `json:"restored,omitempty"`
	Purged   bool     `json:"purged,omitempty"` // erased here, by age or a purge
	Events   int      `json:"events"`           // held in this desk's bin
}

// Bin lists every delete, newest first, with what this desk's bin holds of
// each.
func (s *Store) Bin() ([]BinEntry, error) {
	ctx := context.Background()
	ts, _, _, err := tombs(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	counts := map[string][2]int{} // tomb -> held, erased
	rows, err := s.DB.Query("SELECT tomb, purged, count(*) FROM bin GROUP BY tomb, purged")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tombID string
		var purged, n int
		if err := rows.Scan(&tombID, &purged, &n); err != nil {
			return nil, err
		}
		c := counts[tombID]
		c[purged] = n
		counts[tombID] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []BinEntry
	for i := len(ts) - 1; i >= 0; i-- {
		t := ts[i]
		c := counts[t.Event.ID]
		out = append(out, BinEntry{Event: t.Event, ID: t.Event.ID, Target: t.Target, IDs: t.IDs, Thread: t.Thread, Forget: t.Hashes != nil, At: t.Event.TS,
			Why: BinMetaOf(t.Event).Why, Restored: t.Restored, Purged: t.Purged || (c[1] > 0 && c[0] == 0), Events: c[0]})
	}
	return out, nil
}

// BinEvents returns the events the bin holds and has not erased (for tomb,
// or every delete when tomb is empty).
func (s *Store) BinEvents(tombID string) ([]Event, error) {
	where, args := "purged = 0", []any{}
	if tombID != "" {
		where, args = where+" AND tomb = ?", append(args, tombID)
	}
	return s.Query("bin", where, args...)
}

// PurgeBin erases what the bin holds of every delete made before cutoff
// (an RFC 3339 time, compared as the events' ts are); it returns how many
// events it erased.
func (s *Store) PurgeBin(cutoff string) (int, error) {
	ctx := context.Background()
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE bin SET purged = 1, ts = NULL, host = NULL, level = NULL, title = NULL,
body = NULL, meta = NULL WHERE purged = 0 AND tomb IN (SELECT id FROM events WHERE kind = 'bin' AND ts < ?)`, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	// A forget's erased events keep no path either.
	if _, err := tx.ExecContext(ctx, `UPDATE bin SET path = '' WHERE purged = 1 AND path != '' AND tomb IN (`+forgetTombs+`)`); err != nil {
		return 0, err
	}
	return int(n), tx.Commit()
}

// PreviewDelete returns the events the delete e would take, in id order, by
// applying it in a transaction it then rolls back.
func (s *Store) PreviewDelete(e Event) ([]Event, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := appendEvents(tx, []Event{e}); err != nil {
		return nil, err
	}
	rows, err := tx.Query("SELECT "+cols+" FROM bin WHERE tomb = ? ORDER BY id", e.ID)
	if err != nil {
		return nil, err
	}
	return scanEvents(rows)
}

// BinnedLike returns the id, kind and tomb of what the bin holds or has
// erased whose id ends in suffix, whatever its case.
func (s *Store) BinnedLike(suffix string) ([]Event, error) {
	rows, err := s.DB.Query("SELECT id, kind, tomb FROM bin WHERE substr(id, -length(?)) = upper(?) ORDER BY id", suffix, suffix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Kind, &e.Ref); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ErrNoTomb is returned for a bin action naming no delete.
var ErrNoTomb = errors.New("no such delete in the bin")
