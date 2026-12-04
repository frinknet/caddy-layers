package layers

import (
	"strings"
	"testing"
)

func TestMergeAppendsBaseAfterUserOptions(t *testing.T) {
	user := `{
	admin localhost:2020
	debug
}

:8080 {
	respond "user"
}
`
	base := `{
	admin off
}
`
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	if !strings.Contains(got, "admin localhost:2020") {
		t.Errorf("expected the user's option to be kept, got:\n%s", got)
	}
	if !strings.Contains(got, "admin off") {
		t.Errorf("expected the base's option to be added, got:\n%s", got)
	}
	// the base's option must come last so that it wins
	if strings.Index(got, "admin off") < strings.Index(got, "admin localhost:2020") {
		t.Errorf("expected the base's option to be appended after the user's, got:\n%s", got)
	}
	if !strings.Contains(got, `:8080 {`) || !strings.Contains(got, `respond "user"`) {
		t.Errorf("expected the user's site block to be preserved, got:\n%s", got)
	}
}

func TestMergeAddsGlobalBlockWhenUserHasNone(t *testing.T) {
	user := `:8080 {
	respond "user"
}
`
	base := "{\n\tadmin off\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.HasPrefix(got, "{\n") {
		t.Errorf("expected a global options block to be prepended, got:\n%s", got)
	}
	if !strings.Contains(got, "admin off") {
		t.Errorf("expected the base's option to be present, got:\n%s", got)
	}
	if !strings.Contains(got, `:8080 {`) {
		t.Errorf("expected the user's site block to be preserved, got:\n%s", got)
	}
}

func TestMergeSingleLineGlobalBlock(t *testing.T) {
	user := "{ debug }\n\n:8080 {\n\trespond \"user\"\n}\n"
	base := "{\n\tadmin off\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "debug") {
		t.Errorf("expected the user's option to be kept, got:\n%s", got)
	}
	if !strings.Contains(got, "admin off") {
		t.Errorf("expected the base's option to be present, got:\n%s", got)
	}
}

func TestMergeAcceptsBareBaseOptions(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := "admin off\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "admin off") {
		t.Errorf("expected the base's option to be present, got:\n%s", got)
	}
	if !strings.Contains(got, `:8080 {`) {
		t.Errorf("expected the user's site block to be preserved, got:\n%s", got)
	}
}

func TestMergeEmptyBaseIsANoOp(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"

	got, err := MergeString(user, "{\n}\n")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got != user {
		t.Errorf("expected the user's config to be unchanged, got:\n%s", got)
	}
}

func TestMergePreservesComments(t *testing.T) {
	user := "# a comment\n{\n\t# an option comment\n\tdebug\n}\n\n:8080 {\n\trespond \"user\"\n}\n"
	base := "{\n\tadmin off\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	for _, want := range []string{"# a comment", "# an option comment"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q to be preserved, got:\n%s", want, got)
		}
	}
}

func TestMergeAllowsBaseOrderToWin(t *testing.T) {
	user := `{
	order respond first
}

:8080 {
	respond "user"
}
`
	base := `{
	order respond last
}
`
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if strings.Index(got, "order respond last") < strings.Index(got, "order respond first") {
		t.Errorf("expected the base's order to come last, got:\n%s", got)
	}
}

func TestParseRejectsUnbalancedBraces(t *testing.T) {
	_, err := parseFile([]byte("{\n\tdebug\n"), "layers.caddy")
	if err == nil {
		t.Fatal("expected an error for an unbalanced global options block")
	}
}

func TestParseIgnoresSnippetsAsSites(t *testing.T) {
	parsed, err := parseFile([]byte("(snippet) {\n\trespond \"x\"\n}\n"), "layers.caddy")
	if err != nil {
		t.Fatalf("parseFile: %v", err)
	}
	if len(parsed.blocks) != 1 {
		t.Fatalf("expected one block, got %d", len(parsed.blocks))
	}
	if !parsed.blocks[0].snippet() {
		t.Errorf("expected the block to be recognized as a snippet, got keys %q", parsed.blocks[0].keys)
	}
}

func TestApplyLayersInOrder(t *testing.T) {
	local := []byte(":8080 {\n\trespond \"local\"\n}\n")
	etc := []byte("{\n\tdebug\n}\n")
	embed := []byte("{\n\tadmin :2019\n}\n")

	merged, err := Apply(local,
		Layer{Name: "etc", Data: etc},
		Layer{Name: "embed", Data: embed},
	)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	for _, want := range []string{"debug", "admin :2019", `:8080 {`} {
		if !strings.Contains(string(merged), want) {
			t.Errorf("expected %q in the merged config, got:\n%s", want, merged)
		}
	}
	// the embedded layer is applied last, so it comes after the etc layer
	if strings.Index(string(merged), "admin :2019") < strings.Index(string(merged), "debug") {
		t.Errorf("expected the embed layer to be applied after the etc layer, got:\n%s", merged)
	}
}

func TestApplySkipsEmptyLayers(t *testing.T) {
	local := []byte(":8080 {\n\trespond \"local\"\n}\n")

	merged, err := Apply(local,
		Layer{Name: "etc", Data: nil},
		Layer{Name: "embed", Data: []byte("  \n")},
	)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if string(merged) != string(local) {
		t.Errorf("expected the local config to be unchanged, got:\n%s", merged)
	}
}

func TestApplyEmbedWinsOverEtc(t *testing.T) {
	local := []byte(":8080 {\n\trespond \"local\"\n}\n")
	etc := []byte("{\n\tadmin localhost:1111\n}\n")
	embed := []byte("{\n\tadmin :2019\n}\n")

	merged, err := Apply(local,
		Layer{Name: "etc", Data: etc},
		Layer{Name: "embed", Data: embed},
	)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// both are present, but the embedded one is last and therefore wins
	if strings.Index(string(merged), "admin :2019") < strings.Index(string(merged), "admin localhost:1111") {
		t.Errorf("expected the embed layer's admin to come last, got:\n%s", merged)
	}
}

func TestApplyReportsTheFailingLayer(t *testing.T) {
	_, err := Apply([]byte(":8080 {\n\trespond \"x\"\n}\n"),
		Layer{Name: "etc", Data: []byte("{\n\tdebug\n")},
	)
	if err == nil {
		t.Fatal("expected an error for a malformed layer")
	}
	if !strings.Contains(err.Error(), "etc layer") {
		t.Errorf("expected the error to name the layer, got: %v", err)
	}
}

func TestMergeIgnoresCommentOnlyBase(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := "{\n\t# just a comment\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got != user {
		t.Errorf("expected a comment-only base to be a no-op, got:\n%s", got)
	}
}

func TestAdapterTakesOverTheDefaultName(t *testing.T) {
	if configAdapters["caddyfile"] == nil {
		t.Fatal("expected the caddyfile adapter to be registered")
	}
	if _, ok := configAdapters["caddyfile"].(Adapter); !ok {
		t.Errorf("expected the caddyfile name to be served by the layered adapter, got %T", configAdapters["caddyfile"])
	}
	if configAdapters["caddyfile-native"] == nil {
		t.Error("expected caddy's own adapter to remain reachable as caddyfile-native")
	}
	if _, ok := configAdapters["caddyfile-native"].(Adapter); ok {
		t.Error("expected caddyfile-native to be caddy's adapter, not the layered one")
	}
	if _, ok := configAdapters["layers"].(Adapter); !ok {
		t.Error("expected the layers name to be registered too")
	}
}

func TestMergeSiteBlocksIntoMatchingAddress(t *testing.T) {
	user := ":8080 {\n\troot * /srv/www\n\tfile_server\n}\n"
	base := ":8080 {\n\theader X-Layers yes\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	for _, want := range []string{":8080 {", "root * /srv/www", "file_server", "header X-Layers yes"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in the merged config, got:\n%s", want, got)
		}
	}
	// there must still be exactly one block for the address
	if n := strings.Count(got, ":8080 {"); n != 1 {
		t.Errorf("expected exactly one :8080 block, got %d:\n%s", n, got)
	}
	// the base's directive is appended after the user's, so it wins
	if strings.Index(got, "header X-Layers yes") < strings.Index(got, "root * /srv/www") {
		t.Errorf("expected the base's directives to come after the user's, got:\n%s", got)
	}
}

func TestMergeAddsSiteBlockForNewAddress(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := ":9090 {\n\trespond \"base\"\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	for _, want := range []string{":8080 {", ":9090 {", `respond "user"`, `respond "base"`} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in the merged config, got:\n%s", want, got)
		}
	}
}

func TestMergeKeepsNestedBlocksIntact(t *testing.T) {
	user := ":8080 {\n\thandle /api/* {\n\t\trespond \"api\"\n\t}\n\tfile_server\n}\n"
	base := ":8080 {\n\theader X-Layers yes\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	for _, want := range []string{"handle /api/* {", `respond "api"`, "file_server", "header X-Layers yes"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in the merged config, got:\n%s", want, got)
		}
	}
	if n := strings.Count(got, ":8080 {"); n != 1 {
		t.Errorf("expected exactly one :8080 block, got %d:\n%s", n, got)
	}
}

func TestMergeMatchesAddressCaseInsensitively(t *testing.T) {
	user := "Example.COM {\n\trespond \"user\"\n}\n"
	base := "example.com {\n\theader X-Layers yes\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if n := strings.Count(got, "{"); n < 1 || !strings.Contains(got, "header X-Layers yes") {
		t.Errorf("expected the base's directive to be merged in, got:\n%s", got)
	}
	if n := strings.Count(got, "respond \"user\""); n != 1 {
		t.Errorf("expected the user's block to be kept once, got:\n%s", got)
	}
}

func TestMergeDoesNotTouchSnippets(t *testing.T) {
	user := "(layout) {\n\trespond \"layout\"\n}\n\n:8080 {\n\timport layout\n}\n"
	base := "(other) {\n\trespond \"other\"\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "(other) {") {
		t.Errorf("expected the base's snippet to be carried over, got:\n%s", got)
	}
	if !strings.Contains(got, "(layout) {") {
		t.Errorf("expected the user's snippet to be kept, got:\n%s", got)
	}
}

func TestMergeGlobalOptionsAndSitesTogether(t *testing.T) {
	user := "{\n\tdebug\n}\n\n:8080 {\n\trespond \"user\"\n}\n"
	base := "{\n\tadmin :2019\n}\n\n:8080 {\n\theader X-Layers yes\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	for _, want := range []string{"debug", "admin :2019", "header X-Layers yes", `respond "user"`} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in the merged config, got:\n%s", want, got)
		}
	}
	if n := strings.Count(got, ":8080 {"); n != 1 {
		t.Errorf("expected exactly one :8080 block, got %d:\n%s", n, got)
	}
}

// TestMergeIsFailClosed covers the ways a local config might try to escape its
// site block and take over the global options. None of them may produce a
// config where the local file's options win over the base layer's.
func TestMergeIsFailClosed(t *testing.T) {
	base := "{\n\tadmin :2019\n}\n\n:80 {\n\theader X-Layers yes\n}\n"

	for name, user := range map[string]string{
		"a global options block":      "{\n\tadmin :1234\n}\n\n:80 {\n\trespond \"x\"\n}\n",
		"a second global block":       ":80 {\n\trespond \"x\"\n}\n\n{\n\tadmin :1234\n}\n",
		"stray closing brace":         ":80 {\n\trespond \"x\"\n}\n}\n{\n\tadmin :1234\n}\n",
		"unbalanced opening brace":    ":80 {\n\trespond \"x\"\n",
		"a brace inside a string":     ":80 {\n\trespond \"}\"\n}\n",
		"a nested keyless block":      ":80 {\n\t{\n\t\tadmin :1234\n\t}\n}\n",
		"a global block after a site": "example.com {\n\trespond \"x\"\n}\n\n{\n\tadmin :1234\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Merge([]byte(user), []byte(base))
			if err != nil {
				// refusing the config is the safe outcome
				return
			}

			// the merged config must still be parseable...
			merged, err := parseFile(got, "layers.caddy")
			if err != nil {
				t.Fatalf("the merged config does not parse: %v\n%s", err, got)
			}
			// ...with exactly one global options block...
			if merged.globals == nil {
				t.Fatalf("the merged config has no global options block:\n%s", got)
			}
			// ...whose options the base layer wins, because its own come last
			body := string(bodyText(merged, merged.globals.first, merged.globals.last))
			baseIdx := strings.Index(body, "admin :2019")
			userIdx := strings.Index(body, "admin :1234")
			if baseIdx < 0 {
				t.Fatalf("the base's options are missing from the global block:\n%s", body)
			}
			if userIdx > baseIdx {
				t.Errorf("the local options come after the base's in the global block:\n%s", body)
			}
		})
	}
}

func TestMergeKeepsEverySiteBlockStandalone(t *testing.T) {
	user := "a.com {\n\trespond \"a\"\n}\n\nb.com {\n\trespond \"b\"\n}\n"
	base := "* {\n\tinsistent {\n\t\theader X-Frame-Options DENY\n\t}\n}\n"

	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	// the "*" block is kept as its own block, not injected into the sites, so
	// that absorbStar can fold it into every site (including imported ones)
	if n := strings.Count(got, "insistent"); n != 1 {
		t.Errorf("expected the star block kept once, not injected per site, got %d:\n%s", n, got)
	}
	if !strings.Contains(got, "* {") {
		t.Errorf("expected the catch-all block to survive as its own block:\n%s", got)
	}
}

func TestMergeEverySiteBlockStaysStandaloneWithNoSites(t *testing.T) {
	base := "* {\n\trespond \"default\"\n}\n"

	got, err := MergeString(":8080 {\n\trespond \"user\"\n}\n", base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if n := strings.Count(got, `respond "default"`); n != 1 {
		t.Errorf("expected the star block kept once, got:\n%s", got)
	}
	if !strings.Contains(got, "* {") {
		t.Errorf("expected the catch-all block to survive as its own block:\n%s", got)
	}
}

func TestMergeRejectsStrayClosingBrace(t *testing.T) {
	_, err := MergeString(":80 {\n\trespond \"x\"\n}\n}\n", "{\n\tdebug\n}\n")
	if err == nil {
		t.Fatal("expected an error for a stray closing brace")
	}
}

func TestMergeRejectsLateGlobalOptionsBlock(t *testing.T) {
	_, err := MergeString(":80 {\n\trespond \"x\"\n}\n\n{\n\tdebug\n}\n", "")
	if err == nil {
		t.Fatal("expected an error for a global options block that is not first")
	}
}

func TestMergeRejectsUnbalancedSiteBlock(t *testing.T) {
	_, err := MergeString(":80 {\n\trespond \"x\"\n", "")
	if err == nil {
		t.Fatal("expected an error for an unbalanced site block")
	}
}

func TestMergeEmptyUserAndEmptyBase(t *testing.T) {
	got, err := MergeString("", "")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty output, got %q", got)
	}
}

func TestMergeAddsNewSiteBlockAfterUserBlocks(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := ":9090 {\n\trespond \"base\"\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if strings.Index(got, ":9090") < strings.Index(got, ":8080") {
		t.Errorf("expected the added block after the user's, got:\n%s", got)
	}
}

func TestMergeStarBlockSkipsSnippets(t *testing.T) {
	user := "(snip) {\n\trespond \"x\"\n}\n\n:8080 {\n\trespond \"user\"\n}\n"
	base := "* {\n\theader X-Every yes\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	// the star block stays out of the snippet and is kept as its own block
	snip := got[:strings.Index(got, ":8080")]
	if strings.Contains(snip, "X-Every") {
		t.Errorf("expected the star block to skip the snippet, got:\n%s", got)
	}
	if !strings.Contains(got, "* {") || !strings.Contains(got, "X-Every") {
		t.Errorf("expected the star block to survive standalone, got:\n%s", got)
	}
}

func TestMergeKeepsStarBlockWhenUserHasOnlySnippets(t *testing.T) {
	// the user defines its sites through a top-level import, so it has snippet
	// blocks but no site block for the star block to merge into
	user := "(snip) {\n\trespond \"x\"\n}\n"
	base := "* {\n\tinsistent {\n\t\theader X-Frame-Options DENY\n\t}\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "* {") {
		t.Errorf("expected the star block to survive as its own block, got:\n%s", got)
	}
	if !strings.Contains(got, "X-Frame-Options DENY") {
		t.Errorf("expected the star block directives to be kept, got:\n%s", got)
	}
}

func TestMergeKeepsUserBlockWhenBaseBodyAlreadyPresent(t *testing.T) {
	user := ":8080 {\n\troot * /srv/www\n\tfile_server\n}\n"
	base := ":8080 {\n\troot * /srv/www\n\tfile_server\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if n := strings.Count(got, "file_server"); n != 1 {
		t.Errorf("expected the shared body not to be duplicated, got %d:\n%s", n, got)
	}
}

func TestMergeMatchesAddressWithSpaces(t *testing.T) {
	user := "example.com www.example.com {\n\trespond \"user\"\n}\n"
	base := "www.example.com example.com {\n\theader X-Base yes\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "X-Base") {
		t.Errorf("expected the base body to merge into the user's block, got:\n%s", got)
	}
}

func TestMergePreservesNestedHandlerBlocks(t *testing.T) {
	user := ":8080 {\n\thandle /api/* {\n\t\trespond \"api\"\n\t}\n}\n"
	base := ":8080 {\n\theader X-Base yes\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	for _, want := range []string{"handle /api/* {", `respond "api"`, "X-Base"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, got)
		}
	}
}

func TestMergeCommentOnlyUserWithBaseIsHandled(t *testing.T) {
	user := "# nothing here\n"
	base := ":8080 {\n\trespond \"base\"\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, ":8080") || !strings.Contains(got, "# nothing here") {
		t.Errorf("expected both the comment and the base block, got:\n%s", got)
	}
}

func TestMergeSnippetOnlyBaseIsCarried(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := "(base) {\n\trespond \"base\"\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "(base) {") {
		t.Errorf("expected the base snippet to be carried, got:\n%s", got)
	}
}

func TestMergeSkipsEmptyStarBlock(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := "* {\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if strings.Contains(got, "* {") {
		t.Errorf("expected an empty star block to be dropped, got:\n%s", got)
	}
}

func TestIsEverySiteOnlyBareStar(t *testing.T) {
	cases := map[string]bool{
		"*":              true,
		"*.*":            false,
		"*.example.com":  false,
		"*.*.*.*.nip.io": false,
		"example.com":    false,
	}
	for keys, want := range cases {
		if got := isEverySite(keys); got != want {
			t.Errorf("isEverySite(%q) = %v, want %v", keys, got, want)
		}
	}
}

func TestMergeSkipsEmptyBaseSiteBlock(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := ":9090 {\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if strings.Contains(got, ":9090") {
		t.Errorf("expected an empty base block to be dropped, got:\n%s", got)
	}
}

func TestMergeUserBlockWinsOverStarDirectiveOrder(t *testing.T) {
	user := ":8080 {\n\trespond \"user\"\n}\n"
	base := "* {\n\trespond \"base\"\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	// the star block is standalone, so the user's block is left untouched
	if !strings.Contains(got, "* {") || !strings.Contains(got, `respond "base"`) {
		t.Errorf("expected the star block kept standalone, got:\n%s", got)
	}
	if !strings.Contains(got, `respond "user"`) {
		t.Errorf("expected the user's directive to be kept, got:\n%s", got)
	}
}

func TestMergeTopLevelStatementKept(t *testing.T) {
	user := "import userfile\n\n:8080 {\n\trespond \"user\"\n}\n"
	base := "{\n\tdebug\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "import userfile") {
		t.Errorf("expected the user's import to be kept, got:\n%s", got)
	}
}

func TestMergeUserSnippetWinsOverDifferentCase(t *testing.T) {
	user := "(Snip) {\n\trespond \"user\"\n}\n\n:8080 {\n\timport Snip\n}\n"
	base := "(snip) {\n\trespond \"base\"\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "(Snip) {") {
		t.Errorf("expected the user's snippet to survive, got:\n%s", got)
	}
	if strings.Contains(got, `respond "base"`) {
		t.Errorf("expected the base snippet to be dropped as a duplicate, got:\n%s", got)
	}
}

func TestMergeAddressWithPortMatches(t *testing.T) {
	user := "http://:8080 {\n\trespond \"user\"\n}\n"
	base := "http://:8080 {\n\theader X-Base yes\n}\n"
	got, err := MergeString(user, base)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(got, "X-Base") {
		t.Errorf("expected the base body to merge, got:\n%s", got)
	}
	if n := strings.Count(got, "http://:8080 {"); n != 1 {
		t.Errorf("expected one block for the address, got %d:\n%s", n, got)
	}
}
