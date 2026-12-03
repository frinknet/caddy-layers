package layers

import (
	"strings"

	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
)

// ExpandConsts resolves `const` directives in a merged Caddyfile before the
// native caddyfile adapter runs. A const is a compile-time name/value pair that
// is substituted as raw text into the tokens of the block that declares it and
// every block nested inside it. It is like a Caddy var, but resolved earlier:
// the substitution happens on the token stream, so the values are plain strings
// by the time httpcaddyfile sees them and no runtime middleware is emitted.
//
// Two forms are accepted, at the site-block level and at any handler level:
//
//	const site example.com          # inline: key then value on one line
//	const root /srv/www/{site}
//
//	const {                         # block: one "key value" pair per line
//	    site example.com
//	    root /srv/www/{site}
//	}
//
// A value may reference an earlier const (including one inherited from an
// enclosing block) with {key}; references are resolved on the fly, so
// `root /srv/www/{site}` becomes `/srv/www/example.com`. A {name} that is not a
// declared const is left untouched, which is what keeps Caddy placeholders such
// as {query.domain} and {host} working.
//
// Consts are scoped to the block that declares them. A const declared in a
// site block is visible to that site's handlers; a const declared in a handler
// is visible only inside that handler. Sibling sites never see each other's
// consts, which is what makes per-site isolation fall out for free.
func ExpandConsts(src []byte) ([]byte, error) {
	tokens, err := caddyfile.Tokenize(src, "const")
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return src, nil
	}
	out := expandRange(tokens, nil)
	return render(out), nil
}

// expandRange resolves the consts declared at one block level (the file, a site
// block or a handler block) and recurses into nested blocks. inherited is the
// effective const map of the enclosing scope, already fully resolved. Consts
// declared in the global options block (the outermost brace pair) are treated
// as file-scope: they are inherited by every top-level block, the way a global
// option applies to the whole config. A nested block's own consts stay scoped
// to it.
func expandRange(tokens []caddyfile.Token, inherited map[string]string) []caddyfile.Token {
	own, deleted := collectConsts(tokens)
	effective := resolve(inherited, own)

	// childConsts is what nested blocks inherit. At file scope (inherited ==
	// nil) the file-scope consts (including those declared in a leading global
	// options block, which apply to the whole config) are inherited by every
	// top-level block; inside a block only the enclosing scope is inherited.
	// childConsts is what nested blocks inherit: the enclosing scope's consts.
	// At file scope (inherited == nil) a leading global options block also
	// contributes, so its consts apply to every top-level block.
	childConsts := effective
	if inherited == nil && len(tokens) > 0 && tokens[0].Text == "{" {
		if end := matchBrace(tokens, 0); end >= 0 {
			globalOwn, _ := collectConsts(tokens[1:end])
			childConsts = resolve(effective, globalOwn)
		}
	}

	var out []caddyfile.Token
	for i := 0; i < len(tokens); {
		t := tokens[i]

		switch t.Text {
		case "{":
			// a nested block: find its matching close, recurse into the body
			end := matchBrace(tokens, i)
			if end < 0 {
				out = append(out, t)
				i++
				continue
			}
			out = append(out, t)
			out = append(out, expandRange(tokens[i+1:end], childConsts)...)
			out = append(out, tokens[end])
			i = end + 1
			continue
		case "}":
			out = append(out, t)
			i++
			continue
		}

		if deleted[t.Line] {
			i++
			continue
		}

		t.Text = substitute(t.Text, effective)
		out = append(out, t)
		i++
	}
	return out
}

// collectConsts scans one block level for const directives, returning the pairs
// it declares and the set of source lines they occupy (to be removed from the
// output). Const directives inside nested blocks are left for the recursion.
func collectConsts(tokens []caddyfile.Token) (map[string]string, map[int]bool) {
	own := map[string]string{}
	deleted := map[int]bool{}

	depth := 0
	for i := 0; i < len(tokens); {
		t := tokens[i]
		switch t.Text {
		case "{":
			depth++
			i++
			continue
		case "}":
			depth--
			i++
			continue
		}

		if depth == 0 && t.Text == "const" {
			startLine := t.Line
			j := i + 1
			var inline []caddyfile.Token
			for j < len(tokens) && tokens[j].Line == startLine && tokens[j].Text != "{" && tokens[j].Text != "}" {
				inline = append(inline, tokens[j])
				j++
			}

			// block form: const { ... } on the header line
			if j < len(tokens) && tokens[j].Text == "{" && tokens[j].Line == startLine {
				end := matchBrace(tokens, j)
				if end < 0 {
					i = j
					continue
				}
				for _, kv := range pairs(tokens[j+1 : end]) {
					own[kv[0]] = kv[1]
				}
				for ln := startLine; ln <= tokens[end].Line; ln++ {
					deleted[ln] = true
				}
				i = end + 1
				continue
			}

			// inline form: const key value...
			if len(inline) >= 2 {
				own[inline[0].Text] = joinText(inline[1:])
				deleted[startLine] = true
			}
			i = j
			continue
		}
		i++
	}
	return own, deleted
}

// pairs groups a const block's body tokens into key/value pairs, one per line.
func pairs(tokens []caddyfile.Token) [][2]string {
	var out [][2]string
	for i := 0; i < len(tokens); {
		line := tokens[i].Line
		var kv []caddyfile.Token
		for i < len(tokens) && tokens[i].Line == line {
			kv = append(kv, tokens[i])
			i++
		}
		if len(kv) >= 2 {
			out = append(out, [2]string{kv[0].Text, joinText(kv[1:])})
		}
	}
	return out
}

// resolve merges inherited consts with own, resolving self-references in own to
// a fixed point so a value may chain through another const declared alongside
// it. inherited is assumed already resolved and is never mutated.
func resolve(inherited, own map[string]string) map[string]string {
	effective := make(map[string]string, len(inherited)+len(own))
	for k, v := range inherited {
		effective[k] = v
	}

	// iterate so `a {b}` / `b {c}` / `c x` settle regardless of map order
	for pass := 0; pass < len(own)+1; pass++ {
		changed := false
		for k, v := range own {
			nv := substitute(v, effective)
			if nv != v {
				own[k] = nv
				changed = true
			}
			effective[k] = nv
		}
		if !changed {
			break
		}
	}
	return effective
}

// substitute replaces every {key} in s whose key is a declared const. Unknown
// {names} are left intact so Caddy placeholders keep working.
func substitute(s string, vars map[string]string) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}

// joinText renders a run of tokens as the text of a single value.
func joinText(tokens []caddyfile.Token) string {
	parts := make([]string, len(tokens))
	for i, t := range tokens {
		parts[i] = t.Text
	}
	return strings.Join(parts, " ")
}

// render turns a token stream back into Caddyfile text, grouping tokens by their
// source line. A token whose text contains whitespace (which only happens when
// it was quoted in the source) is re-quoted so the output stays valid.
func render(tokens []caddyfile.Token) []byte {
	var b strings.Builder
	line := 0
	for _, t := range tokens {
		if t.Line != line {
			if line != 0 {
				b.WriteByte('\n')
			}
			line = t.Line
		} else {
			b.WriteByte(' ')
		}
		b.WriteString(quote(t.Text))
	}
	if line != 0 {
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// quote re-quotes a token that contains whitespace, escaping any quotes and
// backslashes so the rendered line lexes back to the same single token.
func quote(s string) string {
	if !strings.ContainsAny(s, " \t\n") {
		return s
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
