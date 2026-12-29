package engine

import (
	"slices"
	"testing"
)

func TestServerSelectionOrder(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	first, err := e.AddServers(AddServers{NewGroup: "First", Text: trojanLink("a.example", "A") + "\n" + trojanLink("b.example", "B")})
	if err != nil || len(first.IDs) != 2 {
		t.Fatalf("first group: %v", err)
	}
	second, err := e.AddServers(AddServers{NewGroup: "Second", Text: trojanLink("c.example", "C")})
	if err != nil || len(second.IDs) != 1 {
		t.Fatalf("second group: %v", err)
	}
	a, b, c := first.IDs[0], first.IDs[1], second.IDs[0]
	for _, test := range []struct {
		name     string
		query    ServersQuery
		listed   []string
		measured []string
	}{
		{"all", ServersQuery{}, []string{a, b, c}, []string{a, b, c}},
		{"one group", ServersQuery{GroupID: first.Group.ID}, []string{a, b}, []string{a, b}},
		{"absent", ServersQuery{GroupID: "absent"}, nil, nil},
		{"unknown IDs", ServersQuery{IDs: []string{"absent"}}, nil, nil},
		{"explicit IDs", ServersQuery{GroupID: first.Group.ID, IDs: []string{c, "absent", b, b, a, c}}, []string{a, b, c}, []string{c, b, a}},
	} {
		t.Run(test.name, func(t *testing.T) {
			servers, err := e.Servers(test.query)
			if err != nil {
				t.Fatal(err)
			}
			var listed []string
			for _, server := range servers {
				listed = append(listed, server.ID)
			}
			if !slices.Equal(listed, test.listed) {
				t.Fatalf("listing: %v, want %v", listed, test.listed)
			}
			targets, err := e.testServersOf(test.query)
			if err != nil {
				t.Fatal(err)
			}
			var measured []string
			for _, target := range targets {
				measured = append(measured, target.Tag)
			}
			if !slices.Equal(measured, test.measured) {
				t.Fatalf("measurements: %v, want %v", measured, test.measured)
			}
			groups, err := e.queryGroups(test.query)
			if err != nil {
				t.Fatal(err)
			}
			var grouped []string
			for _, group := range []string{first.Group.ID, second.Group.ID} {
				grouped = append(grouped, groups[group]...)
			}
			slices.Sort(grouped)
			wanted := slices.Sorted(slices.Values(test.listed))
			if !slices.Equal(grouped, wanted) {
				t.Fatalf("grouped: %v, want %v", grouped, test.listed)
			}
		})
	}
}
