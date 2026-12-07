package redact

import (
	"strings"
	"testing"
)

func TestAlignedPasswordTables(t *testing.T) {
	for _, sep := range []string{"|---|---|", "| --- | --- |", "|:---|---:|", "| :-: | :--- |", "|  ---  |  ---  |"} {
		if got := Text("| User | Passwort |\n" + sep + "\n| anna | hunter2 |"); strings.Contains(got, "hunter2") {
			t.Errorf("%s: %s", sep, got)
		}
	}
}
