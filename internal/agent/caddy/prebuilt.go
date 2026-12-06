package caddy

// The edge image comes ready-made: Berth publishes it as a file on its GitHub releases, and
// the SHA-256 of each file is written here, so a new server downloads it, checks it and loads
// it into Docker in a minute instead of compiling Caddy for a quarter of an hour (which small
// machines may not even manage). The name berth/caddy is never looked up on Docker Hub
// (pull_policy: never in the stack): whoever might own that name there cannot slip an image
// in. If the download fails, the image is built here from the Dockerfile, as before.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wangsirco/berth/internal/sysexec"
)

type prebuilt struct {
	URL    string
	SHA256 string
}

const releaseBase = "https://github.com/wangsirco/berth/releases/download/edge-caddy-2.11-3/"

// Prebuilt: image tag → its file for this machine's architecture (arm64 only for now)
var Prebuilt = map[string]map[string]prebuilt{
	Image:    {"arm64": {URL: releaseBase + "berth-caddy_2.11-3_linux_arm64.tar.gz", SHA256: "c308b4084d01f240d7033baf4c816bcd74e34c9bcf40e47d25cf36d430f6153f"}},
	ImageWAF: {"arm64": {URL: releaseBase + "berth-caddy_2.11-3-waf_linux_arm64.tar.gz", SHA256: "d0d865647cbe2e3b205f9139d69283f7b5d2729e4de1e1bdcb398e5f26752ab1"}},
}

func imagePresent(ctx context.Context, tag string) bool {
	return exec.CommandContext(ctx, "docker", "image", "inspect", tag).Run() == nil
}

// EnsureImage makes sure the edge image is on this machine: already there, downloaded
// ready-made (checked against its SHA-256), or built from the Dockerfile in dir.
func EnsureImage(ctx context.Context, tag, dir string, log func(string)) error {
	if imagePresent(ctx, tag) {
		return nil
	}
	if p, ok := Prebuilt[tag][runtime.GOARCH]; ok {
		log("downloading the ready-made website entry image " + tag)
		if err := loadPrebuilt(ctx, p, tag); err == nil {
			return nil
		} else {
			log("ready-made image not used (" + err.Error() + "); building it here instead, this can take a while")
		}
	}
	c, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(c, "docker", "compose", "--project-directory", dir, "-p", Project, "-f", filepath.Join(dir, "compose.yaml"), "build").CombinedOutput()
	if err != nil {
		return fmt.Errorf("building %s: %s", tag, lastLines(string(out), 8))
	}
	return nil
}

func loadPrebuilt(ctx context.Context, p prebuilt, tag string) error {
	c, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(c, "GET", p.URL, nil)
	req.Header.Set("User-Agent", "berth")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	// on disk, not in /tmp: see sysexec.DiskTemp
	f, err := os.CreateTemp(sysexec.DiskTemp(), "berth-edge-*.tar.gz")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 512<<20)); err != nil {
		f.Close()
		return err
	}
	f.Close()
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, p.SHA256) {
		return fmt.Errorf("checksum does not match (got %s…)", got[:12])
	}
	// docker load reads the whole file: in a scope of its own, so that reading does not
	// count against the agent's memory budget (it stalled there on fresh installs)
	name, args := sysexec.Scoped("docker", "load", "-i", f.Name())
	out, err := exec.CommandContext(c, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker load: %s", lastLines(string(out), 3))
	}
	if !imagePresent(ctx, tag) {
		return fmt.Errorf("the file did not contain %s", tag)
	}
	return nil
}
