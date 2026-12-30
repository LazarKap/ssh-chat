package main

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Channels are fixed for now. Adding one is a one-line change here.
var channels = []string{"general", "random", "dev", "help"}

// topics give each room a one-line purpose, shown in the header.
var topics = map[string]string{
	"general": "anything goes",
	"random":  "off-topic and nonsense",
	"dev":     "building things",
	"help":    "ask here, someone knows",
}

// Message is one line of chat, already joined to its author's name.
type Message struct {
	Channel  string
	Username string
	Color    string // stored preference; empty means "derive it from the name"
	Kind     string // msg | emote | system
	Body     string
	At       time.Time
}

// Message kinds.
const (
	KindMsg    = "msg"
	KindEmote  = "emote"
	KindSystem = "system"
)

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id       INTEGER PRIMARY KEY,
	username TEXT UNIQUE NOT NULL,
	pubkey   TEXT UNIQUE NOT NULL,
	color    TEXT NOT NULL DEFAULT '',
	notify   TEXT NOT NULL DEFAULT 'mention',
	joined   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS messages (
	id      INTEGER PRIMARY KEY,
	channel TEXT NOT NULL,
	user_id INTEGER NOT NULL REFERENCES users(id),
	kind    TEXT NOT NULL DEFAULT 'msg',
	body    TEXT NOT NULL,
	at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS messages_channel ON messages(channel, id);`

func openStore(path string) (*Store, error) {
	// WAL keeps readers from blocking the writer; the busy timeout covers the
	// brief contention when several sessions post at once.
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	// SQLite has no ADD COLUMN IF NOT EXISTS, so databases created before these
	// columns existed pick them up here.
	for _, m := range []struct{ table, col, ddl string }{
		{"users", "color", "ALTER TABLE users ADD COLUMN color TEXT NOT NULL DEFAULT ''"},
		{"messages", "kind", "ALTER TABLE messages ADD COLUMN kind TEXT NOT NULL DEFAULT 'msg'"},
		{"users", "notify", "ALTER TABLE users ADD COLUMN notify TEXT NOT NULL DEFAULT 'mention'"},
	} {
		has, err := hasColumn(db, m.table, m.col)
		if err != nil {
			return nil, err
		}
		if !has {
			if _, err := db.Exec(m.ddl); err != nil {
				return nil, err
			}
		}
	}
	return &Store{db: db}, nil
}

func hasColumn(db *sql.DB, table, col string) (bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) Close() error { return s.db.Close() }

// User is an account, identified by the SSH public key it signed in with.
type User struct {
	ID       int64
	Username string
	Color    string
	Notify   string // all | mention | off
}

// UserByKey looks up the account bound to an authorized-key string.
// A nil user with a nil error means "no account yet" — the signup path.
func (s *Store) UserByKey(pubkey string) (*User, error) {
	var u User
	err := s.db.QueryRow(
		`SELECT id, username, color, notify FROM users WHERE pubkey = ?`, pubkey).
		Scan(&u.ID, &u.Username, &u.Color, &u.Notify)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

var usernameRE = regexp.MustCompile(`^[a-z0-9_-]+$`)

// ErrTaken and ErrBadUsername are shown during signup. Bad nicks come back as
// a nickError, which matches ErrBadUsername but carries the specific reason, so
// onboarding can diagnose the problem instead of restating the rules.
var (
	ErrTaken       = errors.New("that nick is already taken")
	ErrBadUsername = errors.New("invalid nick")
)

// nickError explains exactly what is wrong with a nick.
type nickError struct{ reason string }

func (e nickError) Error() string { return e.reason }

// Is makes errors.Is(err, ErrBadUsername) true for every specific reason.
func (e nickError) Is(target error) bool { return target == ErrBadUsername }

// validateNick returns nil, or a nickError naming the single thing to fix.
// Case is normalised before this runs, so capitals are never an error.
func validateNick(n string) error {
	switch {
	case n == "":
		return nickError{"pick something"}
	case len([]rune(n)) < 2:
		return nickError{"too short — 2 characters at least"}
	case len([]rune(n)) > 16:
		return nickError{"too long — 16 characters at most"}
	case strings.ContainsAny(n, " \t"):
		return nickError{"no spaces — try _ or - instead"}
	case !usernameRE.MatchString(n):
		return nickError{"letters, numbers, _ and - only"}
	}
	return nil
}

func (s *Store) CreateUser(pubkey, username string) (*User, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if err := validateNick(username); err != nil {
		return nil, err
	}
	res, err := s.db.Exec(`INSERT INTO users (username, pubkey) VALUES (?, ?)`, username, pubkey)
	if err != nil {
		// The UNIQUE constraint is the only way this realistically fails.
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrTaken
		}
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &User{ID: id, Username: username, Notify: NotifyMention}, nil
}

// Rename changes a nick in place. Messages reference the user by id, so past
// messages follow the new name automatically.
func (s *Store) Rename(u *User, nick string) error {
	nick = strings.ToLower(strings.TrimSpace(nick))
	if err := validateNick(nick); err != nil {
		return err
	}
	if nick == u.Username {
		return nil
	}
	if _, err := s.db.Exec(`UPDATE users SET username = ? WHERE id = ?`, nick, u.ID); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrTaken
		}
		return err
	}
	u.Username = nick
	return nil
}

// NickAvailable reports whether a nick is both valid and unclaimed. Used to
// decide whether the SSH login name can be offered as the default.
func (s *Store) NickAvailable(nick string) bool {
	nick = strings.ToLower(strings.TrimSpace(nick))
	if validateNick(nick) != nil {
		return false
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE username = ?`, nick).Scan(&n); err != nil {
		return false
	}
	return n == 0
}

// Stats is the handful of numbers worth showing in the sidebar: enough to
// make an empty room feel inhabited rather than abandoned.
type Stats struct {
	Members  int
	Messages int
	Today    int
}

func (s *Store) Stats() Stats {
	var st Stats
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&st.Members)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&st.Messages)
	_ = s.db.QueryRow(
		`SELECT COUNT(*) FROM messages WHERE at >= date('now','start of day')`).
		Scan(&st.Today)
	return st
}

// Recent returns the last n messages in a channel, oldest first.
func (s *Store) Recent(channel string, n int) ([]Message, error) {
	rows, err := s.db.Query(`
		SELECT u.username, u.color, m.kind, m.body, m.at
		FROM (SELECT * FROM messages WHERE channel = ? ORDER BY id DESC LIMIT ?) m
		JOIN users u ON u.id = m.user_id
		ORDER BY m.id ASC`, channel, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Message
	for rows.Next() {
		m := Message{Channel: channel}
		if err := rows.Scan(&m.Username, &m.Color, &m.Kind, &m.Body, &m.At); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Post(channel string, u *User, kind, body string) (Message, error) {
	at := time.Now().UTC()
	_, err := s.db.Exec(
		`INSERT INTO messages (channel, user_id, kind, body, at) VALUES (?, ?, ?, ?, ?)`,
		channel, u.ID, kind, body, at)
	if err != nil {
		return Message{}, err
	}
	return Message{
		Channel: channel, Username: u.Username, Color: u.Color,
		Kind: kind, Body: body, At: at,
	}, nil
}

// Notification preferences.
const (
	NotifyAll     = "all"
	NotifyMention = "mention"
	NotifyOff     = "off"
)

// SetNotify stores when this user wants their terminal to alert them.
func (s *Store) SetNotify(u *User, mode string) error {
	if _, err := s.db.Exec(`UPDATE users SET notify = ? WHERE id = ?`, mode, u.ID); err != nil {
		return err
	}
	u.Notify = mode
	return nil
}

// SetColor stores a colour preference. An empty value clears it, returning the
// user to the colour derived from their name.
func (s *Store) SetColor(u *User, hex string) error {
	if _, err := s.db.Exec(`UPDATE users SET color = ? WHERE id = ?`, hex, u.ID); err != nil {
		return err
	}
	u.Color = hex
	return nil
}
