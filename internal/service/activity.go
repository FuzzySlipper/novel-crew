package service

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"

	"novel-crew/internal/activity"
	"novel-crew/internal/bookstore"
	"novel-crew/internal/config"
)

// WithActor returns a copy of the service that records its work as done by
// actor, such as the name a person gave the pages.
func (s *Service) WithActor(actor string) *Service {
	c := *s
	c.deps.Actor = actor
	return &c
}

func (s *Service) actor() string {
	if s.deps.Actor == "" {
		return activity.CommandLine
	}
	return s.deps.Actor
}

type opKey struct{}

// operation is one command's work, recorded in the book's activity log
// from started to finished, failed or stopped. A command called inside
// another (write and check inside run) joins its operation.
type operation struct {
	s       *Service
	files   bookstore.Files // nil when the book has no store
	id      string
	command string
	what    string // what it does, as its started event says

	mu      sync.Mutex
	err     error // the first failure to record an event
	stopped bool  // work stopped because it was asked to
}

func (o *operation) markStopped() {
	o.mu.Lock()
	o.stopped = true
	o.mu.Unlock()
}

// begin starts an operation for a book, or joins the one ctx carries;
// owned says which, and only the owner ends it.
func (s *Service) begin(ctx context.Context, book config.Book, command, run, text string) (_ context.Context, _ *operation, owned bool) {
	if o, ok := ctx.Value(opKey{}).(*operation); ok {
		return ctx, o, false
	}
	random := make([]byte, 3)
	_, _ = rand.Read(random)
	o := &operation{s: s, id: activity.NewOpID(s.deps.Clock(), random), command: command, what: text}
	if book.Store != "" {
		o.files = s.deps.Books(book)
	}
	o.say(activity.Entry{Event: activity.Started, Run: run, Text: text, Host: s.deps.Host, PID: s.deps.PID})
	return context.WithValue(ctx, opKey{}, o), o, true
}

// say records an event in the book's activity log.
func (o *operation) say(e activity.Entry) {
	e.Time = o.s.deps.Clock().UTC()
	e.Actor = o.s.actor()
	e.Op = o.id
	e.Command = o.command
	if o.files != nil {
		if err := o.files.AppendFile(activity.File, activity.Line(e)); err != nil {
			o.mu.Lock()
			if o.err == nil {
				o.err = err
			}
			o.mu.Unlock()
		}
	}
}

// end records how an operation ended, if owned: stopped when ctx was
// cancelled, failed when err or failure is set, finished otherwise. It
// returns err, or the failure to record the activity if there was one.
func (o *operation) end(ctx context.Context, owned bool, run string, err error, failure string) error {
	o.mu.Lock()
	stopped := o.stopped
	o.mu.Unlock()
	if owned {
		switch {
		case ctx.Err() != nil || stopped:
			o.say(activity.Entry{Event: activity.Stopped, Run: run, Text: "Stopped " + o.what})
		case err != nil:
			o.say(activity.Entry{Event: activity.Failed, Run: run, Text: "Failed " + o.what + ": " + err.Error()})
		case failure != "":
			o.say(activity.Entry{Event: activity.Failed, Run: run, Text: "Failed " + o.what + ": " + failure})
		default:
			o.say(activity.Entry{Event: activity.Finished, Run: run, Text: "Finished " + o.what})
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.err != nil {
		return errors.Join(err, o.err)
	}
	return err
}
