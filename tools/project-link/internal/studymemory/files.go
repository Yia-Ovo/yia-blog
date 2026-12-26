package studymemory

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func workspaceRoot(path string) (*os.Root, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("study workspace is not a real directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	held, err := root.Stat(".")
	if err != nil || !os.SameFile(info, held) {
		root.Close()
		return nil, errors.New("study workspace changed")
	}
	return root, nil
}

func readBounded(root *os.Root, path string, max int64) ([]byte, error) {
	parts := strings.Split(filepath.ToSlash(path), "/")
	var paths []string
	var infos []os.FileInfo
	current := ""
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, errors.New("invalid study relative path")
		}
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (i < len(parts)-1 && !info.IsDir()) || (i == len(parts)-1 && !info.Mode().IsRegular()) {
			return nil, errors.New("study path contains a link or nonregular file")
		}
		paths = append(paths, current)
		infos = append(infos, info)
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	held, err := file.Stat()
	if err != nil || !os.SameFile(infos[len(infos)-1], held) {
		return nil, errors.New("study file changed")
	}
	raw, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > max || !utf8.Valid(raw) {
		return nil, errors.New("study file is too large or invalid UTF-8")
	}
	for i, path := range paths {
		info, err := root.Lstat(path)
		if err != nil || !os.SameFile(infos[i], info) || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("study path changed")
		}
	}
	return raw, nil
}

func ensureDirectory(root *os.Root, path string) error {
	current := ""
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("invalid study directory")
		}
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err = root.Mkdir(current, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			info, err = root.Lstat(current)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("study directory contains a link")
		}
	}
	return nil
}

func writeAtomic(root *os.Root, path string, raw []byte) error {
	if err := ensureDirectory(root, filepath.Dir(path)); err != nil {
		return err
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	tmp := path + ".tmp-" + hex.EncodeToString(random[:])
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = file.Write(raw)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ensureDirectory(root, filepath.Dir(path)); err != nil {
		return err
	}
	return root.Rename(tmp, path)
}
