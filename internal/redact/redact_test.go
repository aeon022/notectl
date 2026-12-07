package redact

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	for _, in := range []string{
		"BN: user  PW: s3cr%t?x  server: 1.2.3.4",
		"**Passwort:** s3cr%t?x",
		"WLAN-Kennwort = s3cr%t?x",
		"Passwort:\n\ns3cr%t?x",
		"token ghp_s3cretxxxxxxxxxxxxxxxxxxxxx",
		"API key: s3cr%t?x",
		"| Passwort | s3cr%t?x |",
		"Passwort - s3cr%t?x",
		"Login: max / Pass: s3cr%t?x",
		"pwd: s3cr%t?x",
		"password\ns3cr%t?x",
		"Kennwort lautet s3cr%t?x",
		"| Name | Passwort |\n|---|---|\n| max | s3cr%t?x |",
		"Passwörter: s3cr%t?x",
		`"apiKey": "s3cr%t?x"`,
		"Passwort:\n```\ns3cr%t?x\n```",
	} {
		if out := Text(in); strings.Contains(out, "s3cr") || !strings.Contains(out, Mark) {
			t.Errorf("%q -> %q", in, out)
		}
	}
	for _, in := range []string{"Passwort zurücksetzen morgen", "Das Passwort ist zu kurz, bitte ändern.", "The token is valid until Friday", "pwd is the shell command", "- Pass - Rückpass", "| Pin | Funktion |", "Spin: 3", "Token-Verbrauch senken"} {
		if out := Text(in); out != in {
			t.Errorf("changed %q -> %q", in, out)
		}
	}
}
