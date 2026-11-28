//go:build linux

package ocr

import "os"

func syncFilePlatform(file *os.File) error { return file.Sync() }
