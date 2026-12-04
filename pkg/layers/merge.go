package layers

import (
	"fmt"
	"strings"

	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
)

// Merge superimposes the global options and the site blocks of base over the
// ones of user and returns the result.
//
// Caddy rejects two global options blocks and two site blocks for the same
// address, so the layers have to be combined before adaptation. Within a block
// the last occurrence of a directive wins, so the base's content is appended
// after the user's: the base takes precedence and the user's own text is left
// otherwise intact.
func Merge(user, base []byte) ([]byte, error) {
	baseFile, err := parseFile(base, "base layer")
	if err != nil {
		return nil, err
	}

	out := user

	if baseFile.globals != nil {
		if body := bodyText(baseFile, baseFile.globals.first, baseFile.globals.last); hasOptions(body) {
			out, err = mergeGlobalOptions(out, body)
			if err != nil {
				return nil, err
			}
		}
	} else if len(baseFile.blocks) == 0 && hasOptions(base) {
		// a base without any block is a bare list of global options
		out, err = mergeGlobalOptions(out, base)
		if err != nil {
			return nil, err
		}
	}

	return mergeSiteBlocks(out, baseFile)
}

// MergeString is Merge for string inputs.
func MergeString(user, base string) (string, error) {
	merged, err := Merge([]byte(user), []byte(base))
	return string(merged), err
}

// lineRange is an inclusive range of one-based lines.
type lineRange struct {
	first int
	last  int
}

// siteBlock is a top-level block of a layer: either the global options
// block, a snippet or a site.
type siteBlock struct {
	keys      string
	openLine  int
	closeLine int
	body      []byte
}

// snippet reports whether the block defines a snippet rather than a site.
func (b siteBlock) snippet() bool {
	return strings.HasPrefix(b.keys, "(") && strings.HasSuffix(b.keys, ")")
}

// parsedFile is a layer split into its global options block and its
// top-level blocks.
type parsedFile struct {
	src     []byte
	globals *lineRange
	blocks  []siteBlock
	// imports holds the top-level statements that are not blocks, such as
	// `import <path>`, in source order. They are preserved across a merge so a
	// layer's imports (which may define snippets other layers rely on) are not
	// silently dropped.
	imports []string
}

// parseFile splits src into its global options block and its top-level blocks.
func parseFile(src []byte, filename string) (*parsedFile, error) {
	tokens, err := caddyfile.Tokenize(src, filename)
	if err != nil {
		// an empty layer is valid: it simply contributes nothing
		if len(tokens) == 0 {
			return &parsedFile{src: src}, nil
		}
		return nil, err
	}

	parsed := &parsedFile{src: src}
	index := 0

	if len(tokens) > 0 && tokens[0].Text == "{" {
		end := matchBrace(tokens, 0)
		if end < 0 {
			return nil, fmt.Errorf("%s:%d: unbalanced braces in the global options block", filename, tokens[0].Line)
		}
		parsed.globals = &lineRange{tokens[0].Line, tokens[end].Line}
		index = end + 1
	}

	for index < len(tokens) {
		// a closing brace at the top level has no block to close, which is what
		// a config looks like when it tries to break out of its site block
		if tokens[index].Text == "}" {
			return nil, fmt.Errorf("%s:%d: unexpected closing brace", filename, tokens[index].Line)
		}

		// a top-level statement (e.g. `import <path>`) is a run of tokens on a
		// single line that is not followed by an opening brace on that line; a
		// block's keys and its brace share a line
		startLine := tokens[index].Line
		stmtStart := index
		for index < len(tokens) && tokens[index].Line == startLine && tokens[index].Text != "{" {
			index++
		}

		if index < len(tokens) && tokens[index].Text == "{" && tokens[index].Line == startLine {
			keys := make([]string, 0, index-stmtStart)
			for _, token := range tokens[stmtStart:index] {
				keys = append(keys, token.Text)
			}
			if len(keys) == 0 {
				// a block without keys is a global options block, and caddy only
				// accepts one of those, as the first block of the file
				return nil, fmt.Errorf("%s:%d: global options block must be the first block", filename, tokens[index].Line)
			}

			open := index
			end := matchBrace(tokens, open)
			if end < 0 {
				return nil, fmt.Errorf("%s:%d: unbalanced braces", filename, tokens[open].Line)
			}

			block := siteBlock{
				keys:      strings.Join(keys, " "),
				openLine:  tokens[open].Line,
				closeLine: tokens[end].Line,
			}
			block.body = bodyText(parsed, block.openLine, block.closeLine)
			parsed.blocks = append(parsed.blocks, block)

			index = end + 1
			continue
		}

		// a top-level statement: keep its text so the merge can re-emit it
		if index > stmtStart {
			parts := make([]string, 0, index-stmtStart)
			for _, token := range tokens[stmtStart:index] {
				parts = append(parts, token.Text)
			}
			parsed.imports = append(parsed.imports, strings.Join(parts, " "))
		}
	}

	return parsed, nil
}

// matchBrace returns the index of the brace closing the one at open, or -1.
func matchBrace(tokens []caddyfile.Token, open int) int {
	depth := 0
	for i := open; i < len(tokens); i++ {
		switch tokens[i].Text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// bodyText returns the raw text between the given one-based lines, without the
// surrounding braces.
func bodyText(parsed *parsedFile, open, close int) []byte {
	lines := strings.Split(string(parsed.src), "\n")
	if open == close {
		line := lines[open-1]
		start := strings.Index(line, "{")
		end := strings.LastIndex(line, "}")
		if start < 0 || end < start {
			return nil
		}
		return []byte(line[start+1 : end])
	}
	if close-open < 2 {
		return nil
	}
	return []byte(strings.Join(lines[open:close-1], "\n"))
}

// hasOptions reports whether src holds at least one token, i.e. that it is
// neither empty nor made up only of comments.
func hasOptions(src []byte) bool {
	tokens, err := caddyfile.Tokenize(src, "layer")
	return err == nil && len(tokens) > 0
}

// mergeGlobalOptions appends body to the global options block of user.
func mergeGlobalOptions(user []byte, body []byte) ([]byte, error) {
	userFile, err := parseFile(user, "layer")
	if err != nil {
		return nil, err
	}

	baseLines := strings.Split(string(body), "\n")
	lines := strings.Split(string(user), "\n")

	var out []string
	switch {
	case userFile.globals == nil:
		// the user has no global options block; add one in front
		out = append(out, "{")
		out = append(out, baseLines...)
		out = append(out, "}")
		out = append(out, lines...)

	case userFile.globals.first == userFile.globals.last:
		// the block is on a single line, so splice just after its opening brace
		line := lines[userFile.globals.first-1]
		brace := strings.Index(line, "{")
		if brace < 0 {
			return nil, fmt.Errorf("layer:%d: cannot find the global options block", userFile.globals.first)
		}
		out = append(out, lines[:userFile.globals.first-1]...)
		out = append(out, line[:brace+1])
		out = append(out, baseLines...)
		out = append(out, line[brace+1:])
		out = append(out, lines[userFile.globals.first:]...)

	default:
		out = append(out, lines[:userFile.globals.last-1]...)
		out = append(out, baseLines...)
		out = append(out, lines[userFile.globals.last-1:]...)
	}

	return []byte(strings.Join(out, "\n")), nil
}

// mergeSiteBlocks appends the site blocks of base to the matching site blocks
// of user, adds the ones that have no counterpart, and carries over the
// snippets the user has not defined.
func mergeSiteBlocks(user []byte, base *parsedFile) ([]byte, error) {
	userFile, err := parseFile(user, "layer")
	if err != nil {
		return nil, err
	}

	if len(base.blocks) == 0 && len(base.imports) == 0 {
		return user, nil
	}

	before := make(map[int][]string)
	after := make(map[int][]string)
	var added []siteBlock

	// a layer's top-level imports (which may define snippets other layers rely
	// on) are re-emitted right after the global options block, before the
	// user's own top-level statements, so those snippets are defined in time
	for _, imp := range base.imports {
		if userFile.globals != nil {
			after[userFile.globals.last] = append(after[userFile.globals.last], imp)
		} else {
			after[0] = append(after[0], imp)
		}
	}

	// snippets have to be defined before they are imported, so they go right
	// after the global options block
	for _, block := range base.blocks {
		if !block.snippet() || !hasOptions(block.body) {
			continue
		}
		if hasSnippet(userFile, block.keys) {
			continue
		}
		text := block.keys + " {\n" + strings.TrimSpace(string(block.body)) + "\n}"
		if userFile.globals != nil {
			after[userFile.globals.last] = append(after[userFile.globals.last], text)
		} else {
			after[0] = append(after[0], text)
		}
	}

	for _, baseBlock := range base.blocks {
		if baseBlock.snippet() || !hasOptions(baseBlock.body) {
			continue
		}

		// a "*" block in a layer stands for every site rather than for a site
		// of its own, so that a layer can add directives to all of them
		if isEverySite(baseBlock.keys) {
			injected := false
			for i := range userFile.blocks {
				if userFile.blocks[i].snippet() {
					continue
				}
				before[userFile.blocks[i].closeLine] = append(before[userFile.blocks[i].closeLine], string(baseBlock.body))
				injected = true
			}
			// with no site of its own to merge into (the user may define its
			// sites through a top-level import), the "*" block stands alone so
			// it still applies to every site rather than being dropped
			if !injected {
				added = append(added, baseBlock)
			}
			continue
		}

		match := findBlock(userFile, baseBlock.keys)
		if match == nil {
			added = append(added, baseBlock)
			continue
		}
		// skip a base block whose body the user's matching block already has,
		// so a shared snippet is not imported twice
		if blockHasBody(userFile, match, baseBlock.body) {
			continue
		}
		before[match.closeLine] = append(before[match.closeLine], string(baseBlock.body))
	}

	if len(before) == 0 && len(after) == 0 && len(added) == 0 {
		return user, nil
	}

	lines := strings.Split(string(user), "\n")
	out := make([]string, 0, len(lines)+len(added)*3)
	out = append(out, after[0]...)
	for i, line := range lines {
		out = append(out, before[i+1]...)
		out = append(out, line)
		out = append(out, after[i+1]...)
	}

	for _, block := range added {
		out = append(out, "")
		out = append(out, block.keys+" {")
		if text := strings.TrimSpace(string(block.body)); text != "" {
			out = append(out, text)
		}
		out = append(out, "}")
	}

	return []byte(strings.Join(out, "\n")), nil
}

// blockHasBody reports whether the user's block already contains every
// non-empty line of body, so a shared snippet or import is not duplicated.
func blockHasBody(user *parsedFile, match *siteBlock, body []byte) bool {
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.Contains(string(match.body), line) {
			return false
		}
	}
	return true
}

// hasSnippet reports whether the file already defines the snippet with the
// given name, e.g. "(name)".
func hasSnippet(parsed *parsedFile, name string) bool {
	want := normalizeKeys(name)
	for i := range parsed.blocks {
		if parsed.blocks[i].snippet() && normalizeKeys(parsed.blocks[i].keys) == want {
			return true
		}
	}
	return false
}

// isEverySite reports whether the keys stand for every site in a layer.
func isEverySite(keys string) bool {
	return normalizeKeys(keys) == "*"
}

// findBlock returns the user's block with the same address keys, or nil.
func findBlock(user *parsedFile, keys string) *siteBlock {
	want := normalizeKeys(keys)
	for i := range user.blocks {
		block := &user.blocks[i]
		if block.snippet() {
			continue
		}
		if normalizeKeys(block.keys) == want {
			return block
		}
	}
	return nil
}

// normalizeKeys makes address keys comparable: lower case, trimmed, and with a
// single comma between them.
func normalizeKeys(keys string) string {
	parts := strings.Split(keys, ",")
	for i := range parts {
		parts[i] = strings.ToLower(strings.TrimSpace(parts[i]))
	}
	return strings.Join(parts, ",")
}
