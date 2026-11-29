package panel

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/wangsirco/berth/internal/trust"
)

func TestCheckCatalog(t *testing.T) {
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	body := []byte(`{"serial":3,"apps":{}}`)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(k, body))
	if _, err := checkCatalog(body, sig, 0); err == nil {
		t.Fatal("a catalog signed by anyone but Berth is refused")
	}
	if _, err := checkCatalog(body, "", 0); err == nil {
		t.Fatal("an unsigned catalog is refused")
	}
}

func TestAssessManifest(t *testing.T) {
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	seed := base64.StdEncoding.EncodeToString(k.Seed())
	man := []byte("id: demo-notes\nname: Demo\n")
	sig, pub, _ := trust.Sign(man, seed)
	if lv, _, _ := assessManifest(man, pub+"\n"+sig+"\n", ""); lv.Level != "developer" {
		t.Fatal(lv)
	}
	if lv, _, _ := assessManifest(append(man, '#'), pub+"\n"+sig, ""); lv.Level != "invalid" {
		t.Fatal("a changed manifest no longer matches its signature:", lv)
	}
	if lv, _, _ := assessManifest(man, "", ""); lv.Level != "unsigned" {
		t.Fatal(lv)
	}
}
