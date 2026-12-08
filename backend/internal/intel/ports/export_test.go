package ports

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func TestCellGuardsFormulas(t *testing.T) {
	for in, want := range map[string]string{
		"=HYPERLINK(\"x\")": "'=HYPERLINK(\"x\")",
		"+31 20":            "'+31 20",
		"-1":                "'-1",
		"@SUM(A1)":          "'@SUM(A1)",
		"\tx":               "'\tx",
		"198.51.100.7":      "198.51.100.7",
		"":                  "",
	} {
		if got := cell(in); got != want {
			t.Errorf("cell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFileName(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 5, 0, 0, time.FixedZone("CET", 3600))
	for name, want := range map[string]string{
		"":                     "intelcron-observables-20261203-0805.csv",
		" S7 (NL, renamed) ":   "intelcron-observables-s7-nl-renamed-20261203-0805.csv",
		"Ünïcode / \"quotes\"": "intelcron-observables-n-code-quotes-20261203-0805.csv",
		"---":                  "intelcron-observables-20261203-0805.csv",
	} {
		if got := fileName(name, at); got != want {
			t.Errorf("fileName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCSVBodyWritesTheHeaderForAnEmptyExport(t *testing.T) {
	var buf bytes.Buffer
	n, err := io.Copy(&buf, csvBody{ctx: t.Context()})
	want := "observable_value,observable_type,first_seen,last_seen,query_id,name,connector,author,labels,confidence," +
		"tlp,is_false_positive,times_seen\n"
	if err != nil || buf.String() != want || n != int64(len(want)) {
		t.Errorf("empty export: %d %q %v", n, buf.String(), err)
	}
}
