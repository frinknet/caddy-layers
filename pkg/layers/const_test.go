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
