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

// Message is one line of chat, already joined to its author's name.
type Message struct {
	Channel  string
	Username string
	Body     string
	At       time.Time
}

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id       INTEGER PRIMARY KEY,
	username TEXT UNIQUE NOT NULL,
	pubkey   TEXT UNIQUE NOT NULL,
	joined   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS messages (
	id      INTEGER PRIMARY KEY,
	channel TEXT NOT NULL,
	user_id INTEGER NOT NULL REFERENCES users(id),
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
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// User is an account, identified by the SSH public key it signed in with.
type User struct {
	ID       int64
	Username string
}

// UserByKey looks up the account bound to an authorized-key string.
// A nil user with a nil error means "no account yet" — the signup path.
func (s *Store) UserByKey(pubkey string) (*User, error) {
	var u User
	err := s.db.QueryRow(`SELECT id, username FROM users WHERE pubkey = ?`, pubkey).
		Scan(&u.ID, &u.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

var usernameRE = regexp.MustCompile(`^[a-z0-9_-]{2,16}$`)

// ErrTaken and ErrBadUsername are shown to the user verbatim during signup.
var (
	ErrTaken       = errors.New("that name is already taken")
	ErrBadUsername = errors.New("2-16 chars, lowercase letters, numbers, _ or - only")
)

func (s *Store) CreateUser(pubkey, username string) (*User, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !usernameRE.MatchString(username) {
		return nil, ErrBadUsername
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
	return &User{ID: id, Username: username}, nil
}

// Recent returns the last n messages in a channel, oldest first.
func (s *Store) Recent(channel string, n int) ([]Message, error) {
	rows, err := s.db.Query(`
		SELECT u.username, m.body, m.at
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
		if err := rows.Scan(&m.Username, &m.Body, &m.At); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Post(channel string, u *User, body string) (Message, error) {
	at := time.Now().UTC()
	_, err := s.db.Exec(
		`INSERT INTO messages (channel, user_id, body, at) VALUES (?, ?, ?, ?)`,
		channel, u.ID, body, at)
	if err != nil {
		return Message{}, err
	}
	return Message{Channel: channel, Username: u.Username, Body: body, At: at}, nil
}
