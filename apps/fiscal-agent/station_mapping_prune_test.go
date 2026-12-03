package main

import (
	"reflect"
	"sort"
	"testing"
)

func TestPruneStationPrintersToKnown(t *testing.T) {
	live := []printStationRow{
		{ID: "kitchen"},
		{ID: " bar "},
	}
	maps := map[string]string{
		"kitchen": "tcp:10.0.0.1:9100",
		" bar ":   "winspool:EPSON",
		"0485448b-c9a9-4a08-b9fe-331adda47119": "tcp:192.168.1.213:9100",
		"":      "tcp:1.1.1.1:9100",
		"ghost": "",
	}
	kept, removed := pruneStationPrintersToKnown(maps, live)
	if len(kept) != 2 {
		t.Fatalf("kept=%v", kept)
	}
	if kept["kitchen"] != "tcp:10.0.0.1:9100" || kept["bar"] != "winspool:EPSON" {
		t.Fatalf("kept values=%v", kept)
	}
	sort.Strings(removed)
	wantRemoved := []string{"0485448b-c9a9-4a08-b9fe-331adda47119"}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Fatalf("removed=%v want %v", removed, wantRemoved)
	}
}

func TestPruneStationPrintersToKnownEmptyLiveClearsAll(t *testing.T) {
	kept, removed := pruneStationPrintersToKnown(
		map[string]string{"stale": "tcp:10.0.0.9:9100"},
		nil,
	)
	if kept != nil {
		t.Fatalf("expected nil kept, got %v", kept)
	}
	if len(removed) != 1 || removed[0] != "stale" {
		t.Fatalf("removed=%v", removed)
	}
}
