package web

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"novel-crew/internal/service"
)

// Job states.
const (
	Running   = "running"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// keepJobs is how many finished jobs the server remembers.
const keepJobs = 100

// Line is one line of a job's log.
type Line struct {
	Time  time.Time `json:"time"`
	Run   string    `json:"run,omitempty"`
	Scene string    `json:"scene,omitempty"`
	Text  string    `json:"text"`
}

// Job is a long operation started from the pages: making runs, writing,
// checking. Its work is in the book's store like any run's; the job itself
// lives only in the server's memory.
type Job struct {
	ID       int        `json:"id"`
	Book     string     `json:"book"`
	Title    string     `json:"title"`
	State    string     `json:"state"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
	Lines    []Line     `json:"lines"`
	Runs     []string   `json:"runs"`
	Error    string     `json:"error,omitempty"`

	cancel context.CancelFunc
}

// ErrBusy means the book already has a job running.
var ErrBusy = errors.New("this book already has a job running; wait for it or cancel it")

// Jobs runs and remembers jobs. A book runs one job at a time, since two
// writing into the same run would clash.
type Jobs struct {
	mu    sync.Mutex
	base  context.Context
	clock func() time.Time
	seq   int
	jobs  []*Job
	wg    sync.WaitGroup
}

// NewJobs makes a job runner whose jobs stop when base is cancelled.
func NewJobs(base context.Context, clock func() time.Time) *Jobs {
	return &Jobs{base: base, clock: clock}
}

// Work is what a job does, with a service that reports progress to the job.
type Work func(ctx context.Context, svc *service.Service, job *JobLog) error

// JobLog lets work record runs and lines on its job.
type JobLog struct {
	jobs *Jobs
	job  *Job
}

// Say adds a line.
func (l *JobLog) Say(format string, args ...any) {
	l.jobs.add(l.job, Line{Text: fmt.Sprintf(format, args...)})
}

// Start begins a job for a book, refusing when the book has one running.
func (j *Jobs) Start(book, title string, svc *service.Service, work Work) (int, error) {
	j.mu.Lock()
	for _, job := range j.jobs {
		if job.Book == book && job.State == Running {
			j.mu.Unlock()
			return 0, ErrBusy
		}
	}
	j.seq++
	ctx, cancel := context.WithCancel(j.base)
	job := &Job{ID: j.seq, Book: book, Title: title, State: Running, Started: j.clock(), Lines: []Line{}, Runs: []string{}, cancel: cancel}
	j.jobs = append(j.jobs, job)
	j.trim()
	j.mu.Unlock()

	watched := svc.WithProgress(func(e service.Event) {
		j.add(job, Line{Run: e.Run, Scene: e.Scene, Text: e.Text})
	})
	j.wg.Add(1)
	go func() {
		defer j.wg.Done()
		defer cancel()
		err := work(ctx, watched, &JobLog{jobs: j, job: job})
		j.mu.Lock()
		defer j.mu.Unlock()
		now := j.clock()
		job.Finished = &now
		switch {
		case ctx.Err() != nil:
			job.State = Cancelled
			job.Lines = append(job.Lines, Line{Time: now, Text: "cancelled"})
		case err != nil:
			job.State, job.Error = Failed, err.Error()
			job.Lines = append(job.Lines, Line{Time: now, Text: "failed: " + err.Error()})
		default:
			job.State = Done
			job.Lines = append(job.Lines, Line{Time: now, Text: "done"})
		}
	}()
	return job.ID, nil
}

// trim forgets the oldest finished jobs beyond keepJobs. Callers hold mu.
func (j *Jobs) trim() {
	for len(j.jobs) > keepJobs {
		dropped := false
		for i, job := range j.jobs {
			if job.State != Running {
				j.jobs = append(j.jobs[:i], j.jobs[i+1:]...)
				dropped = true
				break
			}
		}
		if !dropped {
			return
		}
	}
}

func (j *Jobs) add(job *Job, l Line) {
	j.mu.Lock()
	defer j.mu.Unlock()
	l.Time = j.clock()
	job.Lines = append(job.Lines, l)
	if l.Run != "" {
		known := false
		for _, r := range job.Runs {
			known = known || r == l.Run
		}
		if !known {
			job.Runs = append(job.Runs, l.Run)
		}
	}
}

func snapshot(job *Job) Job {
	c := *job
	c.Lines = append([]Line(nil), job.Lines...)
	c.Runs = append([]string(nil), job.Runs...)
	c.cancel = nil
	return c
}

// Get returns a copy of a job.
func (j *Jobs) Get(id int) (Job, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, job := range j.jobs {
		if job.ID == id {
			return snapshot(job), true
		}
	}
	return Job{}, false
}

// List returns copies of the jobs, newest first, for one book or all ("").
func (j *Jobs) List(book string) []Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []Job
	for i := len(j.jobs) - 1; i >= 0; i-- {
		if book == "" || j.jobs[i].Book == book {
			out = append(out, snapshot(j.jobs[i]))
		}
	}
	return out
}

// Cancel stops a running job. Its model call is stopped, and what it has
// written stays: writing can resume later.
func (j *Jobs) Cancel(id int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, job := range j.jobs {
		if job.ID == id && job.State == Running {
			job.cancel()
			return true
		}
	}
	return false
}

// Wait blocks until every job has finished, for shutdown and tests.
func (j *Jobs) Wait() { j.wg.Wait() }
