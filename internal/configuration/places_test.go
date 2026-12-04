package configuration

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amnezia-gpt/agent-firmware/internal/host"
)

func placesInput(t *testing.T) *Input {
	t.Helper()
	p, err := os.ReadFile("../backendprofile/testdata/profile-v4.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := os.ReadFile("../workloadrelease/testdata/manifest-v6.json")
	if err != nil {
		t.Fatal(err)
	}
	input, err := Parse(bytes.NewReader(p), bytes.NewReader(r))
	if err != nil {
		t.Fatal(err)
	}
	return input
}

func enrolledStore(t *testing.T, input *Input) Store {
	t.Helper()
	store := testStore(t)
	device, err := ParseDevice(bytes.NewReader(input.releaseBytes))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Manufacture(device, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Exclusive(func(s *Session) error { return s.BeginEnrollment(input, false) }); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestNewEnrollmentStartsWithTheReleaseDefault(t *testing.T) {
	store := enrolledStore(t, placesInput(t))
	snapshot, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	places := snapshot.Enrollment.Places
	if !places.Stored || !slices.Equal(places.Codes, []string{"storage"}) {
		t.Fatalf("selection: %+v", places)
	}
	if got := places.Effective(snapshot.Device.Release()); !slices.Equal(got, []string{"storage"}) {
		t.Fatalf("effective: %v", got)
	}
	read, err := store.ReadPlaces()
	if err != nil || !slices.Equal(read.Codes, places.Codes) || !read.Stored {
		t.Fatalf("read: %+v %v", read, err)
	}
}

func TestEnrollmentWithoutSelectionRunsEveryPlace(t *testing.T) {
	// A release without places writes no record, as an enrollment made by
	// an earlier firmware: every place the next release declares runs.
	store := enrolledStore(t, testInput(t))
	if _, err := os.Lstat(filepath.Join(store.Path, host.EnrollmentDir, host.PlacesRecord)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("record written for a release without places: %v", err)
	}
	snapshot, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Enrollment.Places.Stored {
		t.Fatal("legacy enrollment reports a stored selection")
	}
	if got := snapshot.Enrollment.Places.Effective(placesInput(t).Release()); !slices.Equal(got, []string{"agent", "storage"}) {
		t.Fatalf("effective: %v", got)
	}
}

func TestSetPlacesStoresSortedCodesAndKeepsUnknownOnes(t *testing.T) {
	store := enrolledStore(t, placesInput(t))
	changed, err := store.SetPlaces([]string{"later", "agent"})
	if err != nil || !changed {
		t.Fatalf("set: %v %v", changed, err)
	}
	if changed, err := store.SetPlaces([]string{"agent", "later"}); err != nil || changed {
		t.Fatalf("repeat: %v %v", changed, err)
	}
	snapshot, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	places := snapshot.Enrollment.Places
	if !slices.Equal(places.Codes, []string{"agent", "later"}) {
		t.Fatalf("stored: %v", places.Codes)
	}
	if got := places.Effective(snapshot.Device.Release()); !slices.Equal(got, []string{"agent"}) {
		t.Fatalf("effective: %v", got)
	}
	if got := places.Ignored(snapshot.Device.Release()); !slices.Equal(got, []string{"later"}) {
		t.Fatalf("ignored: %v", got)
	}
	if changed, err := store.SetPlaces([]string{}); err != nil || !changed {
		t.Fatalf("empty: %v %v", changed, err)
	}
	read, err := store.ReadPlaces()
	if err != nil || !read.Stored || len(read.Codes) != 0 {
		t.Fatalf("empty selection: %+v %v", read, err)
	}
}

func TestSetPlacesRejectsInvalidSelections(t *testing.T) {
	store := enrolledStore(t, placesInput(t))
	many := make([]string, MaxPlaces+1)
	for i := range many {
		many[i] = "p" + string(rune('a'+i))
	}
	for _, codes := range [][]string{{"Agent"}, {"a-b"}, {""}, {"agent", "agent"}, many} {
		if _, err := store.SetPlaces(codes); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%v accepted: %v", codes, err)
		}
	}
}

func TestSetPlacesNeedsAnEnrollment(t *testing.T) {
	store := testStore(t)
	if _, err := store.Manufacture(testDevice(t), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPlaces([]string{"agent"}); !errors.Is(err, ErrMissing) {
		t.Fatalf("set without enrollment: %v", err)
	}
	if _, err := store.ReadPlaces(); !errors.Is(err, ErrMissing) {
		t.Fatalf("read without enrollment: %v", err)
	}
}

func TestSetPlacesRefusesPendingRemoval(t *testing.T) {
	input := placesInput(t)
	store := enrolledStore(t, input)
	if err := store.Exclusive(func(s *Session) error {
		_, err := s.BeginRemoval("0123456789abcdef0123456789abcdef", false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetPlaces([]string{"agent"}); !errors.Is(err, ErrRemovalPending) {
		t.Fatalf("set during removal: %v", err)
	}
}

func TestCorruptPlacesRecordIsRejected(t *testing.T) {
	store := enrolledStore(t, placesInput(t))
	path := filepath.Join(store.Path, host.EnrollmentDir, host.PlacesRecord)
	for _, data := range []string{
		`{"schema_version":1,"places":["b","a"]}`,
		`{"schema_version":1,"places":["a","a"]}`,
		`{"schema_version":2,"places":[]}`,
		`{"schema_version":1,"places":null}`,
		`{"schema_version":1,"places":[],"extra":1}`,
		`{"schema_version":1,"places":["A"]}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Snapshot(); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("%s accepted: %v", data, err)
		}
	}
}

func TestNewEnrollmentResetsTheSelection(t *testing.T) {
	input := placesInput(t)
	store := enrolledStore(t, input)
	if _, err := store.SetPlaces([]string{"agent"}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(store.Path, host.EnrollmentDir)); err != nil {
		t.Fatal(err)
	}
	if err := store.Exclusive(func(s *Session) error { return s.BeginEnrollment(input, false) }); err != nil {
		t.Fatal(err)
	}
	read, err := store.ReadPlaces()
	if err != nil || !slices.Equal(read.Codes, []string{"storage"}) {
		t.Fatalf("after re-enrollment: %+v %v", read, err)
	}
}

func TestDecommissionAcceptsThePlacesRecord(t *testing.T) {
	store := enrolledStore(t, placesInput(t))
	if err := store.Exclusive(func(s *Session) error { return s.checkDecommissionSubdir(host.EnrollmentDir, false) }); err != nil {
		t.Fatalf("decommission check: %v", err)
	}
}
