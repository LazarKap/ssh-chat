package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := openStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// An unknown key must come back as "no account", which is what sends a new
// connection down the signup path rather than erroring the session out.
func TestUnknownKeyHasNoAccount(t *testing.T) {
	s := testStore(t)
	u, err := s.UserByKey("ssh-ed25519 AAAA-nobody")
	if err != nil {
		t.Fatalf("UserByKey: %v", err)
	}
	if u != nil {
		t.Fatalf("want nil user for unknown key, got %+v", u)
	}
}

func TestSignupThenRecognised(t *testing.T) {
	s := testStore(t)
	const key = "ssh-ed25519 AAAA-alice"

	created, err := s.CreateUser(key, "alice")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	found, err := s.UserByKey(key)
	if err != nil {
		t.Fatalf("UserByKey: %v", err)
	}
	if found == nil || found.ID != created.ID || found.Username != "alice" {
		t.Fatalf("key did not map back to its account: %+v", found)
	}
}

func TestUsernameRules(t *testing.T) {
	s := testStore(t)
	// Note: case is normalised before validation, so "UPPER" is fine; these are not.
	for _, bad := range []string{"", "a", "Has Space", "way-too-long-a-name", "emoji🙂", "dot.dot"} {
		if _, err := s.CreateUser("key-"+bad, bad); !errors.Is(err, ErrBadUsername) {
			t.Errorf("CreateUser(%q): want ErrBadUsername, got %v", bad, err)
		}
	}
	// Names are normalised, so the same name in another case is still taken.
	if _, err := s.CreateUser("key-1", "Bob"); err != nil {
		t.Fatalf("CreateUser(Bob): %v", err)
	}
	if _, err := s.CreateUser("key-2", "bob"); !errors.Is(err, ErrTaken) {
		t.Errorf("duplicate name: want ErrTaken, got %v", err)
	}
}

// One key is one account: a second signup on the same key must be refused.
func TestKeyCannotHaveTwoAccounts(t *testing.T) {
	s := testStore(t)
	const key = "ssh-ed25519 AAAA-dup"
	if _, err := s.CreateUser(key, "first"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := s.CreateUser(key, "second"); err == nil {
		t.Fatal("want error reusing a key, got nil")
	}
}

func TestRecentIsPerChannelAndOrdered(t *testing.T) {
	s := testStore(t)
	u, err := s.CreateUser("k", "carol")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for _, body := range []string{"one", "two", "three"} {
		if _, err := s.Post("general", u, body); err != nil {
			t.Fatalf("Post: %v", err)
		}
	}
	if _, err := s.Post("dev", u, "elsewhere"); err != nil {
		t.Fatalf("Post: %v", err)
	}

	got, err := s.Recent("general", 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 messages in #general, got %d", len(got))
	}
	for i, want := range []string{"one", "two", "three"} { // oldest first
		if got[i].Body != want || got[i].Username != "carol" {
			t.Errorf("message %d = %q by %q, want %q by carol", i, got[i].Body, got[i].Username, want)
		}
	}

	// The limit keeps the newest, still oldest-first.
	tail, err := s.Recent("general", 2)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(tail) != 2 || tail[0].Body != "two" || tail[1].Body != "three" {
		t.Fatalf("limit returned wrong window: %+v", tail)
	}
}

// A rejected nick must say what is wrong, not restate the rules, so the
// onboarding screen has something useful to show on its one error line.
func TestNickErrorsAreSpecific(t *testing.T) {
	cases := map[string]string{
		"":                  "pick something",
		"a":                 "too short",
		"seventeen-chars-x": "too long",
		"has space":         "no spaces",
		"dot.dot":           "letters, numbers",
	}
	for nick, want := range cases {
		err := validateNick(nick)
		if err == nil {
			t.Errorf("validateNick(%q): want an error, got nil", nick)
			continue
		}
		if !errors.Is(err, ErrBadUsername) {
			t.Errorf("validateNick(%q): want it to match ErrBadUsername, got %v", nick, err)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("validateNick(%q) = %q, want it to mention %q", nick, err, want)
		}
	}
	for _, ok := range []string{"ab", "lazar", "a_b-1", "sixteen-chars-ok"} {
		if err := validateNick(ok); err != nil {
			t.Errorf("validateNick(%q): want nil, got %v", ok, err)
		}
	}
}
