//go:build unix

package creation_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/remotion"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

func TestRenderCancellationStopsChild(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "node_modules", ".bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	// The encoder stand-in ignores TERM independently of its parent.
	fixture := `#!/bin/sh
sh -c 'trap "" TERM; echo $$ > child.pid; exec sleep 60' &
wait
`
	if err := os.WriteFile(filepath.Join(bin, "remotion"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, _, err := (remotion.Renderer{Directory: dir}).Render(ctx, nil, nil, "unused"); done <- err }()
	var pid int
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		raw, _ := os.ReadFile(filepath.Join(dir, "child.pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		if pid > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if pid <= 0 {
		t.Fatal("renderer child did not start")
	}
	t.Cleanup(func() {
		if err := syscall.Kill(pid, 0); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("renderer did not stop")
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("renderer child survived cancellation")
}

func TestRemotionCancellationClosesBrowser(t *testing.T) {
	runtimeDir, browser := os.Getenv("STUDIO_RENDER_RUNTIME"), os.Getenv("STUDIO_RENDER_BROWSER")
	if runtimeDir == "" || browser == "" {
		t.Skip("set STUDIO_RENDER_RUNTIME and STUDIO_RENDER_BROWSER for real-browser cancellation")
	}
	e := newAssetFixture(t)
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "browser")
	if err := os.WriteFile(filepath.Join(dir, "target"), []byte(browser), 0600); err != nil {
		t.Fatal(err)
	}
	fixture := `#!/bin/sh
dir=$(dirname "$0")
echo $$ > "$dir/browser.pid"
exec "$(cat "$dir/target")" "$@"
`
	if err := os.WriteFile(wrapper, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	wav := pilotWAV()
	e.bucket.put("image", "v", "image/png", e.data)
	e.bucket.put("voice", "v", "audio/wav", wav)
	input := domain.RenderInput{Image: domain.AssetObject{Key: "image", Version: "v", ContentType: "image/png", Size: int64(len(e.data))},
		Audio: domain.AssetObject{Key: "voice", Version: "v", ContentType: "audio/wav", Size: int64(len(wav))}, DurationMS: 120000, Subtitle: "取消测试"}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := (remotion.Renderer{Directory: runtimeDir, Browser: wrapper}).Render(ctx, []domain.RenderInput{input}, e.bucket, "test")
		done <- err
	}()
	var pid int
	for pid <= 0 {
		select {
		case err := <-done:
			t.Fatalf("render ended before browser started: %v", err)
		case <-time.After(30 * time.Millisecond):
			raw, _ := os.ReadFile(filepath.Join(dir, "browser.pid"))
			pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		}
	}
	// Wait for a real browser helper to start, so this exercises the detached group.
	var helper int
	for helper <= 0 {
		if ctx.Err() != nil {
			t.Fatal("browser did not spawn helpers")
		}
		list, _ := exec.CommandContext(ctx, "pgrep", "-P", strconv.Itoa(pid)).Output()
		if values := strings.Fields(string(list)); len(values) > 0 {
			helper, _ = strconv.Atoi(values[len(values)-1])
		}
		if helper <= 0 {
			time.Sleep(30 * time.Millisecond)
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, id := range []int{pid, helper} {
		ended := false
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			if errors.Is(syscall.Kill(id, 0), syscall.ESRCH) {
				ended = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !ended {
			t.Fatalf("browser process %d remained after renderer cancellation", id)
		}
	}
}
