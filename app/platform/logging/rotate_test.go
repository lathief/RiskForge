package logging

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// logFiles lists the names of the *.log files in dir, sorted.
func logFiles(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*.log"))
	require.NoError(t, err)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, filepath.Base(m))
	}
	sort.Strings(names)
	return names
}

func TestARotatingFileMovesTheOldFilesUpAndDropsTheOldest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "activity.log")
	r, err := openRotating(path, 20, 2)
	require.NoError(t, err)
	defer r.Close()

	// Each line is 10 bytes, so two lines fill a file.
	for i := 1; i <= 7; i++ {
		_, err := r.Write([]byte(fmt.Sprintf("line-%04d\n", i)))
		require.NoError(t, err)
	}

	assert.Equal(t, []string{"activity.1.log", "activity.2.log", "activity.log"}, logFiles(t, dir),
		"the active file and two backups, nothing else")
	assert.Equal(t, "line-0007\n", readFile(t, path))
	assert.Equal(t, "line-0005\nline-0006\n", readFile(t, filepath.Join(dir, "activity.1.log")), "1 is the newest backup")
	assert.Equal(t, "line-0003\nline-0004\n", readFile(t, filepath.Join(dir, "activity.2.log")))
}

func TestARotatingFileNeverSplitsALine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "error.log")
	r, err := openRotating(path, 50, 3)
	require.NoError(t, err)
	defer r.Close()

	for i := 0; i < 40; i++ {
		_, err := r.Write([]byte(strings.Repeat("x", 7+i%11) + "\n"))
		require.NoError(t, err)
	}
	for _, name := range logFiles(t, dir) {
		content := readFile(t, filepath.Join(dir, name))
		assert.True(t, content == "" || strings.HasSuffix(content, "\n"), "%s ends with a whole line", name)
		assert.LessOrEqual(t, len(content), 50, "%s stays within the limit", name)
	}
}

func TestALineLongerThanTheLimitIsWrittenWholeIntoAnEmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "query.log")
	r, err := openRotating(path, 10, 1)
	require.NoError(t, err)
	defer r.Close()

	long := strings.Repeat("y", 100) + "\n"
	_, err = r.Write([]byte(long))
	require.NoError(t, err)
	assert.Equal(t, long, readFile(t, path), "the first line is not refused or cut")

	_, err = r.Write([]byte("next\n"))
	require.NoError(t, err)
	assert.Equal(t, "next\n", readFile(t, path))
	assert.Equal(t, long, readFile(t, filepath.Join(dir, "query.1.log")))
}

func TestAFileThatIsAlreadyTooBigIsRotatedByTheFirstWrite(t *testing.T) {
	// The situation of a development machine that has run for weeks before rotation existed.
	dir := t.TempDir()
	path := filepath.Join(dir, "query.log")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("old line\n", 100)), 0o640))

	r, err := openRotating(path, 200, 1)
	require.NoError(t, err)
	defer r.Close()
	_, err = r.Write([]byte("new line\n"))
	require.NoError(t, err)

	assert.Equal(t, "new line\n", readFile(t, path))
	assert.Equal(t, 900, len(readFile(t, filepath.Join(dir, "query.1.log"))), "the old content is kept as a backup")
}

func TestWithoutBackupsAFullFileIsDeleted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lifetime.log")
	r, err := openRotating(path, 20, 0)
	require.NoError(t, err)
	defer r.Close()

	for i := 1; i <= 5; i++ {
		_, err := r.Write([]byte(fmt.Sprintf("line-%04d\n", i)))
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"lifetime.log"}, logFiles(t, dir))
	assert.Equal(t, "line-0005\n", readFile(t, path))
}

func TestWithALimitOfZeroTheFileIsNotRotated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "activity.log")
	r, err := openRotating(path, 0, 3)
	require.NoError(t, err)
	defer r.Close()

	for i := 0; i < 100; i++ {
		_, err := r.Write([]byte(strings.Repeat("z", 100) + "\n"))
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"activity.log"}, logFiles(t, dir))
	assert.Equal(t, 100*101, len(readFile(t, path)))
}

func TestAFailedRotationKeepsWritingAndTriesAgainLater(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "error.log")
	// A non-empty directory where the backup should go: removing or replacing it fails.
	blocker := filepath.Join(dir, "error.1.log")
	require.NoError(t, os.MkdirAll(blocker, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(blocker, "keep"), []byte("x"), 0o640))

	r, err := openRotating(path, 20, 1)
	require.NoError(t, err)
	defer r.Close()

	for i := 1; i <= 4; i++ {
		_, err := r.Write([]byte(fmt.Sprintf("line-%04d\n", i)))
		require.NoError(t, err, "a log line is never lost because the rotation failed")
	}
	assert.Equal(t, "line-0001\nline-0002\nline-0003\nline-0004\n", readFile(t, path),
		"the file keeps growing instead of dropping lines")

	// Once the obstacle is gone, the next rotation (one limit further on) succeeds.
	require.NoError(t, os.RemoveAll(blocker))
	for i := 5; i <= 12; i++ {
		_, err := r.Write([]byte(fmt.Sprintf("line-%04d\n", i)))
		require.NoError(t, err)
	}
	_, statErr := os.Stat(blocker)
	assert.NoError(t, statErr, "a backup exists again")
	assert.True(t, strings.HasSuffix(readFile(t, path), "line-0012\n"))
}

func TestWritingAfterCloseFails(t *testing.T) {
	r, err := openRotating(filepath.Join(t.TempDir(), "x.log"), 100, 1)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	require.NoError(t, r.Close(), "closing twice is fine")
	_, err = r.Write([]byte("late\n"))
	assert.ErrorIs(t, err, os.ErrClosed)
}

// The Logger writes through the rotating files: many goroutines, a small limit, and every file
// that remains holds only whole JSON lines, within the limit plus the one line that tipped it.
func TestTheLoggerKeepsEveryTypeBoundedAndEveryLineWhole(t *testing.T) {
	dir := t.TempDir()
	l, err := New(Config{AppName: "RiskForge", Dir: dir, MaxFileBytes: 4096, MaxBackups: 2})
	require.NoError(t, err)

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				l.Activity(ActivityEntry{HTTPCode: 200, Path: "/api/v1/products"})
				l.Lifetime("tick", "x")
			}
		}()
	}
	wg.Wait()
	require.NoError(t, l.Close())

	names := logFiles(t, dir)
	for _, n := range names {
		assert.Regexp(t, `^(activity|error|lifetime|query)(\.[12])?\.log$`, n, "no more than two backups per type")
	}
	var total int
	for _, n := range names {
		sc := bufio.NewScanner(strings.NewReader(readFile(t, filepath.Join(dir, n))))
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		var size int
		for sc.Scan() {
			var m map[string]any
			require.NoError(t, json.Unmarshal(sc.Bytes(), &m), "%s holds only whole JSON lines", n)
			size += len(sc.Bytes()) + 1
			total++
		}
		assert.LessOrEqual(t, size, 4096, "%s within the limit", n)
	}
	assert.Greater(t, total, 0)
	assert.Contains(t, names, "activity.1.log", "the volume was enough to rotate")
}
