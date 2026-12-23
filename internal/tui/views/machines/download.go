package machines

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
)

// download is an ISO on its way to this computer.
type download struct {
	got    atomic.Int64
	cancel context.CancelFunc
}

// Write counts what came.
func (dl *download) Write(b []byte) (int, error) {
	dl.got.Add(int64(len(b)))
	return len(b), nil
}

// save downloads an ISO into the user's Downloads folder. It goes on when the
// page is left.
func save(a *app.App, i core.ISO) {
	all := memoryOf(a).downloads
	if all[i.ID] != nil {
		return
	}
	ctx, cancel := context.WithCancel(a.Context())
	defer cancel()
	dl := &download{cancel: cancel}
	all[i.ID] = dl
	defer delete(all, i.ID)
	a.Go(func() {
		for a.Sleep(300*time.Millisecond) && all[i.ID] == dl { // each turn draws the meter again
		}
	})
	a.Saving.Add(1)
	defer a.Saving.Done()
	dir, err := downloads()
	path := ""
	if err == nil {
		path, err = store(dir, filepath.Base(i.File), func(w io.Writer) error {
			return a.API.DownloadISO(ctx, i.ID, io.MultiWriter(w, dl))
		})
	}
	switch {
	case err == nil:
		a.Toast(app.Toast{Kind: app.ToastOK, Title: "Downloaded", Text: path})
	case ctx.Err() != nil:
		a.Note("Download cancelled")
	default:
		a.Report(err, "Could not download "+i.File)
	}
}

// downloads is the folder this user's downloads go to.
func downloads() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	for _, dir := range []string{os.Getenv("XDG_DOWNLOAD_DIR"), filepath.Join(home, "Downloads")} {
		if st, err := os.Stat(dir); err == nil && st.IsDir() && filepath.IsAbs(dir) {
			return dir, nil
		}
	}
	return home, nil
}

// store writes a new file in dir, under a temporary name until it is whole. It
// never replaces a file.
func store(dir, name string, write func(io.Writer) error) (string, error) {
	path := filepath.Join(dir, name)
	taken := fmt.Errorf("%s is already there: move it away to download it again", path)
	if _, err := os.Lstat(path); err == nil {
		return "", taken
	}
	tmp, err := os.CreateTemp(dir, name+".*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	err = write(tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	// The name is taken first, by this file or not at all: a rename alone would replace one made meanwhile.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return "", taken
	}
	if err != nil {
		return "", err
	}
	f.Close()
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}
