package local

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// EnsurePrivate creates dir if needed and makes sure that only the current
// user can get into it. On Windows, SYSTEM and Administrators keep access too.
// Files and folders made inside inherit that.
//
// It refuses a folder that anyone else can already open, because its contents
// can't be trusted, and a path that someone else could point elsewhere.
func EnsurePrivate(dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("%s is not a full path", dir)
	}
	dir = filepath.Clean(dir)
	if err := checkLinks(dir, 0); err != nil {
		return err
	}
	switch info, err := os.Lstat(dir); {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return fmt.Errorf("create the folder above %s: %w", dir, err)
		}
		// Another process may have made it a moment ago. The check below
		// covers that.
		if err := makePrivate(dir); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	case err != nil:
		return fmt.Errorf("check %s: %w", dir, err)
	case isLink(info):
		return fmt.Errorf("%s is a link. agentdeck needs a real folder there", dir)
	case !info.IsDir():
		return fmt.Errorf("%s is a file. agentdeck needs a folder there", dir)
	}
	return verifyPrivate(dir)
}

// CheckPrivate is EnsurePrivate for a folder that has to exist already.
func CheckPrivate(dir string) error {
	if _, err := os.Lstat(dir); err != nil {
		return err
	}
	return EnsurePrivate(dir)
}

func isLink(info fs.FileInfo) bool {
	// Go reports a Windows junction as irregular.
	return !info.IsDir() && info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

const maxLinks = 40

// checkLinks walks path from the top and refuses any link on the way that
// someone else could change. The part that does not exist yet is fine.
func checkLinks(path string, followed int) error {
	if followed > maxLinks {
		return errors.New("the path runs through too many links")
	}
	at := filepath.VolumeName(path) + string(filepath.Separator)
	names := strings.Split(strings.TrimPrefix(path, at), string(filepath.Separator))
	for i, name := range names {
		parent := at
		at = filepath.Join(parent, name)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("check %s: %w", at, err)
		}
		if !isLink(info) {
			continue
		}
		if err := checkLinkOwner(at, parent); err != nil {
			return err
		}
		target, err := os.Readlink(at)
		if err != nil {
			return fmt.Errorf("follow the link %s: %w", at, err)
		}
		rest := filepath.Join(names[i+1:]...)
		return checkLinks(filepath.Join(absoluteTarget(parent, target), rest), followed+1)
	}
	return nil
}

func absoluteTarget(parent, target string) string {
	switch {
	case filepath.IsAbs(target):
		return target
	case target != "" && os.IsPathSeparator(target[0]): // Windows: the top of the same drive
		return filepath.VolumeName(parent) + target
	}
	return filepath.Join(parent, target)
}

func errRedirectable(link string) error {
	return fmt.Errorf("%s is a link that someone else on this computer could change. Set %s to a folder that does not go through it", link, HomeVariable)
}

// WritePrivate replaces the file at path in one step, so a reader sees either
// the old or the new contents. The file must be in a folder that EnsurePrivate
// has checked.
func WritePrivate(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer func() {
		if err != nil {
			os.Remove(tmp.Name())
			err = fmt.Errorf("write %s: %w", path, err)
		}
	}()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return replaceFile(tmp.Name(), path)
}
