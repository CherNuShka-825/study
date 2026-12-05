package timer

import (
	"container/heap"
	"time"
)

const maxDuePerIteration = 128

type Task struct {
	at    time.Time
	run   func()
	index int
	queue *Queue
}

type Queue struct{ tasks taskHeap }

type taskHeap []*Task

func (h taskHeap) Len() int           { return len(h) }
func (h taskHeap) Less(i, j int) bool { return h[i].at.Before(h[j].at) }
func (h taskHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i]; h[i].index = i; h[j].index = j }
func (h *taskHeap) Push(v any)        { t := v.(*Task); t.index = len(*h); *h = append(*h, t) }
func (h *taskHeap) Pop() any {
	old := *h
	n := len(old) - 1
	t := old[n]
	old[n] = nil
	*h = old[:n]
	t.index = -1
	return t
}

func (q *Queue) At(at time.Time, run func()) *Task {
	t := &Task{at: at, run: run, queue: q, index: -1}
	heap.Push(&q.tasks, t)
	return t
}

func (q *Queue) After(delay time.Duration, run func()) *Task { return q.At(time.Now().Add(delay), run) }

func (t *Task) Cancel() {
	if t == nil || t.index < 0 {
		return
	}
	heap.Remove(&t.queue.tasks, t.index)
	t.run = nil
}

func (q *Queue) TimeoutMillis() int {
	if len(q.tasks) == 0 {
		return -1
	}
	remaining := time.Until(q.tasks[0].at)
	if remaining <= 0 {
		return 0
	}
	return int((remaining + time.Millisecond - 1) / time.Millisecond)
}

func (q *Queue) RunDue() {
	now := time.Now()
	for range maxDuePerIteration {
		if len(q.tasks) == 0 || now.Before(q.tasks[0].at) {
			return
		}
		t := heap.Pop(&q.tasks).(*Task)
		run := t.run
		t.run = nil
		run()
	}
}
