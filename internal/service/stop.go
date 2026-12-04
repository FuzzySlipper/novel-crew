package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"

	"novel-crew/internal/activity"
	"novel-crew/internal/bookstore"
)

// StopFile is the file in a run that asks its work to stop.
const StopFile = "stop"

// StopRequest is who asked a run to stop, and when.
type StopRequest struct {
	By string `yaml:"by" json:"by"`
	At string `yaml:"at" json:"at"`
}

// StopResult is the outcome of novelist stop.
type StopResult struct {
	Book string      `json:"book"`
	Run  string      `json:"run"`
	Stop StopRequest `json:"stop"`
	// Already is set when the run had been asked to stop before.
	Already bool `json:"already"`
}

// Stop asks a run's work to stop before its next model call, by writing
// the run's stop file. It works on work in any process, since it is a file:
// the service checks for it before each scene it writes or checks.
func (s *Service) Stop(ctx context.Context, bookName, runID string) (StopResult, error) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return StopResult{}, err
	}
	store := s.deps.Books(book)
	if _, err := readRun(store, bookName, runID); err != nil {
		return StopResult{}, err
	}
	if prev, ok := stopAsked(store, runID); ok {
		return StopResult{Book: bookName, Run: runID, Stop: prev, Already: true}, nil
	}
	req := StopRequest{By: s.actor(), At: s.deps.Clock().UTC().Format(time.RFC3339)}
	data, _ := yaml.Marshal(req)
	ctx, op, owned := s.begin(ctx, book, "stop", runID, "asking run "+runID+" to stop")
	if err := store.WriteRun(runID, StopFile, data); err != nil {
		return StopResult{}, op.end(ctx, owned, runID, err, "")
	}
	op.say(activity.Entry{Event: activity.StopAsked, Run: runID, Text: fmt.Sprintf("Asked run %s to stop before its next model call", runID)})
	return StopResult{Book: bookName, Run: runID, Stop: req}, op.end(ctx, owned, runID, nil, "")
}

// stopAsked reads a run's stop file.
func stopAsked(store bookstore.Runs, runID string) (StopRequest, bool) {
	data, err := store.ReadRun(runID, StopFile)
	if err != nil {
		return StopRequest{}, false
	}
	var req StopRequest
	_ = yaml.Unmarshal(data, &req)
	if req.By == "" {
		req.By = "someone"
	}
	return req, true
}

// resume clears a run's stop file before new work on it, saying who had
// stopped it.
func resume(op *operation, store bookstore.Store, runID string) error {
	req, ok := stopAsked(store, runID)
	if !ok {
		return nil
	}
	if err := os.Remove(store.RunPath(runID, StopFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	op.say(activity.Entry{Event: activity.Resumed, Run: runID, Text: fmt.Sprintf("Resumed run %s, which %s had stopped", runID, req.By)})
	return nil
}

// stopped says why work on a run should not make another model call: the
// operation was cancelled, or someone asked the run to stop.
func (op *operation) shouldStop(ctx context.Context, store bookstore.Runs, runID string) (string, bool) {
	if ctx.Err() != nil {
		op.markStopped()
		return "cancelled", true
	}
	if req, ok := stopAsked(store, runID); ok {
		op.markStopped()
		return req.By + " asked it to stop", true
	}
	return "", false
}

// StopAsked says whether a run has been asked to stop and not resumed.
func (s *Service) StopAsked(bookName, runID string) (StopRequest, bool) {
	book, err := s.storeOf(bookName)
	if err != nil {
		return StopRequest{}, false
	}
	return stopAsked(s.deps.Books(book), runID)
}
