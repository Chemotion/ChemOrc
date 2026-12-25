package patchfeed

import (
	"fmt"
	"slices"
	"strings"
)

// Requires names only a patch's direct requirements; Closure works out
// the rest of the chain and the order to apply it in.

// CycleError is a loop in Requires (or Supersedes): the ids along it.
type CycleError struct {
	Kind string // "requires" or "supersedes"
	IDs  []string
}

func (e *CycleError) Error() string {
	return fmt.Sprintf("the %s form a loop: %s", e.Kind, strings.Join(e.IDs, " -> "))
}

// edges gives the ids an entry points to.
type edges func(e *Entry) []string

func requiresOf(e *Entry) []string {
	out := make([]string, 0, len(e.Requires))
	for _, r := range e.Requires {
		out = append(out, r.ID)
	}
	return out
}

func supersedesOf(e *Entry) []string { return e.Supersedes }

// findCycle returns a loop reachable from start along next, nil when there
// is none. Unknown ids end a path.
func (idx *Index) findCycle(start string, next edges) []string {
	const (
		unseen = iota
		onPath
		done
	)
	state := map[string]int{}
	var path []string
	var visit func(id string) []string
	visit = func(id string) []string {
		switch state[id] {
		case onPath:
			for i, p := range path {
				if p == id {
					return append(append([]string{}, path[i:]...), id)
				}
			}
		case done:
			return nil
		}
		e := idx.Lookup(id)
		if e == nil {
			return nil
		}
		state[id] = onPath
		path = append(path, id)
		targets := append([]string{}, next(e)...)
		slices.Sort(targets)
		for _, t := range targets {
			if c := visit(t); c != nil {
				return c
			}
		}
		path = path[:len(path)-1]
		state[id] = done
		return nil
	}
	return visit(start)
}

// Closure is id and every patch it requires, directly or through others,
// in apply order: each patch after the patches it requires; where the
// order is otherwise open, by id. A requirement is followed to the patch
// that takes its place now on an ELN of version eln, "" for any
// (Replacement). An unknown id or a loop is an
// error.
func (idx *Index) Closure(id, eln string) ([]*Entry, error) {
	if idx.Lookup(id) == nil {
		return nil, fmt.Errorf("%s is not in the patch index", id)
	}
	if c := idx.findCycle(id, func(e *Entry) []string { return idx.resolvedRequires(e, eln) }); c != nil {
		return nil, &CycleError{Kind: "requires", IDs: c}
	}
	members := map[string]bool{}
	var collect func(id string) error
	collect = func(id string) error {
		if members[id] {
			return nil
		}
		e := idx.Lookup(id)
		if e == nil {
			return fmt.Errorf("%s is required but not in the patch index", id)
		}
		members[id] = true
		for _, r := range idx.resolvedRequires(e, eln) {
			if err := collect(r); err != nil {
				return err
			}
		}
		return nil
	}
	if err := collect(id); err != nil {
		return nil, err
	}
	// Kahn's algorithm, always taking the smallest id that is ready.
	pending := map[string]int{}
	dependants := map[string][]string{}
	for m := range members {
		reqs := idx.resolvedRequires(idx.Lookup(m), eln)
		pending[m] = len(reqs)
		for _, r := range reqs {
			dependants[r] = append(dependants[r], m)
		}
	}
	var ready, order []string
	for m, n := range pending {
		if n == 0 {
			ready = append(ready, m)
		}
	}
	for len(ready) > 0 {
		slices.Sort(ready)
		next := ready[0]
		ready = ready[1:]
		order = append(order, next)
		for _, d := range dependants[next] {
			if pending[d]--; pending[d] == 0 {
				ready = append(ready, d)
			}
		}
	}
	out := make([]*Entry, 0, len(order))
	for _, m := range order {
		out = append(out, idx.Lookup(m))
	}
	return out, nil
}

// resolvedRequires are the ids e requires, each followed to its current
// replacement on an ELN of version eln, without duplicates.
func (idx *Index) resolvedRequires(e *Entry, eln string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range e.Requires {
		id := idx.Replacement(r.ID, eln)
		if id == e.ID || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// RequiredVersion is the minimum version of required that e names, 0
// when e does not require it directly.
func (e *Entry) RequiredVersion(required string) int {
	for _, r := range e.Requires {
		if r.ID == required {
			return r.Version
		}
	}
	return 0
}
