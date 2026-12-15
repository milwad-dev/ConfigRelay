package main

import "math/bits"

func percent(passed, total int) int {
	if total == 0 {
		return 0
	}
	return (100*passed + total/2) / total
}

type sourceStat struct {
	Found, Checked, Passed, Score int
}

// Each GUI check accepts up to 64 sources. One bit per source keeps origin
// tracking bounded even when several large subscriptions share every link.
type sourceScores struct {
	owners map[string]uint64
	stats  []sourceStat
}

func newSourceScores(n int) *sourceScores {
	return &sourceScores{make(map[string]uint64), make([]sourceStat, n)}
}

func (s *sourceScores) add(index int, key string) {
	if s == nil {
		return
	}
	bit := uint64(1) << index
	if s.owners[key]&bit == 0 {
		s.owners[key] |= bit
		s.stats[index].Found++
	}
}

// Called by the serialized check progress callback, once per tested link.
func (s *sourceScores) record(r *result) []int {
	var owners []int
	for mask := s.owners[linkKey(r.link)]; mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros64(mask)
		stat := &s.stats[i]
		stat.Checked++
		if r.passed {
			stat.Passed++
		}
		stat.Score = percent(stat.Passed, stat.Checked)
		owners = append(owners, i)
	}

	return owners
}
