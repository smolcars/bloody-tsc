package tsc

import (
	"github.com/microsoft/TypeScript/tsc/internal/ast"
	"github.com/microsoft/TypeScript/tsc/internal/core"
	"github.com/microsoft/TypeScript/tsc/internal/diagnostics"
	"github.com/microsoft/TypeScript/tsc/internal/execute/watchmanager"
	"github.com/microsoft/TypeScript/tsc/internal/locale"
)

// CreateWatchStatusReporter is where both ways to watch say what they do next. So it is also the place
// to start tsc again: after "File change detected", before the rebuild.
//
//overlay:was createWatchStatusReporter
func CreateWatchStatusReporter(sys System, locale locale.Locale, options *core.CompilerOptions, testing CommandLineTesting) DiagnosticReporter {
	report := createWatchStatusReporter(sys, locale, options, testing)
	if testing != nil {
		return report
	}
	watchmanager.Supervise()
	// The processes of content mappers would stay behind.
	canRestart := !options.RunExternalCode.IsTrue()
	return func(diagnostic *ast.Diagnostic) {
		switch diagnostic.MessageKey() {
		case diagnostics.Starting_compilation_in_watch_mode.Key():
			// The process before this one has said that a file changed.
			if !watchmanager.Restarted() {
				report(diagnostic)
			}
		case diagnostics.File_change_detected_Starting_incremental_compilation.Key():
			report(diagnostic)
			if canRestart {
				watchmanager.RestartIfLarge()
			}
		default:
			report(diagnostic)
			watchmanager.BuildDone()
		}
	}
}
