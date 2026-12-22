package censys

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/censys/censys-sdk-go/models/components"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// Every field exists in the SDK's models of Censys's data and is a single value (or a list of them), not a parent
// that would bring back everything below it.
func TestSearchFieldsExist(t *testing.T) {
	models := map[string]reflect.Type{
		"host": reflect.TypeFor[components.Host](),
		"web":  reflect.TypeFor[components.Webproperty](),
		"cert": reflect.TypeFor[components.Certificate](),
	}
	for i, field := range searchFields {
		if slices.Contains(searchFields[:i], field) {
			t.Errorf("%s is listed twice", field)
		}
		path := strings.Split(field, ".")
		typ, ok := models[path[0]]
		for _, name := range path[1:] {
			if !ok {
				break
			}
			typ, ok = jsonField(typ, name)
		}
		if !ok {
			t.Errorf("%s is not in the SDK's models", field)
		} else if typ.Kind() == reflect.Struct {
			t.Errorf("%s is a parent of other fields", field)
		}
	}
}

// jsonField is the type of struct typ's field with JSON name, without pointers and slices.
func jsonField(typ reflect.Type, name string) (reflect.Type, bool) {
	if typ.Kind() != reflect.Struct {
		return nil, false
	}
	for f := range typ.Fields() {
		if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag == name {
			ft := f.Type
			for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice {
				ft = ft.Elem()
			}
			return ft, true
		}
	}
	return nil, false
}

// A Result cut down to searchFields gives the same Observables and sample line as the full one: whatever Extract and
// sample read is asked for.
func TestSearchFieldsCoverWhatIsRead(t *testing.T) {
	files, err := filepath.Glob("testdata/results/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("fixtures: %v %v", files, err)
	}
	for _, file := range files {
		full, err := os.ReadFile(file) //nolint:gosec // G304: a fixture found by the pattern above
		if err != nil {
			t.Fatal(err)
		}
		limited := limitFields(t, full)
		var fromFull, fromLimited inteldomain.ObservableSet
		if err := Extract(full, &fromFull); err != nil {
			t.Fatal(err)
		}
		if err := Extract(limited, &fromLimited); err != nil {
			t.Fatal(err)
		}
		if got, want := fromLimited.Items(), fromFull.Items(); !slices.Equal(got, want) {
			t.Errorf("%s: Observables %v, want %v", file, got, want)
		}
		if got, want := sample(limited), sample(full); got != want {
			t.Errorf("%s: sample %+v, want %+v", file, got, want)
		}
	}
}

// limitFields is raw as Censys returns it when asked for searchFields: resource keeps only those fields; the rest of
// the hit (matched_services) stays.
func limitFields(t *testing.T, raw []byte) []byte {
	t.Helper()
	var hit map[string]map[string]any
	if err := json.Unmarshal(raw, &hit); err != nil {
		t.Fatal(err)
	}
	for asset, prefix := range map[string]string{
		"host_v1": "host", "webproperty_v1": "web", "certificate_v1": "cert",
	} {
		if hit[asset] != nil {
			hit[asset]["resource"] = keepFields(hit[asset]["resource"], prefix)
		}
	}
	out, err := json.Marshal(hit)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// keepFields drops from v, the value at path, every value that is not in searchFields.
func keepFields(v any, path string) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = keepFields(v[i], path)
		}
	case map[string]any:
		for name, child := range v {
			field := path + "." + name
			switch {
			case slices.Contains(searchFields, field):
			case slices.ContainsFunc(searchFields, func(f string) bool { return strings.HasPrefix(f, field+".") }):
				v[name] = keepFields(child, field)
			default:
				delete(v, name)
			}
		}
	}
	return v
}
