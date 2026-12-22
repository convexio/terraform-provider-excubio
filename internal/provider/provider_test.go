package provider

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// The schemas are valid as the framework checks them at plan time.
func TestSchemasAreValid(t *testing.T) {
	server, err := factories["excubio"]()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		t.Errorf("%s: %s", d.Summary, d.Detail)
	}
	if len(resp.ResourceSchemas) != 4 || len(resp.DataSourceSchemas) != 2 {
		t.Errorf("%d resources, %d data sources", len(resp.ResourceSchemas), len(resp.DataSourceSchemas))
	}
}

// Every resource, data source and attribute is in the documentation
// (docs/, the registry's layout).
func TestEveryAttributeIsDocumented(t *testing.T) {
	server, _ := factories["excubio"]()
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(file string, s *tfprotov6.Schema, extra ...string) {
		data, err := os.ReadFile(filepath.Join("..", "..", "docs", file))
		if err != nil {
			t.Error(err)
			return
		}
		for _, n := range append(namesOf(s.Block.Attributes), extra...) {
			if !strings.Contains(string(data), "`"+n+"`") {
				t.Errorf("docs/%s doesn't name `%s`", file, n)
			}
		}
	}
	for name, s := range resp.ResourceSchemas {
		check("resources/"+strings.TrimPrefix(name, "excubio_")+".md", s)
	}
	for name, s := range resp.DataSourceSchemas {
		check("data-sources/"+strings.TrimPrefix(name, "excubio_")+".md", s)
	}
	check("index.md", resp.Provider, EnvEndpoint, EnvToken)
}

// namesOf lists the names of attributes and of their nested attributes.
func namesOf(attrs []*tfprotov6.SchemaAttribute) []string {
	var out []string
	for _, a := range attrs {
		out = append(out, a.Name)
		if a.NestedType != nil {
			out = append(out, namesOf(a.NestedType.Attributes)...)
		}
	}
	return out
}

func TestHelpers(t *testing.T) {
	for _, c := range []struct {
		a, b []string
		same bool
	}{
		{[]string{"a", "b", "c"}, []string{"b", "c", "a"}, true},
		{[]string{"a", "b", "c"}, []string{"c", "a", "b"}, true},
		{[]string{"a", "b", "c"}, []string{"a", "c", "b"}, false},
		{[]string{"a", "b"}, []string{"a"}, false},
		{nil, []string{}, true},
	} {
		if cyclic(c.a, c.b) != c.same {
			t.Errorf("cyclic(%v, %v)", c.a, c.b)
		}
	}
	s := func(v string) *string { return &v }
	if got := sameDuration(types.StringValue("8h"), s("480m")); got.ValueString() != "8h" {
		t.Errorf("8h read as %s", got)
	}
	if got := sameDuration(types.StringValue("8h"), s("481m")); got.ValueString() != "481m" {
		t.Errorf("a change read as %s", got)
	}
	if got := sameTime(types.StringValue("2026-11-02T09:00:00+01:00"), s("2026-11-02T08:00:00Z")); got.ValueString() != "2026-11-02T09:00:00+01:00" {
		t.Errorf("read as %s", got)
	}
	if got := sameTime(types.StringNull(), s("2026-11-02T08:00:00Z")); got.ValueString() != "2026-11-02T08:00:00Z" {
		t.Errorf("import read as %s", got)
	}
	if n, ok := durationSeconds("2d"); !ok || n != 172800 {
		t.Error("2d")
	}
	for _, bad := range []string{"", "5", "1.5h", "-5m", "5 m", "5x"} {
		if _, ok := durationSeconds(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if got := weekOrder([]string{"sun", "mon", "wed"}); strings.Join(got, ",") != "mon,wed,sun" {
		t.Error(got)
	}
	for re, cases := range map[*regexp.Regexp]map[string]bool{
		slugRe:   {"ops": true, "a-b-1": true, "-ops": false, "Ops": false, strings.Repeat("a", 65): false},
		globRe:   {"ops/*": true, "*/primary": true, "ops": false, "Ops/x": false},
		targetRe: {"on-call": true, "rotation:lead": true, "rotation:ops/lead": true, "person:01a1d275-aa77-7227-b5fc-3d47535c21b5": true, "team:x": false},
		e164Re:   {"+15550100042": true, "015550100042": false, "+0123456789": false},
	} {
		for v, ok := range cases {
			if re.MatchString(v) != ok {
				t.Errorf("%s on %q", re, v)
			}
		}
	}
}
