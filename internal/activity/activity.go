// Package activity is a book's record of what was done to it: one line per
// event in <store>/activity.jsonl, written by every command that does work,
// whoever runs it, and read by the pages to show the pipeline at work.
package activity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// File is the activity log's path in a book's store.
const File = "activity.jsonl"

// Events, in the order an operation usually meets them.
const (
	Started        = "started"
	RunMade        = "run-made"
	Compiled       = "compiled"
	Writing        = "writing"
	Retrying       = "retrying"
	Written        = "written"
	Checking       = "checking"
	Checked        = "checked"
	Reported       = "reported"
	Triaged        = "triaged"
	Noted          = "noted"
	NoteTaken      = "note-taken"
	NoteDone       = "note-closed"
	Asked          = "asked"
	Answered       = "answered"
	AnswerUsed     = "answer-used"
	InvolvementSet = "involvement-set"
	StopAsked      = "stop-asked"
	Resumed        = "resumed"
	Finished       = "finished"
	Failed         = "failed"
	Stopped        = "stopped"
)

// Events is every event, for checking a line.
var Events = map[string]bool{
	Started: true, RunMade: true, Compiled: true, Writing: true, Retrying: true,
	Written: true, Checking: true, Checked: true, Reported: true, Triaged: true,
	Noted: true, NoteTaken: true, NoteDone: true, Asked: true, Answered: true, AnswerUsed: true, InvolvementSet: true, StopAsked: true, Resumed: true,
	Finished: true, Failed: true, Stopped: true,
}

// Ends are the events that end an operation.
var Ends = map[string]bool{Finished: true, Failed: true, Stopped: true}

// Actors that are not set by $NOVELIST_ACTOR.
const (
	CommandLine = "command line"
	Pages       = "pages"
)

// Entry is one line of the log.
type Entry struct {
	Time    time.Time `json:"time"`
	Actor   string    `json:"actor"`
	Op      string    `json:"op"`
	Command string    `json:"command"`
	Event   string    `json:"event"`
	Run     string    `json:"run,omitempty"`
	Scene   string    `json:"scene,omitempty"`
	Checker string    `json:"checker,omitempty"`
	Note    string    `json:"note,omitempty"`
	// Question is a round (r2) or one of its questions (r2-3).
	Question string `json:"question,omitempty"`
	Text     string `json:"text"`

	Words      *int     `json:"words,omitempty"`
	Inventions *int     `json:"inventions,omitempty"`
	Findings   *int     `json:"findings,omitempty"`
	Cost       *float64 `json:"cost,omitempty"`

	// Host and PID are on started events, so an operation whose process is
	// gone can be told from one still running.
	Host string `json:"host,omitempty"`
	PID  int    `json:"pid,omitempty"`
}

// Line encodes an entry as one line of the log.
func Line(e Entry) []byte {
	b, _ := json.Marshal(e)
	return append(b, '\n')
}

// Parse reads the log. Lines that are not entries are skipped and counted,
// so one bad line never hides the rest; a last line without its newline is
// a write in progress and is left for the next read.
func Parse(data []byte) (entries []Entry, bad int, used int) {
	for used < len(data) {
		nl := bytes.IndexByte(data[used:], '\n')
		if nl < 0 {
			break
		}
		line := bytes.TrimSpace(data[used : used+nl])
		used += nl + 1
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil || !Events[e.Event] || e.Op == "" {
			bad++
			continue
		}
		entries = append(entries, e)
	}
	return entries, bad, used
}

// Operation states.
const (
	Running     = "running"
	Interrupted = "interrupted"
)

// Op is one operation: a command's events from started to its end.
type Op struct {
	ID      string    `json:"id"`
	Actor   string    `json:"actor"`
	Command string    `json:"command"`
	Runs    []string  `json:"runs"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	// State is running, interrupted, or the ending event (finished,
	// failed, stopped).
	State string `json:"state"`
	Host  string `json:"host,omitempty"`
	PID   int    `json:"pid,omitempty"`
	// Last is the operation's latest event.
	Last Entry `json:"last"`
	// Cost sums the costs its events carry.
	Cost float64 `json:"cost"`
}

// Alive says whether a process is running: known is false when it cannot
// be told (another host).
type Alive func(host string, pid int) (alive, known bool)

// Ops groups entries into operations, oldest first. An operation with no
// end whose process is known to be gone is interrupted.
func Ops(entries []Entry, alive Alive) []Op {
	var ops []Op
	index := map[string]int{}
	for _, e := range entries {
		i, ok := index[e.Op]
		if !ok {
			i = len(ops)
			index[e.Op] = i
			ops = append(ops, Op{ID: e.Op, Actor: e.Actor, Command: e.Command, Started: e.Time, State: Running})
		}
		o := &ops[i]
		if e.Event == Started {
			o.Host, o.PID = e.Host, e.PID
		}
		if e.Run != "" && !contains(o.Runs, e.Run) {
			o.Runs = append(o.Runs, e.Run)
		}
		if e.Cost != nil && (e.Event == Written || e.Event == Checked) {
			o.Cost += *e.Cost
		}
		if Ends[e.Event] {
			o.State, o.Ended = e.Event, e.Time
		}
		o.Last = e
	}
	for i := range ops {
		o := &ops[i]
		if o.State == Running && alive != nil && o.PID != 0 {
			if up, known := alive(o.Host, o.PID); known && !up {
				o.State = Interrupted
			}
		}
	}
	return ops
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Int and Float make the optional counts.
func Int(n int) *int           { return &n }
func Float(f float64) *float64 { return &f }
func Cost(c *float64) *float64 {
	if c == nil {
		return nil
	}
	return Float(*c)
}

// NewOpID names an operation from its start time and a few random bytes.
func NewOpID(t time.Time, random []byte) string {
	return fmt.Sprintf("op-%s-%x", t.UTC().Format("20060102-150405"), random)
}
