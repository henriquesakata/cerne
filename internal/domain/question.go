package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// A note, a decision and a runbook keep the questions they answer (F-0742,
// F-0750), in the words of who asks: the search reads them with the title's
// weight.

// QuestionsMax caps the questions of an entity; each is one line of at most
// GistMax runes.
const QuestionsMax = 5

var (
	// ErrEmptyQuestion is a question with nothing but whitespace.
	ErrEmptyQuestion = errors.New("empty question")
	// ErrQuestionTooLong is a question past GistMax runes.
	ErrQuestionTooLong = errors.New("question too long")
	// ErrTooManyQuestions is a list past QuestionsMax.
	ErrTooManyQuestions = errors.New("too many questions")
)

// DedupeQuestions drops the questions repeated whatever the case, keeping the
// order.
func DedupeQuestions(in []string) []string {
	var out []string
	for _, q := range in {
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, q) }) {
			out = append(out, q)
		}
	}
	return out
}

// NormalizeQuestions makes each question one line, drops the repeated ones and
// refuses an empty or too long one and a sixth.
func NormalizeQuestions(in []string) ([]string, error) {
	var out []string
	for _, raw := range in {
		q := strings.Join(strings.Fields(raw), " ")
		if q == "" {
			return nil, ErrEmptyQuestion
		}
		if n := utf8.RuneCountInString(q); n > GistMax {
			return nil, fmt.Errorf("%w: %d runes, the cap is %d", ErrQuestionTooLong, n, GistMax)
		}
		out = append(out, q)
	}
	if out = DedupeQuestions(out); len(out) > QuestionsMax {
		return nil, fmt.Errorf("%w: %d, the cap is %d", ErrTooManyQuestions, len(out), QuestionsMax)
	}
	return out, nil
}
