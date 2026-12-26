package repo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// openArticleImageReadFile 允许其他实例移动文件，不让自身读句柄阻塞不覆盖发布。
func openArticleImageReadFile(path string) (*os.File, error) {
	name, err := articleImageWindowsReadPath(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	pointer, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	handle, err := windows.CreateFile(pointer, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, &os.PathError{Op: "open", Path: path, Err: errors.New("invalid article image file handle")}
	}
	return file, nil
}

// articleImageWindowsReadPath 保留普通路径语义，并为长路径与 UNC 添加扩展前缀。
func articleImageWindowsReadPath(path string) (string, error) {
	name, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(name, `\\?\`) || len(name) < 248 {
		return name, nil
	}
	if strings.HasPrefix(name, `\\`) {
		return `\\?\UNC\` + name[2:], nil
	}
	return `\\?\` + name, nil
}

func retryableArticleImageRead(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
