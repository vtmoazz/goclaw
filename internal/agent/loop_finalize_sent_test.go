package agent

import (
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/tools"
)

func TestDropSentMedia(t *testing.T) {
	dm := tools.NewDeliveredMedia()
	dm.MarkSent("/ws/tts/a.mp3")
	dm.Mark("/ws/report.pdf") // queued by write_file: still delivered with the reply
	got := dropSentMedia([]MediaResult{{Path: "/ws/tts/a.mp3"}, {Path: "/ws/report.pdf"}}, dm)
	if len(got) != 1 || got[0].Path != "/ws/report.pdf" {
		t.Fatalf("dropSentMedia = %v", got)
	}
	if got := dropSentMedia([]MediaResult{{Path: "x"}}, nil); len(got) != 1 {
		t.Fatalf("nil tracker dropped media: %v", got)
	}
}
