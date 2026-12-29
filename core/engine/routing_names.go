package engine

import "fmt"

type duplicateNamePolicy bool

const (
	rejectDuplicate duplicateNamePolicy = false
	numberDuplicate duplicateNamePolicy = true
)

// Only imports add a suffix. Editing a named item must keep its identity.
func (policy duplicateNamePolicy) resolve(base string, taken func(string) bool) (string, bool) {
	if base == "" || !taken(base) {
		return base, true
	}
	if policy == rejectDuplicate {
		return "", false
	}
	for n := 2; ; n++ {
		name := fmt.Sprintf("%s %d", base, n)
		if !taken(name) {
			return name, true
		}
	}
}
