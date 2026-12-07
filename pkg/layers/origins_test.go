package layers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyReportsDuplicateSnippetOrigin(t *testing.T) {
	dir := t.TempDir()
	dup := filepath.Join(dir, "dup.caddy")
	body := "(host:test) {\n\trespond \"a\"\n}\n\n(host:test) {\n\trespond \"b\"\n}\n"
	if err := os.WriteFile(dup, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	base := []byte("import " + dup + "\n\n:80 {\n\trespond \"x\"\n}\n")
	_, err := Apply(base)
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	if !strings.Contains(err.Error(), "host:test") {
		t.Errorf("expected the snippet name in the error, got: %v", err)
	}
	if !strings.Contains(err.Error(), dup) {
		t.Errorf("expected the file origin in the error, got: %v", err)
	}
}

func TestApplyKeepsSingleSnippet(t *testing.T) {
	base := []byte("(host:test) {\n\trespond \"a\"\n}\n\n:80 {\n\timport host:test\n}\n")
	if _, err := Apply(base); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// writeFile is a small helper that fails the test when the fixture cannot be
// written, so each case stays three lines long.
func writeFile(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckDuplicateSnippetsIgnoresEmptySnippet(t *testing.T) {
	// a snippet with no options is a stub other layers fill in, so two of them
	// are not a conflict
	src := []byte("(host:test) {\n}\n\n(host:test) {\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	if err := checkDuplicateSnippets([]layerSource{{"configuration", src, LocalFS, ""}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckDuplicateSnippetsIgnoresCommentOnlySnippet(t *testing.T) {
	src := []byte("(host:test) {\n\t# nothing here\n}\n\n(host:test) {\n\t# nor here\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	if err := checkDuplicateSnippets([]layerSource{{"configuration", src, LocalFS, ""}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckDuplicateSnippetsMatchesNameCaseInsensitively(t *testing.T) {
	src := []byte("(Host:Test) {\n\trespond \"a\"\n}\n\n(host:test) {\n\trespond \"b\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	err := checkDuplicateSnippets([]layerSource{{"configuration", src, LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	if !strings.Contains(err.Error(), "host:test") {
		t.Errorf("expected the lower-cased name in the error, got: %v", err)
	}
}

func TestCheckDuplicateSnippetsReportsEveryLine(t *testing.T) {
	src := []byte("(host:test) {\n\trespond \"a\"\n}\n\n(host:test) {\n\trespond \"b\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	err := checkDuplicateSnippets([]layerSource{{"configuration", src, LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	for _, want := range []string{"configuration:1", "configuration:5"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in the error, got: %v", want, err)
		}
	}
}

func TestCheckDuplicateSnippetsSpansLayers(t *testing.T) {
	base := []byte("(host:test) {\n\trespond \"a\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	layer := []byte("(host:test) {\n\trespond \"b\"\n}\n")
	err := checkDuplicateSnippets([]layerSource{{"configuration", base, LocalFS, ""}, {"staging", layer, LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	for _, want := range []string{"configuration:1", "staging:1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in the error, got: %v", want, err)
		}
	}
}

func TestCheckDuplicateSnippetsSortsAndJoinsDuplicates(t *testing.T) {
	src := []byte("(zeta) {\n\trespond \"z\"\n}\n\n(zeta) {\n\trespond \"z\"\n}\n\n(alpha) {\n\trespond \"a\"\n}\n\n(alpha) {\n\trespond \"a\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	err := checkDuplicateSnippets([]layerSource{{"configuration", src, LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "alpha (configuration:9, configuration:13); zeta (configuration:1, configuration:5)") {
		t.Errorf("expected sorted, joined duplicates, got: %v", err)
	}
}

func TestCheckDuplicateSnippetsFollowsNestedImports(t *testing.T) {
	dir := t.TempDir()
	inner := writeFile(t, filepath.Join(dir, "inner.caddy"), "(host:test) {\n\trespond \"a\"\n}\n")
	mid := writeFile(t, filepath.Join(dir, "mid.caddy"), "import "+inner+"\n")
	base := []byte("import " + mid + "\n\n(host:test) {\n\trespond \"b\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")

	err := checkDuplicateSnippets([]layerSource{{"configuration", base, LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	for _, want := range []string{"configuration:3", inner + ":1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in the error, got: %v", want, err)
		}
	}
}

func TestCheckDuplicateSnippetsStopsOnImportCycle(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.caddy")
	b := filepath.Join(dir, "b.caddy")
	writeFile(t, a, "import "+b+"\n\n(host:test) {\n\trespond \"a\"\n}\n")
	writeFile(t, b, "import "+a+"\n\n(host:test) {\n\trespond \"b\"\n}\n")

	err := checkDuplicateSnippets([]layerSource{{"configuration", []byte("import " + a + "\n\n:80 {\n\trespond \"x\"\n}\n"), LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	if !strings.Contains(err.Error(), "host:test") {
		t.Errorf("expected the snippet name in the error, got: %v", err)
	}
}

func TestCheckDuplicateSnippetsSkipsMissingImports(t *testing.T) {
	dir := t.TempDir()
	base := []byte("import " + filepath.Join(dir, "absent.caddy") + "\n\n(host:test) {\n\trespond \"a\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	if err := checkDuplicateSnippets([]layerSource{{"configuration", base, LocalFS, ""}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckDuplicateSnippetsSkipsSnippetImport(t *testing.T) {
	base := []byte("(host:test) {\n\trespond \"a\"\n}\n\n:80 {\n\timport host:test\n}\n")
	if err := checkDuplicateSnippets([]layerSource{{"configuration", base, LocalFS, ""}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckDuplicateSnippetsSkipsUnparseableSource(t *testing.T) {
	// the adapter reports the parse error with its own location, so the
	// duplicate scan steps aside rather than shadowing it
	src := []byte(":80 {\n\trespond \"x\"\n")
	if err := checkDuplicateSnippets([]layerSource{{"configuration", src, LocalFS, ""}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestApplyReportsDuplicateAcrossImportedFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "dup.caddy"), "(host:test) {\n\trespond \"a\"\n}\n\n(host:test) {\n\trespond \"b\"\n}\n")
	base := []byte("import " + filepath.Join(dir, "dup.caddy") + "\n\n:80 {\n\trespond \"x\"\n}\n")
	_, err := Apply(base, Layer{Name: "staging", Data: []byte(":81 {\n\trespond \"y\"\n}\n")})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	if !strings.Contains(err.Error(), filepath.Join(dir, "dup.caddy")) {
		t.Errorf("expected the file origin in the error, got: %v", err)
	}
}

func TestFileImportTarget(t *testing.T) {
	dir := t.TempDir()
	plain := writeFile(t, filepath.Join(dir, "plain.caddy"), "")

	// Register a test backend for backend-qualified specs.
	memfs := &memFS{data: map[string]string{"snippets.caddy": "(host:test) {\n\trespond \"a\"\n}\n"}}
	RegisterFilesystem("memfs", memfs)

	tests := []struct {
		name string
		stmt string
		want string
	}{
		{"path with a slash", "import /etc/caddy/snippets.caddy", "/etc/caddy/snippets.caddy"},
		{"path with an argument", "import /etc/caddy/snippets.caddy arg", "/etc/caddy/snippets.caddy"},
		{"snippet reference", "import host:test", ""},
		{"placeholder", "import {env.SNIPPETS}", ""},
		{"not an import", "respond \"x\"", ""},
		{"no argument", "import", ""},
		{"missing bare file", "import absent.caddy", ""},
		{"backend-qualified with slash", "import memfs:snippets.caddy", "memfs:snippets.caddy"},
		{"backend-qualified bare name", "import memfs:sub/snippets.caddy", "memfs:sub/snippets.caddy"},
		{"unregistered backend is still a spec if it has slash", "import unknown:sub/file.caddy", "unknown:sub/file.caddy"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := fileImportTarget(tc.stmt); got != tc.want {
				t.Errorf("fileImportTarget(%q) = %q, want %q", tc.stmt, got, tc.want)
			}
		})
	}

	t.Run("bare file that exists", func(t *testing.T) {
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		defer os.Chdir(wd)
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		if got := fileImportTarget("import " + plain); got != plain {
			t.Errorf("fileImportTarget = %q, want %q", got, plain)
		}
		if got := fileImportTarget("import plain.caddy"); got != "plain.caddy" {
			t.Errorf("fileImportTarget = %q, want %q", got, "plain.caddy")
		}
	})
}

func TestCheckDuplicateSnippetsReportsThreeOccurrences(t *testing.T) {
	src := []byte("(host:test) {\n\trespond \"a\"\n}\n\n(host:test) {\n\trespond \"b\"\n}\n\n(host:test) {\n\trespond \"c\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	err := checkDuplicateSnippets([]layerSource{{"configuration", src, LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	for _, want := range []string{"configuration:1", "configuration:5", "configuration:9"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in the error, got: %v", want, err)
		}
	}
}

func TestCheckDuplicateSnippetsCountsAnImportOnce(t *testing.T) {
	// two files import the same snippet file, so the shared file is scanned
	// once and its single definition is not reported as a duplicate
	dir := t.TempDir()
	shared := writeFile(t, filepath.Join(dir, "shared.caddy"), "(host:test) {\n\trespond \"a\"\n}\n")
	left := writeFile(t, filepath.Join(dir, "left.caddy"), "import "+shared+"\n")
	right := writeFile(t, filepath.Join(dir, "right.caddy"), "import "+shared+"\n")
	base := []byte("import " + left + "\nimport " + right + "\n\n:80 {\n\trespond \"x\"\n}\n")

	if err := checkDuplicateSnippets([]layerSource{{"configuration", base, LocalFS, ""}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckDuplicateSnippetsFindsDuplicateInsideOneLayer(t *testing.T) {
	layer := []byte("(host:test) {\n\trespond \"a\"\n}\n\n(host:test) {\n\trespond \"b\"\n}\n")
	base := []byte(":80 {\n\trespond \"x\"\n}\n")
	err := checkDuplicateSnippets([]layerSource{{"configuration", base, LocalFS, ""}, {"staging", layer, LocalFS, ""}})
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	if !strings.Contains(err.Error(), "staging:1") || !strings.Contains(err.Error(), "staging:5") {
		t.Errorf("expected both staging lines in the error, got: %v", err)
	}
}

func TestApplyReportsDuplicateFromTwoLayers(t *testing.T) {
	base := []byte(":80 {\n\trespond \"x\"\n}\n")
	first := Layer{Name: "first", Data: []byte("(host:test) {\n\trespond \"a\"\n}\n")}
	second := Layer{Name: "second", Data: []byte("(host:test) {\n\trespond \"b\"\n}\n")}
	_, err := Apply(base, first, second)
	if err == nil {
		t.Fatal("expected a duplicate snippet error")
	}
	for _, want := range []string{"first:1", "second:1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in the error, got: %v", want, err)
		}
	}
}

func TestApplySkipsEmptyLayerWhenCheckingDuplicates(t *testing.T) {
	base := []byte("(host:test) {\n\trespond \"a\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	if _, err := Apply(base, Layer{Name: "empty", Data: []byte("   \n")}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckDuplicateSnippetsSkipsDirectoryImport(t *testing.T) {
	dir := t.TempDir()
	base := []byte("import " + dir + "\n\n(host:test) {\n\trespond \"a\"\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	if err := checkDuplicateSnippets([]layerSource{{"configuration", base, LocalFS, ""}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFileImportTargetToleratesExtraWhitespace(t *testing.T) {
	tests := []struct {
		stmt string
		want string
	}{
		{"  import   /etc/caddy/a.caddy  ", "/etc/caddy/a.caddy"},
		{"import\t/etc/caddy/a.caddy", "/etc/caddy/a.caddy"},
		{"import /etc/caddy/a.caddy {", "/etc/caddy/a.caddy"},
	}
	for _, tc := range tests {
		if got := fileImportTarget(tc.stmt); got != tc.want {
			t.Errorf("fileImportTarget(%q) = %q, want %q", tc.stmt, got, tc.want)
		}
	}
}
