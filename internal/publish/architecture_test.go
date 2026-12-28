package publish

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func program(class, machine byte) string {
	head := make([]byte, 64)
	copy(head, "\x7fELF")
	head[4], head[18] = class, machine
	return string(head)
}

func TestAZipSaysWhichDronesItRunsOn(t *testing.T) {
	arm64, armhf, pc := program(2, 183), program(1, 40), program(2, 62)
	for name, c := range map[string]struct {
		files   map[string]string
		want    string
		problem string
	}{
		"no programs":                {map[string]string{"main.py": "print(1)"}, "all", ""},
		"64-bit only":                {map[string]string{"hello": arm64}, "arm64", ""},
		"32-bit only":                {map[string]string{"hello": armhf}, "armhf", ""},
		"both":                       {map[string]string{"main.py": "", "arm64/hello": arm64, "armhf/hello": armhf}, "arm64 armhf", ""},
		"both without folders":       {map[string]string{"a": arm64, "b": armhf}, "", "a runs on one kind of drone only"},
		"a shared 64-bit library":    {map[string]string{"lib.so": arm64, "arm64/hello": arm64, "armhf/hello": armhf}, "", "lib.so runs on one kind of drone only"},
		"64-bit in the 32-bit place": {map[string]string{"armhf/hello": arm64}, "", "armhf/hello is built for arm64"},
		"for a PC":                   {map[string]string{"arm64/hello": pc}, "", "arm64/hello isn't built for the drone"},
		"cut short":                  {map[string]string{"hello": "\x7fELF"}, "", "hello isn't built for the drone"},
	} {
		t.Run(name, func(t *testing.T) {
			got, problems := architecturesOf(slices.Sorted(maps.Keys(c.files)), func(name string) []byte { return []byte(c.files[name]) })
			if c.problem != "" {
				if !strings.Contains(problems.Error(), c.problem) {
					t.Fatalf("said %q, want %q", problems, c.problem)
				}
				return
			}
			if len(problems) > 0 || strings.Join(got, " ") != c.want {
				t.Fatalf("got %v and %q, want %s", got, problems, c.want)
			}
		})
	}
}

func TestEachDroneGetsTheSharedFilesAndItsOwn(t *testing.T) {
	names := []string{"arm64/bin/hello", "armhf/bin/hello", "extension.json"}
	for arch, want := range map[string]map[string]string{
		"arm64": {"bin/hello": "arm64/bin/hello", "extension.json": "extension.json"},
		"armhf": {"bin/hello": "armhf/bin/hello", "extension.json": "extension.json"},
	} {
		if got, problems := filesFor(arch, names); !maps.Equal(got, want) || len(problems) > 0 {
			t.Errorf("%s gets %v and %q, want %v", arch, got, problems, want)
		}
	}
	for _, clash := range [][]string{{"arm64/hello", "hello"}, {"arm64/bin/hello", "bin"}, {"arm64/bin", "bin/hello"}} {
		if _, problems := filesFor("arm64", clash); len(problems) != 1 {
			t.Errorf("%v: said %q", clash, problems)
		}
	}
}
