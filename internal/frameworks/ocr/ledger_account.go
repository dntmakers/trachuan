package ocr

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func managedForHome(home string, create bool) (string, error) {
	suffix := []string{"Library", "Application Support", "trachuan", "frameworks-ocr"}
	dir, err := releaseverify.OpenManagedDirectory(home, suffix, create)
	if err != nil {
		return "", err
	}
	if err = dir.Close(); err != nil {
		return "", err
	}
	return filepath.Join(append([]string{home}, suffix...)...), nil
}
func initLedgerForHomeContext(ctx context.Context, home, work string, now time.Time) error {
	if err := checkLedgerWrite(ctx); err != nil {
		return err
	}
	if err := canonicalDirectory(work); err != nil {
		return err
	}
	managed, err := managedForHome(home, false)
	if err != nil {
		if err = checkLedgerWrite(ctx); err != nil {
			return err
		}
		managed, err = managedForHome(home, true)
		if err != nil {
			return err
		}
	}
	return initializeLedgerContext(ctx, managed, work, now)
}
func accountHome() (string, error) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || account.HomeDir == "" {
		return "", errors.New("cannot determine account home")
	}
	home, err := os.UserHomeDir()
	if err != nil || home != account.HomeDir {
		return "", errors.New("account home override refused")
	}
	return account.HomeDir, nil
}
func InitLedger(ctx context.Context, work string) error {
	if !filepath.IsAbs(work) || filepath.Clean(work) != work {
		return errors.New("invalid OCR work root")
	}
	home, err := accountHome()
	if err != nil {
		return err
	}
	return initLedgerForHomeContext(ctx, home, work, time.Now())
}
func AbandonAttempt(ctx context.Context, work, id string) error {
	if !validHex(id, 32) {
		return errors.New("invalid OCR attempt ID")
	}
	home, err := accountHome()
	if err != nil {
		return err
	}
	return abandonForHomeContext(ctx, home, work, id, time.Now)
}
func abandonForHomeContext(ctx context.Context, home, work, id string, clock func() time.Time) error {
	managed, err := managedForHome(home, false)
	if err != nil {
		return err
	}
	l, err := openLedgerWithContext(ctx, managed, work, clock)
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()
	return l.abandonContext(ctx, id, clock())
}
