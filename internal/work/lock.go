package work

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/leeovery/press/internal/failure"
)

// Holds are the work folders a process holds, so it never takes one it
// holds again: its lock names the process's own pid, which Take reads as an
// earlier process's, and would take over and free. The zero value holds
// none.
type Holds struct {
	mu   sync.Mutex
	held map[string]bool
}

// hold notes lock held, reporting whether it was held already.
func (h *Holds) hold(lock string) (already bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held[lock] {
		return true
	}
	if h.held == nil {
		h.held = map[string]bool{}
	}
	h.held[lock] = true
	return false
}

// free notes lock no longer held.
func (h *Holds) free(lock string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.held, lock)
}

// Take holds the work folder for the run whose process is pid, which holds
// what h notes, until release is called. A folder h notes held already is
// refused: one run takes it once.
func (f Folder) Take(h *Holds, pid int, alive func(int) bool, say func(string)) (release func(), err error) {
	if h == nil {
		return nil, failure.Fail(
			"press can't take "+f.Home+": its run keeps no note of the work folders it holds",
			"run press as built from cmd/press, whose runs keep one",
		)
	}
	if h.hold(f.Lock) {
		return nil, failure.Fail(
			fmt.Sprintf("this run holds %s already, and a step took it again, which would free it while the run still works in it", f.Home),
			"",
		)
	}
	unlock, err := f.lock(pid, alive, say)
	if err != nil {
		h.free(f.Lock)
		return nil, err
	}
	return func() {
		unlock()
		h.free(f.Lock)
	}, nil
}

// lock takes the lock for pid: a lock file naming pid, made whole by a hard
// link, so two runs can't both take it. A lock whose holder alive says is
// running refuses the run; one whose holder is gone is taken over, saying so
// through say, as is one naming pid, left by an earlier process whose pid
// this one has been given.
// Accepted, as the Python press had it: two runs taking over one dead
// holder's lock at once can race, the second removing the first's.
func (f Folder) lock(pid int, alive func(int) bool, say func(string)) (unlock func(), err error) {
	if err := os.MkdirAll(f.Home, 0o700); err != nil {
		return nil, fmt.Errorf("make the work folder: %w", err)
	}
	mine := f.Lock + "." + strconv.Itoa(pid)
	if err := os.WriteFile(mine, []byte(strconv.Itoa(pid)), 0o600); err != nil {
		return nil, fmt.Errorf("take the lock %s: %w", f.Lock, err)
	}
	defer func() { _ = os.Remove(mine) }()
	for range 2 {
		err := os.Link(mine, f.Lock)
		if err == nil {
			return func() { _ = os.Remove(f.Lock) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("take the lock %s: %w", f.Lock, err)
		}
		if holder := f.holder(); holder != 0 && holder != pid && alive(holder) {
			return nil, failure.Fail(
				fmt.Sprintf("another press run, process %d, holds %s", holder, f.Home),
				"run again once it ends",
			)
		}
		say("Taking over " + f.Lock + ", left by a run that's gone.")
		if err := os.Remove(f.Lock); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("take over the lock %s: %w", f.Lock, err)
		}
	}
	return nil, failure.Fail("couldn't take the lock "+f.Lock, "run again")
}

// holder is the process the lock names, 0 where it names none.
func (f Folder) holder() int {
	text, err := os.ReadFile(f.Lock)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
	if err != nil {
		return 0
	}
	return pid
}
