package layers

import (
	"strings"
	"testing"
)

func TestExpandSigilsRewritesMarkedName(t *testing.T) {
	src := `(!app:base) {
	root * /srv/www
}

:8080 {
	app:base
}
`
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	out := string(got)
	if !strings.Contains(out, "(app:base) {") {
		t.Errorf("expected the sigil to be stripped from the definition, got:\n%s", out)
	}
	if !strings.Contains(out, "import app:base") {
		t.Errorf("expected a marked name to become an import, got:\n%s", out)
	}
}

func TestExpandSigilsLeavesUnmarkedNameAlone(t *testing.T) {
	src := `(app:base) {
	root * /srv/www
}

:8080 {
	app:base
}
`
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if strings.Contains(string(got), "import") {
		t.Errorf("expected an unmarked name to be left alone, got:\n%s", got)
	}
}

func TestExpandSigilsLeavesExplicitImportAlone(t *testing.T) {
	src := `(!app:base) {
	root * /srv/www
}

:8080 {
	import app:base
}
`
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if strings.Count(string(got), "import app:base") != 1 {
		t.Errorf("expected exactly one import, got:\n%s", got)
	}
}

func TestExpandSigilsIsIdempotent(t *testing.T) {
	src := `(!app:base) {
	root * /srv/www
}

:8080 {
	app:base
}
`
	once, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	twice, err := ExpandSigils(once)
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if string(once) != string(twice) {
		t.Errorf("expected the pass to be idempotent, got:\n%s\n---\n%s", once, twice)
	}
}

func TestExpandSigilsExpandsTopLevelLine(t *testing.T) {
	src := `(!app:base) {
	root * /srv/www
}

app:base

:8080 {
	root * /srv/www
}
`
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if !strings.Contains(string(got), "import app:base") {
		t.Errorf("expected the top-level reference to be expanded, got:\n%s", got)
	}
}

func TestExpandSigilsKeepsComments(t *testing.T) {
	src := `(!app:base) {
	root * /srv/www
}

:8080 {
	# app:base
	app:base # trailing
}
`
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	out := string(got)
	if !strings.Contains(out, "# app:base") {
		t.Errorf("expected the comment to survive, got:\n%s", out)
	}
	if !strings.Contains(out, "import app:base # trailing") {
		t.Errorf("expected the trailing comment to survive the rewrite, got:\n%s", out)
	}
}

func TestApplyNormalizesMergedLayers(t *testing.T) {
	local := `(!app:base) {
	root * /srv/www
	file_server
}
`
	lower := `:8081 {
	app:base
}
`
	merged, err := Apply([]byte(local), Layer{Name: "default", Data: []byte(lower)})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	out := string(merged)
	if strings.Count(out, "import app:base") != 1 {
		t.Errorf("expected exactly one import of the marked name, got:\n%s", out)
	}
	if strings.Contains(out, "(!app:base) {") {
		t.Errorf("expected the sigil to be stripped from the definition, got:\n%s", out)
	}
}

func TestExpandSigilsNoSigilIsUnchanged(t *testing.T) {
	src := ":80 {\n\tfile_server\n}\n"
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if string(got) != src {
		t.Errorf("expected the source unchanged, got:\n%s", got)
	}
}

func TestExpandSigilsEmptyInput(t *testing.T) {
	got, err := ExpandSigils(nil)
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected no output, got %q", got)
	}
}

func TestExpandSigilsIgnoresSigilInNestedName(t *testing.T) {
	src := ":80 {\n\t(!inner) {\n\t\tfile_server\n\t}\n}\n"
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if strings.Contains(string(got), "import") {
		t.Errorf("expected no import from a nested sigil, got:\n%s", got)
	}
}

func TestExpandSigilsStripsOnlyLeadingSigil(t *testing.T) {
	src := "(!app:base) {\n\tfile_server\n}\n\n:80 {\n\tapp:base\n}\n"
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	out := string(got)
	if strings.Count(out, "import app:base") != 1 {
		t.Errorf("expected one import, got:\n%s", out)
	}
	if strings.Contains(out, "(!") {
		t.Errorf("expected the sigil to be gone, got:\n%s", out)
	}
}

func TestExpandSigilsLeavesBareSigilAlone(t *testing.T) {
	src := "(!) {\n\tfile_server\n}\n\n:80 {\n\tfile_server\n}\n"
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if strings.Contains(string(got), "import") {
		t.Errorf("expected no import for an empty name, got:\n%s", got)
	}
}

func TestExpandSigilsMultipleNames(t *testing.T) {
	src := "(!a) {\n\tfile_server\n}\n\n(!b) {\n\tfile_server\n}\n\n:80 {\n\ta\n\tb\n}\n"
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	out := string(got)
	if !strings.Contains(out, "import a") || !strings.Contains(out, "import b") {
		t.Errorf("expected both names to be imported, got:\n%s", out)
	}
}

func TestExpandSigilsKeepsIndentation(t *testing.T) {
	src := "(!a) {\n\tfile_server\n}\n\n:80 {\n\t\ta\n}\n"
	got, err := ExpandSigils([]byte(src))
	if err != nil {
		t.Fatalf("ExpandSigils: %v", err)
	}
	if !strings.Contains(string(got), "\t\timport a") {
		t.Errorf("expected the indentation to survive, got:\n%s", got)
	}
}
