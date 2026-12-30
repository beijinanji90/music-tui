package mpv

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func findMPV(t *testing.T) string {
	t.Helper()
	if p, err := exec.LookPath("mpv"); err == nil {
		return p
	}
	p, err := filepath.Abs("../../third_party/mpv.app/Contents/MacOS/mpv")
	if err == nil {
		if st, statErr := os.Stat(p); statErr == nil && !st.IsDir() {
			return p
		}
	}
	t.Skip("mpv not available; skipping integration test")
	return ""
}

func testFile(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Skipf("missing testdata %s", name)
	}
	return p
}

func waitFor(t *testing.T, c *Client, timeout time.Duration, what string, pred func(Event) bool) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-c.Events:
			if pred(ev) {
				return
			}
		case <-deadline:
			t.Fatalf("timeout waiting for %s", what)
		}
	}
}

// TestPlaybackControls drives a real mpv (null audio output) through the same
// code paths the TUI uses: load, poll position, pause, seek, resume to EOF, volume.
func TestPlaybackControls(t *testing.T) {
	c, err := Start(findMPV(t), "--ao=null")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer c.Close()

	if err := c.LoadFile(testFile(t, "Sub/无人声 - 静默.wav")); err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	waitFor(t, c, 3*time.Second, "file-loaded", func(ev Event) bool { return ev.Kind == "file-loaded" })

	// position starts advancing
	var pos float64
	var ok bool
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pos, ok, err = c.GetFloat("time-pos")
		if err == nil && ok && pos > 0.05 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ok || pos <= 0 {
		t.Fatalf("time-pos not advancing: pos=%v ok=%v err=%v", pos, ok, err)
	}

	dur, _, _ := c.GetFloat("duration")
	if dur < 1.5 || dur > 2.5 {
		t.Fatalf("duration = %v, want ~2.0", dur)
	}

	// pause must freeze the position
	if err := c.SetPause(true); err != nil {
		t.Fatalf("SetPause: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	p1, _, _ := c.GetFloat("time-pos")
	time.Sleep(400 * time.Millisecond)
	p2, _, _ := c.GetFloat("time-pos")
	if p2-p1 > 0.2 || p2-p1 < -0.05 {
		t.Fatalf("position moved while paused: %.3f -> %.3f", p1, p2)
	}

	// seek while paused
	if err := c.SeekAbsolute(1.2); err != nil {
		t.Fatalf("SeekAbsolute: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	p3, _, _ := c.GetFloat("time-pos")
	if p3 < 0.9 || p3 > 1.6 {
		t.Fatalf("seek to 1.2 landed at %.3f", p3)
	}

	// resume and let it finish: mpv must report end-file/eof
	if err := c.SetPause(false); err != nil {
		t.Fatalf("SetPause(false): %v", err)
	}
	waitFor(t, c, 4*time.Second, "end-file eof", func(ev Event) bool {
		return ev.Kind == "end-file" && ev.Reason == "eof"
	})

	// volume round-trips
	if err := c.SetVolume(55); err != nil {
		t.Fatalf("SetVolume: %v", err)
	}
	vol, _, _ := c.GetFloat("volume")
	if vol != 55 {
		t.Fatalf("volume = %v, want 55", vol)
	}

	// idle: time-pos is unavailable (null), not an error
	if _, ok, err := c.GetFloat("time-pos"); err != nil || ok {
		t.Fatalf("after EOF: time-pos ok=%v err=%v, want ok=false err=nil", ok, err)
	}
}

// TestBadFile checks that a missing file surfaces as end-file/error (this is
// what drives the "skip and keep going" logic in the UI).
func TestBadFile(t *testing.T) {
	c, err := Start(findMPV(t), "--ao=null")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer c.Close()

	_ = c.LoadFile("/nonexistent/music-tui-missing-file.mp3")
	waitFor(t, c, 3*time.Second, "end-file error", func(ev Event) bool {
		return ev.Kind == "end-file" && ev.Reason == "error"
	})
}
