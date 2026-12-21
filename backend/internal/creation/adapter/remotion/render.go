// Package remotion renders the studio's reviewed shots with the official Remotion CLI.
package remotion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

type Renderer struct{ Directory, Browser string }
type shotProps struct {
	Image      string `json:"image"`
	Audio      string `json:"audio"`
	Subtitle   string `json:"subtitle"`
	DurationMS int    `json:"durationMs"`
}

func (r Renderer) Render(ctx context.Context, inputs []domain.RenderInput, storage application.ArtifactStorage, key string) (string, int64, error) {
	runtimeDir, err := filepath.Abs(r.Directory)
	if err != nil {
		return "", 0, err
	}
	dir, err := os.MkdirTemp("", "apelles-render-")
	if err != nil {
		return "", 0, err
	}
	defer os.RemoveAll(dir)
	media := filepath.Join(dir, "media")
	if err = os.Mkdir(media, 0700); err != nil {
		return "", 0, err
	}
	props := struct {
		Shots []shotProps `json:"shots"`
	}{}
	files := map[string]string{}
	var total int64
	getFile := func(o domain.AssetObject) (string, error) {
		k := o.Key + "\x00" + o.Version
		if f, ok := files[k]; ok {
			return f, nil
		}
		ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "audio/mpeg": ".mp3", "audio/wav": ".wav", "audio/x-wav": ".wav", "audio/vnd.wave": ".wav"}[o.ContentType]
		total += o.Size
		if ext == "" || total > 256<<20 {
			return "", domain.ErrDeliveryNotReady
		}
		name := strconv.Itoa(len(files)) + ext
		obj, err := storage.Open(ctx, o.Key, o.Version)
		if err != nil {
			return "", err
		}
		defer obj.Body.Close()
		if obj.Size != o.Size || obj.Version != o.Version || obj.ContentType != o.ContentType {
			return "", application.ErrAssetObject
		}
		f, err := os.Create(filepath.Join(media, name))
		if err != nil {
			return "", err
		}
		n, err := io.Copy(f, io.LimitReader(obj.Body, o.Size+1))
		err = errors.Join(err, f.Close())
		if err != nil {
			return "", err
		}
		if n != o.Size {
			return "", application.ErrAssetObject
		}
		files[k] = name
		return name, nil
	}
	for _, input := range inputs {
		image, err := getFile(input.Image)
		if err != nil {
			return "", 0, err
		}
		audio, err := getFile(input.Audio)
		if err != nil {
			return "", 0, err
		}
		props.Shots = append(props.Shots, shotProps{image, audio, input.Subtitle, input.DurationMS})
	}
	data, err := json.Marshal(props)
	if err != nil {
		return "", 0, err
	}
	config := filepath.Join(dir, "props.json")
	if err = os.WriteFile(config, data, 0600); err != nil {
		return "", 0, err
	}
	output := filepath.Join(dir, "episode.mp4")
	args := []string{"render", "episode.jsx", "Episode", output, "--props=" + config, "--public-dir=" + media, "--concurrency=2", "--codec=h264", "--audio-codec=aac", "--log=error"}
	if r.Browser != "" {
		args = append(args, "--browser-executable="+r.Browser)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(runtimeDir, "node_modules", ".bin", "remotion"), args...)
	cmd.Dir = runtimeDir
	// The private renderer receives resolved local files; provider secrets stay with Go.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "REMOTION_DISABLE_TELEMETRY=1"}
	if err := runRenderer(ctx, cmd); err != nil {
		return "", 0, fmt.Errorf("render episode: %w", err)
	}
	f, err := os.Open(output)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if stat.Size() <= 0 || stat.Size() > 128<<20 {
		return "", 0, application.ErrAssetObject
	}
	version, err := storage.SaveArtifact(ctx, key, f, stat.Size())
	return version, stat.Size(), err
}
