package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"middlemanagement/migrations"
	_ "modernc.org/sqlite"
)

type Store struct {
	db          *sql.DB
	maxMemories int
}
type Memory struct {
	ID, User           int64
	Kind, Body, Origin string
	Importance         int
	At                 time.Time
}
type Chat struct {
	ID                int64
	Paused, Proactive bool
	Language          string
	LanguageLocked    bool
}

func Open(ctx context.Context, path string, maxMemories int) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{"PRAGMA busy_timeout=5000", "PRAGMA journal_mode=WAL", "PRAGMA secure_delete=ON"} {
		if _, err = db.ExecContext(ctx, pragma); err != nil {
			db.Close()
			return nil, err
		}
	}
	s := &Store{db: db, maxMemories: maxMemories}
	if err = s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY)"); err != nil {
		return err
	}
	files, err := migrations.Files.ReadDir(".")
	if err != nil {
		return err
	}
	for _, file := range files {
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=?)", file.Name()).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		script, err := migrations.Files.ReadFile(file.Name())
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, string(script)); err != nil {
			return fmt.Errorf("migration %s: %w", file.Name(), err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations VALUES (?)", file.Name()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) Close() error                   { return s.db.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
func (s *Store) Seen(ctx context.Context, id int64) (bool, error) {
	now := time.Now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM updates WHERE ts<?", now.AddDate(0, 0, -8).Unix()); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO updates VALUES (?,?)", id, now.Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 0, tx.Commit()
}
func (s *Store) Chat(ctx context.Context, id int64) (Chat, error) {
	c := Chat{ID: id}
	err := s.db.QueryRowContext(ctx, "SELECT paused,proactive,language,language_locked FROM chats WHERE id=?", id).Scan(&c.Paused, &c.Proactive, &c.Language, &c.LanguageLocked)
	if err == sql.ErrNoRows {
		err = nil
	}
	return c, err
}
func (s *Store) SetChat(ctx context.Context, c Chat) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO chats(id,paused,proactive,language,language_locked) VALUES (?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET paused=excluded.paused, proactive=excluded.proactive, language=excluded.language, language_locked=excluded.language_locked", c.ID, c.Paused, c.Proactive, c.Language, c.LanguageLocked)
	return err
}
func (s *Store) Active(ctx context.Context) ([]Chat, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,language FROM chats WHERE proactive AND NOT paused")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var chats []Chat
	for rows.Next() {
		c := Chat{Proactive: true}
		if err = rows.Scan(&c.ID, &c.Language); err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, rows.Err()
}
func (s *Store) Claim(ctx context.Context, chat int64, day string, slot, limit int, now time.Time, cooldown time.Duration) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO scheduled
 SELECT ?,?,?,? WHERE EXISTS(SELECT 1 FROM chats WHERE id=? AND proactive AND NOT paused)
 AND (SELECT count(*) FROM scheduled WHERE chat=? AND day=?) < ?
 AND NOT EXISTS(SELECT 1 FROM scheduled WHERE chat=? AND claimed>?)`,
		chat, day, slot, now.Unix(), chat, chat, day, limit, chat, now.Add(-cooldown).Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
func (s *Store) AddInput(ctx context.Context, chat, user int64, body, kind, origin, language string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	if _, err = tx.ExecContext(ctx, "INSERT INTO memories(chat,user,kind,body,origin,importance,ts) VALUES(?,?,'employee',?,?,1,?)", chat, user, body, origin, now); err != nil {
		return err
	}
	if kind != "general" && kind != "technical" && kind != "availability" {
		if _, err = tx.ExecContext(ctx, "INSERT INTO memories(chat,user,kind,body,origin,importance,ts) VALUES(?,?,?,?,?,4,?)", chat, user, kind, body, origin, now); err != nil {
			return err
		}
	}
	// Respect an explicit /lang choice; otherwise track the latest message.
	if _, err = tx.ExecContext(ctx, "INSERT INTO chats(id,language) VALUES (?,?) ON CONFLICT(id) DO UPDATE SET language=excluded.language WHERE chats.language_locked=0", chat, language); err != nil {
		return err
	}
	if err = s.pruneMemories(ctx, tx, chat); err != nil {
		return err
	}
	// Keep a rolling extractive summary of important facts leaving the recent window.
	// Individual source rows remain searchable and retain their original attribution.
	if _, err = tx.ExecContext(ctx, `WITH old AS (
 SELECT id,kind,body,ts FROM memories
 WHERE chat=? AND user=? AND kind IN ('achievement','incident','decision','promise','carm','people','project')
 AND id < (SELECT id FROM memories WHERE chat=? AND kind='employee' ORDER BY id DESC LIMIT 1 OFFSET 10)
 ORDER BY id DESC LIMIT 8
 )
 INSERT INTO memories(chat,user,kind,body,origin,importance,ts)
 SELECT ?,?,'summary',group_concat(kind||': '||substr(body,1,160),char(10)),CAST(max(id) AS TEXT),3,max(ts)
 FROM old HAVING max(id)>coalesce((SELECT CAST(origin AS INTEGER) FROM memories
 WHERE chat=? AND user=? AND kind='summary' ORDER BY id DESC LIMIT 1),0)`, chat, user, chat, chat, user, chat, user); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM memories WHERE chat=? AND user=? AND kind='summary'
 AND id < (SELECT max(id) FROM memories WHERE chat=? AND user=? AND kind='summary')`, chat, user, chat, user); err != nil {
		return err
	}
	return tx.Commit()
}

// pruneMemories drops the oldest low-importance dialogue rows once a chat
// passes the configured cap. Important facts and summaries are never pruned.
func (s *Store) pruneMemories(ctx context.Context, tx *sql.Tx, chat int64) error {
	if s.maxMemories <= 0 {
		return nil
	}
	var total int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM memories WHERE chat=?", chat).Scan(&total); err != nil {
		return err
	}
	if excess := total - s.maxMemories; excess > 0 {
		_, err := tx.ExecContext(ctx, "DELETE FROM memories WHERE id IN (SELECT id FROM memories WHERE chat=? AND importance=1 AND kind IN ('employee','manager') ORDER BY id ASC LIMIT ?)", chat, excess)
		return err
	}
	return nil
}

func (s *Store) AddOutput(ctx context.Context, chat, user int64, body, strategy, origin, input string, kinds []string, fulfillReport bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	if _, err = tx.ExecContext(ctx, "INSERT INTO memories(chat,user,kind,body,origin,importance,ts) VALUES(?,?,'manager',?,?,1,?)", chat, user, body, origin, now); err != nil {
		return err
	}
	if strategy != "" {
		if _, err = tx.ExecContext(ctx, "INSERT INTO events(chat,user,kind,ts) VALUES(?,?,?,?)", chat, user, "strategy:"+strategy, now); err != nil {
			return err
		}
	}
	if fulfillReport {
		res, err := tx.ExecContext(ctx, "UPDATE promises SET fulfilled=1 WHERE chat=? AND user=? AND NOT fulfilled AND (lower(body) LIKE '%report%—%' OR lower(body) LIKE '%rapport%—%')", chat, user)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		for range n {
			kinds = append(kinds, "fulfilled")
		}
	}
	for _, kind := range kinds {
		if _, err = tx.ExecContext(ctx, "INSERT INTO events(chat,user,kind,ts) VALUES(?,?,?,?)", chat, user, kind, now); err != nil {
			return err
		}
		if kind == "promised" {
			if _, err = tx.ExecContext(ctx, "INSERT INTO promises(chat,user,body,ts) VALUES(?,?,?,?)", chat, user, body+" — "+input, now); err != nil {
				return err
			}
		}
		switch kind {
		case "delegated", "credited", "avoided", "carm", "promised", "excuse":
			if _, err = tx.ExecContext(ctx, "INSERT INTO memories(chat,user,kind,body,origin,importance,ts) VALUES(?,?,?,?,?,4,?)", chat, user, kind, "Topic: "+input+" | Manager: "+body, origin, now); err != nil {
				return err
			}
		}
	}
	// Fulfilled promises are history, not commitments; drop them after 90 days.
	if _, err = tx.ExecContext(ctx, "DELETE FROM promises WHERE chat=? AND fulfilled AND ts<?", chat, now-90*86400); err != nil {
		return err
	}
	if err = s.pruneMemories(ctx, tx, chat); err != nil {
		return err
	}
	return tx.Commit()
}

const memoryCols = "id,user,kind,body,origin,importance,ts"

func (s *Store) memories(ctx context.Context, q string, args ...any) ([]Memory, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Memory
	for rows.Next() {
		var m Memory
		var ts int64
		if err = rows.Scan(&m.ID, &m.User, &m.Kind, &m.Body, &m.Origin, &m.Importance, &ts); err != nil {
			return nil, err
		}
		m.At = time.Unix(ts, 0)
		result = append(result, m)
	}
	return result, rows.Err()
}
func (s *Store) Recent(ctx context.Context, chat int64, limit int) ([]Memory, error) {
	return s.memories(ctx, "SELECT "+memoryCols+" FROM memories WHERE chat=? AND kind IN ('employee','manager') ORDER BY id DESC LIMIT ?", chat, limit)
}
func (s *Store) Personal(ctx context.Context, chat, user int64, limit int) ([]Memory, error) {
	return s.memories(ctx, "SELECT "+memoryCols+" FROM memories WHERE chat=? AND user=? AND kind IN ('employee','achievement','incident','project','people','summary','decision','promise','carm','handover','budget','vacation') ORDER BY importance DESC,id DESC LIMIT ?", chat, user, limit)
}
func (s *Store) Retrieve(ctx context.Context, chat int64, terms []string, kind string, limit int) ([]Memory, error) {
	weights := "importance+3.0/(1+max(0,(unixepoch()-ts)/86400.0))"
	if kind != "" {
		return s.memories(ctx, "SELECT "+memoryCols+" FROM memories WHERE chat=? AND kind=? ORDER BY id DESC LIMIT ?", chat, kind, limit)
	}
	// Terms come from the Unicode word extractor. Quote each for the FTS parser as well.
	for i, term := range terms {
		terms[i] = `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
	}
	var result []Memory
	if len(terms) > 0 {
		matches, err := s.memories(ctx, "SELECT "+memoryCols+" FROM memories JOIN (SELECT rowid AS match_id, rank AS relevance FROM memory_search WHERE memory_search MATCH ?) ON id=match_id WHERE chat=? ORDER BY "+weights+"-relevance DESC,id DESC LIMIT ?", strings.Join(terms, " OR "), chat, limit)
		if err != nil {
			return nil, err
		}
		result = matches
	}
	if len(result) >= limit {
		return result, nil
	}
	fallback, err := s.memories(ctx, "SELECT "+memoryCols+" FROM memories WHERE chat=? AND importance>1 ORDER BY "+weights+" DESC,id DESC LIMIT ?", chat, limit)
	if err != nil {
		return nil, err
	}
	ids := make(map[int64]bool)
	for _, m := range result {
		ids[m.ID] = true
	}
	for _, m := range fallback {
		if !ids[m.ID] && len(result) < limit {
			result = append(result, m)
		}
	}
	return result, nil
}
func (s *Store) Strategies(ctx context.Context, chat int64) ([]string, error) {
	return s.strings(ctx, "SELECT substr(kind,10) FROM events WHERE chat=? AND kind LIKE 'strategy:%' ORDER BY id DESC LIMIT 4", chat)
}

type Promise struct {
	Body string
	At   time.Time
}

func (s *Store) Promises(ctx context.Context, chat int64) ([]Promise, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT body,ts FROM promises WHERE chat=? AND NOT fulfilled ORDER BY id DESC LIMIT 8", chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Promise
	for rows.Next() {
		var p Promise
		var ts int64
		if err = rows.Scan(&p.Body, &ts); err != nil {
			return nil, err
		}
		p.At = time.Unix(ts, 0)
		result = append(result, p)
	}
	return result, rows.Err()
}
func (s *Store) strings(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var v string
		if err = rows.Scan(&v); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (s *Store) Counts(ctx context.Context, chat int64) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT kind,count(*) FROM events WHERE chat=? AND kind NOT LIKE 'strategy:%' GROUP BY kind", chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var k string
		var n int
		if err = rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		counts[k] = n
	}
	return counts, rows.Err()
}
func (s *Store) Forget(ctx context.Context, chat, user int64) error {
	// Any generated group reply can have seen this user's context, even when addressed to someone else.
	return s.remove(ctx, chat, &user)
}
func (s *Store) Reset(ctx context.Context, chat int64) error { return s.remove(ctx, chat, nil) }
func (s *Store) remove(ctx context.Context, chat int64, user *int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"memories", "events", "promises", "scheduled", "chats"} {
		column := "chat"
		if table == "chats" {
			column = "id"
		}
		q := "DELETE FROM " + table + " WHERE " + column + "=?"
		args := []any{chat}
		if user != nil {
			switch table {
			case "scheduled", "chats":
				continue
			case "memories":
				q += " AND (user=? OR origin LIKE 'generated:%')"
				args = append(args, *user)
			case "promises": // Commitments may be derived from other group members' messages.
			case "events":
				q += " AND user=?"
				args = append(args, *user)
			}
		}
		if _, err = tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}
