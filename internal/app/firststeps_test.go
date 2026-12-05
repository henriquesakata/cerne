package app

import (
	"reflect"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0529 crit. 2, 5, 6
// F-0580 crit. 4
func TestFirstSteps(t *testing.T) {
	ev := func(typ string) domain.Event { return domain.Event{Type: typ} }
	tests := []struct {
		name      string
		knowledge bool
		in        []domain.Event
		want      []FirstStep
	}{
		{"no events", false, nil, []FirstStep{{"interview", false}, {"ask", false}, {"approve", false}, {"accept", false}}},
		{"only imported", false, []domain.Event{ev("feature.imported"), ev("decision.imported")}, []FirstStep{{"interview", false}, {"ask", false}, {"approve", false}, {"accept", false}}},
		{"created", false, []domain.Event{ev("feature.created")}, []FirstStep{{"interview", false}, {"ask", true}, {"approve", false}, {"accept", false}}},
		{"created and approved", false, []domain.Event{ev("feature.created"), ev("feature.approved")}, []FirstStep{{"interview", false}, {"ask", true}, {"approve", true}, {"accept", false}}},
		{"accepted", false, []domain.Event{ev("feature.created"), ev("feature.approved"), ev("feature.accepted")}, nil},
		// F-0529: knowledge projects (critérios 2, 5 e 6).
		{"knowledge no events", true, nil, []FirstStep{{"interview", false}, {"note", false}, {"reference", false}}},
		{"knowledge only imported", true, []domain.Event{ev("note.imported"), ev("reference.imported")}, []FirstStep{{"interview", false}, {"note", false}, {"reference", false}}},
		{"knowledge only note", true, []domain.Event{ev("note.created")}, []FirstStep{{"interview", true}, {"note", true}, {"reference", false}}},
		{"knowledge only reference", true, []domain.Event{ev("reference.created")}, []FirstStep{{"interview", true}, {"note", false}, {"reference", true}}},
		{"knowledge both", true, []domain.Event{ev("note.created"), ev("reference.created")}, nil},
		{"knowledge with a feature", true, []domain.Event{ev("feature.created"), ev("feature.approved")}, []FirstStep{{"interview", false}, {"note", false}, {"reference", false}}},
		{"knowledge feature accepted", true, []domain.Event{ev("feature.accepted")}, []FirstStep{{"interview", false}, {"note", false}, {"reference", false}}},
		{"code project: a note ticks only the interview", false, []domain.Event{ev("note.created"), ev("reference.created")}, []FirstStep{{"interview", true}, {"ask", false}, {"approve", false}, {"accept", false}}},
		// F-0580: the interview is done by the first note, decision or reference.
		{"code project decision", false, []domain.Event{ev("decision.created")}, []FirstStep{{"interview", true}, {"ask", false}, {"approve", false}, {"accept", false}}},
		{"code project imported only", false, []domain.Event{ev("note.imported"), ev("decision.imported")}, []FirstStep{{"interview", false}, {"ask", false}, {"approve", false}, {"accept", false}}},
		{"knowledge decision", true, []domain.Event{ev("decision.created")}, []FirstStep{{"interview", true}, {"note", false}, {"reference", false}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FirstSteps(tt.in, tt.knowledge); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("FirstSteps = %v, want %v", got, tt.want)
			}
		})
	}
}
