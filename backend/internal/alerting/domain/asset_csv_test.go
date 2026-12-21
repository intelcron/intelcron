package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestParseAssetCSV(t *testing.T) {
	t.Parallel()
	assets, err := ParseAssetCSV(strings.NewReader("\xef\xbb\xbfValue , TYPE,organization,labels,silenced\n" +
		"'=1.2.3.4,ip,X,,\n" + // not an IP once unguarded: refused below; here a valid one follows
		""))
	if err == nil {
		t.Fatalf("a formula-looking value that is no IP: want an error, got %v", assets)
	}
	assets, err = ParseAssetCSV(strings.NewReader("Value , TYPE,organization,labels,silenced\n" +
		"192.0.2.1,IP,Acme,\"NL, OT\",yes\n" +
		"\n" +
		"198.51.100.0 - 198.51.100.9,ip range,Acme,,\n" +
		"Mail.Example.org.,domain,'@Acme,,FALSE\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 3 || !assets[0].Silenced || len(assets[0].Labels) != 2 ||
		assets[1].Value != "198.51.100.0-198.51.100.9" || assets[2].Value != "mail.example.org" ||
		assets[2].Organization != "@Acme" {
		t.Errorf("assets: %+v", assets)
	}
}

func TestParseAssetCSVRefuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		text string
		want []AssetRowError
	}{
		"empty":           {"", []AssetRowError{{Line: 1}}},
		"header only":     {"type,value,organization\n", []AssetRowError{{Line: 1}}},
		"unknown column":  {"type,value,organization,owner\n", []AssetRowError{{Line: 1}}},
		"missing column":  {"type,value\nip,192.0.2.1\n", []AssetRowError{{Line: 1}}},
		"repeated column": {"type,value,organization,type\n", []AssetRowError{{Line: 1}}},
		"bad lines": {
			"type,value,organization,silenced\n" +
				"ip,192.0.2.1,X,\n" +
				"host,192.0.2.2,X,\n" +
				"ip,192.0.2.1,Y,\n" +
				"ip,192.0.2.3,,\n" +
				"ip,192.0.2.4,X,maybe\n" +
				"ip,\"192.0.2.5,X\n",
			[]AssetRowError{
				{Line: 3, Column: "type"}, {Line: 4, Column: "value"}, {Line: 5, Column: "organization"},
				{Line: 6, Column: "silenced"}, {Line: 7},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseAssetCSV(strings.NewReader(tc.text))
			var ie AssetImportError
			if !errors.As(err, &ie) {
				t.Fatalf("want AssetImportError, got %v", err)
			}
			if len(ie.Rows) != len(tc.want) || ie.Total != len(tc.want) {
				t.Fatalf("rows %+v, want %+v", ie.Rows, tc.want)
			}
			for i, w := range tc.want {
				if ie.Rows[i].Line != w.Line || ie.Rows[i].Column != w.Column || ie.Rows[i].Reason == "" {
					t.Errorf("row %d: %+v, want %+v", i, ie.Rows[i], w)
				}
			}
		})
	}
}

func TestAssetCSVRoundTrip(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString(strings.Join(AssetCSVColumns, ",") + "\n")
	for _, a := range SampleAssets {
		rec := AssetCSVRecord(a)
		for i, f := range rec {
			rec[i] = `"` + strings.ReplaceAll(f, `"`, `""`) + `"`
		}
		b.WriteString(strings.Join(rec, ",") + "\n")
	}
	got, err := ParseAssetCSV(strings.NewReader(b.String()))
	if err != nil {
		t.Fatalf("the sample must upload as it is: %v", err)
	}
	if len(got) != len(SampleAssets) {
		t.Fatalf("got %d Assets", len(got))
	}
	for i, a := range got {
		if a.Value != SampleAssets[i].Value || a.Organization != SampleAssets[i].Organization ||
			a.Silenced != SampleAssets[i].Silenced {
			t.Errorf("line %d: %+v, want %+v", i+2, a, SampleAssets[i])
		}
	}
	if CSVCell("-1") != "'-1" || unguard("'-1") != "-1" || unguard("'abc") != "'abc" {
		t.Error("guard")
	}
}
