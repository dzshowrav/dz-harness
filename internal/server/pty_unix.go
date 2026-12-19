//go:build linux || android

package server

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// livePTY owns a real /dev/ptmx master FD attached to a child shell process.
type livePTY struct {
	id       string
	title    string
	command  string
	dir      string
	created  int64
	ptmx     *os.File
	cmd      *exec.Cmd
	mu       sync.Mutex
	output   []byte
	status   string
	exitCode int
	doneCh   chan struct{}
	subs     map[chan []byte]struct{}
}

var (
	livePTYMu  sync.Mutex
	livePTYMap = map[string]*livePTY{}
)

func openPTM() (master *os.File, slavePath string, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, "", err
	}
	fd := int(master.Fd())
	ptyNum, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		_ = master.Close()
		return nil, "", err
	}
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		_ = master.Close()
		return nil, "", err
	}
	return master, fmt.Sprintf("/dev/pts/%d", ptyNum), nil
}

func startLivePTY(id, title, cmdStr string, args []string, dir string, cols, rows int) (*livePTY, error) {
	master, slavePath, err := openPTM()
	if err != nil {
		return nil, err
	}
	slave, err := os.OpenFile(slavePath, os.O_RDWR, 0)
	if err != nil {
		_ = master.Close()
		return nil, err
	}
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	ws := &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}
	_, _, _ = unix.Syscall(unix.SYS_IOCTL, master.Fd(), unix.TIOCSWINSZ, uintptr(unsafe.Pointer(ws)))

	var cmd *exec.Cmd
	if len(args) > 0 {
		cmd = exec.Command(cmdStr, args...)
	} else {
		cmd = exec.Command("sh", "-i")
		if cmdStr != "" && cmdStr != "sh" {
			cmd = exec.Command("sh", "-c", cmdStr)
		}
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, err
	}
	_ = slave.Close()

	lp := &livePTY{
		id:      id,
		title:   title,
		command: cmdStr,
		dir:     dir,
		created: time.Now().UnixMilli(),
		ptmx:    master,
		cmd:     cmd,
		status:  "running",
		doneCh:  make(chan struct{}),
		subs:    map[chan []byte]struct{}{},
	}

	// Stream reader goroutine
	go func() {
		buf := make([]byte, 4096)
		for {
			n, rerr := master.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				lp.mu.Lock()
				lp.output = append(lp.output, chunk...)
				if len(lp.output) > 256*1024 {
					lp.output = lp.output[len(lp.output)-256*1024:]
				}
				for ch := range lp.subs {
					select {
					case ch <- chunk:
					default:
					}
				}
				lp.mu.Unlock()
			}
			if rerr != nil {
				break
			}
		}
	}()

	// Wait goroutine
	go func() {
		err := cmd.Wait()
		code := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = 1
			}
		}
		lp.mu.Lock()
		lp.status = "exited"
		lp.exitCode = code
		ptmx := lp.ptmx
		lp.ptmx = nil
		lp.mu.Unlock()
		if ptmx != nil {
			_ = ptmx.Close()
		}
		close(lp.doneCh)
	}()

	livePTYMu.Lock()
	livePTYMap[id] = lp
	livePTYMu.Unlock()
	return lp, nil
}

func (lp *livePTY) snapshot() ptySession {
	lp.mu.Lock()
	defer lp.mu.Unlock()
	return ptySession{
		ID:        lp.id,
		Title:     lp.title,
		Command:   lp.command,
		Dir:       lp.dir,
		Status:    lp.status,
		Output:    string(lp.output),
		ExitCode:  lp.exitCode,
		CreatedAt: lp.created,
	}
}

func (lp *livePTY) writeInput(data string) error {
	lp.mu.Lock()
	if lp.status != "running" || lp.ptmx == nil {
		lp.mu.Unlock()
		return os.ErrClosed
	}
	ptmx := lp.ptmx
	lp.mu.Unlock()
	_, err := ptmx.Write([]byte(data))
	return err
}

func (lp *livePTY) resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	lp.mu.Lock()
	defer lp.mu.Unlock()
	if lp.status != "running" || lp.ptmx == nil {
		return nil
	}
	ws := &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, lp.ptmx.Fd(), unix.TIOCSWINSZ, uintptr(unsafe.Pointer(ws)))
	if errno != 0 {
		return errno
	}
	return nil
}

func (lp *livePTY) closePTY() {
	lp.mu.Lock()
	ptmx := lp.ptmx
	lp.ptmx = nil
	lp.status = "exited"
	lp.mu.Unlock()
	if lp.cmd != nil && lp.cmd.Process != nil {
		_ = lp.cmd.Process.Kill()
	}
	if ptmx != nil {
		_ = ptmx.Close()
	}
}
