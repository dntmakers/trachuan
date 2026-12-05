package sourcechange

import (
	"bytes"
	"fmt"
	"os/exec"
	"reflect"
	"regexp"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/intake"
	"danny.vn/trachuan/internal/knowledge"
)

const limit = 500

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

func Check(dir, base, head string) error {
	mergeBase, err := git(dir, "merge-base", base, head)
	if err != nil {
		return err
	}
	base = strings.TrimSpace(string(mergeBase))
	paths, err := git(dir, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--name-only", "-z", base, head, "--", "sources/")
	if err != nil {
		return err
	}
	pattern := regexp.MustCompile(`^sources/([a-z]{2})-(knowledge|reports)\.yaml$`)
	totals := map[string]int{}
	for _, path := range bytes.Split(paths, []byte{0}) {
		match := pattern.FindStringSubmatch(string(path))
		if match == nil {
			continue
		}
		var before []byte
		before, err = fileAt(dir, base, string(path))
		if err != nil {
			return err
		}
		var after []byte
		after, err = fileAt(dir, head, string(path))
		if err != nil {
			return err
		}
		var n int
		n, err = count(match[1], match[2], before, after)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		totals[match[2]] += n
	}
	for _, kind := range []string{"knowledge", "reports"} {
		if totals[kind] > limit {
			return fmt.Errorf("%s: %d changed entries exceeds limit %d", kind, totals[kind], limit)
		}
	}
	return nil
}

func fileAt(dir, rev, path string) ([]byte, error) {
	out, err := git(dir, "ls-tree", "--name-only", "-z", rev, "--", path)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return git(dir, "show", rev+":"+path)
}

func count(country, kind string, before, after []byte) (int, error) {
	if kind == "reports" {
		a, err := intake.Parse(country, before)
		if err != nil {
			return 0, err
		}
		b, err := intake.Parse(country, after)
		if err != nil {
			return 0, err
		}
		old := map[[2]string]intake.Record{}
		for _, r := range a.Records {
			old[[2]string{r.Origin, r.OriginID}] = r
		}
		n := 0
		for _, r := range b.Records {
			key := [2]string{r.Origin, r.OriginID}
			v, ok := old[key]
			if !ok || v != r {
				n++
			}
			delete(old, key)
		}
		return n + len(old), nil
	}
	a, err := knowledge.Parse(country, before)
	if err != nil {
		return 0, err
	}
	b, err := knowledge.Parse(country, after)
	if err != nil {
		return 0, err
	}
	old := entries(a)
	n := 0
	for id, item := range entries(b) {
		v, ok := old[id]
		if !ok || !reflect.DeepEqual(v, item) {
			n++
		}
		delete(old, id)
	}
	return n + len(old), nil
}

func entries(f knowledge.File) map[string]any {
	out := map[string]any{}
	for _, d := range f.Decisions {
		d.Position = 0
		out[d.ID] = d
	}
	for _, c := range f.Claims {
		c.Position = 0
		out[c.ID] = c
	}
	for _, c := range f.ControlLawLinks {
		c.Position = 0
		out[c.ID] = c
	}
	return out
}
