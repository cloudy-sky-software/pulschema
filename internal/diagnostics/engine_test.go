// Copyright 2026, Cloudy Sky Software.

package diagnostics

import (
	"testing"

	"github.com/stretchr/testify/require"
)

type countedValue struct{ calls int }

func (v *countedValue) String() string {
	v.calls++
	return "example"
}

func TestFanOut(t *testing.T) {
	var engine Engine
	var received []Event
	var order []int
	engine.Register(func(e Event) {
		order = append(order, 1)
		received = append(received, e)
		e.Message = "changed by first sink"
	}, nil)
	engine.Register(func(e Event) {
		order = append(order, 2)
		received = append(received, e)
	})
	value := &countedValue{}
	engine.Emitf(Warning, "collision", "skipping %s", value)
	want := Event{Level: Warning, Code: "collision", Message: "skipping example"}
	require.Equal(t, 1, value.calls)
	require.Equal(t, []int{1, 2}, order)
	require.Equal(t, []Event{want, want}, received)
}
