package fixture

import (
	"testing"
)

// Files saved by Windows editors often carry a UTF-8 BOM; the read-only tool
// must accept them without rewriting the input.
func TestBOMIsAccepted(t *testing.T) {
	plain := []byte(`{
		"id": "bom",
		"events": [{"action": "a"}, {"action": "anchor", "anchor": true}],
		"fixed": [[0, 1]],
		"public": ["a", "anchor"]
	}`)
	bom := append([]byte{0xEF, 0xBB, 0xBF}, plain...)

	cases, err := LoadCases(bom)
	if err != nil {
		t.Fatalf("BOM-prefixed input rejected: %v", err)
	}
	if v := Verify(cases[0]); !v.Legal {
		t.Fatalf("BOM case must verify: %s", v.Counterexample)
	}
}

// The minimal actions/projection/fixed shape used by fixture.json and the
// extended typed-event shape must produce identical segment structure.
func TestMinimalAndExtendedShapesEquivalent(t *testing.T) {
	minimal, err := LoadCase([]byte(`{
		"actions": ["prepare", "anchor", "clear"],
		"projection": ["prepare", "anchor", "clear"],
		"fixed": [[0, 1], [1, 2]]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	extended, err := LoadCase([]byte(`{
		"events": [
			{"action": "prepare"},
			{"action": "anchor", "anchor": true},
			{"action": "clear"}
		],
		"fixed": [[0, 1], [1, 2]],
		"public": ["prepare", "anchor", "clear"]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if !Verify(*minimal).Legal || !Verify(*extended).Legal {
		t.Fatal("both shapes must verify")
	}
	m1, err := build(minimal)
	if err != nil {
		t.Fatal(err)
	}
	m2, err := build(extended)
	if err != nil {
		t.Fatal(err)
	}
	if len(m1.segments) != len(m2.segments) || len(m1.anchors) != len(m2.anchors) {
		t.Fatalf("segment structure differs: minimal=%d/%d extended=%d/%d",
			len(m1.segments), len(m1.anchors), len(m2.segments), len(m2.anchors))
	}
}
