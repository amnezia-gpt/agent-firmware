package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amnezia-gpt/agent-firmware/internal/configuration"
	"github.com/amnezia-gpt/agent-firmware/internal/deviceapi"
	"github.com/amnezia-gpt/agent-firmware/internal/workload"
)

const placesManifestFixture = "../../internal/workloadrelease/testdata/manifest-v6.json"

func placesStore(t *testing.T) (configuration.Store, configuration.Snapshot) {
	t.Helper()
	device, err := configuration.ParseDevice(bytes.NewReader(fixture(t, placesManifestFixture)))
	if err != nil {
		t.Fatal(err)
	}
	store := configuration.Store{Path: filepath.Join(t.TempDir(), "state")}
	if _, err := store.Manufacture(device, nil); err != nil {
		t.Fatal(err)
	}
	input, err := device.WithProfile(fixture(t, profileFixture))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Exclusive(func(s *configuration.Session) error { return s.BeginEnrollment(input, false) }); err != nil {
		t.Fatal(err)
	}
	return store, placesSnapshot(t, store)
}

func placesSnapshot(t *testing.T, store configuration.Store) configuration.Snapshot {
	t.Helper()
	snapshot, err := store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func cycleStack(t *testing.T, places *placeService, snapshot configuration.Snapshot) workload.Stack {
	t.Helper()
	stack, err := workload.FromInput(snapshot.Enrollment.Input(snapshot.Device))
	if err != nil {
		t.Fatal(err)
	}
	return places.selectStack(snapshot, stack)
}

func placeEvents(places *placeService) []placesEvent {
	var events []placesEvent
	for range len(places.events) {
		events = append(events, <-places.events)
	}
	return events
}

func TestPlaceServiceConvergesOnTheStoredSelection(t *testing.T) {
	store, snapshot := placesStore(t)
	places := newPlaceService(store)
	stack := cycleStack(t, places, snapshot)
	if got := []string{stack.Specs[0].Role, stack.Specs[1].Role}; len(stack.Specs) != 2 || !slices.Equal(got, []string{"gateway", "storage"}) {
		t.Fatalf("default stack: %+v", stack.Specs)
	}
	if status, err := places.Get(); err != nil || status.State != "converging" || len(status.Active) != 0 {
		t.Fatalf("before the first cycle: %+v %v", status, err)
	}
	places.converged(snapshot, stack)
	status, err := places.Get()
	if err != nil || status.State != "applied" || !slices.Equal(status.Active, []string{"storage"}) || !slices.Equal(status.Selected, []string{"storage"}) {
		t.Fatalf("after the first cycle: %+v %v", status, err)
	}

	status, changed, err := places.Put([]string{"agent", "storage", "later"})
	if err != nil || !changed || status.State != "converging" || !slices.Equal(status.Selected, []string{"agent", "later", "storage"}) {
		t.Fatalf("put: %+v %t %v", status, changed, err)
	}
	select {
	case <-places.wake:
	default:
		t.Fatal("a new selection did not wake the supervisor")
	}
	snapshot = placesSnapshot(t, store)
	stack = cycleStack(t, places, snapshot)
	if len(stack.Specs) != 3 || !slices.Equal(stack.Places, []string{"agent", "storage"}) {
		t.Fatalf("selected stack: %+v", stack)
	}
	places.converged(snapshot, stack)
	if status, _ := places.Get(); status.State != "applied" || !slices.Equal(status.Active, []string{"agent", "storage"}) {
		t.Fatalf("applied: %+v", status)
	}

	if _, changed, err := places.Put([]string{"storage", "later", "agent"}); err != nil || changed {
		t.Fatalf("repeat: %t %v", changed, err)
	}
	if len(places.wake) != 0 {
		t.Fatal("an unchanged selection woke the supervisor")
	}
	events := placeEvents(places)
	want := []placesEvent{
		{Event: "workload_places", Outcome: "applied", Places: []string{"storage"}, Ignored: []string{}},
		{Event: "workload_places", Outcome: "applied", Places: []string{"agent", "storage"}, Ignored: []string{"later"}},
		{Event: "workload_places", Outcome: "unchanged", Places: []string{"agent", "later", "storage"}},
	}
	if len(events) != len(want) {
		t.Fatalf("events: %+v", events)
	}
	for i := range want {
		if events[i].Outcome != want[i].Outcome || !slices.Equal(events[i].Places, want[i].Places) || !slices.Equal(events[i].Ignored, want[i].Ignored) {
			t.Fatalf("event %d: %+v, want %+v", i, events[i], want[i])
		}
	}
}

func TestPlaceServiceKeepsActivePlacesAfterAFailedCycle(t *testing.T) {
	store, snapshot := placesStore(t)
	places := newPlaceService(store)
	places.converged(snapshot, cycleStack(t, places, snapshot))
	if _, _, err := places.Put([]string{"agent"}); err != nil {
		t.Fatal(err)
	}
	snapshot = placesSnapshot(t, store)
	cycleStack(t, places, snapshot)
	for range 2 {
		places.failedCycle(snapshot, workload.ErrHealth, string(workload.ErrHealth))
	}
	status, err := places.Get()
	if err != nil || status.State != "failed" || !slices.Equal(status.Active, []string{"storage"}) {
		t.Fatalf("failed: %+v %v", status, err)
	}
	places.failedCycle(snapshot, configuration.ErrBusy, string(configuration.ErrBusy))
	events := placeEvents(places)
	if len(events) != 2 || events[1].Outcome != "failed" || events[1].Reason != "workload_health_failed" || !slices.Equal(events[1].Places, []string{"agent"}) {
		t.Fatalf("events: %+v", events)
	}
}

func TestPlaceServiceRejectsWithBoundedReasons(t *testing.T) {
	store, _ := placesStore(t)
	places := newPlaceService(store)
	if _, _, err := places.Put([]string{"Agent"}); !errors.Is(err, deviceapi.ErrRequest) {
		t.Fatalf("invalid: %v", err)
	}
	empty := newPlaceService(configuration.Store{Path: filepath.Join(t.TempDir(), "missing")})
	if _, _, err := empty.Put([]string{"agent"}); !errors.Is(err, deviceapi.ErrNotEnrolled) {
		t.Fatalf("not enrolled: %v", err)
	}
	if _, err := empty.Get(); !errors.Is(err, deviceapi.ErrNotEnrolled) {
		t.Fatalf("get not enrolled: %v", err)
	}
	events := placeEvents(places)
	events = append(events, placeEvents(empty)...)
	for i, reason := range []string{"invalid_request", "not_enrolled"} {
		data, _ := json.Marshal(events[i])
		if events[i].Outcome != "rejected" || events[i].Reason != reason || strings.Contains(string(data), `"places"`) {
			t.Fatalf("event %d: %s", i, data)
		}
	}
}

func TestEmptyAppliedSelectionIsReported(t *testing.T) {
	store, snapshot := placesStore(t)
	places := newPlaceService(store)
	if _, _, err := places.Put([]string{}); err != nil {
		t.Fatal(err)
	}
	snapshot = placesSnapshot(t, store)
	stack := cycleStack(t, places, snapshot)
	if len(stack.Specs) != 1 || stack.Specs[0].Role != "gateway" {
		t.Fatalf("empty selection stack: %+v", stack.Specs)
	}
	places.converged(snapshot, stack)
	events := placeEvents(places)
	data, _ := json.Marshal(events[len(events)-1])
	if !strings.Contains(string(data), `"places":[]`) {
		t.Fatalf("applied event: %s", data)
	}
	if status, _ := places.Get(); status.State != "applied" || len(status.Active) != 0 || status.Selected == nil {
		t.Fatalf("status: %+v", status)
	}
}

func TestServiceWithoutPlacesStillNarrowsTheStack(t *testing.T) {
	_, snapshot := placesStore(t)
	var places *placeService
	stack := cycleStack(t, places, snapshot)
	if len(stack.Specs) != 2 {
		t.Fatalf("stack without a place service: %+v", stack.Specs)
	}
	places.converged(snapshot, stack)
	places.failedCycle(snapshot, workload.ErrHealth, "x")
}

func TestReleaseWithoutPlacesReportsNoPlaceEvents(t *testing.T) {
	device, err := configuration.ParseDevice(bytes.NewReader(fixture(t, manifestFixture)))
	if err != nil {
		t.Fatal(err)
	}
	store := configuration.Store{Path: filepath.Join(t.TempDir(), "state")}
	if _, err := store.Manufacture(device, nil); err != nil {
		t.Fatal(err)
	}
	input, err := device.WithProfile(fixture(t, profileFixture))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Exclusive(func(s *configuration.Session) error { return s.BeginEnrollment(input, false) }); err != nil {
		t.Fatal(err)
	}
	snapshot := placesSnapshot(t, store)
	places := newPlaceService(store)
	stack := cycleStack(t, places, snapshot)
	if len(stack.Specs) != 3 {
		t.Fatalf("stack: %+v", stack.Specs)
	}
	places.converged(snapshot, stack)
	if events := placeEvents(places); len(events) != 0 {
		t.Fatalf("events: %+v", events)
	}
	if status, err := places.Get(); err != nil || status.State != "applied" {
		t.Fatalf("status: %+v %v", status, err)
	}
}
