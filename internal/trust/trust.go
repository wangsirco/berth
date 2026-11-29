// Package trust says who stands behind a plugin, an app manifest or an update catalog.
//
// Three levels, from most to least trusted:
//
//   - official: signed with a Berth key (the release key, or the key that signs the app
//     catalog). Their public keys are built into the program, so nobody else can claim them.
//   - verified: signed with a developer's own key that comes with a publisher certificate —
//     a short statement ("this key belongs to <name>, valid until <date>, may sign plugins
//     and apps") signed with the Berth release key.
//   - developer: signed with a developer's own key and nothing more; people compare the
//     fingerprint and the panel remembers it, warning when it changes.
//
// Anything whose id starts with "berth", or that names Berth as its author, must be official.
package trust

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/version"
)

// The Berth keys (public halves). The release key signs Berth itself and publisher
// certificates; the plugin key signs Berth's own plugins; the catalog key only signs the app
// update catalog. The catalog is signed by a daily job, so its key is kept apart and can be
// replaced on its own.
const (
	OfficialReleaseKey = "2kOidyaeAace7xBaSU0Tq5460HdwT75b7ldWkaNaAOY="
	OfficialPluginKey  = "9lRcItP9Kq98qHADmd7TGiLTeP5EutUItBaIi/K3Eio="
	OfficialCatalogKey = "Hjw5MSu/wiCh+C1pWstEd7ctrTNSCcq2UlnnRVLLAHc="
)

// releaseKeys: the key this build was released with, and the built-in one.
func releaseKeys() []string {
	if version.ReleasePubKey != "" && version.ReleasePubKey != OfficialReleaseKey {
		return []string{version.ReleasePubKey, OfficialReleaseKey}
	}
	return []string{OfficialReleaseKey}
}

// IsOfficial: is this public key one of Berth's?
func IsOfficial(pubB64 string) bool {
	if pubB64 == "" {
		return false
	}
	for _, k := range append(releaseKeys(), OfficialPluginKey, OfficialCatalogKey) {
		if pubB64 == k {
			return true
		}
	}
	return false
}

// Fingerprint: a short, readable form of a key, for people to compare.
func Fingerprint(pubB64 string) string {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
	if err != nil || len(pub) == 0 {
		return ""
	}
	sum := sha256.Sum256(pub)
	h := strings.ToUpper(hex.EncodeToString(sum[:10]))
	var parts []string
	for i := 0; i < len(h); i += 4 {
		parts = append(parts, h[i:i+4])
	}
	return strings.Join(parts, " ")
}

// Verify checks a detached base64 signature of data against a base64 public key.
func Verify(data []byte, sigB64, pubB64 string) bool {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(pub, data, sig)
}

// Sign signs data with a base64 seed (a *.seed file, or a key made by `berth plugin keygen`).
func Sign(data []byte, seedB64 string) (sig, pub string, err error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seedB64))
	if err != nil || len(seed) != ed25519.SeedSize {
		return "", "", errors.New("not a signing key")
	}
	k := ed25519.NewKeyFromSeed(seed)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(k, data)), base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)), nil
}

// Certificate: Berth vouches that Key belongs to Name.
type Certificate struct {
	Name    string   `json:"name"`
	Key     string   `json:"key"`    // the developer's public key (base64)
	Scopes  []string `json:"scopes"` // plugin, app
	Issued  int64    `json:"issued"`
	Expires int64    `json:"expires"` // 0: no end
	Contact string   `json:"contact,omitempty"`
}

// SignedCertificate is how a certificate travels: its JSON, and Berth's signature of exactly
// those bytes.
type SignedCertificate struct {
	Cert string `json:"cert"`
	Sig  string `json:"sig"`
}

// Issue makes a certificate; it needs the Berth release key's seed.
func Issue(c Certificate, releaseSeedB64 string) (SignedCertificate, error) {
	b, _ := json.Marshal(c)
	sig, pub, err := Sign(b, releaseSeedB64)
	if err != nil {
		return SignedCertificate{}, err
	}
	ok := false
	for _, k := range releaseKeys() {
		ok = ok || pub == k
	}
	if !ok {
		return SignedCertificate{}, errors.New("this is not the Berth release key")
	}
	return SignedCertificate{Cert: string(b), Sig: sig}, nil
}

// Check returns the certificate when it is genuine, current and covers the scope.
func (s SignedCertificate) Check(scope string, now time.Time) (Certificate, error) {
	var c Certificate
	ok := false
	for _, k := range releaseKeys() {
		ok = ok || Verify([]byte(s.Cert), s.Sig, k)
	}
	if !ok {
		return c, errors.New("certificate not signed by Berth")
	}
	if err := json.Unmarshal([]byte(s.Cert), &c); err != nil {
		return c, errors.New("certificate unreadable")
	}
	if c.Expires != 0 && now.Unix() > c.Expires {
		return c, errors.New("certificate expired")
	}
	for _, x := range c.Scopes {
		if x == scope {
			return c, nil
		}
	}
	return c, errors.New("certificate does not cover " + scope)
}

// Level of trust for something signed.
type Level struct {
	Level       string `json:"level"` // official | verified | developer | unsigned | invalid
	Publisher   string `json:"publisher,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Problem     string `json:"problem,omitempty"` // why a certificate was not accepted
}

// Assess works out the level. signer is the public key the item says it was signed with,
// sigOK whether that signature checked out; cert is optional.
func Assess(signer string, sigOK bool, cert *SignedCertificate, scope string) Level {
	switch {
	case signer == "":
		return Level{Level: "unsigned"}
	case !sigOK:
		return Level{Level: "invalid", Fingerprint: Fingerprint(signer)}
	case IsOfficial(signer):
		return Level{Level: "official", Publisher: "Berth", Fingerprint: Fingerprint(signer)}
	}
	l := Level{Level: "developer", Fingerprint: Fingerprint(signer)}
	if cert != nil && cert.Cert != "" {
		c, err := cert.Check(scope, time.Now())
		switch {
		case err != nil:
			l.Problem = err.Error()
		case c.Key != signer:
			l.Problem = "certificate is for another key"
		default:
			l.Level, l.Publisher = "verified", c.Name
		}
	}
	return l
}

// Reserved: ids and author names only Berth itself may use.
func Reserved(id, author string) bool {
	id, author = strings.ToLower(strings.TrimSpace(id)), strings.ToLower(strings.TrimSpace(author))
	return strings.HasPrefix(id, "berth") || author == "berth" || strings.HasPrefix(author, "berth ") || strings.Contains(author, "berth 官方")
}

// Impersonates: a reserved id or author on something that is not officially signed.
func Impersonates(id, author string, l Level) bool {
	return Reserved(id, author) && l.Level != "official"
}
