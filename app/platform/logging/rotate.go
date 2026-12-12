package logging

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// rotatingFile is an append-only log file that keeps its size bounded (REL-07).
//
// When a write would take the file past maxBytes, the file is renamed to <name>.1.log, the
// previous <name>.1.log to <name>.2.log, and so on; the oldest of the backups is deleted, and a
// new file is started. The numbered files keep the .log extension so that tools and tests that
// read "*.log" also see the history. With backups == 0 the full file is simply deleted.
//
// A line is never split: a rotation happens between two writes, and a single line longer than
// maxBytes is written whole into an empty file. maxBytes <= 0 turns rotation off.
//
// A file shared with another process (two Compose stacks mount the same storage/logs in
// development) still works: the other process keeps writing to the file it has open, which is
// then a backup, until it rotates or restarts. Nothing is lost, and nothing is split.
type rotatingFile struct {
	path     string
	maxBytes int64
	backups  int

	mu sync.Mutex
	f  *os.File
	// size is the length of the open file, including what it held when it was opened.
	size int64
	// limit is the size at which the next rotation is tried. It equals maxBytes, and moves up by
	// maxBytes after a failed rotation, so that a directory that cannot be renamed in is retried
	// once per maxBytes of output and not on every line.
	limit  int64
	failed bool
}

func openRotating(path string, maxBytes int64, backups int) (*rotatingFile, error) {
	r := &rotatingFile{path: path, maxBytes: maxBytes, backups: backups, limit: maxBytes}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotatingFile) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	r.f, r.size = f, info.Size()
	return nil
}

// backupName returns the path of backup n: activity.log, 1 gives activity.1.log.
func (r *rotatingFile) backupName(n int) string {
	return fmt.Sprintf("%s.%d.log", strings.TrimSuffix(r.path, ".log"), n)
}

// Write appends p, rotating first when p would not fit.
func (r *rotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return 0, os.ErrClosed
	}
	if r.maxBytes > 0 && r.size > 0 && r.size+int64(len(p)) > r.limit {
		r.rotate()
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// rotate moves the files up by one. On failure it keeps writing to the current file: losing a
// log line to a full disk is worse than a file that grows past its limit for a while.
func (r *rotatingFile) rotate() {
	if err := r.f.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "logging: close %s before rotation: %v\n", r.path, err)
	}
	err := r.shift()
	// Reopen in every case: after a success it creates the new file, after a failure it
	// appends to the file that could not be moved.
	if openErr := r.open(); openErr != nil {
		// Nothing can be written now; the next Write reports the closed file.
		r.f = nil
		fmt.Fprintf(os.Stderr, "logging: reopen %s after rotation: %v\n", r.path, openErr)
		return
	}
	if err != nil {
		r.limit = r.size + r.maxBytes
		if !r.failed {
			fmt.Fprintf(os.Stderr, "logging: cannot rotate %s, it keeps growing: %v\n", r.path, err)
			r.failed = true
		}
		return
	}
	r.limit, r.failed = r.maxBytes, false
}

func (r *rotatingFile) shift() error {
	if r.backups <= 0 {
		return os.Remove(r.path)
	}
	if err := os.Remove(r.backupName(r.backups)); err != nil && !os.IsNotExist(err) {
		return err
	}
	for n := r.backups - 1; n >= 1; n-- {
		if err := os.Rename(r.backupName(n), r.backupName(n+1)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Rename(r.path, r.backupName(1))
}

// Close closes the open file; later writes fail with os.ErrClosed.
func (r *rotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
