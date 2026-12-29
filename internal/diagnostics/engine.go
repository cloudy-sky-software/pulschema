// Copyright 2026, Cloudy Sky Software.

// Package diagnostics dispatches structured events during one conversion.
package diagnostics

import "fmt"

// Event is passed by value so each sink sees the original diagnostic.
type Event struct {
	Level     string `json:"level"`
	Verbosity int32  `json:"verbosity,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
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
	e.send(Event{Level: level, Code: code, Message: fmt.Sprintf(format, args...)})
}

// Debugf records every trace in the report. Only the log sink applies -v.
func (e Engine) Debugf(verbosity int32, code, format string, args ...any) {
	e.send(Event{Level: Debug, Verbosity: verbosity, Code: code, Message: fmt.Sprintf(format, args...)})
}

func (e Engine) send(event Event) {
	for _, sink := range e.sinks {
		sink(event)
	}
}
