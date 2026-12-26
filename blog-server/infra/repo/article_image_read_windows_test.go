package repo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestArticleImageReadHandleAllowsDeletionSharingOnWindows(t *testing.T) {
	directory := t.TempDir()
	target, moved := filepath.Join(directory, "read-target"), filepath.Join(directory, "moved-target")
	data := avatarFilePNG(t)
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := openArticleImageReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := os.Rename(target, moved); err != nil {
		t.Fatalf("article image reader blocked a concurrent move: %v", err)
	}
	if got, err := os.ReadFile(moved); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("shared reader changed image bytes: %v", err)
	}
}

func TestArticleImageReadWaitsForExternalHandleOnWindows(t *testing.T) {
	r, held, name, data := lockedArticleImageTarget(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	type outcome struct {
		data []byte
		err  error
	}
	started, finished := make(chan struct{}), make(chan outcome, 1)
	go func() {
		close(started)
		got, err := r.Read(ctx, name)
		result := outcome{err: err}
		if got != nil {
			result.data = got.Data
		}
		finished <- result
	}()
	<-started
	select {
	case result := <-finished:
		t.Fatalf("read did not wait for the external handle: %v", result.err)
	case <-time.After(20 * time.Millisecond):
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-finished:
		if result.err != nil || !bytes.Equal(result.data, data) {
			t.Fatalf("read after handle release: %v", result.err)
		}
	case <-ctx.Done():
		t.Fatalf("read did not finish after handle release: %v", ctx.Err())
	}
}

func TestArticleImageExternalHandleWaitHonorsCancellationOnWindows(t *testing.T) {
	for _, action := range []string{"read", "save"} {
		t.Run(action, func(t *testing.T) {
			r, held, name, data := lockedArticleImageTarget(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			started, finished := make(chan struct{}), make(chan error, 1)
			go func() {
				close(started)
				var err error
				if action == "read" {
					_, err = r.Read(ctx, name)
				} else {
					_, err = r.Save(ctx, data)
				}
				finished <- err
			}()
			<-started
			select {
			case err := <-finished:
				t.Fatalf("operation did not wait for the external handle: %v", err)
			case <-time.After(20 * time.Millisecond):
			}
			cancel()
			select {
			case err := <-finished:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("sharing conflict hid cancellation: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("canceled operation remained blocked by the external handle")
			}
			if err := held.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := r.Read(context.Background(), name)
			if err != nil || !bytes.Equal(got.Data, data) {
				t.Fatalf("cancellation changed the immutable image: %v", err)
			}
			entries, err := os.ReadDir(r.directory)
			if err != nil || len(entries) != 1 {
				t.Fatalf("canceled operation left temporary files: %v %v", entries, err)
			}
		})
	}
}

func TestArticleImageExternalHandleRetriesAreBoundedOnWindows(t *testing.T) {
	r, _, name, _ := lockedArticleImageTarget(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := r.Read(ctx, name); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("permanent sharing conflict changed its error: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("reader waited until the caller deadline instead of bounding sharing retries")
	}
}

// lockedArticleImageTarget 在文件创建时持有独占句柄，确定性阻止其他读句柄。
func lockedArticleImageTarget(t *testing.T) (*ArticleImageFileRepo, *os.File, string, []byte) {
	t.Helper()
	r := NewArticleImageFileRepo(t.TempDir())
	data := avatarFilePNG(t)
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + ".png"
	path := filepath.Join(r.directory, name)
	windowsPath, err := articleImageWindowsReadPath(path)
	if err != nil {
		t.Fatal(err)
	}
	pointer, err := windows.UTF16PtrFromString(windowsPath)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(pointer, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		t.Fatal("invalid external test handle")
	}
	t.Cleanup(func() { _ = file.Close() })
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := file.Sync(); err != nil {
		t.Fatal(err)
	}
	return r, file, name, data
}
