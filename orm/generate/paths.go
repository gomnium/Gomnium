package generate

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// checkTargets keeps generated ownership separate from authored sources. Ent may
// replace its output files; refusing authored/symlinked targets prevents data loss.
func checkTargets(o Options) error {
	for _, path := range []string{o.Output, o.SchemaTarget, o.EntTarget, o.Source} {
		if path != "" {
			if err := checkPath(path); err != nil {
				return err
			}
		}
	}

	for _, dir := range []string{o.SchemaTarget, o.EntTarget} {
		err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("orm generate: refusing symlink %s", path)
			}
			if !entry.IsDir() && strings.HasSuffix(path, ".go") {
				if !entry.Type().IsRegular() {
					return fmt.Errorf("orm generate: output is not a regular file: %s", path)
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if !bytes.HasPrefix(data, []byte("// Code generated")) {
					return fmt.Errorf("orm generate: authored Go source in generated target %s", path)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func checkPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for current := abs; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("orm generate: refusing symlink %s", current)
		}
		if current == filepath.Dir(current) {
			return nil
		}
	}
}
