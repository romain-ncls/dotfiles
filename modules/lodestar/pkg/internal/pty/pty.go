// Package pty runs a command on a pseudo-terminal, so that what it prints
// can also go to the log.
package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// grace is how long Run still reads after the command ended, when a process
// it left behind holds the pseudo-terminal open.
const grace = 200 * time.Millisecond

// ErrInterrupted is a command that ended well after a ctrl-C.
var ErrInterrupted = errors.New("interrupted")

// Run runs cmd with its stdout and its stderr on one new pseudo-terminal of
// term's size, and copies what it prints to out.
//
// One for both keeps them in order: pacman prints its list on stdout and its
// question on stderr, and with a pipe for stderr the question could reach the
// terminal first (sudo relays stdout, not a pipe). A pseudo-terminal, not a
// pipe, keeps the colours and progress bars. It is not cmd's controlling
// terminal: that stays the real one, whose sudo ticket cmd uses, and where
// questions are answered.
//
// Ctrl-C reaches cmd, as part of the terminal's foreground group; lodestar
// waits for it to end, and logs how.
func Run(cmd *exec.Cmd, term *os.File, out io.Writer) error {
	master, slave, err := open()
	if err != nil { // no devpts: without colours, but still in order
		cmd.Stdout, cmd.Stderr = out, out
		return cmd.Run()
	}
	defer master.Close()
	resize(master, term)
	cmd.Stdout, cmd.Stderr = slave, slave

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGWINCH, os.Interrupt)
	defer signal.Stop(sigs)
	err = cmd.Start()
	slave.Close()
	if err != nil {
		return err
	}
	exited, copied := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(copied)
		relay(out, master, exited)
	}()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	interrupted := false
	for {
		select {
		case s := <-sigs:
			if s == os.Interrupt {
				interrupted = true
			} else {
				resize(master, term)
			}
			continue
		case err = <-waited:
		}
		break
	}
	close(exited)
	master.SetReadDeadline(time.Now().Add(grace))
	<-copied
	if err == nil && interrupted {
		return ErrInterrupted
	}
	return err
}

// relay copies master to out until every process closed the other side, or
// until it stays silent for grace after the command exited. When out fails
// it still reads, or the command would block on a full pseudo-terminal.
func relay(out io.Writer, master *os.File, exited <-chan struct{}) {
	buf := make([]byte, 32<<10)
	for {
		n, err := master.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
		}
		if err != nil { // EIO: closed
			return
		}
		select {
		case <-exited:
			master.SetReadDeadline(time.Now().Add(grace))
		default:
		}
	}
}

// open opens a new pseudo-terminal.
func open() (master, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	n := 0
	if cerr := control(master, func(fd int) {
		if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err == nil {
			n, err = unix.IoctlGetInt(fd, unix.TIOCGPTN)
		}
	}); err == nil {
		err = cerr
	}
	if err == nil {
		slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

// resize gives the pseudo-terminal term's size, for pacman's progress bars.
func resize(master, term *os.File) {
	control(term, func(from int) {
		if size, err := unix.IoctlGetWinsize(from, unix.TIOCGWINSZ); err == nil {
			control(master, func(to int) { unix.IoctlSetWinsize(to, unix.TIOCSWINSZ, size) })
		}
	})
}

// control calls do with the file's descriptor; File.Fd would make master
// blocking, without read deadlines.
func control(f *os.File, do func(fd int)) error {
	c, err := f.SyscallConn()
	if err != nil {
		return err
	}
	return c.Control(func(fd uintptr) { do(int(fd)) })
}
