//go:build !windows

package repo

import "os"

func openArticleImageReadFile(path string) (*os.File, error) { return os.Open(path) }

func retryableArticleImageRead(error) bool { return false }
