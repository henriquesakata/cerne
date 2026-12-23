package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0718 crit. 4, 7: each idea of the list carries the research that informs
// it, newest first, [] when none; one that does not read is left out.
func TestIdeasAPIResearch(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "")
	var ids []string
	for _, title := range []string{"testada", "descartada", "sem pesquisa"} {
		i, err := app.CreateIdea(repoDir, projDir, title, "", nil, nil, "", false)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, i.ID)
	}
	if _, err := app.DropIdea(repoDir, projDir, ids[1], "não deu"); err != nil {
		t.Fatal(err)
	}
	for n, day := range []int{2, 9} {
		q := store.Research{ID: []string{"Q-0001", "Q-0002"}[n], Title: "pergunta", Informs: ids[:2], CreatedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC)}
		if err := store.SaveResearch(repoDir, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "entities", "research", "Q-0003.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Ideas []struct {
			ID       string           `json:"id"`
			Research []store.Research `json:"research"`
		} `json:"ideas"`
	}
	doJSON(t, h, http.MethodGet, "/api/ideas?state=all", "", &list)
	if len(list.Ideas) != 3 {
		t.Fatalf("ideas = %+v", list.Ideas)
	}
	for _, it := range list.Ideas {
		if it.Research == nil {
			t.Fatalf("%s research must be [] not null", it.ID)
		}
		if it.ID == ids[2] {
			if len(it.Research) != 0 {
				t.Fatalf("%s research = %+v, want none", it.ID, it.Research)
			}
		} else if len(it.Research) != 2 || it.Research[0].ID != "Q-0002" || it.Research[1].ID != "Q-0001" {
			t.Fatalf("%s research = %+v, want Q-0002, Q-0001", it.ID, it.Research)
		}
	}
}
