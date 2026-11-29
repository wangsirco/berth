package trust

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/wangsirco/berth/internal/version"
)

func newKey(t *testing.T) (seed, pub string) {
	p, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(k.Seed()), base64.StdEncoding.EncodeToString(p)
}

func TestLevels(t *testing.T) {
	// stand in for the release key in this test
	relSeed, relPub := newKey(t)
	old := version.ReleasePubKey
	version.ReleasePubKey = relPub
	defer func() { version.ReleasePubKey = old }()

	devSeed, devPub := newKey(t)
	data := []byte("package digest")
	sig, pub, err := Sign(data, devSeed)
	if err != nil || pub != devPub || !Verify(data, sig, devPub) || Verify([]byte("other"), sig, devPub) {
		t.Fatal("sign/verify")
	}
	if l := Assess("", false, nil, "plugin"); l.Level != "unsigned" {
		t.Fatal(l)
	}
	if l := Assess(devPub, false, nil, "plugin"); l.Level != "invalid" {
		t.Fatal(l)
	}
	if l := Assess(devPub, true, nil, "plugin"); l.Level != "developer" || l.Fingerprint == "" {
		t.Fatal(l)
	}
	if l := Assess(relPub, true, nil, "plugin"); l.Level != "official" {
		t.Fatal(l)
	}
	if l := Assess(OfficialPluginKey, true, nil, "plugin"); l.Level != "official" {
		t.Fatal(l)
	}
	if l := Assess(OfficialCatalogKey, true, nil, "app"); l.Level != "official" {
		t.Fatal(l)
	}

	cert, err := Issue(Certificate{Name: "Example Studio", Key: devPub, Scopes: []string{"plugin"}, Issued: time.Now().Unix(), Expires: time.Now().Add(time.Hour).Unix()}, relSeed)
	if err != nil {
		t.Fatal(err)
	}
	if l := Assess(devPub, true, &cert, "plugin"); l.Level != "verified" || l.Publisher != "Example Studio" {
		t.Fatal(l)
	}
	if l := Assess(devPub, true, &cert, "app"); l.Level != "developer" || l.Problem == "" {
		t.Fatal("scope not covered:", l)
	}
	_, otherPub := newKey(t)
	if l := Assess(otherPub, true, &cert, "plugin"); l.Level != "developer" {
		t.Fatal("certificate for another key:", l)
	}
	// a certificate signed by someone else is not Berth's
	fake, _, _ := Sign([]byte(cert.Cert), devSeed)
	if _, err := (SignedCertificate{Cert: cert.Cert, Sig: fake}).Check("plugin", time.Now()); err == nil {
		t.Fatal("self-signed certificate accepted")
	}
	if _, err := cert.Check("plugin", time.Now().Add(2*time.Hour)); err == nil {
		t.Fatal("expired certificate accepted")
	}
	if _, err := Issue(Certificate{Name: "x", Key: devPub}, devSeed); err == nil {
		t.Fatal("only the release key issues certificates")
	}
}

func TestReserved(t *testing.T) {
	dev := Level{Level: "developer"}
	if !Impersonates("berth-backup", "someone", dev) || !Impersonates("tools", "Berth", dev) || !Impersonates("x", "Berth 官方", dev) {
		t.Fatal("reserved names")
	}
	if Impersonates("berth-backup", "", Level{Level: "official"}) || Impersonates("my-tool", "Example Studio", dev) {
		t.Fatal("allowed names")
	}
}
