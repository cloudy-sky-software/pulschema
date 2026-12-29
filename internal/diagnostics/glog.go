// Copyright 2026, Cloudy Sky Software.

package diagnostics

import "github.com/golang/glog"

// Glog preserves the converter's logging thresholds. Notes are available to
// other sinks without adding log noise. Skip Glog and Emitf so glog reports
// the original call site and evaluates -vmodule against the correct file.
func Glog(event Event) {
	const depth = 2
	switch event.Level {
	case Warning:
		glog.WarningDepth(depth, event.Message)
	case Info:
		glog.InfoDepth(depth, event.Message)
	case Debug:
		glog.VDepth(depth, 3).InfoDepth(depth, event.Message)
	}
}
