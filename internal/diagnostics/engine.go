// Copyright 2026, Cloudy Sky Software.

// Package diagnostics dispatches structured events during one conversion.
package diagnostics

import "fmt"

// Event is passed by value so each sink sees the original diagnostic.
type Event struct {
	Level   string
	Code    string
	Message string
}

const (
	Note    = "note"
	Debug   = "debug"
	Info    = "info"
	Warning = "warning"
)

// Engine delivers events synchronously in registration order. Configure the
// sinks before conversion; the zero value simply discards events.
type Engine struct {
	sinks []func(Event)
}

func (e *Engine) Register(sinks ...func(Event)) {
	for _, sink := range sinks {
		if sink != nil {
			e.sinks = append(e.sinks, sink)
		}
	}
}

func (e Engine) Emitf(level, code, format string, args ...any) {
	event := Event{Level: level, Code: code, Message: fmt.Sprintf(format, args...)}
	for _, sink := range e.sinks {
		sink(event)
	}
}
