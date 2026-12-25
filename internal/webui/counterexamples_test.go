//go:build counterexample

package webui_test

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/autox-my/mill/internal/domain"
	"github.com/autox-my/mill/internal/observer"
)

func extractTSInterfaceFields(t *testing.T, src, ifaceName string) map[string]bool {
	t.Helper()
	re := regexp.MustCompile(`(?s)export interface ` + regexp.QuoteMeta(ifaceName) + `\s*\{(.*?)\}`)
	m := re.FindStringSubmatch(src)
	if len(m) < 2 {
		t.Fatalf("interface %s not found in web/src/types/mill.ts", ifaceName)
	}
	fieldRe := regexp.MustCompile(`(?m)^\s*([a-zA-Z0-9_]+)\??\s*:`)
	fields := make(map[string]bool)
	for _, fm := range fieldRe.FindAllStringSubmatch(m[1], -1) {
		fields[fm[1]] = true
	}
	return fields
}

func goJSONFields(typ reflect.Type) []string {
	var out []string
	for i := 0; i < typ.NumField(); i++ {
		tag := typ.Field(i).Tag.Get("json")
		name := strings.Split(tag, ",")[0]
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	return out
}

// CE-WEB-01: web/src/types/mill.ts drops multiple Go JSON contract fields emitted by
// domain.StatsSummary, observer.Report, and observer.SliceSummary.
func TestCounterexample_WebTypeScriptInterfacesDriftFromGoJSONContracts(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "types", "mill.ts"))
	if err != nil {
		t.Fatalf("read mill.ts: %v", err)
	}
	src := string(raw)

	pairs := []struct {
		tsName string
		goType reflect.Type
	}{
		{"StatsSummary", reflect.TypeOf(domain.StatsSummary{})},
		{"ObserverReport", reflect.TypeOf(observer.Report{})},
		{"HotspotSlice", reflect.TypeOf(observer.SliceSummary{})},
	}

	for _, p := range pairs {
		tsFields := extractTSInterfaceFields(t, src, p.tsName)
		var missing []string
		for _, f := range goJSONFields(p.goType) {
			if !tsFields[f] {
				missing = append(missing, f)
			}
		}
		if len(missing) > 0 {
			t.Errorf("counterexample: TS interface %s missing Go JSON fields %v", p.tsName, missing)
		}
	}
}
