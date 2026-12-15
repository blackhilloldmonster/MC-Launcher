// Package proc starts the Minecraft child process with its own process group,
// writes stdout/stderr directly to a file, and provides log tailing.
package proc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Exit describes one finished game process.
type Exit struct {
	Code       int
	Err        error
	FinishedAt time.Time
}

// Process owns a running child process.
type Process struct {
	Cmd     *exec.Cmd
	PID     int
	LogPath string

	mu         sync.Mutex
	done       chan Exit
	finishedCh chan struct{}
	finished   bool
	exit       Exit
}

// Start launches java with args in gameDir and redirects output to logsDir/latest.log.
func Start(java string, args []string, gameDir, logsDir string, keep int) (*Process, error) {
	if java == "" {
		return nil, fmt.Errorf("java path is empty")
	}
	if gameDir == "" {
		return nil, fmt.Errorf("game directory is empty")
	}
	logPath, err := PrepareLog(logsDir, keep)
	if err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(java, args...)
	cmd.Dir = gameDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, err
	}
	_ = logFile.Close()

	p := &Process{Cmd: cmd, PID: cmd.Process.Pid, LogPath: logPath, done: make(chan Exit, 1), finishedCh: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		exit := Exit{FinishedAt: time.Now(), Err: err}
		if cmd.ProcessState != nil {
			exit.Code = cmd.ProcessState.ExitCode()
		}
		p.mu.Lock()
		p.finished = true
		p.exit = exit
		p.mu.Unlock()
		p.done <- exit
		close(p.done)
		close(p.finishedCh)
	}()
	return p, nil
}

// Done is closed after the process exits.
func (p *Process) Done() <-chan Exit { return p.done }

// Running reports whether the process has not exited yet.
func (p *Process) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.finished
}

// Exit returns the exit result once available.
func (p *Process) Exit() (Exit, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exit, p.finished
}

// Stop terminates the process group, escalating to SIGKILL after timeout.
func (p *Process) Stop(timeout time.Duration) error {
	if p == nil || p.Cmd == nil || p.Cmd.Process == nil {
		return nil
	}
	if !p.Running() {
		return nil
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	_ = syscall.Kill(-p.PID, syscall.SIGTERM)
	select {
	case <-p.finishedCh:
		return nil
	case <-time.After(timeout):
	}
	_ = syscall.Kill(-p.PID, syscall.SIGKILL)
	select {
	case <-p.finishedCh:
		return nil
	case <-time.After(2 * time.Second):
		return fmt.Errorf("process %d did not exit", p.PID)
	}
}

// PrepareLog rotates latest.log and prunes old logs, keeping at most keep files.
func PrepareLog(logsDir string, keep int) (string, error) {
	if logsDir == "" {
		return "", fmt.Errorf("logs directory is empty")
	}
	if keep <= 0 {
		keep = 10
	}
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		return "", err
	}
	latest := filepath.Join(logsDir, "latest.log")
	if info, err := os.Stat(latest); err == nil && info.Size() > 0 {
		name := time.Now().Format("20060102-150405") + ".log"
		_ = os.Rename(latest, filepath.Join(logsDir, name))
	}
	if err := prune(logsDir, keep); err != nil {
		return "", err
	}
	return latest, nil
}

func prune(logsDir string, keep int) error {
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		return err
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") || entry.Name() == "latest.log" {
			continue
		}
		files = append(files, filepath.Join(logsDir, entry.Name()))
	}
	sort.Slice(files, func(i, j int) bool {
		ii, _ := os.Stat(files[i])
		jj, _ := os.Stat(files[j])
		if ii == nil || jj == nil {
			return files[i] < files[j]
		}
		return ii.ModTime().After(jj.ModTime())
	})
	for i := keep - 1; i < len(files); i++ {
		_ = os.Remove(files[i])
	}
	return nil
}

// Diagnose classifies a finished process from its log and exit code.
func Diagnose(logPath string, exitCode int) string {
	if exitCode == 0 {
		return "已退出（0）"
	}
	lines, _ := Tail(logPath, 300)
	text := strings.Join(lines, "\n")
	switch {
	case strings.Contains(text, "OutOfMemoryError"):
		return "内存不足（OutOfMemoryError）"
	case strings.Contains(text, "UnsupportedClassVersionError"):
		return "Java 版本不匹配（UnsupportedClassVersionError）"
	case strings.Contains(text, "hs_err_pid"):
		return "游戏崩溃，已生成 hs_err 日志"
	default:
		return fmt.Sprintf("已退出（%d）", exitCode)
	}
}

// LatestCrashReport returns the newest hs_err_pid*.log under gameDir/logs or gameDir.
func LatestCrashReport(gameDir string) string {
	var newest string
	var newestTime time.Time
	for _, dir := range []string{gameDir, filepath.Join(gameDir, "logs")} {
		matches, _ := filepath.Glob(filepath.Join(dir, "hs_err_pid*.log"))
		for _, match := range matches {
			info, err := os.Stat(match)
			if err != nil {
				continue
			}
			if info.ModTime().After(newestTime) {
				newest = match
				newestTime = info.ModTime()
			}
		}
	}
	return newest
}

// Tail returns the last n lines of a log file.
func Tail(path string, n int) ([]string, error) {
	if n <= 0 {
		n = 200
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	const chunk = 64 * 1024
	start := info.Size() - chunk
	if start < 0 {
		start = 0
	}
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && len(buf) > 0 {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}
