package deviceapi

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

type fakePlaces struct {
	stored []string
	err    error
	puts   int
}

func (f *fakePlaces) Get() (PlaceStatus, error) {
	if f.err != nil {
		return PlaceStatus{}, f.err
	}
	return PlaceStatus{Selected: f.stored, Active: []string{}, State: "applied"}, nil
}

func (f *fakePlaces) Put(codes []string) (PlaceStatus, bool, error) {
	f.puts++
	if f.err != nil {
		return PlaceStatus{}, false, f.err
	}
	for _, code := range codes {
		if code == "Bad" {
			return PlaceStatus{}, false, ErrRequest
		}
	}
	changed := !slices.Equal(f.stored, codes)
	f.stored = codes
	return PlaceStatus{Selected: codes, Active: []string{}, State: "converging"}, changed, nil
}

func TestPlacesRouteReadsAndStoresTheSelection(t *testing.T) {
	v, _ := testVault(t)
	places := &fakePlaces{stored: []string{"storage"}}
	h := NewHandler(v, nil, nil).WithPlaces(places)
	caps := callAPI(h, "GET", "/v3/capabilities", "")
	if !strings.Contains(caps.Body.String(), PlacesCapability) {
		t.Fatalf("capabilities: %s", caps.Body)
	}
	get := callAPI(h, "GET", "/v3/workload/places", "")
	var status PlaceStatus
	if get.Code != 200 || json.Unmarshal(get.Body.Bytes(), &status) != nil || !slices.Equal(status.Selected, []string{"storage"}) || status.State != "applied" {
		t.Fatalf("get: %d %s", get.Code, get.Body)
	}
	put := callAPI(h, "PUT", "/v3/workload/places", `{"places":["agent","storage"]}`)
	if put.Code != 202 || !strings.Contains(put.Body.String(), `"state":"converging"`) {
		t.Fatalf("put: %d %s", put.Code, put.Body)
	}
	if again := callAPI(h, "PUT", "/v3/workload/places", `{"places":["agent","storage"]}`); again.Code != 200 {
		t.Fatalf("repeat: %d %s", again.Code, again.Body)
	}
	if empty := callAPI(h, "PUT", "/v3/workload/places", `{"places":[]}`); empty.Code != 202 || !strings.Contains(empty.Body.String(), `"selected":[]`) {
		t.Fatalf("empty: %d %s", empty.Code, empty.Body)
	}
}

func TestPlacesRouteRejectsMalformedRequests(t *testing.T) {
	v, _ := testVault(t)
	places := &fakePlaces{}
	h := NewHandler(v, nil, nil).WithPlaces(places)
	for _, c := range []struct {
		method, path, body string
		code               int
	}{
		{"PUT", "/v3/workload/places", `{"places":null}`, 400},
		{"PUT", "/v3/workload/places", `{"places":"agent"}`, 400},
		{"PUT", "/v3/workload/places", `{"places":[1]}`, 400},
		{"PUT", "/v3/workload/places", `{"places":[],"places":[]}`, 400},
		{"PUT", "/v3/workload/places", `{"Places":[]}`, 400},
		{"PUT", "/v3/workload/places", `{"places":[],"extra":1}`, 400},
		{"PUT", "/v3/workload/places", `{"places":["Bad"]}`, 400},
		{"PUT", "/v3/workload/places", ``, 400},
		{"POST", "/v3/workload/places", `{"places":[]}`, 405},
		{"DELETE", "/v3/workload/places", ``, 405},
		{"GET", "/v3/workload/places", `{}`, 400},
		{"GET", "/v3/workload/places?x=1", ``, 400},
	} {
		w := callAPI(h, c.method, c.path, c.body)
		if w.Code != c.code {
			t.Fatalf("%s %s %q: %d %s", c.method, c.path, c.body, w.Code, w.Body)
		}
	}
	if w := callAPI(h, "POST", "/v3/workload/places", ""); w.Header().Get("Allow") != "GET, PUT" {
		t.Fatalf("allow: %q", w.Header().Get("Allow"))
	}
}

func TestPlacesRouteReportsStateFailures(t *testing.T) {
	v, _ := testVault(t)
	for _, c := range []struct {
		err       error
		code      int
		errorCode string
	}{
		{ErrNotEnrolled, 409, "not_enrolled"},
		{errors.New("disk"), 503, "state_unavailable"},
	} {
		h := NewHandler(v, nil, nil).WithPlaces(&fakePlaces{err: c.err})
		for _, method := range []string{"GET", "PUT"} {
			body := ""
			if method == "PUT" {
				body = `{"places":[]}`
			}
			w := callAPI(h, method, "/v3/workload/places", body)
			if w.Code != c.code || !strings.Contains(w.Body.String(), c.errorCode) {
				t.Fatalf("%s %v: %d %s", method, c.err, w.Code, w.Body)
			}
		}
	}
}

func TestPlacesRouteIsAbsentWithoutAService(t *testing.T) {
	v, _ := testVault(t)
	h := NewHandler(v, nil, nil)
	if w := callAPI(h, "GET", "/v3/workload/places", ""); w.Code != 404 {
		t.Fatalf("route without places: %d", w.Code)
	}
	if strings.Contains(callAPI(h, "GET", "/v3/capabilities", "").Body.String(), PlacesCapability) {
		t.Fatal("capability without places")
	}
}
