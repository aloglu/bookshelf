// Package authtest is a passkey in software, for tests: it answers as a
// browser and an authenticator do together.
package authtest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/url"
)

// Passkey is a made passkey. Its fields can be changed to make it misbehave.
type Passkey struct {
	key     *ecdsa.PrivateKey
	ID      []byte
	Owner   []byte // the owner's id it was made with
	Count   uint32 // how often it was used; 0 for a passkey that doesn't count, as synced ones don't
	Unasked bool   // answers without checking that it is the owner
	Synced  bool   // kept by a password manager that copies it to the owner's other devices, soon after it is made
}

// Options are what the server's options hold that a passkey needs.
type Options struct {
	Challenge string `json:"challenge"`
	User      struct {
		ID string `json:"id"`
	} `json:"user"`
}

var b64 = base64.RawURLEncoding

// Read takes the options out of what the server (or package auth) gave.
func Read(options any) Options {
	raw, _ := json.Marshal(options)
	var o Options
	json.Unmarshal(raw, &o)
	return o
}

// New is a passkey no site knows yet.
func New() *Passkey {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	id := make([]byte, 16)
	rand.Read(id)
	return &Passkey{key: key, ID: id}
}

func clientData(kind, challenge, origin string) []byte {
	raw, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": origin, "crossOrigin": false})
	return raw
}

func (p *Passkey) authData(origin string, attested []byte) []byte {
	u, _ := url.Parse(origin)
	host := sha256.Sum256([]byte(u.Hostname()))
	flags := byte(0x01) // someone was there
	if !p.Unasked {
		flags |= 0x04 // and it was the owner
	}
	if p.Synced {
		flags |= 0x08 // may be copied
		if attested == nil {
			flags |= 0x10 // and has been
		}
	}
	if attested != nil {
		flags |= 0x40
	}
	out := append(host[:], flags)
	out = binary.BigEndian.AppendUint32(out, p.Count)
	return append(out, attested...)
}

// Make answers the options for making a passkey, in a page at origin.
func (p *Passkey) Make(o Options, origin string) json.RawMessage {
	p.Owner, _ = b64.DecodeString(o.User.ID)
	point, _ := p.key.PublicKey.Bytes() // 4, x, y
	attested := make([]byte, 16)        // no model given
	attested = binary.BigEndian.AppendUint16(attested, uint16(len(p.ID)))
	attested = append(attested, p.ID...)
	// The public key in COSE's CBOR: {1: 2, 3: -7, -1: 1, -2: x, -3: y}.
	attested = append(attested, 0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20)
	attested = append(attested, point[1:33]...)
	attested = append(attested, 0x22, 0x58, 0x20)
	attested = append(attested, point[33:]...)
	data := p.authData(origin, attested)
	// {"fmt": "none", "attStmt": {}, "authData": data}
	object := append([]byte("\xa3\x63fmt\x64none\x67attStmt\xa0\x68authData\x58"), byte(len(data)))
	object = append(object, data...)
	return p.answer(map[string]string{
		"clientDataJSON": b64.EncodeToString(clientData("webauthn.create", o.Challenge, origin)), "attestationObject": b64.EncodeToString(object)})
}

// SignIn answers the options for signing in, in a page at origin.
func (p *Passkey) SignIn(o Options, origin string) json.RawMessage {
	client, data := clientData("webauthn.get", o.Challenge, origin), p.authData(origin, nil)
	hash := sha256.Sum256(client)
	signed := sha256.Sum256(append(append([]byte{}, data...), hash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, p.key, signed[:])
	if err != nil {
		panic(err)
	}
	return p.answer(map[string]string{"clientDataJSON": b64.EncodeToString(client), "authenticatorData": b64.EncodeToString(data),
		"signature": b64.EncodeToString(sig), "userHandle": b64.EncodeToString(p.Owner)})
}

func (p *Passkey) answer(response map[string]string) json.RawMessage {
	id := b64.EncodeToString(p.ID)
	raw, _ := json.Marshal(map[string]any{"id": id, "rawId": id, "type": "public-key", "response": response, "clientExtensionResults": map[string]any{}})
	return raw
}
