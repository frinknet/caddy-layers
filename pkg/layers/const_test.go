package layers

import (
	"strings"
	"testing"
)

func expand(t *testing.T, src string) string {
	t.Helper()
	out, err := ExpandConsts([]byte(src))
	if err != nil {
		t.Fatalf("ExpandConsts: %v", err)
	}
	return string(out)
}

func TestExpandConstsInline(t *testing.T) {
	got := expand(t, "{\n\tconst site example.com\n}\n\n:80 {\n\troot * /srv/www/{site}\n}\n")
	if !strings.Contains(got, "root * /srv/www/example.com") {
		t.Errorf("expected the inline const to be substituted, got:\n%s", got)
	}
	if strings.Contains(got, "const") {
		t.Errorf("expected the const directive to be removed, got:\n%s", got)
	}
}

func TestExpandConstsBlock(t *testing.T) {
	got := expand(t, "{\n\tconst {\n\t\tsite example.com\n\t\troot /srv/www/{site}\n\t}\n}\n\n:80 {\n\troot * {root}\n}\n")
	if !strings.Contains(got, "root * /srv/www/example.com") {
		t.Errorf("expected the block const to be substituted, got:\n%s", got)
	}
	if strings.Contains(got, "const") {
		t.Errorf("expected the const block to be removed, got:\n%s", got)
	}
}

func TestExpandConstsChainedReferences(t *testing.T) {
	// `a {b}` / `b {c}` / `c x` must settle regardless of declaration order.
	got := expand(t, "{\n\tconst {\n\t\tc x\n\t\tb {c}\n\t\ta {b}\n\t}\n}\n\n:80 {\n\trespond {a}\n}\n")
	if !strings.Contains(got, "respond x") {
		t.Errorf("expected chained consts to resolve to x, got:\n%s", got)
	}
}

func TestExpandConstsFileScopeConstVisibleInSite(t *testing.T) {
	// a const declared at the top level (outside any block) is inherited by
	// every site block.
	got := expand(t, "const site example.com\n\n:80 {\n\trespond {site}\n}\n")
	if !strings.Contains(got, "respond example.com") {
		t.Errorf("expected the file-scope const to reach the site block, got:\n%s", got)
	}
}

func TestExpandConstsLeavesUnknownPlaceholders(t *testing.T) {
	got := expand(t, "{\n\tconst site example.com\n}\n\n:80 {\n\trespond {host} {query.domain} {site}\n}\n")
	if !strings.Contains(got, "{host}") || !strings.Contains(got, "{query.domain}") {
		t.Errorf("expected Caddy placeholders to be left intact, got:\n%s", got)
	}
	if !strings.Contains(got, "example.com") {
		t.Errorf("expected the declared const to be substituted, got:\n%s", got)
	}
}

func TestExpandConstsScopedToEnclosingBlock(t *testing.T) {
	// a const declared in one site block must not leak into a sibling.
	got := expand(t, ":80 {\n\tconst site a.example\n\trespond {site}\n}\n\n:81 {\n\trespond {site}\n}\n")
	parts := strings.Split(got, ":81")
	if len(parts) != 2 {
		t.Fatalf("expected two site blocks, got:\n%s", got)
	}
	if !strings.Contains(parts[0], "respond a.example") {
		t.Errorf("expected the declaring block to see the const, got:\n%s", got)
	}
	if !strings.Contains(parts[1], "respond {site}") {
		t.Errorf("expected the sibling block not to see the const, got:\n%s", got)
	}
}

func TestExpandConstsEmptyInput(t *testing.T) {
	if _, err := ExpandConsts([]byte("\n\n")); err != nil {
		t.Errorf("expected no error for blank input, got %v", err)
	}
}

func TestExpandConstsOverwritesInherited(t *testing.T) {
	got := expand(t, "{\n\tconst site top.example\n}\n\n:80 {\n\tconst site local.example\n\trespond {site}\n}\n")
	if !strings.Contains(got, "respond local.example") {
		t.Errorf("expected the inner const to win, got:\n%s", got)
	}
}

func TestExpandConstsSiblingHandlersDoNotShare(t *testing.T) {
	got := expand(t, ":80 {\n\troute {\n\t\tconst a one\n\t}\n\troute {\n\t\trespond {a}\n\t}\n}\n")
	if !strings.Contains(got, "{a}") {
		t.Errorf("expected the sibling handler not to see the const, got:\n%s", got)
	}
}

func TestExpandConstsHandlerSeesSiteConst(t *testing.T) {
	got := expand(t, ":80 {\n\tconst site example.com\n\troute {\n\t\trespond {site}\n\t}\n}\n")
	if !strings.Contains(got, "respond example.com") {
		t.Errorf("expected the handler to inherit the site const, got:\n%s", got)
	}
}

func TestExpandConstsInlineValueWithSpaces(t *testing.T) {
	got := expand(t, "{\n\tconst msg hello world\n}\n\n:80 {\n\trespond \"{msg}\"\n}\n")
	if !strings.Contains(got, "hello world") {
		t.Errorf("expected the multi-word value, got:\n%s", got)
	}
}

func TestExpandConstsLeavesBareWordAlone(t *testing.T) {
	got := expand(t, "{\n\tconst site example.com\n}\n\n:80 {\n\trespond {host}\n}\n")
	if !strings.Contains(got, "{host}") {
		t.Errorf("expected {host} to survive, got:\n%s", got)
	}
}

func TestExpandConstsGlobalBlockConstsReachEverySite(t *testing.T) {
	got := expand(t, "{\n\tconst site example.com\n}\n\n:80 {\n\trespond {site}\n}\n\n:81 {\n\trespond {site}\n}\n")
	if n := strings.Count(got, "respond example.com"); n != 2 {
		t.Errorf("expected both sites to see the const, got %d:\n%s", n, got)
	}
}

func TestExpandConstsEmptyBlockIsRemoved(t *testing.T) {
	got := expand(t, "{\n\tconst {\n\t}\n}\n\n:80 {\n\trespond \"x\"\n}\n")
	if strings.Contains(got, "const") {
		t.Errorf("expected the empty const block to be removed, got:\n%s", got)
	}
}

func TestExpandConstsSingleLineBlock(t *testing.T) {
	got := expand(t, "{\n\tconst { site example.com }\n}\n\n:80 {\n\trespond {site}\n}\n")
	if !strings.Contains(got, "respond example.com") {
		t.Errorf("expected the single-line const block to apply, got:\n%s", got)
	}
}

func TestExpandConstsNoConstsKeepsDirectives(t *testing.T) {
	src := ":80 {\n\tfile_server\n}\n"
	got := expand(t, src)
	if !strings.Contains(got, "file_server") {
		t.Errorf("expected the directive to survive, got:\n%s", got)
	}
	if strings.Contains(got, "const") {
		t.Errorf("expected no const text, got:\n%s", got)
	}
}
