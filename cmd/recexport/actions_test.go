package main

import (
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/SorrowXXX/r6-rec-reverse/format"
)

// TestActionRow decodes a Y11S4 player block and checks the enriched actions.csv row.
func TestActionRow(t *testing.T) {
	blob := make([]byte, 726)
	binary.LittleEndian.PutUint32(blob, 0x1DA01F18)
	put := func(off int, v uint32) { binary.LittleEndian.PutUint32(blob[4+off:], v) }
	put(72, 1)   // category: throw
	put(84, 3)   // phase: release
	put(68, 544) // Razorbloom Shell
	put(652, 2)  // reload: partial
	put(140, 2)  // Y11S4 swap 2 -> put_away (1 in Y11S3 convention)
	put(176, 3)  // rappel: moving
	put(100, 2)  // observation: active
	put(64, 213) // pickup: Defuser
	a, ok := format.DecodePlayerActions(blob)
	if !ok {
		t.Fatal("Y11S4 block rejected")
	}
	want := []string{"P3", "throw", "release", "544", "Razorbloom Shell", "partial", "put_away", "moving", "active", "213", "Defuser"}
	if got := actionRow("P3", a); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	put(72, 9) // unmapped category and phase: the game's numbers
	put(84, 8)
	put(68, 999) // unnamed item
	put(652, 0)
	put(140, 0)
	put(176, 9) // not on rappel -> ""
	put(100, 0)
	put(64, 0)
	a, _ = format.DecodePlayerActions(blob)
	want2 := []string{"P3", "9", "8", "999", "", "", "", "", "", "", ""}
	if got := actionRow("P3", a); !reflect.DeepEqual(got, want2) {
		t.Fatalf("got %v, want %v", got, want2)
	}

	wantIdle := []string{"P1", "none", "", "", "", "", "", "", "", "", ""}
	if got := actionRow("P1", format.PlayerActions{}); !reflect.DeepEqual(got, wantIdle) {
		t.Fatalf("idle: got %v, want %v", got, wantIdle)
	}
}
