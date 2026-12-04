package workload

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/amnezia-gpt/agent-firmware/internal/configuration"
)

func placesInput(t *testing.T) *configuration.Input {
	t.Helper()
	p, err := os.ReadFile("../backendprofile/testdata/profile-v4.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := os.ReadFile("../workloadrelease/testdata/manifest-v6.json")
	if err != nil {
		t.Fatal(err)
	}
	input, err := configuration.Parse(bytes.NewReader(p), bytes.NewReader(r))
	if err != nil {
		t.Fatal(err)
	}
	return input
}

func roles(stack Stack) []string {
	var names []string
	for _, spec := range stack.Specs {
		names = append(names, spec.Role)
	}
	return names
}

func TestSelectPlacesKeepsServicesOutsidePlaces(t *testing.T) {
	input := placesInput(t)
	full, err := FromInput(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		places []string
		roles  []string
	}{
		{[]string{"agent", "storage"}, []string{"gateway", "agent", "storage"}},
		{[]string{"storage"}, []string{"gateway", "storage"}},
		{[]string{}, []string{"gateway"}},
	} {
		stack := SelectPlaces(full, input.Release(), test.places)
		if !slices.Equal(roles(stack), test.roles) || !slices.Equal(stack.Places, test.places) {
			t.Fatalf("%v: roles %v places %v", test.places, roles(stack), stack.Places)
		}
		if len(stack.Volumes) != len(full.Volumes) {
			t.Fatal("selection changed the volume set")
		}
	}
	if len(full.Specs) != 3 {
		t.Fatal("selection mutated the source stack")
	}
}

func TestRecoveryAfterThePlaceOfAnUnfinishedCreateWasDeselected(t *testing.T) {
	input := placesInput(t)
	full, err := FromInput(input)
	if err != nil {
		t.Fatal(err)
	}
	e := fake()
	j := &memoryJournal{}
	agent, _ := specFor(full, "agent")
	op := operation{Version: 1, ID: strings.Repeat("2", 32), Generation: full.Generation, Entries: []entry{{SpecRole: "agent", Name: agent.Name, Action: "create"}}}
	if err := save(j, &op); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Create(context.Background(), agent, op.ID); err != nil {
		t.Fatal(err)
	}
	result, err := Apply(context.Background(), e, j, SelectPlaces(full, input.Release(), []string{"storage"}))
	if err != nil || !result.Recovered {
		t.Fatalf("recovery: %+v %v", result, err)
	}
	if _, present := e.states[agent.Name]; present {
		t.Fatal("the unfinished container of a deselected place survived recovery")
	}
}

func TestRecoveryOfARetirementAfterThePlaceWasSelectedAgain(t *testing.T) {
	input := placesInput(t)
	full, err := FromInput(input)
	if err != nil {
		t.Fatal(err)
	}
	e := fake()
	j := &memoryJournal{}
	if _, err := Apply(context.Background(), e, j, full); err != nil {
		t.Fatal(err)
	}
	agent, _ := specFor(full, "agent")
	old := e.states[agent.Name]
	op := operation{Version: 1, ID: strings.Repeat("3", 32), Generation: full.Generation, Entries: []entry{{SpecRole: "agent", Name: agent.Name, Action: "retire", Old: old}}}
	if err := save(j, &op); err != nil {
		t.Fatal(err)
	}
	if err := e.Mutate(context.Background(), old, "policy", "no"); err != nil {
		t.Fatal(err)
	}
	if err := e.Mutate(context.Background(), e.states[agent.Name], "stop", ""); err != nil {
		t.Fatal(err)
	}
	result, err := Apply(context.Background(), e, j, full)
	current := e.states[agent.Name]
	if err != nil || !result.Recovered || current.ID != old.ID || !current.Running || current.Policy != old.Policy {
		t.Fatalf("recovery: %+v %+v %v", result, current, err)
	}
}
