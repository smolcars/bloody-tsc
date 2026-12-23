package project

import (
	"context"

	"github.com/microsoft/TypeScript/tsc/internal/lsp/lsproto"
)

// OpenFile returns the text and the version of a file that the editor has open.
func (s *Session) OpenFile(ctx context.Context, uri lsproto.DocumentUri) (text string, version int32, ok bool) {
	// Takes in the changes that wait. With the file, or its project would be made from scratch.
	s.getSnapshot(ctx, ResourceRequest{Documents: []lsproto.DocumentUri{uri}}, false)
	name := uri.FileName()
	for _, overlay := range s.fs.Overlays() {
		if overlay.FileName() == name {
			return overlay.OriginalText(), overlay.Version(), true
		}
	}
	return "", 0, false
}
