package logs

import "sort"

// Store keeps the operations shown on screen, newest first, deduplicated by
// ID. A refresh merges the newest page instead of replacing the list, so
// older pages already loaded stay visible.
type Store struct {
	ops []Operation
}

// Operations returns the stored operations, newest first. The slice must not
// be modified.
func (s *Store) Operations() []Operation { return s.ops }

// Len returns the number of stored operations.
func (s *Store) Len() int { return len(s.ops) }

// Reset drops every operation, e.g. when filters change.
func (s *Store) Reset() { s.ops = nil }

// MergeHead merges the first (newest) page of a query.
//
// The page is authoritative for the time window it covers: an operation
// stored in that window but absent from the page no longer matches the query
// (for example its state changed while an errors-only filter is active) and
// is removed. When complete is true the page holds every matching operation,
// so the window extends to the beginning of time.
func (s *Store) MergeHead(page []Operation, complete bool) {
	inPage := make(map[string]bool, len(page))
	for _, op := range page {
		inPage[op.ID] = true
	}

	kept := s.ops[:0:0]
	switch {
	case complete:
		// Nothing outside the page matches the query.
	case len(page) == 0:
		kept = append(kept, s.ops...)
	default:
		oldest := page[0].CreatedAt
		for _, op := range page[1:] {
			if op.CreatedAt.Before(oldest) {
				oldest = op.CreatedAt
			}
		}
		for _, op := range s.ops {
			// Keep operations older than the window. Same-timestamp rows may
			// have been cut off by the page limit, so they are kept too.
			if !op.CreatedAt.After(oldest) && !inPage[op.ID] {
				kept = append(kept, op)
			}
		}
	}

	s.ops = kept
	s.upsert(page)
}

// Append adds an older page loaded with a cursor.
func (s *Store) Append(page []Operation) { s.upsert(page) }

func (s *Store) upsert(page []Operation) {
	index := make(map[string]int, len(s.ops))
	for i, op := range s.ops {
		index[op.ID] = i
	}
	for _, op := range page {
		if i, ok := index[op.ID]; ok {
			s.ops[i] = op
			continue
		}
		index[op.ID] = len(s.ops)
		s.ops = append(s.ops, op)
	}
	sort.SliceStable(s.ops, func(i, j int) bool {
		a, b := s.ops[i], s.ops[j]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return a.ID > b.ID
	})
}
