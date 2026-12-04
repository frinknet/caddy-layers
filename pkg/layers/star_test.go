package layers

import (
	"encoding/json"
	"reflect"
	"testing"
)

// assertJSONEqual compares two configs by structure, ignoring key order.
func assertJSONEqual(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("got is not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("config mismatch\n got: %s\nwant: %s", got, want)
	}
}

func TestAbsorbStarFoldsHeaderIntoSite(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}}]}]}],"terminal":true}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"file_server"}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}},{"handler":"file_server"}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarWinsStaticResponseClash(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"static_response","body":"star"}]}]}],"terminal":true}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"static_response","body":"site"}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"static_response","body":"star"}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarHeaderKeyClashStarWins(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Site":["B"]}}}]}]}],"terminal":true}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Site":["A"],"X-Keep":["1"]}}}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Site":["B"],"X-Keep":["1"]}}}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarLeavesConfigWithoutStar(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"file_server"}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(in))
}

func TestAbsorbStarLeavesConfigWithoutHTTP(t *testing.T) {
	in := `{"apps":{"tls":{"certificates":{}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(in))
}

func TestAbsorbStarIsIdempotent(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}}]}]}],"terminal":true}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"file_server"}]}]}
	}}}}`
	once, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("first absorbStar: %v", err)
	}
	twice, err := absorbStar(once)
	if err != nil {
		t.Fatalf("second absorbStar: %v", err)
	}
	assertJSONEqual(t, twice, once)
}

func TestAbsorbStarHandlesRouteWithoutSubroute(t *testing.T) {
	// a `*` route whose handle is not wrapped in a subroute still contributes
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}}]}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"file_server"}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}},{"handler":"file_server"}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarFoldsIntoEveryServer(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}}]}]}],"terminal":true}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"file_server"}]}]},
		"srv2":{"listen":[":8081"],"routes":[{"handle":[{"handler":"static_response","body":"two"}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}},{"handler":"file_server"}]}]},
		"srv2":{"listen":[":8081"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}},{"handler":"static_response","body":"two"}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarMergesAddAndSetHeaders(t *testing.T) {
	// the star adds a header while the site sets a different one; both survive
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"add":{"X-Add":["foo"]}}}]}]}],"terminal":true}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Site":["site"]}}}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Site":["site"]},"add":{"X-Add":["foo"]}}}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarRemovesLoneStarServer(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}}]}]}],"terminal":true}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarKeepsServerLevelFields(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"logs":{"default":{"level":"DEBUG"}},"routes":[
			{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}}]}]}],"terminal":true},
			{"match":[{"host":["bobavich.com"]}],"handle":[{"handler":"static_response","body":"bob"}]}
		]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"logs":{"default":{"level":"DEBUG"}},"routes":[
			{"match":[{"host":["bobavich.com"]}],"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}},{"handler":"static_response","body":"bob"}]}
		]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarPreservesUnknownHandlerFields(t *testing.T) {
	// a plugin handler (e.g. "insistent") carries its own fields; the merge
	// keeps them while the star still wins the header keys it sets
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","insistent":true,"response":{"set":{"X-Every":["yes"]}}}]}]}],"terminal":true}]},
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Site":["site"]}}}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":80"],"routes":[{"handle":[{"handler":"headers","insistent":true,"response":{"set":{"X-Every":["yes"],"X-Site":["site"]}}}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}

func TestAbsorbStarLeavesWildcardHostSite(t *testing.T) {
	in := `{"apps":{"http":{"servers":{
		"srv0":{"listen":[":443"],"routes":[{"match":[{"host":["*"]}],"handle":[{"handler":"subroute","routes":[{"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}}]}]}],"terminal":true}]},
		"srv1":{"listen":[":443"],"routes":[{"match":[{"host":["*.*"]}],"handle":[{"handler":"static_response","body":"wild"}]}]}
	}}}}`
	want := `{"apps":{"http":{"servers":{
		"srv1":{"listen":[":443"],"routes":[{"match":[{"host":["*.*"]}],"handle":[{"handler":"headers","response":{"set":{"X-Every":["yes"]}}},{"handler":"static_response","body":"wild"}]}]}
	}}}}`
	got, err := absorbStar([]byte(in))
	if err != nil {
		t.Fatalf("absorbStar: %v", err)
	}
	assertJSONEqual(t, got, []byte(want))
}
