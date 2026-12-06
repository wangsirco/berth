package files

// Moving and copying several files or folders into another folder. Everything is checked
// before anything is touched: a name already taken in the target folder, or a folder
// being put inside itself, stops the whole move. A move across disks (where a plain
// rename cannot work) copies and then removes the original.

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/wangsirco/berth/internal/errs"
)

// planInto checks every path against the target folder and returns the new paths in order.
func planInto(root string, paths []string, dest string) ([]string, []string, string, error) {
	dest, err := resolve(root, dest)
	if err != nil {
		return nil, nil, "", err
	}
	if st, err := os.Stat(dest); err != nil {
		return nil, nil, "", fsErr(err, dest)
	} else if !st.IsDir() {
		return nil, nil, "", errs.New(400, "files.not_dir", "path", dest)
	}
	from := make([]string, 0, len(paths))
	to := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, p := range paths {
		p, err := resolve(root, p)
		if err != nil {
			return nil, nil, "", err
		}
		if _, err := os.Lstat(p); err != nil {
			return nil, nil, "", fsErr(err, p)
		}
		if p == dest || within(p, dest) {
			return nil, nil, "", errs.New(400, "files.into_itself", "path", p)
		}
		t := filepath.Join(dest, filepath.Base(p))
		if seen[t] {
			return nil, nil, "", errs.New(409, "files.exists", "path", t)
		}
		seen[t] = true
		if _, err := os.Lstat(t); err == nil {
			return nil, nil, "", errs.New(409, "files.exists", "path", t)
		}
		from, to = append(from, p), append(to, t)
	}
	return from, to, dest, nil
}

// Move puts each path into dest and returns where they went.
func Move(ctx context.Context, root string, paths []string, dest string, progress func(string)) ([]string, error) {
	from, to, _, err := planInto(root, paths, dest)
	if err != nil {
		return nil, err
	}
	done := []string{}
	for i := range from {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		progress(filepath.Base(from[i]))
		err := moveAcross(from[i], to[i])
		if err != nil {
			return done, fsErr(err, from[i])
		}
		done = append(done, to[i])
	}
	return done, nil
}

// Copy copies each path into dest (folders with everything in them) and returns the copies.
func Copy(ctx context.Context, root string, paths []string, dest string, progress func(string)) ([]string, error) {
	from, to, _, err := planInto(root, paths, dest)
	if err != nil {
		return nil, err
	}
	done := []string{}
	for i := range from {
		progress(filepath.Base(from[i]))
		if err := copyAll(ctx, from[i], to[i]); err != nil {
			os.RemoveAll(to[i])
			return done, fsErr(err, from[i])
		}
		done = append(done, to[i])
	}
	return done, nil
}

// copyAll copies a file, link or folder, keeping modes, owners and times.
func copyAll(ctx context.Context, src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.Symlink(l, t); err != nil {
				return err
			}
		case info.IsDir():
			if err := os.Mkdir(t, info.Mode().Perm()); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copyFile(p, t, info.Mode().Perm()); err != nil {
				return err
			}
		default:
			return nil // sockets, devices: skipped
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			_ = os.Lchown(t, int(st.Uid), int(st.Gid))
		}
		if info.Mode()&os.ModeSymlink == 0 {
			_ = os.Chmod(t, info.Mode().Perm()|info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky))
			_ = os.Chtimes(t, info.ModTime(), info.ModTime())
		}
		return nil
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
