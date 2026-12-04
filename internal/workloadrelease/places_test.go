package workloadrelease

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func v6Vector(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../.agents/plans/SELF-38/workload-release-v6.vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct{ Valid json.RawMessage }
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	return vectors.Valid
}

func TestPlacesOfARelease(t *testing.T) {
	release, err := Parse(bytes.NewReader(v6Vector(t)))
	if err != nil {
		t.Fatal(err)
	}
	if got := release.Places(); !slices.Equal(got, []string{"work"}) {
		t.Fatalf("places: %v", got)
	}
	if !slices.Equal(release.DefaultPlaces, []string{"work"}) || release.Services["worker"].Place != "work" || release.Services["front"].Place != "" {
		t.Fatalf("parsed places: %+v", release)
	}
	manifest, err := os.ReadFile("testdata/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	old, err := Parse(bytes.NewReader(manifest))
	if err != nil {
		t.Fatal(err)
	}
	if len(old.Places()) != 0 {
		t.Fatalf("v4 places: %v", old.Places())
	}
}

func TestEmptyDefaultPlacesAreAllowed(t *testing.T) {
	var manifest map[string]any
	if err := json.Unmarshal(v6Vector(t), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["default_places"] = []string{}
	input, _ := json.Marshal(manifest)
	release, err := Parse(bytes.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if release.DefaultPlaces == nil || len(release.DefaultPlaces) != 0 {
		t.Fatalf("defaults: %#v", release.DefaultPlaces)
	}
}

func TestCanonicalEncodingKeepsEarlierSchemas(t *testing.T) {
	manifest, err := os.ReadFile("testdata/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	release, err := Parse(bytes.NewReader(manifest))
	if err != nil {
		t.Fatal(err)
	}
	canonical, _ := json.Marshal(release)
	if bytes.Contains(canonical, []byte("place")) {
		t.Fatalf("v4 canonical form gained place members: %s", canonical)
	}
}
