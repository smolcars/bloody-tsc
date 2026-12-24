package project

import (
	"context"

	"github.com/microsoft/TypeScript/tsc/internal/lsp/lsproto"
)

// Pause ends what runs all the time in the background. StartPerformanceTelemetry starts it again.
func (s *Session) Pause() { s.stopPerformanceTelemetry() }

// TakeOver is DidChangeWatchedFiles for changes that another server has told the editor about.
func (s *Session) TakeOver(ctx context.Context, changes []*lsproto.FileEvent) {
	s.DidChangeWatchedFiles(ctx, changes)
	s.cancelDiagnosticsRefresh()
}

// Knows returns how many files and names to import this session knows. It is more when another project was opened.
func (s *Session) Knows() int {
	snapshot := s.Snapshot()
	n := 0
	for _, p := range snapshot.ProjectCollection.Projects() {
		if p.Program != nil {
			n += len(p.Program.SourceFiles())
		}
	}
	if snapshot.AutoImports != nil {
		n += snapshot.AutoImports.Size()
	}
	return n
}
