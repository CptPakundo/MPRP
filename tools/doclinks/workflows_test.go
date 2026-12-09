package doclinks

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	ciPathRe     = regexp.MustCompile(`tools/ci/([\w.-]+)`)
	actionRe     = regexp.MustCompile(`\.github/actions/([\w-]+)`)
	goRunRe      = regexp.MustCompile(`\./tools/(\w+)`)
	directRunRe  = regexp.MustCompile(`(?:^|[\s"(])\./tools/ci/([\w-]+\.sh)`)
	hereRe       = regexp.MustCompile(`\$here/([\w.-]+)`)
	dirnameRe    = regexp.MustCompile(`\$\(dirname "\$0"\)/([\w.-]+)`)
	psScriptRe   = regexp.MustCompile(`\$PSScriptRoot '([^']+)'`)
	pathsStartRe = regexp.MustCompile(`^\s*paths:\s*(.*)$`)
	quotedRe     = regexp.MustCompile(`'([^']+)'|"([^"]+)"`)
	blockItemRe  = regexp.MustCompile(`^\s*-\s*['"]?([^'"\s]+)['"]?\s*$`)
)

const (
	pathsNone = iota
	pathsInline
	pathsBlock
)

// TestWorkflowsFindTheirScripts checks that every script and folder the CI files name exists, so that a rename or a
// move that misses one fails here and not in a CI run (or in a release run). It reads the files line by line (the
// standard library has no YAML parser):
//   - in .github/workflows and .github/actions: every tools/ci/<file>, .github/actions/<name> and ./tools/<name>
//     (go run) exists, and every entry of a `paths:` list (the canary's pull request trigger) exists;
//   - in tools/ci: every sibling call ($here/x, "$(dirname "$0")/x", $PSScriptRoot 'x') and every tools/ci/x exists;
//   - every script a workflow or action runs directly (./tools/ci/x.sh) has the executable bit in the git index (a
//     Windows checkout has none to read). Skipped, with a note, when git or the repository's index is not there.
//
// A mention in a comment counts: it must stay true too.
func TestWorkflowsFindTheirScripts(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil
	}
	check := func(file string, line int, rel string) {
		t.Helper()
		checked++
		if !exists(rel) {
			t.Errorf("%s:%d names %s, which does not exist", file, line, rel)
		}
	}
	trim := func(name string) string { return strings.TrimRight(name, ".-") }
	read := func(rel string) []string {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	}
	list := func(dir string, keep func(name string) bool) []string {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			if !e.IsDir() && keep(e.Name()) {
				out = append(out, dir+"/"+e.Name())
			}
		}
		return out
	}

	// Workflows and composite actions.
	files := list(".github/workflows", func(n string) bool { return strings.HasSuffix(n, ".yml") })
	actions, err := os.ReadDir(filepath.Join(root, ".github", "actions"))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range actions {
		if a.IsDir() {
			files = append(files, ".github/actions/"+a.Name()+"/action.yml")
		}
	}
	if len(files) < 5 {
		t.Fatalf("found only %d workflow and action files; is the test looking in the right place?", len(files))
	}
	direct := map[string]string{} // script -> first place that runs it directly
	for _, f := range files {
		paths := pathsNone
		for i, line := range read(f) {
			n := i + 1
			for _, m := range ciPathRe.FindAllStringSubmatch(line, -1) {
				check(f, n, "tools/ci/"+trim(m[1]))
			}
			for _, m := range actionRe.FindAllStringSubmatch(line, -1) {
				check(f, n, ".github/actions/"+m[1]+"/action.yml")
			}
			for _, m := range goRunRe.FindAllStringSubmatch(line, -1) {
				check(f, n, "tools/"+m[1])
			}
			for _, m := range directRunRe.FindAllStringSubmatch(line, -1) {
				if _, ok := direct[m[1]]; !ok {
					direct[m[1]] = f + ":" + strconv.Itoa(n)
				}
			}
			// A paths: list, inline ([...], possibly over several lines) or as block items.
			if m := pathsStartRe.FindStringSubmatch(line); m != nil {
				paths = pathsBlock
				if strings.TrimSpace(m[1]) != "" {
					paths = pathsInline
					line = m[1]
				} else {
					continue
				}
			}
			switch paths {
			case pathsInline:
				for _, q := range quotedRe.FindAllStringSubmatch(line, -1) {
					checkPath(check, f, n, q[1]+q[2])
				}
				if strings.Contains(line, "]") {
					paths = pathsNone
				}
			case pathsBlock:
				if m := blockItemRe.FindStringSubmatch(line); m != nil {
					checkPath(check, f, n, m[1])
				} else {
					paths = pathsNone
				}
			}
		}
	}

	// The CI scripts' own references.
	for _, f := range list("tools/ci", func(n string) bool { return true }) {
		for i, line := range read(f) {
			n := i + 1
			for _, m := range ciPathRe.FindAllStringSubmatch(line, -1) {
				check(f, n, "tools/ci/"+trim(m[1]))
			}
			for _, re := range []*regexp.Regexp{hereRe, dirnameRe, psScriptRe} {
				for _, m := range re.FindAllStringSubmatch(line, -1) {
					if strings.HasPrefix(m[1], ".") { // "$(dirname "$0")/../.." is the repository root
						continue
					}
					check(f, n, "tools/ci/"+trim(m[1]))
				}
			}
		}
	}
	t.Logf("%d references checked", checked)

	// The executable bit, from the git index.
	out, err := exec.Command("git", "-C", root, "ls-files", "-s", "--", "tools/ci").Output()
	if err != nil || len(out) == 0 {
		t.Logf("executable bits not checked: git index not readable (%v)", err)
		return
	}
	modes := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if tab := strings.IndexByte(l, '\t'); tab > 0 && len(l) >= 6 {
			modes[strings.TrimSpace(l[tab+1:])] = l[:6]
		}
	}
	for script, where := range direct {
		if mode, ok := modes["tools/ci/"+script]; ok && mode != "100755" {
			t.Errorf("%s runs tools/ci/%s directly, but its mode in the git index is %s, not 100755 (git update-index --chmod=+x)", where, script, mode)
		}
	}
	t.Logf("%d directly run scripts checked for the executable bit", len(direct))
}

// checkPath checks one entry of a paths: list; entries with a wildcard are patterns, not files.
func checkPath(check func(file string, line int, rel string), file string, line int, entry string) {
	if strings.ContainsAny(entry, "*?[{!") {
		return
	}
	check(file, line, entry)
}
