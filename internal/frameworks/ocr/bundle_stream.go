package ocr

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type exportStream struct {
	name  string
	write func(io.Writer) error
}

func (s *ledgerSequence) writeExportStage(stage *os.File, stagePath string, tracked *createdStage, export *exportStage) error {
	if len(export.pages) > 0 {
		if err := s.writeExportPages(stage, stagePath, tracked, export); err != nil {
			return err
		}
	}
	for _, stream := range export.streams {
		if filepath.Base(stream.name) != stream.name || export.references[stream.name].SHA256 == "" {
			return errors.New("invalid streamed bundle member")
		}
		name, write := stream.name, stream.write
		buffered := func(w io.Writer) error {
			b := bufio.NewWriterSize(w, 1024*1024)
			if err := write(b); err != nil {
				return err
			}
			return b.Flush()
		}
		if err := s.writeExclusiveStream(stage, name, buffered, func(f *os.File) error { return tracked.record(name, f, false) }); err != nil {
			return err
		}
	}
	return nil
}

func (s *ledgerSequence) writeExclusiveStream(dir *os.File, name string, write func(io.Writer) error, created func(*os.File) error) error {
	if name == "" || filepath.Base(name) != name || name == "." || name == ".." {
		return errors.New("invalid OCR state name")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errors.New("cannot create OCR state")
	}
	f := os.NewFile(uintptr(fd), "OCR state")
	defer func() { _ = f.Close() }()
	if created != nil {
		if err = created(f); err != nil {
			return err
		}
	}
	if err = unix.Fchmod(fd, 0600); err != nil {
		return errors.New("cannot set OCR state mode")
	}
	if err = write(f); err != nil {
		return errors.New("cannot write OCR state")
	}
	if err = syncFile(f); err != nil {
		return errors.New("cannot sync OCR state")
	}
	if err = syncDirectory(dir); err != nil {
		return errors.New("cannot sync OCR state directory")
	}
	return nil
}
