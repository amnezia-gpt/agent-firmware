package main

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/amnezia-gpt/agent-firmware/internal/configuration"
	"github.com/amnezia-gpt/agent-firmware/internal/deviceapi"
	"github.com/amnezia-gpt/agent-firmware/internal/workload"
	"github.com/amnezia-gpt/agent-firmware/internal/workloadrelease"
)

const placesEventQueue = 16

// placesEvent is a `workload_places` service record. It carries place codes
// and bounded reasons only.
type placesEvent struct {
	Event   string   `json:"event"`
	Outcome string   `json:"outcome"`
	Places  []string `json:"places,omitzero"`
	Ignored []string `json:"ignored,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// placeService relays the server's selection between the Device API and the
// convergence cycles. The firmware decides nothing about places: it stores
// what the link client sends and runs the services of the selected places.
type placeService struct {
	store configuration.Store
	wake  chan struct{}

	mu       sync.Mutex
	release  workloadrelease.Release
	active   []string
	applied  bool     // active reflects a successful cycle
	attempt  []string // effective selection of the last failed cycle
	failure  string   // reason of the last failed cycle
	reported []string // effective selection last reported as applied
	failed   string   // last reported failure
	events   chan placesEvent
	dropped  atomic.Uint64
}

func newPlaceService(store configuration.Store) *placeService {
	return &placeService{store: store, wake: make(chan struct{}, 1), events: make(chan placesEvent, placesEventQueue)}
}

func (p *placeService) emit(event placesEvent) {
	event.Event = "workload_places"
	select {
	case p.events <- event:
	default:
		p.dropped.Add(1)
	}
}

func placesError(err error) error {
	switch {
	case errors.Is(err, configuration.ErrInvalid):
		return deviceapi.ErrRequest
	case errors.Is(err, configuration.ErrMissing), errors.Is(err, configuration.ErrRemovalPending):
		return deviceapi.ErrNotEnrolled
	default:
		return err
	}
}

func placesReason(err error) string {
	switch {
	case errors.Is(err, deviceapi.ErrRequest):
		return string(deviceapi.ErrRequest)
	case errors.Is(err, deviceapi.ErrNotEnrolled):
		return string(deviceapi.ErrNotEnrolled)
	default:
		return "state_unavailable"
	}
}

// status must be called with the mutex held.
func (p *placeService) status(selection configuration.PlaceSelection) deviceapi.PlaceStatus {
	effective := selection.Effective(p.release)
	status := deviceapi.PlaceStatus{Selected: selection.Selected(p.release), Active: slices.Clone(p.active), State: "converging"}
	if status.Selected == nil {
		status.Selected = []string{}
	}
	if status.Active == nil {
		status.Active = []string{}
	}
	switch {
	case p.applied && p.failure == "" && slices.Equal(effective, p.active):
		status.State = "applied"
	case p.failure != "" && slices.Equal(effective, p.attempt):
		status.State = "failed"
	}
	return status
}

func (p *placeService) Get() (deviceapi.PlaceStatus, error) {
	selection, err := p.store.ReadPlaces()
	if err != nil {
		return deviceapi.PlaceStatus{}, placesError(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status(selection), nil
}

func (p *placeService) Put(codes []string) (deviceapi.PlaceStatus, bool, error) {
	changed, err := p.store.SetPlaces(codes)
	if err != nil {
		err = placesError(err)
		p.emit(placesEvent{Outcome: "rejected", Reason: placesReason(err)})
		return deviceapi.PlaceStatus{}, false, err
	}
	selection, err := p.store.ReadPlaces()
	if err != nil {
		return deviceapi.PlaceStatus{}, false, placesError(err)
	}
	p.mu.Lock()
	status := p.status(selection)
	p.mu.Unlock()
	if !changed {
		p.emit(placesEvent{Outcome: "unchanged", Places: selection.Codes})
		return status, false, nil
	}
	select {
	case p.wake <- struct{}{}:
	default:
	}
	return status, true, nil
}

// selectStack narrows a cycle's stack to the enrollment's effective places.
// Without a service (commands other than serve) it only narrows the stack.
func (p *placeService) selectStack(snapshot configuration.Snapshot, stack workload.Stack) workload.Stack {
	release := snapshot.Device.Release()
	if p == nil {
		return workload.SelectPlaces(stack, release, snapshot.Enrollment.Places.Effective(release))
	}
	p.mu.Lock()
	p.release = release
	p.mu.Unlock()
	return workload.SelectPlaces(stack, release, snapshot.Enrollment.Places.Effective(release))
}

// converged records a successful cycle for the places of its stack.
func (p *placeService) converged(snapshot configuration.Snapshot, stack workload.Stack) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.active, p.applied = slices.Clone(stack.Places), true
	p.attempt, p.failure, p.failed = nil, "", ""
	// A release without places has nothing to report.
	if len(snapshot.Device.Release().Places()) == 0 || p.reported != nil && slices.Equal(p.reported, stack.Places) {
		return
	}
	p.reported = slices.Clone(stack.Places)
	p.emit(placesEvent{Outcome: "applied", Places: slices.Clone(stack.Places),
		Ignored: snapshot.Enrollment.Places.Ignored(snapshot.Device.Release())})
}

// failedCycle records a failed cycle. The executor rolled the stack back, so
// the active places stay those of the last successful cycle.
func (p *placeService) failedCycle(snapshot configuration.Snapshot, err error, code string) {
	if p == nil || errors.Is(err, configuration.ErrBusy) {
		return
	}
	release := snapshot.Device.Release()
	effective := snapshot.Enrollment.Places.Effective(release)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.release, p.attempt, p.failure = release, effective, code
	key := code + "\x00" + string(encodeCodes(effective))
	if slices.Equal(effective, p.reported) || p.failed == key {
		return
	}
	p.failed = key
	p.emit(placesEvent{Outcome: "failed", Places: slices.Clone(effective), Reason: code})
}

func encodeCodes(codes []string) []byte {
	var out []byte
	for _, code := range codes {
		out = append(out, code...)
		out = append(out, ',')
	}
	return out
}
