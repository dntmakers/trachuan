package fixture

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"danny.vn/trachuan/internal/releaseverify"

	"golang.org/x/sys/unix"
)

var errPermission = errors.New("permission rejected")

func LoadPermission(path string) (Permission, error) {
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return Permission{}, fmt.Errorf("permission directory: %w", err)
	}
	defer func() { _ = dir.Close() }()
	fd, err := unix.Openat(int(dir.Fd()), filepath.Base(path), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return Permission{}, fmt.Errorf("open permission: %w", err)
	}
	f := os.NewFile(uintptr(fd), "permission")
	defer func() { _ = f.Close() }()
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		return Permission{}, fmt.Errorf("stat permission: %w", err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != uint32(os.Getuid()) || st.Nlink != 1 || st.Size > 65536 {
		return Permission{}, errPermission
	}
	if err = releaseverify.ValidatePrivateFile(f); err != nil {
		return Permission{}, fmt.Errorf("private permission: %w", err)
	}
	dec := json.NewDecoder(io.LimitReader(f, 65537))
	dec.DisallowUnknownFields()
	var p Permission
	if err = dec.Decode(&p); err != nil {
		return Permission{}, fmt.Errorf("read permission: %w", err)
	}
	var extra any
	if err = dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return Permission{}, errPermission
	}
	return p, nil
}

func checkPermission(cfg Config) error {
	if !cfg.ClockSynced || cfg.Permission == nil || cfg.Now == nil {
		return errPermission
	}
	p, err := cfg.Permission()
	if err != nil {
		return errors.Join(errPermission, err)
	}
	return CheckPermission(p, cfg.Now(), cfg.ClockSynced)
}

func CheckPermission(p Permission, now time.Time, clockSynced bool) error {
	if !clockSynced {
		return errPermission
	}
	if p.Source != "https://sso.agc.gov.sg/Terms-of-Use" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(p.TermsSHA256) {
		return errPermission
	}
	reviewed, err := time.Parse("2006-01-02", p.Reviewed)
	if err != nil {
		return errPermission
	}
	location, err := time.LoadLocation("Asia/Singapore")
	if err != nil {
		return errors.Join(errPermission, err)
	}
	localNow := now.In(location)
	today := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, time.UTC)
	if reviewed.After(today) || reviewed.Before(today.AddDate(0, 0, -2)) {
		return errPermission
	}
	for _, use := range p.Uses {
		if use == "fixtures" {
			return nil
		}
	}
	return errPermission
}
