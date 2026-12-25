package route

import (
	"fmt"
	"testing"
)

func names(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("instance-%d", i)
	}
	return out
}

func TestSameKeySameInstance(t *testing.T) {
	inst := names(8)
	for k := range 100 {
		key := fmt.Sprint("channel-", k)
		if Pick(key, inst) != Pick(key, names(8)) {
			t.Fatalf("%s moved between calls", key)
		}
	}
}

func TestSpreadsKeys(t *testing.T) {
	inst := names(8)
	count := make([]int, len(inst))
	for k := range 8000 {
		count[Pick(fmt.Sprint("channel-", k), inst)]++
	}
	for i, c := range count {
		if c < 800 || c > 1200 { // 1000 expected each
			t.Errorf("instance %d got %d of 8000 keys", i, c)
		}
	}
}

// Removing one of 8 instances should move only that instance's keys (~1/8),
// not reshuffle everything as hash % n would.
func TestRemovingAnInstanceMovesOnlyItsKeys(t *testing.T) {
	before, after := names(8), names(7) // instance-7 removed
	moved := 0
	for k := range 8000 {
		key := fmt.Sprint("channel-", k)
		b, a := Pick(key, before), Pick(key, after)
		if b != 7 && before[b] != after[a] {
			t.Fatalf("%s moved from %s to %s though its instance is still there", key, before[b], after[a])
		}
		if b == 7 {
			moved++
		}
	}
	if moved < 800 || moved > 1200 {
		t.Errorf("moved %d of 8000 keys, want about 1000", moved)
	}
}
