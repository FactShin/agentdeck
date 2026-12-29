package install

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Apply writes a change that Plan or Remove worked out. It keeps a copy of the
// old file first and replaces the file in one step, so that a tool reading it
// at the same moment sees either the old or the new one. If the file changed
// since the change was worked out, nothing is written.
func Apply(c Change) error {
	if c.Empty() {
		return nil
	}
	if err := c.unchanged(); err != nil {
		return fmt.Errorf("write %s: %w. Nothing was changed", c.Path, err)
	}
	if c.exists {
		if err := writeNew(c.Backup, c.before, c.file); err != nil {
			return fmt.Errorf("keep a copy of %s: %w. Nothing was changed", c.Path, err)
		}
	} else if err := os.MkdirAll(filepath.Dir(c.file), 0o700); err != nil {
		return fmt.Errorf("create the folder for %s: %w", c.Path, err)
	}
	if err := c.swapIn(); err != nil {
		if c.exists {
			_ = os.Remove(c.Backup)
		}
		return fmt.Errorf("write %s: %w. Nothing was changed", c.Path, err)
	}
	return c.verify()
}

// swapIn writes the new content next to the file and moves it into place.
func (c Change) swapIn() error {
	like := ""
	if c.exists {
		like = c.file
	}
	temp := fmt.Sprintf("%s.agentdeck-%d.tmp", c.file, os.Getpid())
	if err := writeNew(temp, c.after, like); err != nil {
		return err
	}
	err := c.replaceWith(temp)
	if err != nil {
		_ = os.Remove(temp)
	}
	return err
}

// replaceWith tries for a moment, because on Windows a virus scanner or another
// program can hold the file open. That program may be saving it, so every try
// looks at the content again.
func (c Change) replaceWith(temp string) error {
	var err error
	for range 10 {
		if err := c.unchanged(); err != nil {
			return err
		}
		if err = os.Rename(temp, c.file); err == nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

func (c Change) unchanged() error {
	now, err := os.ReadFile(c.file)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if exists != c.exists || !bytes.Equal(now, c.before) {
		return errors.New("something else changed the file at the same time, so try again")
	}
	return nil
}

func (c Change) verify() error {
	now, err := os.ReadFile(c.file)
	if err == nil && bytes.Equal(now, c.after) {
		if _, err = parseDocument(now); err == nil {
			return nil
		}
	}
	if err == nil {
		err = errors.New("it does not hold what was written")
	}
	if c.exists {
		return fmt.Errorf("check %s: %w. The old file is in %s", c.Path, err, c.Backup)
	}
	return fmt.Errorf("check %s: %w", c.Path, err)
}

// writeNew creates a file that must not exist yet. It gets the access rights of
// like before anything is written to it, or is private if like is empty.
func writeNew(path string, content []byte, like string) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if like != "" {
		if err := copyAccess(like, path); err != nil {
			return fmt.Errorf("copy the access rights: %w", err)
		}
	}
	if _, err := file.Write(content); err != nil {
		return err
	}
	return file.Sync()
}
