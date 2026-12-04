package configuration

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"

	"github.com/amnezia-gpt/agent-firmware/internal/host"
	"github.com/amnezia-gpt/agent-firmware/internal/strictjson"
	"github.com/amnezia-gpt/agent-firmware/internal/workloadrelease"
)

// MaxPlaces bounds a stored selection, unknown codes included.
const MaxPlaces = 16

const placesRecord = host.PlacesRecord

// PlaceSelection is the server's choice of places for one enrollment. The
// firmware treats every code as an opaque label from the workload release.
type PlaceSelection struct {
	// Codes are sorted and unique. They may name places the current release
	// does not declare; those are kept and ignored.
	Codes []string
	// Stored is false for an enrollment that predates places: every service runs.
	Stored bool
}

// Effective returns the selected places the release declares, sorted.
func (p PlaceSelection) Effective(release workloadrelease.Release) []string {
	declared := release.Places()
	if !p.Stored {
		return declared
	}
	effective := []string{}
	for _, code := range p.Codes {
		if slices.Contains(declared, code) {
			effective = append(effective, code)
		}
	}
	return effective
}

// Ignored returns the selected codes the release does not declare.
func (p PlaceSelection) Ignored(release workloadrelease.Release) []string {
	declared := release.Places()
	ignored := []string{}
	for _, code := range p.Codes {
		if !slices.Contains(declared, code) {
			ignored = append(ignored, code)
		}
	}
	return ignored
}

// Selected returns the stored codes, or every declared place without a record.
func (p PlaceSelection) Selected(release workloadrelease.Release) []string {
	if !p.Stored {
		return release.Places()
	}
	return slices.Clone(p.Codes)
}

type placesRecordFields struct {
	Version int      `json:"schema_version"`
	Places  []string `json:"places"`
}

func normalizePlaces(codes []string) ([]string, bool) {
	sorted := slices.Clone(codes)
	if sorted == nil {
		sorted = []string{}
	}
	slices.Sort(sorted)
	if len(sorted) > MaxPlaces || len(slices.Compact(slices.Clone(sorted))) != len(sorted) {
		return nil, false
	}
	for _, code := range sorted {
		if !workloadrelease.ValidPlace(code) {
			return nil, false
		}
	}
	return sorted, true
}

func encodePlaces(codes []string) []byte {
	data, _ := json.Marshal(placesRecordFields{Version: 1, Places: codes})
	return data
}

func readPlaces(dir *os.Root) (PlaceSelection, error) {
	data, err := readRecord(dir, placesRecord)
	if errors.Is(err, ErrMissing) {
		return PlaceSelection{}, nil
	}
	if err != nil {
		return PlaceSelection{}, err
	}
	fields, ok := strictjson.Object(data, "schema_version", "places")
	var record placesRecordFields
	if !ok || string(bytes.TrimSpace(fields["schema_version"])) != "1" ||
		bytes.Equal(bytes.TrimSpace(fields["places"]), []byte("null")) || json.Unmarshal(data, &record) != nil {
		return PlaceSelection{}, ErrCorrupt
	}
	codes, valid := normalizePlaces(record.Places)
	if !valid || !slices.Equal(codes, record.Places) {
		return PlaceSelection{}, ErrCorrupt
	}
	return PlaceSelection{Codes: codes, Stored: true}, nil
}

// placesWriter serializes selection writers inside the service. Only serve
// writes a selection after enrollment; it never takes the configuration
// writer lock, which a convergence cycle holds for minutes.
var placesWriter sync.Mutex

// openPlaces opens the current enrollment directory for a selection read or
// write. A write into a directory that removal renames or deletes meanwhile
// is discarded with that directory.
func (s Store) openPlaces() (*os.Root, error) {
	root, err := s.root(false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := checkDecommission(root); err != nil {
		return nil, err
	}
	if removal, err := loadRemoval(root); err != nil {
		return nil, err
	} else if removal != nil {
		return nil, ErrRemovalPending
	}
	dir, err := enrollmentRoot(root, host.EnrollmentDir)
	if err != nil {
		return nil, err
	}
	if _, err := dir.Lstat(enrollmentState); err != nil {
		dir.Close()
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrMissing
		}
		return nil, ErrRead
	}
	return dir, nil
}

// ReadPlaces returns the selection of the current enrollment without opening
// its keys.
func (s Store) ReadPlaces() (PlaceSelection, error) {
	dir, err := s.openPlaces()
	if err != nil {
		return PlaceSelection{}, err
	}
	defer dir.Close()
	return readPlaces(dir)
}

// SetPlaces stores the server's selection for the current enrollment. It
// reports whether the stored selection changed.
func (s Store) SetPlaces(codes []string) (bool, error) {
	normalized, ok := normalizePlaces(codes)
	if !ok {
		return false, ErrInvalid
	}
	placesWriter.Lock()
	defer placesWriter.Unlock()
	dir, err := s.openPlaces()
	if err != nil {
		return false, err
	}
	defer dir.Close()
	current, err := readPlaces(dir)
	if err != nil && !errors.Is(err, ErrCorrupt) {
		return false, err
	}
	if err == nil && current.Stored && slices.Equal(current.Codes, normalized) {
		return false, nil
	}
	if err := s.atomic(dir, placesRecord, encodePlaces(normalized)); err != nil {
		return false, err
	}
	return true, nil
}
