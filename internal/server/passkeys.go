package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/aloglu/bookshelf/internal/auth"
	"github.com/aloglu/bookshelf/internal/store"
)

// Signing in takes two requests: the page asks for a challenge, the browser
// has the owner's passkey sign it, and the page sends the answer. Making a
// passkey goes the same way. The page says which address it is at (origin);
// the browser then puts the real one in what is signed, and only that counts.

func (s *Server) signInOptions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin string `json:"origin"`
	}
	if err := readJSON(r, &in); err != nil {
		s.failErr(w, r, err)
		return
	}
	opts, err := s.Auth.SignInOptions(in.Origin)
	if err != nil {
		s.failErr(w, r, err)
		return
	}
	// The sign-in page asks for a setup code right away where no passkey has been made.
	writeJSON(w, http.StatusOK, map[string]any{"publicKey": opts, "hasPasskey": s.Auth.HasPasskey(in.Origin)})
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Credential json.RawMessage `json:"credential"`
	}
	if err := readJSON(r, &in); err != nil {
		s.failErr(w, r, err)
		return
	}
	c, err := s.Auth.SignIn(r.Context(), in.Credential, r)
	if err != nil {
		s.failErr(w, r, err)
		return
	}
	http.SetCookie(w, c)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if ss, ok := s.Auth.Session(r); ok {
		if err := s.Auth.SignOut(r.Context(), ss); err != nil {
			s.failErr(w, r, err)
			return
		}
	}
	http.SetCookie(w, auth.NoCookie())
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- the passkeys

type passkeyView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Site      string    `json:"site"` // the host name it works at
	CreatedAt time.Time `json:"createdAt"`
	UsedAt    time.Time `json:"usedAt"`
	Current   bool      `json:"current"` // this device signed in with it
}

func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	ss, _ := s.Auth.Session(r)
	list := []passkeyView{}
	for _, p := range s.Store.Snapshot().Passkeys {
		list = append(list, passkeyView{p.ID, p.Name, p.Site, p.CreatedAt, p.UsedAt, p.ID == ss.PasskeyID})
	}
	writeJSON(w, http.StatusOK, list)
}

// confirmed lets through an owner who used a passkey a moment ago. Anyone else
// is told so: the page has the owner use it again, and repeats the request.
func (s *Server) confirmed(w http.ResponseWriter, r *http.Request) bool {
	ss, ok := s.Auth.Session(r)
	switch {
	case !ok:
		fail(w, http.StatusUnauthorized, "Sign in first.")
	case !s.Auth.Confirmed(ss):
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "Use your passkey again to change your passkeys.", "confirm": true})
	default:
		return true
	}
	return false
}

// mayAdd says whether a request may make a passkey: with the setup code, or
// from an owner just confirmed.
func (s *Server) mayAdd(w http.ResponseWriter, r *http.Request, code string) bool {
	if code == "" {
		return s.confirmed(w, r)
	}
	if err := s.Auth.CheckCode(code); err != nil {
		s.failErr(w, r, err)
		return false
	}
	return true
}

func (s *Server) passkeyOptions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin string `json:"origin"`
		Code   string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		s.failErr(w, r, err)
		return
	}
	if !s.mayAdd(w, r, in.Code) {
		return
	}
	opts, err := s.Auth.CreationOptions(in.Origin)
	if err != nil {
		s.failErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"publicKey": opts})
}

// addPasskey keeps a new passkey. One made with the setup code signs its
// maker in as well.
func (s *Server) addPasskey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code       string          `json:"code"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := readJSON(r, &in); err != nil {
		s.failErr(w, r, err)
		return
	}
	if !s.mayAdd(w, r, in.Code) {
		return
	}
	p, err := s.Auth.Create(r.Context(), in.Credential, in.Name, in.Code)
	if err != nil {
		s.Log.Warn("passkey not made", "err", err)
		s.failErr(w, r, err)
		return
	}
	s.Log.Info("a passkey was made", "name", p.Name, "site", p.Site, "with a setup code", in.Code != "")
	if in.Code != "" {
		c, err := s.Auth.Start(r.Context(), p, r)
		if err != nil {
			s.failErr(w, r, err)
			return
		}
		http.SetCookie(w, c)
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) renamePasskey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		s.failErr(w, r, err)
		return
	}
	if err := s.Store.RenamePasskey(r.Context(), r.PathValue("id"), in.Name); err != nil {
		s.failErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removePasskey(w http.ResponseWriter, r *http.Request) {
	if !s.confirmed(w, r) {
		return
	}
	p, ok := s.Store.Snapshot().Passkey(r.PathValue("id"))
	if !ok {
		s.failErr(w, r, store.ErrNotFound)
		return
	}
	if err := s.Store.RemovePasskey(r.Context(), p.ID); err != nil {
		s.failErr(w, r, err)
		return
	}
	s.Log.Info("a passkey was removed", "name", p.Name, "site", p.Site)
	w.WriteHeader(http.StatusNoContent)
}
