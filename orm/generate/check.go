package generate

import (
	"io/fs"
	"path/filepath"
	"sort"
)

func goFiles(root string) ([]string, error) {
	var result []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(path) == ".go" {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			result = append(result, rel)
		}
		return nil
	})
	sort.Strings(result)
	return result, err
}
