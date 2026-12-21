package api

import (
	"bufio"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const realm = "mercy-registry"

// Credentials holds the users allowed to write, with their bcrypt hashes.
type Credentials struct {
	hashes map[string][]byte
	// dummy is checked when the user is unknown, so an unknown user takes as long to refuse
	// as a wrong password does.
	dummy []byte
}

// LoadCredentials reads a file of "user:hash" lines. Blank lines and lines starting with #
// are skipped.
func LoadCredentials(path string) (*Credentials, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseCredentials(f)
}

func ParseCredentials(r io.Reader) (*Credentials, error) {
	c := &Credentials{hashes: map[string][]byte{}}
	cost := bcrypt.MinCost
	sc := bufio.NewScanner(r)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		user, hash, ok := strings.Cut(text, ":")
		if !ok || user == "" {
			return nil, fmt.Errorf("credentials line %d: expected user:hash", line)
		}
		hc, err := bcrypt.Cost([]byte(hash))
		if err != nil {
			return nil, fmt.Errorf("credentials line %d: the hash for %q is not a bcrypt hash", line, user)
		}
		cost = max(cost, hc)
		c.hashes[user] = []byte(hash)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(c.hashes) == 0 {
		return c, nil
	}
	secret := make([]byte, 16)
	rand.Read(secret)
	c.dummy, _ = bcrypt.GenerateFromPassword(secret, cost)
	return c, nil
}

// Empty reports whether nobody may write.
func (c *Credentials) Empty() bool {
	return c == nil || len(c.hashes) == 0
}

func (c *Credentials) Check(user, password string) bool {
	hash, known := c.hashes[user]
	if !known {
		bcrypt.CompareHashAndPassword(c.dummy, []byte(password))
		return false
	}
	return bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
}

func isRead(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// authorize lets reads through and checks the password for every other method. It answers the
// request itself when it refuses, before any body is read.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request, info *requestInfo) bool {
	if isRead(r.Method) {
		return true
	}
	if s.creds.Empty() {
		writeError(w, http.StatusForbidden, "DENIED", "this registry is read-only")
		return false
	}
	user, password, ok := r.BasicAuth()
	if !ok || !s.creds.Check(user, password) {
		challenge(w)
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return false
	}
	info.user = user
	return true
}

func challenge(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="`+realm+`"`)
}
