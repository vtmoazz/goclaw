package protocol

import (
	"encoding/json"
	"testing"
)

func TestIsAudioFile(t *testing.T) {
	for path, want := range map[string]bool{"a.mp3": true, "b.M4A": true, "c.ogg": true, "d.jpg": false, "e.pdf": false} {
		if got := IsAudioFile(path); got != want {
			t.Errorf("IsAudioFile(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestVoiceParams(t *testing.T) {
	sess := &Session{IMEI: "imei"}
	g, err := voiceParams(sess, "200", ThreadTypeGroup, "https://f/v.mp3", 42)
	if err != nil {
		t.Fatal(err)
	}
	if g["grid"] != "200" || g["visibility"] != 0 || g["msgType"] != 3 || g["toId"] != nil {
		t.Fatalf("group params = %v", g)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(g["msgInfo"].(string)), &info); err != nil {
		t.Fatal(err)
	}
	if info["voiceUrl"] != "https://f/v.mp3" || info["m4aUrl"] != "https://f/v.mp3" || info["fileSize"] != float64(42) {
		t.Fatalf("msgInfo = %v", info)
	}
	u, _ := voiceParams(sess, "100", ThreadTypeUser, "https://f/v.mp3", 42)
	if u["toId"] != "100" || u["grid"] != nil || u["visibility"] != nil {
		t.Fatalf("user params = %v", u)
	}
}
