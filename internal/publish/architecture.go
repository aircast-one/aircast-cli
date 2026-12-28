package publish

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

const (
	archAny       = "all"
	archARM64     = "arm64"
	archARMHF     = "armhf"
	elfHeaderLen  = 20
	elfMachineAt  = 18
	elf32         = 1
	elf64         = 2
	elfARM        = 40
	elfARM64      = 183
	ownArchFolder = "put 64-bit programs in arm64/ and 32-bit ones in armhf/"
)

var (
	elfMagic      = []byte("\x7fELF")
	architectures = []string{archARM64, archARMHF}
)

func builtFor(head []byte) string {
	if len(head) < elfHeaderLen {
		return ""
	}
	switch machine := binary.LittleEndian.Uint16(head[elfMachineAt:]); {
	case head[4] == elf64 && machine == elfARM64:
		return archARM64
	case head[4] == elf32 && machine == elfARM:
		return archARMHF
	}
	return ""
}

func architectureFolder(name string) (folder, rest string) {
	folder, rest, nested := strings.Cut(name, "/")
	if nested && slices.Contains(architectures, folder) {
		return folder, rest
	}
	return "", name
}

func architecturesOf(names []string, head func(name string) []byte) ([]string, Problems) {
	var problems Problems
	var shared []string
	found := map[string]bool{}
	for _, name := range names {
		folder, _ := architectureFolder(name)
		if folder != "" {
			found[folder] = true
		}
		start := head(name)
		if !bytes.HasPrefix(start, elfMagic) {
			continue
		}
		arch := builtFor(start)
		switch {
		case arch == "":
			problems = append(problems, name+" isn't built for the drone: build it for ARM Linux, 64-bit (arm64) or 32-bit (armhf)")
			continue
		case folder == "":
			shared = append(shared, name)
		case folder != arch:
			problems = append(problems, fmt.Sprintf("%s is built for %s: %s", name, arch, ownArchFolder))
		}
		found[arch] = true
	}
	if len(found) > 1 {
		for _, name := range shared {
			problems = append(problems, fmt.Sprintf("%s runs on one kind of drone only: %s", name, ownArchFolder))
		}
	}
	if len(found) == 0 {
		return []string{archAny}, problems
	}
	return slices.Sorted(maps.Keys(found)), problems
}

func filesFor(arch string, names []string) (map[string]string, Problems) {
	files := make(map[string]string, len(names))
	var problems Problems
	for _, name := range names {
		folder, rest := architectureFolder(name)
		if folder != "" && folder != arch {
			continue
		}
		if files[rest] != "" {
			problems = append(problems, fmt.Sprintf("%s and %s have the same name on the drone", files[rest], name))
		}
		files[rest] = name
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		for folder := path.Dir(name); folder != "."; folder = path.Dir(folder) {
			if files[folder] != "" {
				problems = append(problems, fmt.Sprintf("%s and the folder of %s have the same name on the drone", files[folder], files[name]))
			}
		}
	}
	return files, problems
}
