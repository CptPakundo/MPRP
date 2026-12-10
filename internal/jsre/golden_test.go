package jsre

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

type goldenFile struct {
	Pool []string `json:"pool"`
	Regs []struct {
		Pattern string `json:"pattern"`
		Flags   string `json:"flags"`
		File    string `json:"file"`
		Results map[string]struct {
			M     [][]json.RawMessage `json:"m"`
			Rep   string              `json:"rep"`
			Split []*string           `json:"split"`
		} `json:"results"`
	} `json:"regs"`
}

// recorded gives, for one recorded pattern and string, the matches in the form the recording has (index in UTF-16
// units, groups with nil for one that did not take part) and the result of replacing with "<$&|$1|$2|$`|$'>".
func recorded(re *Regexp, s string) (matches [][]interface{}, replaced string) {
	ngroups := re.re.NumSubexp() - len(re.tails)
	for _, m := range re.FindAll(s) {
		groups := []interface{}{}
		for g := 0; g <= ngroups; g++ {
			if m.Has(g) {
				groups = append(groups, m.Str(g))
			} else {
				groups = append(groups, nil)
			}
		}
		matches = append(matches, []interface{}{float64(len(utf16.Encode([]rune(m.s[:m.loc[0]])))), groups})
	}
	replaced = re.Replace(s, func(m *Match) string {
		group := func(n int) string {
			if n > ngroups {
				return "$" + strconv.Itoa(n)
			}
			return m.Str(n)
		}
		return "<" + m.Str(0) + "|" + group(1) + "|" + group(2) + "|" + m.s[:m.loc[0]] + "|" + m.s[m.loc[1]:] + ">"
	})
	return
}

// Every recorded pattern that Go's regexp (with this package's translation) can run must behave exactly like
// JavaScript's own RegExp. The patterns Compile refuses (a lookahead or lookbehind of another shape) are the ones
// the program writes in another way; core's replay tests check what it makes of file names with them.
func TestAgainstJavaScript(t *testing.T) {
	f, err := os.Open("testdata/golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := gzip.NewReader(f)
	var g goldenFile
	if err := json.NewDecoder(zr).Decode(&g); err != nil {
		t.Fatal(err)
	}
	checked, skipped := 0, 0
	for _, r := range g.Regs {
		re, err := Compile(r.Pattern, r.Flags)
		if err != nil {
			// only the eight rewritten patterns may be refused: each has a lookaround of a shape
			// Compile does not run
			if !strings.Contains(r.Pattern, "(?!") && !strings.Contains(r.Pattern, "(?=[A-Za-z0-9]*") {
				t.Errorf("/%s/%s: %v", r.Pattern, r.Flags, err)
			}
			skipped++
			continue
		}
		for idx, s := range g.Pool {
			want, has := r.Results[strconv.Itoa(idx)]
			got, rep := recorded(re, s)
			if !has {
				if len(got) != 0 {
					t.Errorf("/%s/%s on %q: Go matched, JS did not", r.Pattern, r.Flags, s)
				}
				continue
			}
			var wantM [][]interface{}
			for _, wm := range want.M {
				var idxv float64
				var groups []interface{}
				_ = json.Unmarshal(wm[0], &idxv)
				_ = json.Unmarshal(wm[1], &groups)
				wantM = append(wantM, []interface{}{idxv, groups})
			}
			if len(got) != 0 || len(wantM) != 0 {
				if !reflect.DeepEqual(got, wantM) {
					t.Errorf("/%s/%s on %q:\n go: %v\n js: %v", r.Pattern, r.Flags, s, got, wantM)
					continue
				}
			}
			if rep != want.Rep {
				t.Errorf("/%s/%s replace on %q:\n go: %q\n js: %q", r.Pattern, r.Flags, s, rep, want.Rep)
			}
			// Split is checked for patterns without groups (the program splits only on those)
			if re.re.NumSubexp() == 0 && re.behind == nil {
				noG := MustCompile(r.Pattern, strings.ReplaceAll(r.Flags, "g", ""))
				var wsp []string
				for _, p := range want.Split {
					if p == nil {
						wsp = append(wsp, "")
					} else {
						wsp = append(wsp, *p)
					}
				}
				if sp := noG.Split(s); fmt.Sprint(sp) != fmt.Sprint(wsp) {
					t.Errorf("/%s/%s split on %q:\n go: %q\n js: %q", r.Pattern, r.Flags, s, sp, wsp)
				}
			}
			checked++
		}
	}
	if skipped != 8 {
		t.Errorf("%d patterns were left to the program's tests, want the 8 rewritten ones", skipped)
	}
	t.Logf("%d pattern/string pairs compared, %d patterns left to the program's tests", checked, skipped)
}
