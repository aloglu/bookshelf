// Package auth signs the owner in with passkeys (WebAuthn): a key kept by the
// owner's phone, computer, password manager or security key, which checks that
// it is them (a face, a finger, a PIN) and proves it to the one site it was
// made at. There is nothing to guess, and nothing here worth stealing: the
// library keeps only public keys.
//
// The first passkey, or a new one when all are lost, is made with a setup code
// (see code.go); any other by an owner who has just used one.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/aloglu/bookshelf/internal/store"
)

const (
	CookieName = "bookshelf_session"

	// ceremonyTime is how long the owner has to answer their passkey's prompt.
	ceremonyTime = 5 * time.Minute
	// confirmedFor is how long after using a passkey the owner may add and
	// remove passkeys: a browser left signed in isn't enough to do either.
	confirmedFor = 10 * time.Minute
	// touchEvery keeps a device's use from writing to the disk every time.
	touchEvery = time.Hour
)

// A Refusal is why a passkey or a setup code wasn't taken, in words for the owner.
type Refusal string

func (r Refusal) Error() string { return string(r) }

const (
	ErrAddress = Refusal("Passkeys need a secure address: https with a domain name, or localhost.")
	ErrExpired = Refusal("That took too long. Try again.")
	ErrUnknown = Refusal("This library doesn’t know that passkey. It may have been removed.")
	ErrRefused = Refusal("That passkey wasn’t accepted.")
	ErrCopied  = Refusal("That passkey seems to have been copied, so it wasn’t accepted. Use another, or a setup code, and remove it in Settings.")
	ErrCode    = Refusal("That setup code isn’t right, or it has run out. Make a new one.")
)

// Auth checks passkeys and sessions.
type Auth struct {
	store *store.Store
	dir   string // the data folder, where a setup code is left
	key   []byte // signs challenges; new each time Bookshelf starts
	now   func() time.Time

	mu   sync.Mutex           // passkeys are taken one at a time
	used map[string]time.Time // challenges already answered, until they run out
}

// New makes an Auth for the library in the data folder dir.
func New(st *store.Store, dir string) *Auth {
	key := make([]byte, 32)
	rand.Read(key)
	return &Auth{store: st, dir: dir, key: key, now: time.Now, used: map[string]time.Time{}}
}

// ---------------------------------------------------------------- the site

// site is the host name passkeys made at origin belong to. Browsers allow
// passkeys only at https addresses with a domain name, and at localhost.
func site(origin string) (string, error) {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || strings.TrimSuffix(origin, "/") != u.Scheme+"://"+u.Host {
		return "", ErrAddress
	}
	host := strings.ToLower(u.Hostname())
	if _, err := netip.ParseAddr(host); err == nil || host == "" {
		return "", ErrAddress
	}
	if u.Scheme != "https" && (u.Scheme != "http" || host != "localhost") {
		return "", ErrAddress
	}
	return host, nil
}

// HasPasskey reports whether a passkey was made at the site origin belongs to.
func (a *Auth) HasPasskey(origin string) bool {
	host, err := site(origin)
	return err == nil && slices.ContainsFunc(a.store.Snapshot().Passkeys, func(p store.Passkey) bool { return p.Site == host })
}

// relyingParty is the library as WebAuthn sees it at origin.
func (a *Auth) relyingParty(origin string) (*webauthn.WebAuthn, string, error) {
	host, err := site(origin)
	if err != nil {
		return nil, "", err
	}
	required := true
	w, err := webauthn.New(&webauthn.Config{
		RPID:                  host,
		RPDisplayName:         "Bookshelf",
		RPOrigins:             []string{origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: &required,
			UserVerification:   protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, "", ErrAddress
	}
	return w, host, nil
}

// owner is the one user there is, with the passkeys made at one site.
type owner struct {
	id   []byte
	keys []webauthn.Credential
}

func (o owner) WebAuthnID() []byte                         { return o.id }
func (o owner) WebAuthnName() string                       { return "Owner" }
func (o owner) WebAuthnDisplayName() string                { return "Owner" }
func (o owner) WebAuthnCredentials() []webauthn.Credential { return o.keys }

func (a *Auth) owner(host string) (owner, error) {
	snap := a.store.Snapshot()
	o := owner{id: snap.Owner}
	for _, p := range snap.Passkeys {
		if p.Site != host {
			continue
		}
		var c webauthn.Credential
		if err := json.Unmarshal(p.Credential, &c); err != nil {
			return o, fmt.Errorf("read passkey %q: %w", p.Name, err)
		}
		o.keys = append(o.keys, c)
	}
	return o, nil
}

// ---------------------------------------------------------------- challenges

// A challenge is what a passkey signs, once. It carries its own proof that
// this server made it, for this purpose at this address, and when it runs out,
// so nothing is kept for the visitors who ask for one and never answer.
const (
	signingIn = "sign in"
	making    = "make a passkey"
)

const nonceSize = 24 // 16 random bytes and the time it runs out

func (a *Auth) challenge(purpose, origin string) []byte {
	nonce := make([]byte, 16, nonceSize+sha256.Size)
	rand.Read(nonce)
	nonce = binary.BigEndian.AppendUint64(nonce, uint64(a.now().Add(ceremonyTime).Unix()))
	return append(nonce, a.sign(nonce, purpose, origin)...)
}

func (a *Auth) sign(nonce []byte, purpose, origin string) []byte {
	m := hmac.New(sha256.New, a.key)
	m.Write(nonce)
	m.Write([]byte(purpose + "\n" + origin))
	return m.Sum(nil)
}

// answered checks the challenge an answer names, and spends it. Hold a.mu.
func (a *Auth) answered(c protocol.CollectedClientData, purpose string) error {
	raw, err := base64.RawURLEncoding.DecodeString(c.Challenge)
	if err != nil || len(raw) != nonceSize+sha256.Size || !hmac.Equal(raw[nonceSize:], a.sign(raw[:nonceSize], purpose, c.Origin)) {
		return ErrRefused
	}
	now, ends := a.now(), time.Unix(int64(binary.BigEndian.Uint64(raw[16:nonceSize])), 0)
	if now.After(ends) {
		return ErrExpired
	}
	for k, t := range a.used {
		if now.After(t) {
			delete(a.used, k)
		}
	}
	if _, again := a.used[string(raw)]; again {
		return ErrRefused
	}
	a.used[string(raw)] = ends
	return nil
}

// ---------------------------------------------------------------- making a passkey

// CreationOptions is what the page at origin gives the browser to make a
// passkey with.
func (a *Auth) CreationOptions(origin string) (any, error) {
	w, host, err := a.relyingParty(origin)
	if err != nil {
		return nil, err
	}
	o, err := a.owner(host)
	if err != nil {
		return nil, err
	}
	opts, _, err := w.BeginRegistration(o,
		webauthn.WithExclusions(webauthn.Credentials(o.keys).CredentialDescriptors()),
		func(c *protocol.PublicKeyCredentialCreationOptions) error {
			c.Challenge = a.challenge(making, origin)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return opts.Response, nil
}

// Create keeps the passkey a browser made (its answer, as JSON). With a setup
// code, the code is spent; without one, the caller has checked that the owner
// is Confirmed.
func (a *Auth) Create(ctx context.Context, answer []byte, name, code string) (store.Passkey, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return store.Passkey{}, ErrRefused
	}
	client := parsed.Response.CollectedClientData
	w, host, err := a.relyingParty(client.Origin)
	if err != nil {
		return store.Passkey{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.answered(client, making); err != nil {
		return store.Passkey{}, err
	}
	o, err := a.owner(host)
	if err != nil {
		return store.Passkey{}, err
	}
	cred, err := w.CreateCredential(o, webauthn.SessionData{Challenge: client.Challenge, UserID: o.id,
		UserVerification: protocol.VerificationRequired, CredParams: webauthn.CredentialParametersDefault()}, parsed)
	if err != nil {
		return store.Passkey{}, fmt.Errorf("%w (%w)", ErrRefused, err) // the reason is for the log
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return store.Passkey{}, err
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	if _, taken := a.store.Snapshot().Passkey(id); taken {
		return store.Passkey{}, ErrRefused
	}
	if code != "" { // last, so that a passkey that goes wrong doesn't cost the owner their code
		if err := a.spendCode(code); err != nil {
			return store.Passkey{}, err
		}
	}
	now := a.now()
	p := store.Passkey{ID: id, Site: host, Name: name, Credential: raw, CreatedAt: now, UsedAt: now}
	return p, a.store.AddPasskey(ctx, p)
}

// ---------------------------------------------------------------- signing in

// SignInOptions is what the page at origin gives the browser to sign in with.
// It names no passkeys: which ones there are is nobody else's business.
func (a *Auth) SignInOptions(origin string) (any, error) {
	w, _, err := a.relyingParty(origin)
	if err != nil {
		return nil, err
	}
	opts, _, err := w.BeginDiscoverableLogin(webauthn.WithChallenge(a.challenge(signingIn, origin)))
	if err != nil {
		return nil, err
	}
	return opts.Response, nil
}

// SignIn checks a passkey's answer (as JSON) and signs the device in.
func (a *Auth) SignIn(ctx context.Context, answer []byte, r *http.Request) (*http.Cookie, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return nil, ErrRefused
	}
	client := parsed.Response.CollectedClientData
	w, host, err := a.relyingParty(client.Origin)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.store.Snapshot().Passkey(base64.RawURLEncoding.EncodeToString(parsed.RawID))
	if !ok || p.Site != host {
		return nil, ErrUnknown
	}
	o, err := a.owner(host)
	if err != nil {
		return nil, err
	}
	cred, err := w.ValidateDiscoverableLogin(func(_, _ []byte) (webauthn.User, error) { return o, nil },
		webauthn.SessionData{Challenge: client.Challenge, UserVerification: protocol.VerificationRequired}, parsed)
	if err != nil {
		return nil, ErrRefused
	}
	// Only now is it the owner's answer: a stranger's never fills the list of spent challenges.
	if err := a.answered(client, signingIn); err != nil {
		return nil, err
	}
	if cred.Authenticator.CloneWarning {
		return nil, ErrCopied
	}
	if p.Credential, err = json.Marshal(cred); err != nil {
		return nil, err
	}
	p.UsedAt = a.now()
	return a.Start(ctx, p, r)
}

// Start signs the device r came from in with p, which has just been checked,
// in place of any session it had.
func (a *Auth) Start(ctx context.Context, p store.Passkey, r *http.Request) (*http.Cookie, error) {
	token := make([]byte, 32)
	rand.Read(token)
	raw, now := hex.EncodeToString(token), a.now()
	before := ""
	if c, err := r.Cookie(CookieName); err == nil {
		before = hash(c.Value)
	}
	ss := store.Session{TokenHash: hash(raw), PasskeyID: p.ID, CreatedAt: now, ExpiresAt: now.Add(store.SessionAge), LastSeen: now}
	if err := a.store.SignIn(ctx, p, ss, before); err != nil {
		return nil, err
	}
	return cookie(raw, p.Site), nil
}

// ---------------------------------------------------------------- sessions

func hash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// cookie carries a session's token. It travels over https only, except at
// localhost, where it never leaves the computer, and only from this site's own
// pages.
func cookie(token, site string) *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: site != "localhost", MaxAge: int(store.SessionAge / time.Second)}
}

// NoCookie takes the session's cookie away.
func NoCookie() *http.Cookie {
	return &http.Cookie{Name: CookieName, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1}
}

// Session is the valid session a request carries, if it does.
func (a *Auth) Session(r *http.Request) (store.Session, bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return store.Session{}, false
	}
	ss, ok := a.store.Snapshot().Sessions[hash(c.Value)]
	if !ok || a.now().After(ss.ExpiresAt) {
		return store.Session{}, false
	}
	return ss, true
}

// Renew keeps a session in use alive: here, and in the browser, which would
// otherwise drop its cookie a week after signing in. It returns the cookie to
// send, or nil when it was renewed not long ago.
func (a *Auth) Renew(r *http.Request) *http.Cookie {
	ss, ok := a.Session(r)
	if !ok || a.now().Sub(ss.LastSeen) < touchEvery {
		return nil
	}
	p, ok := a.store.Snapshot().Passkey(ss.PasskeyID)
	if !ok || a.store.TouchSession(r.Context(), ss.TokenHash, a.now()) != nil {
		return nil
	}
	c, _ := r.Cookie(CookieName)
	return cookie(c.Value, p.Site)
}

// Confirmed reports whether the owner used a passkey for this session only a
// moment ago.
func (a *Auth) Confirmed(ss store.Session) bool { return a.now().Sub(ss.CreatedAt) < confirmedFor }

// SignOut ends a session.
func (a *Auth) SignOut(ctx context.Context, ss store.Session) error {
	return a.store.RemoveSession(ctx, ss.TokenHash)
}
