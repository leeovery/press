package fakemac

import (
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// An archive ditto or tar makes is a file naming what it holds, which is kept
// aside in the Mac's store, Home/fakestore/<n>: unpacking copies it back.

// pack makes the archive at archive of names in folder.
func (m *Mac) pack(archive, folder string, names []string) error {
	m.mu.Lock()
	m.packed++
	n := m.packed
	m.mu.Unlock()
	store := filepath.Join(m.Home, "fakestore", strconv.Itoa(n))
	for _, name := range names {
		if err := copyTree(filepath.Join(folder, name), filepath.Join(store, name)); err != nil {
			return err
		}
	}
	listed, err := json.Marshal(names)
	if err != nil {
		return fmt.Errorf("fakemac: pack %s: %w", archive, err)
	}
	text := fmt.Sprintf("archive %s %d\n%s", filepath.Base(archive), n, listed)
	if err := os.WriteFile(archive, []byte(text), 0o644); err != nil {
		return fmt.Errorf("fakemac: pack %s: %w", archive, err)
	}
	return nil
}

// unpack copies what the archive at archive holds into into.
func (m *Mac) unpack(archive, into string) error {
	data, err := os.ReadFile(archive)
	if err != nil {
		return fmt.Errorf("fakemac: unpack %s: %w", archive, err)
	}
	head, listed, _ := strings.Cut(string(data), "\n")
	fields := strings.Fields(head)
	var names []string
	if len(fields) != 3 || fields[0] != "archive" || json.Unmarshal([]byte(listed), &names) != nil {
		return fmt.Errorf("fakemac: %s isn't an archive the Mac made", archive)
	}
	store := filepath.Join(m.Home, "fakestore", fields[2])
	for _, name := range names {
		if err := copyTree(filepath.Join(store, name), filepath.Join(into, name)); err != nil {
			return err
		}
	}
	return nil
}

// copyTree copies the file or folder src to dst, with its modes, whatever
// the umask, and its symbolic links, as ditto does.
func copyTree(src, dst string) error {
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			if err := os.MkdirAll(to, info.Mode().Perm()); err != nil {
				return err
			}
			return os.Chmod(to, info.Mode().Perm())
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		}
		return copyFile(path, to, info.Mode().Perm())
	})
	if err != nil {
		return fmt.Errorf("fakemac: copy %s: %w", src, err)
	}
	return nil
}

// copyFile copies the file from to to, with mode, whatever the umask.
func copyFile(from, to string, mode fs.FileMode) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(to, data, mode); err != nil {
		return err
	}
	return os.Chmod(to, mode)
}
