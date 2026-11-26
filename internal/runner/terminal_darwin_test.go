package runner_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestExec_ACommandHasNoTerminal(t *testing.T) {
	t.Parallel()
	terminal := openTerminal(t)
	c := helper(t, "under-a-terminal")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// A press of its own, with a terminal, whatever the tests run with.
	press := exec.CommandContext(ctx, c.Name, c.Args...)
	press.Env = helperEnv(t)
	press.Stdin = terminal
	var out, said bytes.Buffer
	press.Stdout, press.Stderr = &out, &said
	press.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}

	err := press.Run()

	if said.Len() > 0 {
		t.Logf("the helper under a terminal said on stderr:\n%s", said.String())
	}
	if err != nil {
		t.Fatalf("the helper under a terminal: %v", err)
	}

	if want := "a terminal\nno terminal\n"; out.String() != want {
		t.Errorf("under a terminal, the helper and its command said %q, want %q: a program opening /dev/tty must fail at once, never wait on press's terminal", out.String(), want)
	}
}

// openTerminal opens a new pseudo-terminal, as the standard library's
// syscalls make one on macOS, and returns its terminal end, its other end
// held open until the test ends.
func openTerminal(t *testing.T) *os.File {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = master.Close() })
	for _, req := range []uintptr{syscall.TIOCPTYGRANT, syscall.TIOCPTYUNLK} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), req, 0); errno != 0 {
			t.Fatalf("ioctl %#x on /dev/ptmx: %v", req, errno)
		}
	}
	var name [128]byte
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		t.Fatalf("ioctl TIOCPTYGNAME on /dev/ptmx: %v", errno)
	}
	path := string(name[:bytes.IndexByte(name[:], 0)])
	terminal, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = terminal.Close() })
	return terminal
}
