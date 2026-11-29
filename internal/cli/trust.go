package cli

// berth trust: publisher certificates and app manifest signatures.
//
//   For Berth itself (needs the Berth release key):
//     berth trust certify --release-key FILE --name NAME --pub KEY [--scopes plugin,app] [--days 365] [-o cert.json]
//   For developers:
//     berth trust sign-app <manifest.yaml> --key FILE [--cert FILE]     writes <manifest>.sig (and .cert)
//     berth trust show <cert.json>                                     who a certificate is for

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/trust"
)

const trustUsage = `berth trust — who stands behind a plugin or an app

  berth trust certify --release-key FILE --name NAME --pub KEY [--scopes plugin,app] [--days 365] [-o cert.json]
        issue a publisher certificate (Berth only: needs the Berth release key)
  berth trust sign-app <manifest.yaml> --key FILE [--cert FILE]
        sign a store app manifest; writes <manifest>.sig (and <manifest>.cert with --cert)
  berth trust show <cert.json>
        show who a certificate is for and until when`

func flagMap(args []string) (map[string]string, []string) {
	m := map[string]string{}
	var rest []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") && i+1 < len(args) {
			m[strings.TrimLeft(args[i], "-")] = args[i+1]
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	return m, rest
}

func cmdTrust(args []string) error {
	if len(args) == 0 {
		fmt.Println(trustUsage)
		return nil
	}
	f, rest := flagMap(args[1:])
	switch args[0] {
	case "certify":
		seed, err := os.ReadFile(f["release-key"])
		if err != nil || f["name"] == "" || f["pub"] == "" {
			return errors.New("usage: " + strings.Split(trustUsage, "\n")[2])
		}
		days, _ := strconv.Atoi(firstOr(f["days"], "365"))
		scopes := strings.Split(firstOr(f["scopes"], "plugin,app"), ",")
		now := time.Now()
		c, err := trust.Issue(trust.Certificate{Name: f["name"], Key: f["pub"], Scopes: scopes, Issued: now.Unix(), Expires: now.AddDate(0, 0, days).Unix(), Contact: f["contact"]}, string(seed))
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(c, "", "  ")
		out := firstOr(f["o"], "publisher.cert.json")
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return err
		}
		fmt.Printf("%s: %s, key %s, until %s\n", out, f["name"], trust.Fingerprint(f["pub"]), now.AddDate(0, 0, days).Format("2006-01-02"))
		return nil
	case "sign-app":
		if len(rest) != 1 || f["key"] == "" {
			return errors.New("usage: berth trust sign-app <manifest.yaml> --key FILE [--cert FILE]")
		}
		data, err := os.ReadFile(rest[0])
		if err != nil {
			return err
		}
		seed, err := os.ReadFile(f["key"])
		if err != nil {
			return err
		}
		sig, pub, err := trust.Sign(data, string(seed))
		if err != nil {
			return err
		}
		if err := os.WriteFile(rest[0]+".sig", []byte(pub+"\n"+sig+"\n"), 0o644); err != nil {
			return err
		}
		var cert *trust.SignedCertificate
		if f["cert"] != "" {
			b, err := os.ReadFile(f["cert"])
			if err != nil {
				return err
			}
			var c trust.SignedCertificate
			if json.Unmarshal(b, &c) != nil {
				return errors.New(f["cert"] + " is not a publisher certificate")
			}
			cert = &c
			os.WriteFile(rest[0]+".cert", b, 0o644)
		}
		l := trust.Assess(pub, true, cert, "app")
		fmt.Printf("%s.sig written; key %s; level %s %s\n", rest[0], l.Fingerprint, l.Level, l.Publisher)
		if l.Problem != "" {
			fmt.Println("publisher certificate not accepted:", l.Problem)
		}
		return nil
	case "show":
		if len(rest) != 1 {
			return errors.New("usage: berth trust show <cert.json>")
		}
		b, err := os.ReadFile(rest[0])
		if err != nil {
			return err
		}
		var c trust.SignedCertificate
		json.Unmarshal(b, &c)
		cert, err := c.Check("plugin", time.Now())
		if err != nil {
			if cert, err = c.Check("app", time.Now()); err != nil {
				return err
			}
		}
		fmt.Printf("%s · key %s · %s · until %s\n", cert.Name, trust.Fingerprint(cert.Key), strings.Join(cert.Scopes, ", "), time.Unix(cert.Expires, 0).Format("2006-01-02"))
		return nil
	}
	fmt.Println(trustUsage)
	return nil
}

func firstOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
