package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// problem is one reason a creation is refused and the option that solves it,
// empty when the reason has none of its own.
type problem struct {
	option string
	err    error
}

// refusalList is every problem of one refused creation, in the order found
// (F-0775): an agent fixes all of them in one run.
type refusalList []problem

func (l *refusalList) add(option string, err error) {
	// The same bad value given twice is one problem.
	if err == nil || slices.ContainsFunc(*l, func(r problem) bool { return r.err.Error() == err.Error() }) {
		return
	}
	*l = append(*l, problem{option, err})
}

// err is nil, the only refusal as it came (today's message and value), or the list.
func (l refusalList) err() error {
	switch len(l) {
	case 0:
		return nil
	case 1:
		return l[0].err
	}
	return l
}

func (l refusalList) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d problems, nothing was created. Fix them all in one run:", len(l))
	for _, r := range l {
		line := r.err.Error()
		if r.option != "" && !strings.Contains(line, r.option) {
			line = r.option + ": " + line
		}
		b.WriteString("\n- " + strings.ReplaceAll(line, "\n", "\n  "))
	}
	return b.String()
}

// Unwrap keeps errors.Is and errors.As answering for every refusal inside.
func (l refusalList) Unwrap() []error {
	errs := make([]error, len(l))
	for i, r := range l {
		errs[i] = r.err
	}
	return errs
}

// Refused is the refusals a command found on its own as one error.
func Refused(refused []error) error {
	var l refusalList
	for _, err := range refused {
		l.add("", err)
	}
	return l.err()
}

// Refusals is the problems inside err, err itself when it is a single one. The
// first is what a creation refused before it listed them all: a caller that
// picks a path or a status by the kind of refusal looks at that one.
func Refusals(err error) []error {
	var l refusalList
	if errors.As(err, &l) {
		return l.Unwrap()
	}
	return []error{err}
}
