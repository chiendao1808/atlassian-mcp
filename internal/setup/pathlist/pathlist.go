// Package pathlist compares the folders of a PATH. Rules for such comparisons belong here.
package pathlist

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const onWindows = runtime.GOOS == "windows"

func OnPath(list, dir string) bool {
	return slices.ContainsFunc(filepath.SplitList(list), func(entry string) bool { return SamePathEntry(entry, dir) })
}

func SamePathEntry(entry, dir string) bool {
	clean := func(path string) string {
		path = filepath.Clean(strings.Trim(strings.TrimSpace(path), `"`))
		if onWindows {
			path = strings.ToLower(path)
		}
		return path
	}
	return strings.TrimSpace(entry) != "" && clean(entry) == clean(dir)
}
