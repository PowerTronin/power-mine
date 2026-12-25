package minecraft

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LaunchLogs records the state before Java starts so a previous session's
// failure cannot be attributed to the next launch.
type LaunchLogs struct {
	gameDir string
	reports map[string]time.Time
	path    string
	before  os.FileInfo
	end     []byte
}

func TrackLaunchLogs(gameDir string) LaunchLogs {
	path := filepath.Join(gameDir, "logs", "latest.log")
	log := LaunchLogs{gameDir: gameDir, path: path, reports: reportTimes(gameDir)}
	file, info := log.open()
	if file != nil {
		defer file.Close()
		log.before = info
		log.end = logEnd(file, info.Size())
	}
	return log
}

func (log LaunchLogs) open() (*os.File, os.FileInfo) {
	info, err := os.Lstat(log.path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	file, err := os.OpenInRoot(log.gameDir, filepath.Join("logs", "latest.log"))
	if err != nil {
		return nil, nil
	}
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, nil
	}
	return file, info
}

func logEnd(file *os.File, size int64) []byte {
	n := min(256, size)
	data := make([]byte, n)
	if _, err := file.ReadAt(data, size-n); err != nil {
		return nil
	}
	return data
}

func (log LaunchLogs) latestErrors() LaunchDiagnostics {
	var result LaunchDiagnostics
	file, info := log.open()
	if file == nil {
		return result
	}
	defer file.Close()
	start := max(0, info.Size()-diagnosticLogBytes)
	if old := log.before; old != nil && os.SameFile(old, info) {
		if info.Size() == old.Size() && info.ModTime().Equal(old.ModTime()) {
			return result
		}
		// If Java truncated and rewrote the same file, read the new content
		// from the beginning even when it grew past the previous size.
		if info.Size() > old.Size() && bytes.Equal(log.end, logEnd(file, old.Size())) {
			start = max(start, old.Size())
		}
	}
	data, err := io.ReadAll(io.NewSectionReader(file, start, info.Size()-start))
	if err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			result.Observe(line)
		}
	}
	return result
}

const diagnosticLogBytes = 64 * 1024

// Crash reports put the cause near the top, often before a long list of mods.
// Only read the newest changed report, and never follow a report symlink.
func reportTimes(gameDir string) map[string]time.Time {
	times := make(map[string]time.Time)
	for _, dir := range []string{"crash-reports", "."} {
		entries, _ := os.ReadDir(filepath.Join(gameDir, dir))
		for _, entry := range entries {
			name := entry.Name()
			if dir == "." {
				if !strings.HasPrefix(name, "hs_err_pid") || !strings.HasSuffix(name, ".log") {
					continue
				}
			} else if !strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, "-server.txt") {
				continue
			}
			if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
				times[filepath.Join(dir, name)] = info.ModTime()
			}
		}
	}
	return times
}

func (log LaunchLogs) Diagnostics() LaunchDiagnostics {
	result := log.latestErrors()
	var newest string
	var modified time.Time
	for path, when := range reportTimes(log.gameDir) {
		if !when.Equal(log.reports[path]) && when.After(modified) {
			newest, modified = path, when
		}
	}
	if newest == "" {
		return result
	}
	file, err := os.OpenInRoot(log.gameDir, newest)
	if err != nil {
		return result
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, diagnosticLogBytes))
	if err != nil {
		return result
	}
	var report LaunchDiagnostics
	for line := range strings.SplitSeq(string(data), "\n") {
		report.Observe(line)
	}
	if report.problem != noProblem {
		report.Merge(result)
		report.fatal = true
		return report
	}
	return result
}
