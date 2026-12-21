package domain

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// AssetCSVColumns are the columns of the Asset CSV, in the order an export and the sample write them (docs/PRODUCT.md:
// Asset). An upload needs type, value and organization; the others may be left out, in any order.
var AssetCSVColumns = []string{"type", "value", "organization", "description", "labels", "silenced"}

var requiredAssetColumns = []string{"type", "value", "organization"}

// Limits of an Asset upload.
const (
	MaxAssetImportRows   = 100_000
	MaxAssetImportBytes  = 32 << 20
	maxAssetImportErrors = 100
)

// AssetRowError says why one line of an upload is not accepted; Line 1 is the header. Column is empty for the
// whole line.
type AssetRowError struct {
	Line   int
	Column string
	Reason string
}

// AssetImportError reports an upload that is refused as a whole: the first rows with errors (at most 100), and how
// many there are in all.
type AssetImportError struct {
	Rows  []AssetRowError
	Total int
}

func (e AssetImportError) Error() string {
	switch {
	case e.Total == 1 && len(e.Rows) == 1 && e.Rows[0].Line <= 1:
		return e.Rows[0].Reason + " Nothing was imported."
	case e.Total == 1:
		return "1 row is not valid; nothing was imported."
	}
	return fmt.Sprintf("%d rows are not valid; nothing was imported.", e.Total)
}

// AssetImportResult is what an upload changed.
type AssetImportResult struct {
	Created, Updated, Unchanged int
}

// ParseAssetCSV reads an upload (RFC 4180, UTF-8, with or without a byte order mark): the header names the columns,
// each further line is one Asset, checked as CheckAsset does. A cell an export guarded with a leading ' (as
// CSVCell writes it) is read back without it. All or nothing: any invalid line, a repeated type and value, an
// unknown or missing column, or more than MaxAssetImportRows lines returns an AssetImportError.
func ParseAssetCSV(r io.Reader) ([]Asset, error) {
	cr := csv.NewReader(stripBOM(r))
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return nil, headerError(
			"The file is empty: start with the header line " + strings.Join(AssetCSVColumns, ",") + ".",
		)
	}
	if err != nil {
		return nil, headerError("The file is not valid CSV: " + csvReason(err))
	}
	cols, err := assetColumns(header)
	if err != nil {
		return nil, err
	}
	var (
		assets []Asset
		rows   []AssetRowError
		total  int
		seen   = map[string]int{}
	)
	fail := func(line int, column, reason string) {
		total++
		if len(rows) < maxAssetImportErrors {
			rows = append(rows, AssetRowError{Line: line, Column: column, Reason: reason})
		}
	}
	for {
		record, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if !errors.As(err, &pe) {
				return nil, fmt.Errorf("read the upload: %w", err)
			}
			fail(pe.StartLine, "", "Not valid CSV: "+csvReason(err))
			continue
		}
		line, _ := cr.FieldPos(0)
		if isBlank(record) {
			continue
		}
		if len(assets)+total >= MaxAssetImportRows {
			return nil, headerError(
				fmt.Sprintf("A file has at most %d Assets; split it and upload the parts.", MaxAssetImportRows),
			)
		}
		a, column, err := assetFromRecord(record, cols)
		if err != nil {
			fail(line, column, err.Error())
			continue
		}
		key := string(a.Type) + " " + a.Value
		if first, ok := seen[key]; ok {
			fail(line, "value", fmt.Sprintf("The same Asset as line %d.", first))
			continue
		}
		seen[key] = line
		assets = append(assets, a)
	}
	if total > 0 {
		return nil, AssetImportError{Rows: rows, Total: total}
	}
	if len(assets) == 0 {
		return nil, headerError("The file has no Assets: add one line per Asset below the header.")
	}
	return assets, nil
}

// assetColumns maps the header to column indexes: names are matched ignoring case and spaces; every column known,
// none twice, the required ones present.
func assetColumns(header []string) (map[string]int, error) {
	cols := map[string]int{}
	for i, h := range header {
		name := strings.ToLower(strings.TrimSpace(h))
		switch {
		case !slices.Contains(AssetCSVColumns, name):
			return nil, headerError(fmt.Sprintf(
				"Unknown column %q: the columns are %s.", strings.TrimSpace(h), strings.Join(AssetCSVColumns, ", "),
			))
		case hasColumn(cols, name):
			return nil, headerError(fmt.Sprintf("The column %q appears twice.", name))
		}
		cols[name] = i
	}
	for _, c := range requiredAssetColumns {
		if !hasColumn(cols, c) {
			return nil, headerError(fmt.Sprintf(
				"The column %q is missing: the header needs at least %s.", c, strings.Join(requiredAssetColumns, ", "),
			))
		}
	}
	return cols, nil
}

func hasColumn(cols map[string]int, name string) bool {
	_, ok := cols[name]
	return ok
}

// assetFromRecord builds and checks one Asset; on an error it also names the column (empty for the whole line).
func assetFromRecord(record []string, cols map[string]int) (Asset, string, error) {
	get := func(name string) string {
		i, ok := cols[name]
		if !ok || i >= len(record) {
			return ""
		}
		return unguard(strings.TrimSpace(record[i]))
	}
	t := strings.NewReplacer(" ", "-", "_", "-").Replace(strings.ToLower(get("type")))
	a := Asset{
		Type:         AssetType(t),
		Value:        get("value"),
		Organization: get("organization"),
		Description:  get("description"),
		Labels:       strings.Split(get("labels"), ","),
	}
	silenced, ok := parseSilenced(get("silenced"))
	if !ok {
		return a, "silenced", InvalidFieldError{Field: "/silenced", Reason: "Write silenced as true or false."}
	}
	a.Silenced = silenced
	a, err := CheckAsset(a)
	var fe InvalidFieldError
	if errors.As(err, &fe) {
		if fe.Field == "/type" {
			return a, "type", InvalidFieldError{Field: "/type", Reason: "Choose ip, ip-range or domain."}
		}
		return a, strings.TrimPrefix(fe.Field, "/"), fe
	}
	return a, "", err
}

func parseSilenced(s string) (silenced, ok bool) {
	switch strings.ToLower(s) {
	case "", "false", "no", "0":
		return false, true
	case "true", "yes", "1":
		return true, true
	}
	return false, false
}

// CSVCell guards a value that spreadsheets would run as a formula (OWASP: CSV injection) with a leading '.
func CSVCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// unguard removes the ' that CSVCell adds.
func unguard(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune("=+-@\t\r", rune(s[1])) {
		return s[1:]
	}
	return s
}

// AssetCSVRecord is one Asset as a line of the Asset CSV (AssetCSVColumns), guarded against formulas.
func AssetCSVRecord(a Asset) []string {
	return []string{
		string(a.Type),
		CSVCell(a.Value),
		CSVCell(a.Organization),
		CSVCell(a.Description),
		CSVCell(strings.Join(a.Labels, ", ")),
		strconv.FormatBool(a.Silenced),
	}
}

// SampleAssets are the example lines of the sample CSV: one per type, a silenced one, and a Label list.
var SampleAssets = []Asset{
	{
		Type: AssetIP, Value: "192.0.2.10", Organization: "Acme Inc.", Description: "Mail gateway",
		Labels: []string{"NL"},
	},
	{
		Type: AssetIPRange, Value: "198.51.100.0-198.51.100.255", Organization: "Acme Inc.",
		Description: "Office network", Labels: []string{"NL", "Office"},
	},
	{Type: AssetIPRange, Value: "2001:db8::-2001:db8::ffff", Organization: "Acme Labs"},
	{
		Type: AssetDomain, Value: "mail.example.org", Organization: "Acme, Inc. (Germany)",
		Description: "Webmail, scanned on purpose", Labels: []string{"DE"}, Silenced: true,
	},
}

func headerError(reason string) AssetImportError {
	return AssetImportError{Rows: []AssetRowError{{Line: 1, Reason: reason}}, Total: 1}
}

func csvReason(err error) string {
	var pe *csv.ParseError
	if errors.As(err, &pe) {
		return pe.Err.Error() + "."
	}
	return err.Error() + "."
}

func isBlank(record []string) bool {
	for _, f := range record {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

// stripBOM drops a UTF-8 byte order mark, which spreadsheets often write.
func stripBOM(r io.Reader) io.Reader {
	buf := make([]byte, 3)
	n, err := io.ReadFull(r, buf)
	if n == 3 && string(buf) == "\xef\xbb\xbf" {
		return r
	}
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return io.MultiReader(strings.NewReader(string(buf[:n])), errReader{err})
	}
	return io.MultiReader(strings.NewReader(string(buf[:n])), r)
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }
