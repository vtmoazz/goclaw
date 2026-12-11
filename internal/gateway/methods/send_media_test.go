package methods

import "testing"

func TestSendMediaAttachmentsRejectsOutsideWorkspace(t *testing.T) {
	for _, p := range []string{"/etc/passwd", "/app/workspace/../data/config.json", "relative.mp3"} {
		if _, err := sendMediaAttachments([]string{p}); err == nil {
			t.Errorf("path %q accepted", p)
		}
	}
	if got, err := sendMediaAttachments(nil); err != nil || got != nil {
		t.Fatalf("no media: got %v, %v", got, err)
	}
}
