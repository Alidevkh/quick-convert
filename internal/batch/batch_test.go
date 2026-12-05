package batch

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// world is a set of pretend programs sharing one groups file.
type world struct {
	file    string
	clock   time.Time
	running map[int]bool
}

func newWorld(t *testing.T) *world {
	return &world{file: filepath.Join(t.TempDir(), "batch.json"), clock: time.Unix(1_800_000_000, 0), running: map[int]bool{}}
}

func (w *world) program(pid int) *Tracker {
	w.running[pid] = true
	return &Tracker{File: w.file, pid: pid, now: func() time.Time { return w.clock }, alive: func(p int) bool { return w.running[p] }}
}

// Three photos converted together: one notification, from the last one.
func TestGroupOfThree(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.program(1), w.program(2), w.program(3)
	idA, firstA := a.Join()
	w.clock = w.clock.Add(500 * time.Millisecond)
	idB, firstB := b.Join()
	idC, firstC := c.Join()
	if !firstA || firstB || firstC || idA != idB || idB != idC {
		t.Fatalf("ids %d %d %d, first %v %v %v", idA, idB, idC, firstA, firstB, firstC)
	}
	if s := b.Leave(idB, []string{"b.png"}, false); s != nil {
		t.Errorf("b: %+v", s)
	}
	if s := a.Leave(idA, nil, true); s != nil {
		t.Errorf("a: %+v", s)
	}
	s := c.Leave(idC, []string{"c.png"}, false)
	if s == nil || !reflect.DeepEqual(s.Outputs, [][]string{{"b.png"}, {"c.png"}}) || s.Failed != 1 {
		t.Errorf("summary %+v", s)
	}
	if data, _ := os.ReadFile(w.file); string(data) != `{"groups":[]}` && string(data) != `{"groups":null}` {
		t.Errorf("left %s", data)
	}
}

// A conversion started later (after the window) is its own group, and
// doesn't wait for a long video still running.
func TestLaterConversionIsSeparate(t *testing.T) {
	w := newWorld(t)
	video, photo := w.program(1), w.program(2)
	idV, _ := video.Join()
	w.clock = w.clock.Add(time.Minute)
	idP, first := photo.Join()
	if idV == idP || !first {
		t.Fatal("photo joined the video's group")
	}
	if s := photo.Leave(idP, []string{"p.png"}, false); s == nil || len(s.Outputs) != 1 {
		t.Errorf("photo: %+v", s)
	}
}

// A program killed while converting doesn't keep its group open.
func TestKilledProgram(t *testing.T) {
	w := newWorld(t)
	a, b := w.program(1), w.program(2)
	id, _ := a.Join()
	b.Join()
	w.running[2] = false // b was killed
	if s := a.Leave(id, []string{"a.png"}, false); s == nil || len(s.Outputs) != 1 {
		t.Errorf("summary %+v", s)
	}
}

// Without a usable groups file, every program simply finishes alone.
func TestNoFile(t *testing.T) {
	tr := New(filepath.Join(t.TempDir(), "missing-folder", "batch.json"))
	id, first := tr.Join()
	if id != 0 || !first {
		t.Errorf("id %d first %v", id, first)
	}
	if s := tr.Leave(id, []string{"a.png"}, false); s == nil || len(s.Outputs) != 1 {
		t.Errorf("summary %+v", s)
	}
}

// Many programs at once: exactly one of them gets the summary, with every
// result in it.
func TestManyAtOnce(t *testing.T) {
	w := newWorld(t)
	const n = 30
	trackers := make([]*Tracker, n)
	for i := range trackers {
		trackers[i] = w.program(100 + i)
		trackers[i].alive = func(int) bool { return true }
	}
	ids := make([]int64, n)
	for i, tr := range trackers {
		ids[i], _ = tr.Join()
	}
	var mu sync.Mutex
	var sums []*Summary
	var wg sync.WaitGroup
	for i, tr := range trackers {
		wg.Add(1)
		go func(i int, tr *Tracker) {
			defer wg.Done()
			if s := tr.Leave(ids[i], []string{"f"}, false); s != nil {
				mu.Lock()
				sums = append(sums, s)
				mu.Unlock()
			}
		}(i, tr)
	}
	wg.Wait()
	if len(sums) != 1 || len(sums[0].Outputs) != n {
		t.Errorf("%d summaries: %+v", len(sums), sums)
	}
}

func TestProcessAlive(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Error("this program is not alive?")
	}
	if processAlive(1 << 30) {
		t.Error("a made-up process is alive")
	}
}
