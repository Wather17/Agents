package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestReplaceExecutableWhileRunning(t *testing.T) {
	const childEnv = "AGENT_TEST_HOLD_EXECUTABLE"
	if os.Getenv(childEnv) == "1" {
		fmt.Println("ready")
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
		return
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "running.exe")
	replacement := filepath.Join(dir, "downloaded.exe")
	if err := os.WriteFile(target, original, 0o755); err != nil {
		t.Fatal(err)
	}
	replacementData := append(bytes.Clone(original), []byte("test overlay")...)
	if err := os.WriteFile(replacement, replacementData, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, target, "-test.run=^TestReplaceExecutableWhileRunning$")
	cmd.Env = environmentWithValue(os.Environ(), childEnv, "1")
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("waiting for running binary: %q, %v", line, err)
	}

	err = replaceExecutable(replacement, target)
	if err != nil {
		t.Fatalf("expected rename-aside replacement of running executable to succeed: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(data, replacementData) {
		t.Fatalf("running executable did not receive replacement bytes: %v", err)
	}
}
