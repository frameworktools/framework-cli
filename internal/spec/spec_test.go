package spec

import (
	"strings"
	"testing"
)

func TestParseAndLanguage(t *testing.T) {
	cases := map[string]string{
		`{"spec_version":1,"name":"A","layers":[]}`: "r",
		`{"spec_version":1,"name":"A","layers":[{"kind":"settings","layer":{"language":"python"}},{"kind":"project","key":"a","layer":{}}]}`:               "python",
		`{"spec_version":1,"name":"A","layers":[{"kind":"base","layer":{"language":"python"}},{"kind":"project","key":"a","layer":{"language":"stata"}}]}`: "stata",
	}
	for doc, want := range cases {
		env, err := Parse([]byte(doc))
		if err != nil {
			t.Fatalf("%s: %v", doc, err)
		}
		if got := env.Language(); got != want {
			t.Errorf("%s: language %q; want %q", doc, got, want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	bad := []string{
		`not json`,
		`{"spec_version":2,"name":"A","layers":[]}`,
		`{"spec_version":1,"layers":[]}`,
		`{"spec_version":1,"name":"A","layers":[{"kind":"project","layer":{"language":"julia"}}]}`,
		`{"spec_version":1,"name":"A","layers":[{"kind":"project","layer":{"directories":{"x":"../escape"}}}]}`,
	}
	for _, doc := range bad {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: want an error", doc)
		}
	}
}

func TestMarshalRoundTrip(t *testing.T) {
	doc := `{"spec_version":1,"name":"A","layers":[{"kind":"project","key":"a","version":3,"layer":{"language":"r","directories":{"notebooks":"nb"}}}]}`
	env, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	out, err := env.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"version": 3`) || !strings.Contains(string(out), `"notebooks": "nb"`) {
		t.Errorf("lost data:\n%s", out)
	}
}

func TestPublishingLayerSchema(t *testing.T) {
	valid := `{"spec_version":1,"name":"A","layers":[{"kind":"settings","layer":{"publish":{"default":"pages","destinations":{"pages":{"driver":"github"},"lab":{"driver":"folder","path":"/Volumes/lab"}}}}}]}`
	env, e := Parse([]byte(valid))
	if e != nil {
		t.Fatal(e)
	}
	out, e := env.Marshal()
	if e != nil || !strings.Contains(string(out), `"publish"`) {
		t.Fatal(e, string(out))
	}
	for _, bad := range []string{strings.Replace(valid, `"driver":"github"`, `"driver":"ftp"`, 1), strings.Replace(valid, `"default":"pages"`, `"default":42`, 1)} {
		if _, e := Parse([]byte(bad)); e == nil {
			t.Fatal("invalid publishing configuration accepted", bad)
		}
	}
}

func TestPublishingLayersRejectStoredSecrets(t *testing.T) {
	for _, options := range []string{`"secret_key":"literal"`, `"credentials":{"token":"literal"}`, `"endpoint":"https://user:password@example.org"`} {
		doc := `{"spec_version":1,"name":"A","layers":[{"kind":"settings","layer":{"publish":{"destinations":{"bucket":{"driver":"s3",` + options + `}}}}}]}`
		if _, e := Parse([]byte(doc)); e == nil {
			t.Fatal("saved secret accepted", options)
		}
	}
	doc := `{"spec_version":1,"name":"A","layers":[{"kind":"settings","layer":{"publish":{"destinations":{"bucket":{"driver":"s3","secret_key":"env(\"BUCKET_SECRET\")"}}}}}]}`
	if _, e := Parse([]byte(doc)); e != nil {
		t.Fatal(e)
	}
}

// The schemas from framework 2.1.10 refuse a path into .git, where a file
// such as .git/config or a hook would make git run commands
func TestSchemasRefuseGitPaths(t *testing.T) {
	layers := func(layer string) []byte {
		return []byte(`{"spec_version":1,"name":"A","layers":[{"kind":"project","layer":` + layer + `}]}`)
	}
	for _, p := range []string{".git", ".git/hooks", ".GIT/config", "sub/.Git/x", ".git./config", ".git ./config"} {
		q := strings.ReplaceAll(p, `"`, `\"`)
		for _, layer := range []string{
			`{"directories":{"x":"` + q + `"}}`,
			`{"render_dirs":{"x":"` + q + `"}}`,
			`{"files":{"` + q + `":{"content":"x"}}}`,
			`{"extra_directories":{"x":{"path":"` + q + `"}}}`,
		} {
			if _, err := Parse(layers(layer)); err == nil {
				t.Errorf("Parse accepted %s", layer)
			}
		}
		if err := ValidateResolved(map[string]any{"directories": map[string]any{"x": p}}); err == nil || !strings.Contains(err.Error(), "'/directories/x': '") {
			t.Errorf("ValidateResolved accepted %q: %v", p, err)
		}
	}
	for _, p := range []string{".github/workflows", ".gitignore", "x.git", "a.git/b", ".gitkeep"} {
		if _, err := Parse(layers(`{"directories":{"x":"` + p + `"},"files":{"` + p + `/f":{"content":"x"}}}`)); err != nil {
			t.Errorf("Parse refused %q: %v", p, err)
		}
	}
}
