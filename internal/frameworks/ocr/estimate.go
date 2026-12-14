package ocr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type Estimate struct {
	SchemaVersion              int    `json:"schema_version"`
	Code                       string `json:"code"`
	Version                    string `json:"version"`
	PDFSHA256                  string `json:"pdf_sha256"`
	PageCount                  int    `json:"page_count"`
	VisionRequests             int    `json:"vision_requests"`
	CheckerReservationMicroUSD int64  `json:"checker_reservation_microusd"`
}

func NewEstimate(code, version, hash string, pages int, table parse.Table) (Estimate, error) {
	if err := table.ValidateCISRegistryBinding("", code, version, []string{hash}); err != nil {
		return Estimate{}, err
	}
	return Estimate{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: hash, PageCount: pages, VisionRequests: pages, CheckerReservationMicroUSD: claudeReservation}, nil
}

func WriteEstimate(ctx context.Context, work string, estimate Estimate, table parse.Table) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := table.ValidateCISRegistryBinding("", estimate.Code, estimate.Version, []string{estimate.PDFSHA256}); err != nil {
		return err
	}
	if err := canonicalDirectory(work); err != nil {
		return err
	}
	root, err := releaseverify.OpenPrivateDirectory(work)
	if err != nil {
		return fmt.Errorf("open work root: %w", err)
	}
	defer func() { _ = root.Close() }()
	if err = unix.Mkdirat(int(root.Fd()), "ocr-estimates", 0700); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("create estimate directory: %w", err)
	}
	if err = syncDirectory(root); err != nil {
		return fmt.Errorf("sync work root: %w", err)
	}
	fd, err := unix.Openat(int(root.Fd()), "ocr-estimates", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open estimates: %w", err)
	}
	dir := os.NewFile(uintptr(fd), "estimates")
	defer func() { _ = dir.Close() }()
	path := filepath.Join(work, "ocr-estimates")
	checked, err := build.CheckedDirectory(path)
	if err != nil || checked != path {
		return errors.New("unsafe estimate directory")
	}
	verified, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return fmt.Errorf("verify estimates: %w", err)
	}
	defer func() { _ = verified.Close() }()
	a, e1 := dir.Stat()
	b, e2 := verified.Stat()
	if e1 != nil || e2 != nil || !os.SameFile(a, b) {
		return errors.New("estimate directory changed")
	}
	if err = waitLedgerLock(ctx, int(dir.Fd())); err != nil {
		return fmt.Errorf("lock estimate directory: %w", err)
	}
	directoryLocked := true
	defer func() {
		if directoryLocked {
			_ = unix.Flock(int(dir.Fd()), unix.LOCK_UN)
		}
	}()
	if cleanupErr := cleanEstimateTemps(dir); cleanupErr != nil {
		return cleanupErr
	}
	data, err := json.Marshal(estimate)
	if err != nil {
		return fmt.Errorf("encode estimate: %w", err)
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return fmt.Errorf("generate estimate name: %w", err)
	}
	id := hex.EncodeToString(random)
	name := id + ".json"
	temp := ".ocr-state-" + id
	if err = ctx.Err(); err != nil {
		return err
	}
	fd, err = unix.Openat(int(dir.Fd()), temp, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return fmt.Errorf("create estimate: %w", err)
	}
	file := os.NewFile(uintptr(fd), "estimate")
	defer func() { _ = file.Close() }()
	if err = flockLedger(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock estimate: %w", err)
	}
	if err = unix.Flock(int(dir.Fd()), unix.LOCK_UN); err != nil {
		return fmt.Errorf("unlock estimate directory: %w", err)
	}
	directoryLocked = false
	published, success := false, false
	defer func() {
		if !success {
			entry := temp
			if published {
				entry = name
			}
			var opened, current unix.Stat_t
			if unix.Fstat(fd, &opened) == nil && unix.Fstatat(int(dir.Fd()), entry, &current, unix.AT_SYMLINK_NOFOLLOW) == nil && opened.Dev == current.Dev && opened.Ino == current.Ino && opened.Nlink == 1 {
				_ = unix.Unlinkat(int(dir.Fd()), entry, 0)
				_ = syncDirectory(dir)
			}
		}
	}()
	if err = file.Chmod(0600); err == nil {
		var n int
		n, err = file.Write(data)
		if err == nil && n != len(data) {
			err = errors.New("short estimate write")
		}
	}
	if err != nil {
		return fmt.Errorf("write estimate: %w", err)
	}
	if err = syncFile(file); err != nil {
		return fmt.Errorf("sync estimate: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = renamePublished(int(dir.Fd()), temp, name, false); err != nil {
		return fmt.Errorf("publish estimate: %w", err)
	}
	published = true
	if err = syncDirectory(dir); err != nil {
		return fmt.Errorf("sync estimates: %w", err)
	}
	success = true
	return nil
}
