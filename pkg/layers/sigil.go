package layers

import (
	"strings"

	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
)

// Sigil marks a snippet definition as promotable. A snippet declared as
// (!name) is defined under name, and a bare top-level name line is rewritten
// into an import of it.
const Sigil = "!"

// ExpandSigils rewrites a bare top-level snippet reference into an explicit
// import, for the snippets a layer marks with the sigil, and strips the sigil
// from those definitions. It runs on the merged config, so a name marked in any
// layer is usable bare in any layer. An explicit import is never touched, so the
// pass is idempotent.
//
// A snippet is marked in its definition:
//
//	(!app:base) {
//	    root * /srv/www
//	}
//
// and pulled in without the sigil, as a line of its own inside the site block
// that uses it:
//
//	:8080 {
//	    app:base
//	}
//
// which becomes `import app:base`. A top-level reference works too, as long as
// the merged config defines the snippet before it: the merge carries snippets
// above the user's own statements, so the import resolves. Only names some
// layer marks are rewritten, so a stray line is still the error it always was.
func ExpandSigils(src []byte) ([]byte, error) {
	tokens, err := caddyfile.Tokenize(src, "sigil")
	if err != nil {
		// an empty layer is valid: it simply contributes nothing
		if len(tokens) == 0 {
			return src, nil
		}
		return nil, err
	}
	if len(tokens) == 0 {
		return src, nil
	}

	names := sigilNames(tokens)
	if len(names) == 0 {
		return stripSigil(src), nil
	}

	return stripSigil(expandImports(src, names)), nil
}

// expandImports rewrites the bare reference lines, leaving every other line
// exactly as it was. Only a line inside a block is a candidate: a top-level
// import is resolved before any snippet exists, so it can only name a file.
func expandImports(src []byte, names map[string]bool) []byte {
	lines := strings.Split(string(src), "\n")
	depth := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		opens := strings.Count(trimmed, "{")
		closes := strings.Count(trimmed, "}")
		// a line that opens a block is a definition or a site, never a
		// reference; a bare name on any other line is a candidate, including a
		// top-level one, since the merged config defines the snippet before the
		// reference that pulls it in
		candidate := opens == 0
		depth += opens - closes
		if depth < 0 {
			depth = 0
		}
		if !candidate {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimPrefix(fields[0], Sigil)
		if _, ok := names[name]; !ok {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		lines[i] = indent + "import " + name
		if rest != "" {
			lines[i] += " " + rest
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// stripSigil removes the sigil from every snippet definition, so Caddy sees the
// name the layer uses bare.
func stripSigil(src []byte) []byte {
	lines := strings.Split(string(src), "\n")
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(trimmed, "("+Sigil) {
			continue
		}
		indent := line[:len(line)-len(trimmed)]
		lines[i] = indent + strings.Replace(trimmed, "("+Sigil, "(", 1)
	}
	return []byte(strings.Join(lines, "\n"))
}

// sigilNames returns the promotable snippet names in tokens. The tokenizer keeps
// a snippet header as one token, so the name is read from the header text with
// the sigil and the surrounding parens removed.
func sigilNames(tokens []caddyfile.Token) map[string]bool {
	names := map[string]bool{}
	for _, t := range tokens {
		if !strings.HasPrefix(t.Text, "(") || !strings.HasSuffix(t.Text, ")") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(t.Text, "("), ")")
		if !strings.HasPrefix(name, Sigil) {
			continue
		}
		if bare := strings.TrimPrefix(name, Sigil); bare != "" {
			names[bare] = true
		}
	}
	return names
}
