package fixture

import (
	"io"
	"path/filepath"
)

func (b *CaptureBinding) Read(p []byte) (int, error) { return b.Manifest.Read(p) }
func (b *CaptureBinding) Seek(offset int64, whence int) (int64, error) {
	return b.Manifest.Seek(offset, whence)
}
func (b *CaptureBinding) validateManifest() error {
	if err := b.validateDirectories(); err != nil {
		return err
	}
	if err := validateSame(b.manifestDir, filepath.Base(b.data.Manifest), b.Manifest, false); err != nil {
		return err
	}
	if err := validateSame(b.bindingDir, "binding.json", b.bindingFile, false); err != nil {
		return err
	}
	return b.verifyContent()
}

func (b *CaptureBinding) Write(p []byte) (int, error) {
	if err := b.validateManifest(); err != nil {
		return 0, err
	}
	if _, err := b.Manifest.Seek(0, io.SeekEnd); err != nil {
		return 0, err
	}
	return b.Manifest.Write(p)
}
func (b *CaptureBinding) Sync() error {
	if err := b.validateManifest(); err != nil {
		return err
	}
	if err := b.Manifest.Sync(); err != nil {
		return err
	}
	return b.validateManifest()
}
