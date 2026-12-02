package layers

import (
	"strings"
	"testing"
)

// A layer's top-level import is re-emitted so a snippet the base defines is
// available to the user's block that imports it.
func TestMergeCarriesBaseSnippetForUserImport(t *testing.T) {
	user := "(mysite) {\n\troot * /srv/www\n}\n\nimport mysite\n"
	base := "(basesnip) {\n\theader X-Base yes\n}\n\n:80 {\n\timport basesnip\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(basesnip) {", "header X-Base yes", "import basesnip"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in merged config, got:\n%s", want, got)
		}
	}
}

// An empty user layer is valid: the base's `*` block is added as-is.
func TestMergeEmptyUserWithStarBase(t *testing.T) {
	base := "* {\n\theader X-Every yes\n}\n"
	got, err := MergeString("", base)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "* {") || !strings.Contains(got, "header X-Every yes") {
		t.Errorf("expected the base star block, got:\n%s", got)
	}
}

// When both layers define the same snippet, the user's wins and the base's
// import is not duplicated.
func TestMergeSharedSnippetNotImportedTwice(t *testing.T) {
	user := "(snip) {\n\troot * /user\n}\n\n:80 {\n\timport snip\n}\n"
	base := "(snip) {\n\troot * /base\n}\n\n:80 {\n\timport snip\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "import snip"); n != 1 {
		t.Errorf("expected exactly one import snip, got %d:\n%s", n, got)
	}
	if strings.Contains(got, "/base") {
		t.Errorf("expected the user's snippet to win, got:\n%s", got)
	}
}

// A base top-level import is emitted before the user's own top-level statements.
func TestMergeBaseImportEmittedFirst(t *testing.T) {
	user := "import userimport\n\n:80 {\n\troot * /srv/www\n}\n"
	base := "import baseimport\n\n:80 {\n\tfile_server\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(got, "baseimport") > strings.Index(got, "userimport") {
		t.Errorf("expected baseimport before userimport, got:\n%s", got)
	}
}
