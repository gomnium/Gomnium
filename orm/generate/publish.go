package generate

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

type fileState struct {
	Data []byte
	Mode fs.FileMode
}

func artifactNames[M ~map[string]V, V any](m M) []string {
	names := make([]string, 0, len(m))
	for path := range m {
		names = append(names, path)
	}
	slices.Sort(names)
	return names
}
func ownedArtifacts(o Options) (map[string]fileState, error) {
	result := map[string]fileState{}
	paths := []string{o.Output}
	for _, dir := range []string{o.SchemaTarget, o.EntTarget} {
		files, err := goFiles(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, rel := range files {
			paths = append(paths, filepath.Join(dir, rel))
		}
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("orm generate: output is not a regular file: %s", path)
		}
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !bytes.HasPrefix(data, []byte("// Code generated")) {
			return nil, fmt.Errorf("orm generate: refusing authored output %s", path)
		}
		info, err = os.Stat(path)
		if err != nil {
			return nil, err
		}
		result[path] = fileState{data, info.Mode().Perm()}
	}
	return result, nil
}

type replacement struct {
	path, next, backup string
	hadOld             bool
}

// publish uses same-directory temporary files for atomic individual replacements.
// A multi-directory set is not a filesystem transaction: callers must quiesce
// readers and run one generator at a time. Ordinary errors restore the old set.
func publish(want artifactSet, old map[string]fileState, rename func(string, string) error) (err error) {
	union := map[string]bool{}
	for p := range want {
		union[p] = true
	}
	for p := range old {
		union[p] = true
	}
	var plan []replacement
	var dirs []string
	keepRecovery := false
	defer func() {
		for _, r := range plan {
			_ = os.Remove(r.next)
			if !keepRecovery {
				_ = os.Remove(r.backup)
			}
		}
		for i := len(dirs) - 1; i >= 0; i-- {
			_ = os.Remove(dirs[i])
		}
	}()
	// Prepare every new file and backup before the first visible replacement.
	for _, path := range artifactNames(union) {
		if previous, ok := old[path]; ok {
			if next, keep := want[path]; keep && bytes.Equal(previous.Data, next) {
				continue
			}
		}
		if err = checkPath(path); err != nil {
			return err
		}
		if err = makeParents(filepath.Dir(path), &dirs); err != nil {
			return err
		}
		r := replacement{path: path}
		plan = append(plan, r)
		item := &plan[len(plan)-1]
		if previous, ok := old[path]; ok {
			item.hadOld = true
			item.backup, err = tempFile(filepath.Dir(path), previous.Data, previous.Mode)
			if err != nil {
				return err
			}
		}
		if next, ok := want[path]; ok {
			item.next, err = tempFile(filepath.Dir(path), next, 0644)
			if err != nil {
				return err
			}
		}
	}
	applied := 0
	for i, r := range plan {
		// Reject changes made since staging; do not overwrite concurrent owner edits.
		if err = unchanged(r.path, old); err == nil {
			if r.next != "" {
				err = rename(r.next, r.path)
			} else {
				err = os.Remove(r.path)
			}
		}
		if err == nil {
			applied = i + 1
			continue
		}
		var rollback error
		for j := applied - 1; j >= 0; j-- {
			prior := plan[j]
			var e error
			if prior.hadOld {
				e = rename(prior.backup, prior.path)
			} else {
				e = os.Remove(prior.path)
			}
			if e != nil {
				keepRecovery = true
				rollback = errors.Join(rollback, fmt.Errorf("restore %s from %s: %w", prior.path, prior.backup, e))
			}
		}
		return errors.Join(fmt.Errorf("orm generate: publication failed: %w", err), rollback)
	}
	return nil
}
func unchanged(path string, old map[string]fileState) error {
	if err := checkPath(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if _, exists := old[path]; !exists {
			return nil
		}
		return fmt.Errorf("orm generate: output changed during generation: %s", path)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("orm generate: output is not a regular file: %s", path)
	}
	previous, exists := old[path]
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !exists || !bytes.Equal(data, previous.Data) || info.Mode().Perm() != previous.Mode {
		return fmt.Errorf("orm generate: output changed during generation: %s", path)
	}
	return nil
}
func makeParents(dir string, created *[]string) error {
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("orm generate: invalid output directory %s", dir)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := makeParents(filepath.Dir(dir), created); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	*created = append(*created, dir)
	return nil
}
func tempFile(dir string, data []byte, mode fs.FileMode) (path string, err error) {
	f, err := os.CreateTemp(dir, ".orm-publish-")
	if err != nil {
		return "", err
	}
	path = f.Name()
	defer func() {
		_ = f.Close()
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if err = f.Chmod(mode); err != nil {
		return path, err
	}
	if _, err = f.Write(data); err != nil {
		return path, err
	}
	err = f.Close()
	return path, err
}
