// Package route picks which data service instance handles a key.
//
// Discord routes "all requests for the same channel ... to the same instance"
// with consistent hashing. This uses rendezvous hashing, a simple form of
// consistent hashing: each instance gets a score for the key and the highest
// score wins. When an instance is removed, only the keys it owned move.
package route

import "hash/fnv"

// Pick returns the index of the instance (of n) that owns key.
func Pick(key string, instances []string) int {
	best, bestScore := 0, uint64(0)
	for i, inst := range instances {
		h := fnv.New64a()
		h.Write([]byte(inst))
		h.Write([]byte{0})
		h.Write([]byte(key))
		if s := mix(h.Sum64()); i == 0 || s > bestScore {
			best, bestScore = i, s
		}
	}
	return best
}

// mix spreads FNV's output so close inputs get unrelated scores (splitmix64).
func mix(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ x>>31
}
