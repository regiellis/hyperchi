package studio

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const recoveryDir = ".hyperchi-studio-recovery"

// Private per-edit directories keep the original inode reachable across
// process restarts. Existing descriptors can still write to that inode.
type publication struct {
	p                  *Project
	live, before, next string // slash paths under the project root
}

func (p *Project) preparePublication(rel string, data []byte, expected [sha256.Size]byte) (*publication, error) {
	// Avoid displacing a file already known to conflict.
	current, err := p.readFile(rel)
	if err != nil {
		return nil, err
	}
	if sha256.Sum256(current) != expected {
		return nil, &undoConflict{Changes: map[string]string{rel: undoDiff(current, data)}}
	}
	if err := p.ensureRecovery(); err != nil {
		return nil, err
	}
	dir := recoveryDir + "/" + time.Now().UTC().Format("20060102T150405.000000000Z") + "-" + rand.Text()
	if err := p.root.Mkdir(filepath.FromSlash(dir), 0700); err != nil {
		return nil, err
	}
	before := dir + "/" + rel + "/before"
	pub := &publication{p: p, live: rel, before: before, next: dir + "/" + rel + "/next"}
	// All files beneath this new directory belong to this attempted edit.
	cleanup := func(err error) (*publication, error) {
		return nil, errors.Join(err, p.root.RemoveAll(filepath.FromSlash(dir)))
	}
	if err := p.root.MkdirAll(filepath.Dir(filepath.FromSlash(before)), 0700); err != nil {
		return cleanup(err)
	}
	next, err := p.root.OpenFile(filepath.FromSlash(pub.next), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return cleanup(err)
	}
	_, err = next.Write(data)
	if err = errors.Join(err, next.Close()); err != nil {
		return cleanup(err)
	}
	// Require hard-link support before displacing the live file. The reserved
	// regular destination also keeps a concurrent directory replacement in place.
	// Cross-volume rename fails before anything is displaced.
	if err := p.root.Link(filepath.FromSlash(pub.next), filepath.FromSlash(before)); err != nil {
		return cleanup(fmt.Errorf("studio: recovery needs hard-link support for %s: %w", rel, err))
	}
	return pub, nil
}

func (p *Project) ensureRecovery() error {
	err := p.root.Mkdir(recoveryDir, 0700)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := p.root.Lstat(recoveryDir)
	if err != nil {
		return err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return fmt.Errorf("studio: %s must be a private directory", recoveryDir)
	}
	name := filepath.Join(recoveryDir, ".gitignore")
	f, err := p.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, fs.ErrExist) {
		data, err := p.readFile(recoveryDir + "/.gitignore")
		if err != nil {
			return err
		}
		if !bytes.Equal(data, []byte("*\n")) {
			return fmt.Errorf("studio: expected %s to ignore all recovery files", name)
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString("*\n")
	return errors.Join(err, f.Close())
}

// displace captures the actual destination as a single filesystem operation.
// An atomic save that wins the race before this move is itself captured.
func (u *publication) displace() error {
	if err := u.p.root.Rename(filepath.FromSlash(u.live), filepath.FromSlash(u.before)); err != nil {
		return fmt.Errorf("studio: move %s to same-volume recovery: %w", u.live, err)
	}
	return nil
}

// install links complete content only when the destination is still vacant.
// A competing creation always wins. Restoration uses the same no-clobber rule.
func (u *publication) install(data []byte, expected [sha256.Size]byte) error {
	captured, err := u.p.readFile(u.before)
	if err == nil && sha256.Sum256(captured) != expected {
		err = &undoConflict{saved: u.before, Changes: map[string]string{u.live: undoDiff(captured, data)}}
	}
	if err == nil {
		// Preserve permission changes made between staging and displacement.
		info, statErr := u.p.root.Lstat(filepath.FromSlash(u.before))
		err = statErr
		if err == nil {
			err = u.p.root.Chmod(filepath.FromSlash(u.next), info.Mode().Perm())
		}
	}
	if err == nil {
		err = u.p.root.Link(filepath.FromSlash(u.next), filepath.FromSlash(u.live))
		if err == nil {
			return nil
		}
		if errors.Is(err, fs.ErrExist) {
			return u.concurrentSave(data)
		}
	}
	restore := u.p.root.Link(filepath.FromSlash(u.before), filepath.FromSlash(u.live))
	if errors.Is(restore, fs.ErrExist) {
		return errors.Join(u.concurrentSave(data), err)
	}
	if restore != nil {
		return errors.Join(err, fmt.Errorf("studio: restore %s from %s after the filesystem error: %w", u.live, u.before, restore))
	}
	return err
}

func (u *publication) concurrentSave(data []byte) error {
	detail := "The path was recreated while Studio was writing."
	if current, err := u.p.readFile(u.live); err == nil {
		detail = undoDiff(current, data)
	}
	return &undoConflict{saved: u.before, Changes: map[string]string{u.live: detail + "\nPreserved version: " + u.before}}
}

func (p *Project) replaceFile(rel string, data []byte, expected [sha256.Size]byte) (string, error) {
	u, err := p.preparePublication(rel, data, expected)
	if err != nil {
		return "", err
	}
	if err = u.displace(); err != nil {
		// A network filesystem may report an ambiguous rename outcome.
		// Keep both names so a displaced version is always recoverable.
		return "", fmt.Errorf("%w (recovery entry %s)", err, filepath.Dir(filepath.FromSlash(u.before)))
	}
	if err = u.install(data, expected); err != nil {
		// The staged proposal and captured version both survive the conflict.
		return "", err
	}
	// A failure to unlink the extra name after publication cannot roll back
	// the installed edit. The staging file remains inside its recovery entry.
	_ = p.root.Remove(filepath.FromSlash(u.next))
	return u.before, nil
}
