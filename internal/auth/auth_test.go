package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aloglu/bookshelf/internal/auth/authtest"
	"github.com/aloglu/bookshelf/internal/store"
)

const home = "https://books.example.com"

var ctx = context.Background()

func setup(t *testing.T) (*Auth, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := New(st, dir)
	now := time.Now()
	a.now = func() time.Time { return now }
	return a, &now
}

func options(t *testing.T, ask func(string) (any, error), origin string) authtest.Options {
	t.Helper()
	o, err := ask(origin)
	if err != nil {
		t.Fatal(err)
	}
	return authtest.Read(o)
}

// made is a passkey the library knows, made at origin.
func made(t *testing.T, a *Auth, origin string) (*authtest.Passkey, store.Passkey) {
	t.Helper()
	k := authtest.New()
	p, err := a.Create(ctx, k.Make(options(t, a.CreationOptions, origin), origin), "Phone", "")
	if err != nil {
		t.Fatal(err)
	}
	return k, p
}

func request(c *http.Cookie) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	if c != nil {
		r.AddCookie(c)
	}
	return r
}

func (a *Auth) try(t *testing.T, k *authtest.Passkey, origin string) (*http.Cookie, error) {
	t.Helper()
	return a.SignIn(ctx, k.SignIn(options(t, a.SignInOptions, origin), origin), request(nil))
}

func TestOnlyAddressesWherePasskeysWork(t *testing.T) {
	for origin, want := range map[string]string{
		"https://books.example.com": "books.example.com", "https://Books.example.com:8443": "books.example.com",
		"http://localhost:8080": "localhost", "https://localhost": "localhost",
		"http://books.example.com": "", "http://192.168.1.20:8080": "", "https://192.168.1.20": "", "https://[::1]": "", "http://127.0.0.1:8080": "",
		"https://books.example.com/path": "", "https://me@books.example.com": "", "null": "", "": "", "http://localhost.example.com": "",
	} {
		if got, _ := site(origin); got != want {
			t.Errorf("site(%q) = %q, want %q", origin, got, want)
		}
	}
}

func TestSigningIn(t *testing.T) {
	a, _ := setup(t)
	k, p := made(t, a, home)
	if p.Site != "books.example.com" || !a.HasPasskey(home) || a.HasPasskey("http://localhost:8080") {
		t.Fatalf("made: %+v", p)
	}
	c, err := a.try(t, k, home)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("the cookie isn't kept close: %+v", c)
	}
	ss, ok := a.Session(request(c))
	if !ok || ss.PasskeyID != p.ID {
		t.Fatal("a fresh session was refused")
	}
	// Signing in again on the same device takes the old session's place.
	again, err := a.SignIn(ctx, k.SignIn(options(t, a.SignInOptions, home), home), request(c))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Session(request(c)); ok || len(a.store.Snapshot().Sessions) != 1 {
		t.Fatal("the session before is still there")
	}
	ss, _ = a.Session(request(again))
	if err := a.SignOut(ctx, ss); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Session(request(again)); ok {
		t.Fatal("a signed-out session still works")
	}
}

func TestWhatIsRefused(t *testing.T) {
	a, now := setup(t)
	k, _ := made(t, a, home)
	refused := func(what string, want error, answer []byte) {
		t.Helper()
		if _, err := a.SignIn(ctx, answer, request(nil)); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}
	o := options(t, a.SignInOptions, home)
	refused("a passkey nobody made here", ErrUnknown, authtest.New().SignIn(o, home))
	refused("not JSON", ErrRefused, []byte("hello"))
	refused("nothing", ErrRefused, nil)

	stranger := authtest.New()
	stranger.ID, stranger.Owner = k.ID, k.Owner
	refused("the right name with the wrong key", ErrRefused, stranger.SignIn(o, home))

	k.Unasked = true
	refused("a passkey that didn't check who it was", ErrRefused, k.SignIn(o, home))
	k.Unasked = false

	refused("an answer from another site", ErrUnknown, k.SignIn(o, "https://books.example.net"))
	refused("an answer from a name beneath this one", ErrUnknown, k.SignIn(o, "https://evil.books.example.com"))
	refused("an answer over plain http", ErrAddress, k.SignIn(o, "http://books.example.com"))
	refused("a challenge asked for at another port", ErrRefused, k.SignIn(o, home+":8443"))
	refused("a challenge for making a passkey", ErrRefused, k.SignIn(options(t, a.CreationOptions, home), home))
	other, _ := setup(t)
	refused("another server's challenge", ErrRefused, k.SignIn(options(t, other.SignInOptions, home), home))

	good := k.SignIn(o, home) // none of the above spent the challenge
	if _, err := a.SignIn(ctx, good, request(nil)); err != nil {
		t.Fatal(err)
	}
	refused("the same answer twice", ErrRefused, good)
	if len(a.used) != 2 { // the one the passkey was made with, and this one
		t.Errorf("%d challenges are remembered, want only the owner's two", len(a.used))
	}

	late := k.SignIn(options(t, a.SignInOptions, home), home)
	*now = now.Add(ceremonyTime + time.Second)
	refused("an answer that took too long", ErrExpired, late)
	if _, err := a.try(t, k, home); err != nil {
		t.Fatal(err)
	}
	if len(a.used) != 1 {
		t.Error("spent challenges that ran out are still remembered")
	}
}

func TestACopiedPasskey(t *testing.T) {
	a, _ := setup(t)
	k, _ := made(t, a, home)
	k.Count = 5
	if _, err := a.try(t, k, home); err != nil {
		t.Fatal(err)
	}
	k.Count = 3 // a copy that was used less
	if _, err := a.try(t, k, home); !errors.Is(err, ErrCopied) {
		t.Fatalf("a copy: %v", err)
	}
	k.Count = 6
	if _, err := a.try(t, k, home); err != nil {
		t.Fatalf("the real one afterwards: %v", err)
	}
}

// An iPhone's passkeys, and most password managers', are copied to the owner's
// other devices and never count their uses.
func TestASyncedPasskey(t *testing.T) {
	a, _ := setup(t)
	k := authtest.New()
	k.Synced = true
	if _, err := a.Create(ctx, k.Make(options(t, a.CreationOptions, home), home), "iPhone", ""); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := a.try(t, k, home); err != nil {
			t.Fatal(err)
		}
	}
}

func TestASessionInUseGoesOn(t *testing.T) {
	a, now := setup(t)
	k, _ := made(t, a, home)
	c, err := a.try(t, k, home)
	if err != nil {
		t.Fatal(err)
	}
	if a.Renew(request(c)) != nil {
		t.Fatal("renewed at once")
	}
	for range 5 { // five weeks, used every sixth day
		*now = now.Add(6 * 24 * time.Hour)
		next := a.Renew(request(c))
		if next == nil || next.Value != c.Value || next.MaxAge != c.MaxAge || !next.Secure {
			t.Fatalf("the browser's cookie wasn't renewed: %+v", next)
		}
	}
	*now = now.Add(store.SessionAge + time.Second)
	if _, ok := a.Session(request(c)); ok || a.Renew(request(c)) != nil {
		t.Fatal("a session unused for a week still works")
	}
}

func TestConfirmed(t *testing.T) {
	a, now := setup(t)
	k, _ := made(t, a, home)
	c, _ := a.try(t, k, home)
	ss, _ := a.Session(request(c))
	if !a.Confirmed(ss) {
		t.Fatal("not confirmed right after signing in")
	}
	*now = now.Add(2 * time.Hour)
	a.Renew(request(c))
	if ss, _ = a.Session(request(c)); a.Confirmed(ss) {
		t.Fatal("using Bookshelf counts as using the passkey")
	}
}

func TestLocalhost(t *testing.T) {
	a, _ := setup(t)
	k, _ := made(t, a, "http://localhost:8080")
	c, err := a.try(t, k, "http://localhost:5173") // the port doesn't matter to a passkey
	if err != nil {
		t.Fatal(err)
	}
	if c.Secure {
		t.Fatal("Safari doesn't keep a secure cookie from http://localhost")
	}
	if _, err := a.try(t, k, home); !errors.Is(err, ErrUnknown) {
		t.Fatalf("a localhost passkey at the domain: %v", err)
	}
}

func TestTheSetupCode(t *testing.T) {
	a, now := setup(t)
	make := func(code string) error {
		_, err := a.Create(ctx, authtest.New().Make(options(t, a.CreationOptions, home), home), "", code)
		return err
	}
	if err := make("0000-0000-0000-0000"); !errors.Is(err, ErrCode) {
		t.Fatalf("no code was made: %v", err)
	}
	code, err := NewCode(a.dir)
	if err != nil || len(code) != 19 {
		t.Fatalf("code %q: %v", code, err)
	}
	path := filepath.Join(a.dir, CodeFile)
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), strings.ReplaceAll(code, "-", "")) {
		t.Fatal("the code is kept as it is")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("the code's file is %v", info.Mode().Perm())
	}
	if err := make("0000-0000-0000-0000"); !errors.Is(err, ErrCode) {
		t.Fatalf("a wrong code: %v", err)
	}
	// A passkey that goes wrong doesn't cost the code.
	bad := authtest.New()
	bad.Unasked = true
	if _, err := a.Create(ctx, bad.Make(options(t, a.CreationOptions, home), home), "", code); !errors.Is(err, ErrRefused) {
		t.Fatalf("a passkey that didn't check who it was: %v", err)
	}
	if err := make(" " + strings.ToLower(strings.ReplaceAll(code, "-", " "))); err != nil {
		t.Fatalf("the code typed another way: %v", err)
	}
	if err := make(code); !errors.Is(err, ErrCode) {
		t.Fatalf("the code twice: %v", err)
	}

	first, _ := NewCode(a.dir)
	second, _ := NewCode(a.dir)
	if a.CheckCode(first) == nil || a.CheckCode(second) != nil {
		t.Fatal("a new code should take the old one's place")
	}
	*now = now.Add(CodeAge + 2*time.Second)
	if err := a.CheckCode(second); !errors.Is(err, ErrCode) {
		t.Fatalf("a code that ran out: %v", err)
	}
}
