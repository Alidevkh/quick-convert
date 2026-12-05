// Package batch lets the QuickConvert programs started together share one
// "Done" notification.
//
// Selecting 20 photos and choosing Convert to > PNG makes Windows start
// QuickConvert 20 times, once per photo, at nearly the same moment. Each
// one joins a group; the last one to finish shows one notification for
// all ("Done: 20 files"), instead of 20 notifications.
//
// The groups are kept in a small file (Tracker.File), changed only while
// holding a lock file next to it. A program that was killed (Task Manager,
// power cut) is noticed by its process number no longer running, so it
// can't keep a group open.
package batch

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"time"
)

// window: a program joins the group another one joined less than this
// long ago (Windows starts one program per selected file, quickly one
// after another). Later conversions start a new group.
const window = 3 * time.Second

// Tracker keeps the groups in File.
type Tracker struct {
	File  string
	alive func(pid int) bool // tests replace it
	now   func() time.Time
	pid   int
}

// New returns a Tracker for this program, keeping its groups in file.
func New(file string) *Tracker {
	return &Tracker{File: file, alive: processAlive, now: time.Now, pid: os.Getpid()}
}

// Summary is what a finished group did.
type Summary struct {
	Outputs [][]string // the files saved by each successful program, in finishing order
	Failed  int        // how many programs failed
}

type group struct {
	ID       int64      `json:"id"`
	LastJoin time.Time  `json:"last_join"`
	Running  []int      `json:"running"`
	Done     [][]string `json:"done"`
	Failed   int        `json:"failed"`
}

type state struct {
	Groups []*group `json:"groups"`
}

// Join adds this program to the group started just now, or starts a new
// one. first is true for the first program of its group. The group id is
// passed back to Leave.
func (t *Tracker) Join() (id int64, first bool) {
	err := t.change(func(s *state) {
		now := t.now()
		for _, g := range s.Groups {
			if now.Sub(g.LastJoin) < window && now.Sub(g.LastJoin) >= 0 {
				g.LastJoin = now
				g.Running = append(g.Running, t.pid)
				id = g.ID
				return
			}
		}
		id, first = now.UnixNano(), true
		s.Groups = append(s.Groups, &group{ID: id, LastJoin: now, Running: []int{t.pid}})
	})
	if err != nil {
		return 0, true // no shared file: behave as a group of one
	}
	return id, first
}

// Leave takes this program out of group id, with the files it saved
// (none if it failed: failed is true). If it was the last one running, the
// group is over and its Summary is returned; otherwise nil.
func (t *Tracker) Leave(id int64, outputs []string, failed bool) *Summary {
	alone := &Summary{}
	if failed {
		alone.Failed = 1
	} else if len(outputs) > 0 {
		alone.Outputs = [][]string{outputs}
	}
	if id == 0 {
		return alone
	}
	var sum *Summary
	err := t.change(func(s *state) {
		for i, g := range s.Groups {
			if g.ID != id {
				continue
			}
			g.Running = remove(g.Running, t.pid)
			if failed {
				g.Failed++
			} else if len(outputs) > 0 {
				g.Done = append(g.Done, outputs)
			}
			if len(g.Running) == 0 {
				sum = &Summary{Outputs: g.Done, Failed: g.Failed}
				s.Groups = append(s.Groups[:i], s.Groups[i+1:]...)
			}
			return
		}
		sum = alone // the group is gone (its file was deleted): finish alone
	})
	if err != nil {
		return alone
	}
	return sum
}

// change reads the groups, lets f change them, and writes them back, all
// while holding the lock. Programs that are no longer running are taken
// out first, and empty groups are dropped.
func (t *Tracker) change(f func(*state)) error {
	unlock, err := t.lock()
	if err != nil {
		return err
	}
	defer unlock()
	var s state
	if data, err := os.ReadFile(t.File); err == nil {
		_ = json.Unmarshal(data, &s) // a damaged file is simply started again
	}
	var keep []*group
	for _, g := range s.Groups {
		var running []int
		for _, pid := range g.Running {
			if pid == t.pid || t.alive(pid) {
				running = append(running, pid)
			}
		}
		g.Running = running
		if len(running) > 0 {
			keep = append(keep, g)
		}
	}
	s.Groups = keep
	f(&s)
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := t.File + "." + strconv.Itoa(t.pid)
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, t.File)
}

// lockWait is how long to wait for the lock; staleLock is when a lock left
// by a killed program is ignored.
const (
	lockWait  = 5 * time.Second
	staleLock = 10 * time.Second
)

// lock creates File.lock, waiting while another program holds it.
func (t *Tracker) lock() (unlock func(), err error) {
	path := t.File + ".lock"
	deadline := time.Now().Add(lockWait)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > staleLock {
			os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, errors.New("batch file is locked")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func remove(list []int, x int) []int {
	var out []int
	for _, v := range list {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}
