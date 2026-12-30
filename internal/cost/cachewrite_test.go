package cost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// split1h rewrites a synthetic line's usage to say n of its cache write was
// written for one hour.
func split1h(line string, n string) string {
	return strings.Replace(line, `"cache_creation_input_tokens"`, `"cache_creation":{"ephemeral_1h_input_tokens":`+n+`},"cache_creation_input_tokens"`, 1)
}

// F-0776 crit. 4: a transcript that splits the cache write is weighed at both
// rates; one that does not, at the model's single (5-minute) one.
func TestCacheWriteOfOneHourIsWeighedApart(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", domain.StateImplemented)
	bindAt(t, in.CacheDir, "s1", "", "F-0001", at(0))
	writeLines(t, in.Roots[0], "-tmp-p/s1.jsonl",
		split1h(tmsg{ts: at(1), id: "a", req: "1", c: cc(0, 1000, 0, 0)}.line("s1"), "600"),
		tmsg{ts: at(2), id: "b", req: "2", c: cc(0, 1000, 0, 0)}.line("s1"))
	r := compute(t, in, "F-0001")
	if r.Counters.CacheCreation != 2000 || r.Counters.CacheCreation1h != 600 {
		t.Fatalf("counters = %+v", r.Counters)
	}
	r.Price(pricer())
	if r.Weighted != 1400*1.25+600*2 {
		t.Fatalf("weighted = %v", r.Weighted)
	}
	p := filepath.Join(t.TempDir(), "u.jsonl")
	raw := split1h(tmsg{ts: at(1), id: "a", req: "1", c: cc(0, 1000, 0, 0)}.line("s1"), "600")
	if err := os.WriteFile(p, []byte(raw+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if u, err := ReadUsage(p); err != nil || u.CacheCreation1h != 600 {
		t.Fatalf("ReadUsage = %+v, %v", u, err)
	}
}

// F-0776 crit. 6: an anchor stamped before the split still takes the roles and
// efforts read from transcripts that carry it.
func TestOldAnchorTakesPartsWithoutTheOneHourSplit(t *testing.T) {
	long := Counters{CacheCreation: 10, CacheCreation1h: 10}
	a := share{Counters: Counters{CacheCreation: 10}, ByRole: map[string]Counters{"other": {CacheCreation: 10}}}
	roles, ok := mergeRoles(a, long, Counters{})
	if !ok || roles["critic"] != (Counters{CacheCreation: 10}) {
		t.Fatalf("roles = %+v, %v", roles, ok)
	}
	if long.like(a.Counters) != a.Counters {
		t.Fatalf("like = %+v", long.like(a.Counters))
	}
}
