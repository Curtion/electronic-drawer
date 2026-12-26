package main

import (
	"context"
	"reflect"
	"time"

	"github.com/egoist/mygo/ui"
)

// Refresh once when a page becomes active again, then while it stays in
// the foreground. The watch owns the timer for just that active period.
func autoRefresh(ready func() bool, refresh func()) {
	window := ui.Current()
	active, hidden := window.WindowActive(), window.WindowHidden()
	first := true
	ui.Watch(func() bool {
		return active.Get() && !hidden.Get() && (ready == nil || ready())
	}, func(visible, _ bool) {
		initial := first
		first = false
		if !visible {
			return
		}
		if !initial {
			refresh()
		}
		var cancel func()
		var tick func()
		tick = func() {
			refresh()
			cancel = window.After(3*time.Second, tick)
		}
		cancel = window.After(3*time.Second, tick)
		ui.OnCleanup(func() { cancel() })
	})
}

// Keep the most recent notification pending while the page is busy or editing.
func (a *app) onHTTPWrite(ready func() bool, refresh func()) {
	hidden := ui.Current().WindowHidden()
	seen := a.changes.Peek()
	ui.Watch(func() int {
		if hidden.Get() || ready != nil && !ready() {
			return seen
		}
		return a.changes.Get()
	}, func(version, _ int) {
		if version != seen {
			seen = version
			refresh()
		}
	})
}

// Async resolves on every refresh. Only rebuild the dependent UI when
// the content changed, so scrolling and keyboard focus survive a poll.
func liveData[T any](source *ui.Async[T], ready func() bool) *ui.Memo[T] {
	autoRefresh(ready, func() {
		if source.Err() == nil && !ui.IsPending(func() { source.Get() }) {
			ui.RefreshCoalesced(source)
		}
	})
	return ui.NewMemoFunc(source.Get, func(a, b T) bool { return reflect.DeepEqual(a, b) })
}

// Each mounted page owns its work. Navigating away cancels database calls
// and prevents late completions from updating the replacement view.
type task struct {
	ctx  context.Context
	busy *ui.Signal[bool]
}

func newTask() *task {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	return &task{ctx, ui.NewSignal(false)}
}

func run[T any](job *task, work func(context.Context) (T, error), done func(T, error)) {
	if job.busy.Peek() || job.ctx.Err() != nil {
		return
	}
	job.busy.Set(true)
	window := ui.Current()
	go func() {
		ctx, cancel := context.WithTimeout(job.ctx, 15*time.Second)
		defer cancel()
		result, err := work(ctx)
		window.Post(func() {
			if job.ctx.Err() != nil {
				return
			}
			job.busy.Set(false)
			done(result, err)
		})
	}()
}
