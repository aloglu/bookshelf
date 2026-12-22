package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A setup code lets someone without a passkey make one, once: whoever can run
// a command where Bookshelf runs is its owner. `bookshelf setup-code` makes it
// and leaves only its hash, with the time it runs out, in the data folder,
// where the running server finds it.

// CodeFile is the setup code's file in the data folder.
const CodeFile = "setup-code"

// CodeAge is how long a setup code works.
const CodeAge = 15 * time.Minute

// alphabet has no letter that reads like a digit or another letter.
const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewCode makes a setup code for the library in dir, in place of any before.
func NewCode(dir string) (string, error) {
	raw := make([]byte, 16) // 16 characters of 5 bits each: 80 bits, far past guessing in 15 minutes
	rand.Read(raw)
	for i, b := range raw {
		raw[i] = alphabet[b%32]
	}
	code := string(raw)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".setup-code-*") // readable by its owner only
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(hash(code) + " " + time.Now().Add(CodeAge).UTC().Format(time.RFC3339) + "\n"); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, CodeFile)); err != nil {
		return "", err
	}
	return code[:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:], nil
}

// asMade reads a code as it was made: however it was typed, with a letter that
// looks like a digit taken as the digit.
var asMade = strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1")

// CheckCode reports whether code is the setup code, without spending it.
func (a *Auth) CheckCode(code string) error {
	raw, err := os.ReadFile(filepath.Join(a.dir, CodeFile))
	if errors.Is(err, os.ErrNotExist) {
		return ErrCode
	}
	if err != nil {
		return err
	}
	kept, until, _ := strings.Cut(strings.TrimSpace(string(raw)), " ")
	ends, err := time.Parse(time.RFC3339, until)
	want, herr := hex.DecodeString(kept)
	got := sha256.Sum256([]byte(asMade.Replace(strings.ToUpper(strings.TrimSpace(code)))))
	if err != nil || herr != nil || a.now().After(ends) || !hmac.Equal(got[:], want) {
		return ErrCode
	}
	return nil
}

// spendCode checks a setup code and does away with it. Hold a.mu.
func (a *Auth) spendCode(code string) error {
	if err := a.CheckCode(code); err != nil {
		return err
	}
	return os.Remove(filepath.Join(a.dir, CodeFile))
}
