package app

import (
	"errors"
	"strings"

	"github.com/henriquesakata/cerne/internal/store"
)

// A refusal or a failure of a promotion (F-0767) is a sentence of the command
// and, for the screen, which writes its own in the viewer's language, a code
// and its values.

// PromoteFailure is why a row was not promoted. Refusals are the reasons when
// the code is "refused".
type PromoteFailure struct {
	Code     string            `json:"code,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
	Refusals []PromoteRefusal  `json:"refusals,omitempty"`
}

// PromoteError is a failure of a row: it reads as err and carries its code.
type PromoteError struct {
	PromoteFailure
	err error
}

func (e *PromoteError) Error() string { return e.err.Error() }

func (e *PromoteError) Unwrap() error { return e.err }

func failed(code string, values map[string]string, err error) error {
	return &PromoteError{PromoteFailure{Code: code, Values: values}, err}
}

// PromoteCode is the code and values of an error that stops a whole table; ""
// for one the screen has no sentence for.
func PromoteCode(err error, to string) (string, map[string]string) {
	for code, sentinel := range map[string]error{"no_such_base": ErrNoSuchBase, "base_unread": ErrBaseUnread, "as_invalid": ErrPromoteAs} {
		if errors.Is(err, sentinel) {
			return code, map[string]string{"base": to}
		}
	}
	return "", nil
}

// refValues are the values that name ref: the base's name today, or its
// address when no linked base has it.
func refValues(projDir string, ref store.BaseRef, values map[string]string) map[string]string {
	if name := BaseName(projDir, ref); name != "" {
		values["to"] = name + ":" + ref.ID
	} else {
		values["to"] = strings.TrimSpace(ref.ID)
		values["backend"] = ref.Backend
	}
	return values
}
