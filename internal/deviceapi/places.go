package deviceapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/amnezia-gpt/agent-firmware/internal/strictjson"
)

// PlacesCapability lets the link client relay the server's place selection.
// The firmware attaches no meaning to a place code.
const PlacesCapability = "urn:agent-firmware:device-service:workload-places:v1"

// ErrNotEnrolled reports that no enrollment can hold a selection.
const ErrNotEnrolled Error = "not_enrolled"

// PlaceStatus is the reply of both place methods.
type PlaceStatus struct {
	Selected []string `json:"selected"`
	Active   []string `json:"active"`
	State    string   `json:"state"`
}

// Places stores a selection without waiting for convergence. Put returns
// ErrRequest for a selection outside the bounds and reports whether the
// stored selection changed.
type Places interface {
	Get() (PlaceStatus, error)
	Put([]string) (PlaceStatus, bool, error)
}

// WithPlaces enables the place route and its capability.
func (h *Handler) WithPlaces(places Places) *Handler {
	h.places = places
	return h
}

func (h *Handler) getPlaces(w http.ResponseWriter) {
	status, err := h.places.Get()
	if err != nil {
		placesFailure(w, err)
		return
	}
	reply(w, 200, status)
}

func (h *Handler) putPlaces(w http.ResponseWriter, body []byte) {
	fields, ok := strictjson.Object(body, "places")
	var codes []string
	if !ok || bytes.Equal(bytes.TrimSpace(fields["places"]), []byte("null")) || json.Unmarshal(fields["places"], &codes) != nil {
		failure(w, 400, string(ErrRequest), false)
		return
	}
	if codes == nil {
		codes = []string{}
	}
	status, changed, err := h.places.Put(codes)
	if err != nil {
		placesFailure(w, err)
		return
	}
	if changed {
		reply(w, 202, status)
		return
	}
	reply(w, 200, status)
}

func placesFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrRequest):
		failure(w, 400, string(ErrRequest), false)
	case errors.Is(err, ErrNotEnrolled):
		failure(w, 409, string(ErrNotEnrolled), false)
	default:
		failure(w, 503, "state_unavailable", true)
	}
}
