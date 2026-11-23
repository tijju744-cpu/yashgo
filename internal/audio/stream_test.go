package audio

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestNextPacketReportsProcessFailureAtEOF(t *testing.T) {
	if os.Getenv("AUDIO_STREAM_FAILURE_HELPER") == "1" {
		_, _ = os.Stderr.WriteString("simulated ffmpeg failure\n")
		os.Exit(7)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestNextPacketReportsProcessFailureAtEOF$")
	cmd.Env = append(os.Environ(), "AUDIO_STREAM_FAILURE_HELPER=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := newBoundedBuffer(8 << 10)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	stream := &Stream{
		cmd:    cmd,
		stdout: stdout,
		reader: newOggReader(stdout),
		stderr: stderr,
	}
	_, err = stream.NextPacket()
	stream.Close()
	if err == nil {
		t.Fatal("NextPacket returned success after the process failed")
	}
	if !strings.Contains(err.Error(), "simulated ffmpeg failure") {
		t.Fatalf("NextPacket error = %v, want process diagnostics", err)
	}
}
