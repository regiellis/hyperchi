package studio

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Close releases the directory handle that confines project operations.
func (p *Project) Close() error { return p.root.Close() }

// walkFiles visits only ordinary files and never descends into a directory link.
// fs.WalkDir follows a symlink supplied as its starting point, so check it first.
func (p *Project) walkFiles(dir string, visit func(string, fs.DirEntry) error) error {
	info, err := p.root.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return fs.WalkDir(p.root.FS(), dir, func(name string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return visit(name, d)
	})
}

// openRegular refuses terminal links and special files. The directory handle
// confines parent components even when a different process replaces a link.
func openRegular(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("studio: %s is not a regular file", name)
	}
	f, err := root.OpenFile(name, os.O_RDONLY|nonblockingOpen, 0)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err == nil && (!opened.Mode().IsRegular() || !os.SameFile(info, opened)) {
		err = fmt.Errorf("studio: %s changed while opening", name)
	}
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func (p *Project) readFile(rel string) ([]byte, error) {
	name, err := filepath.Localize(rel)
	if err != nil {
		return nil, err
	}
	f, err := openRegular(p.root, name)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	return data, errors.Join(err, f.Close())
}

type fileChange struct{ before, after []byte }

// applyChanges rolls back earlier replacements if a subsequent file conflicts
// or a write fails. The returned names reflect any files still changed, so
// Undo remains accurate even if the filesystem also rejects a rollback.
func (p *Project) applyChanges(changes map[string]fileChange) (map[string]string, error) {
	applied := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		change := changes[name]
		saved, err := p.replaceFile(name, change.after, sha256.Sum256(change.before))
		if err == nil {
			applied[name] = saved
			continue
		}
		remaining := make(map[string]string)
		for done, before := range applied {
			prior := changes[done]
			if _, rollback := p.replaceFile(done, prior.before, sha256.Sum256(prior.after)); rollback != nil {
				remaining[done] = before
				err = errors.Join(err, fmt.Errorf("studio: could not roll back %s: %w", done, rollback))
			}
		}
		return remaining, err
	}
	return applied, nil
}
