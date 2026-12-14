package fixture

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type bindingData struct {
	Scope    string   `json:"scope"`
	Store    string   `json:"store"`
	Manifest string   `json:"manifest"`
	Database string   `json:"database"`
	URLs     []string `json:"urls"`
}

type CaptureBinding struct {
	Manifest    *os.File
	data        bindingData
	bindingDir  *os.File
	manifestDir *os.File
	bindingFile *os.File
	fresh       bool
	initialized bool
}

func bindingSpec(store, manifest, id, database string, extra []string) (bindingData, error) {
	if !filepath.IsAbs(store) || filepath.Clean(store) != store || filepath.Base(store) != "sso-v1" || !filepath.IsAbs(manifest) || filepath.Clean(manifest) != manifest || !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(id) || len(id) > 32 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(database) {
		return bindingData{}, errors.New("invalid capture binding")
	}
	if err := validateCandidateExtras(extra); err != nil {
		return bindingData{}, err
	}
	return bindingData{Scope: "fixture:" + id, Store: store, Manifest: manifest, Database: database, URLs: append(Candidates(), extra...)}, nil
}

func openBindingFile(dir *os.File, name string, create bool) (*os.File, error) {
	flags := unix.O_RDWR | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
	if create {
		flags |= unix.O_CREAT | unix.O_EXCL
	}
	fd, err := unix.Openat(int(dir.Fd()), name, flags, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "capture evidence")
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != uint32(os.Getuid()) || st.Nlink != 1 {
		return nil, rejectBindingFile(dir, name, f, create, errors.New("unsafe capture evidence"))
	}
	if err = releaseverify.ValidatePrivateFile(f); err != nil {
		return nil, rejectBindingFile(dir, name, f, create, err)
	}
	return f, nil
}

func CreateCaptureBinding(store, manifest, id, database string, extra []string, snapshot ledger.FixtureSnapshot) (*CaptureBinding, error) {
	data, err := bindingSpec(store, manifest, id, database, extra)
	if err != nil {
		return nil, err
	}
	if !snapshot.ReadComplete || snapshot.Scope != data.Scope || snapshot.Database != database || snapshot.Exists || snapshot.Attempts != 0 || snapshot.ChargedBytes != 0 || snapshot.Blocked || len(snapshot.Rows) != 0 {
		return nil, errors.New("capture scope is not unused")
	}
	bd, err := releaseverify.OpenPrivateDirectory(filepath.Join(store, "fixtures", id))
	if err != nil {
		return nil, err
	}
	md, err := releaseverify.OpenPrivateDirectory(filepath.Dir(manifest))
	if err != nil {
		_ = bd.Close()
		return nil, err
	}
	b := &CaptureBinding{data: data, bindingDir: bd, manifestDir: md, fresh: true}
	b.Manifest, err = openBindingFile(md, filepath.Base(manifest), true)
	if err != nil {
		_ = b.Close()
		return nil, err
	}
	b.bindingFile, err = openBindingFile(bd, "binding.json", true)
	if err != nil {
		cleanupErr := unlinkSame(md, filepath.Base(manifest), b.Manifest, true)
		if cleanupErr == nil {
			cleanupErr = md.Sync()
		}
		return nil, errors.Join(err, cleanupErr, b.Close())
	}
	if err = b.writeInitial(); err != nil {
		cleanupErr := b.CleanupEmpty(ledger.FixtureSnapshot{Scope: data.Scope, Database: data.Database, ReadComplete: true})
		return nil, errors.Join(err, cleanupErr, b.Close())
	}
	b.initialized = true
	return b, nil
}

func (b *CaptureBinding) writeInitial() error {
	data, err := json.Marshal(b.data)
	if err != nil {
		return err
	}
	n, err := b.bindingFile.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	if err = b.bindingFile.Sync(); err != nil {
		return err
	}
	if err = b.Manifest.Sync(); err != nil {
		return err
	}
	if err = b.bindingDir.Sync(); err != nil {
		return err
	}
	return b.manifestDir.Sync()
}

func OpenCaptureBinding(store, manifest, id, database string, extra []string) (*CaptureBinding, error) {
	expected, err := bindingSpec(store, manifest, id, database, extra)
	if err != nil {
		return nil, err
	}
	bd, err := releaseverify.OpenPrivateDirectory(filepath.Join(store, "fixtures", id))
	if err != nil {
		return nil, err
	}
	md, err := releaseverify.OpenPrivateDirectory(filepath.Dir(manifest))
	if err != nil {
		_ = bd.Close()
		return nil, err
	}
	b := &CaptureBinding{bindingDir: bd, manifestDir: md}
	b.Manifest, err = openBindingFile(md, filepath.Base(manifest), false)
	if err != nil {
		_ = b.Close()
		return nil, err
	}
	b.bindingFile, err = openBindingFile(bd, "binding.json", false)
	if err != nil {
		_ = b.Close()
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(b.bindingFile, 131073))
	if err != nil || len(raw) > 131072 {
		_ = b.Close()
		return nil, errors.New("invalid binding")
	}
	fields, fieldsErr := uniqueFields(raw)
	if fieldsErr != nil || len(fields) != 5 {
		_ = b.Close()
		return nil, errors.New("invalid binding")
	}
	for _, key := range []string{"scope", "store", "manifest", "database", "urls"} {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			_ = b.Close()
			return nil, errors.New("invalid binding")
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&b.data); err != nil {
		_ = b.Close()
		return nil, errors.New("invalid binding")
	}
	var trailing any
	if err = dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		_ = b.Close()
		return nil, errors.New("invalid binding")
	}
	if b.data.Scope != expected.Scope || b.data.Store != expected.Store || b.data.Manifest != expected.Manifest || b.data.Database != expected.Database || len(b.data.URLs) < len(Candidates()) || len(expected.URLs) < len(b.data.URLs) || !slices.Equal(b.data.URLs, expected.URLs[:len(b.data.URLs)]) {
		_ = b.Close()
		return nil, errors.New("binding mismatch")
	}
	if _, err = b.Manifest.Seek(0, io.SeekEnd); err != nil {
		_ = b.Close()
		return nil, err
	}
	return b, nil
}

func validateSame(dir *os.File, name string, file *os.File, empty bool) error {
	if file == nil {
		return errors.New("missing capture evidence")
	}
	var opened, current unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &opened); err != nil {
		return err
	}
	if err := unix.Fstatat(int(dir.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if opened.Dev != current.Dev || opened.Ino != current.Ino || current.Uid != uint32(os.Getuid()) || current.Nlink != 1 || current.Mode&unix.S_IFMT != unix.S_IFREG || current.Mode&07777 != 0600 || (empty && (opened.Size != 0 || current.Size != 0)) {
		return errors.New("capture evidence changed")
	}
	if err := releaseverify.ValidatePrivateFile(file); err != nil {
		return err
	}
	return nil
}

func unlinkSame(dir *os.File, name string, file *os.File, empty bool) error {
	if err := validateSame(dir, name, file, empty); err != nil {
		return err
	}
	return unix.Unlinkat(int(dir.Fd()), name, 0)
}

func (b *CaptureBinding) validateDirectories() error {
	for _, entry := range []struct {
		path   string
		opened *os.File
	}{
		{filepath.Join(b.data.Store, "fixtures", strings.TrimPrefix(b.data.Scope, "fixture:")), b.bindingDir},
		{filepath.Dir(b.data.Manifest), b.manifestDir},
	} {
		if err := releaseverify.ValidatePrivateDirectory(entry.opened); err != nil {
			return err
		}
		current, err := releaseverify.OpenPrivateDirectory(entry.path)
		if err != nil {
			return err
		}
		oldInfo, oldErr := entry.opened.Stat()
		newInfo, newErr := current.Stat()
		closeErr := current.Close()
		if oldErr != nil || newErr != nil || closeErr != nil || !os.SameFile(oldInfo, newInfo) {
			return errors.New("capture directory changed")
		}
	}
	return nil
}

func (b *CaptureBinding) CleanupEmpty(snapshot ledger.FixtureSnapshot) error {
	if !b.fresh || !snapshot.ReadComplete || snapshot.Database != b.data.Database || snapshot.Scope != b.data.Scope || snapshot.Attempts != 0 || snapshot.ChargedBytes != 0 || snapshot.Blocked || len(snapshot.Rows) != 0 {
		return errors.New("capture is not empty")
	}
	if err := b.validateDirectories(); err != nil {
		return err
	}
	if err := validateSame(b.manifestDir, filepath.Base(b.data.Manifest), b.Manifest, true); err != nil {
		return err
	}
	if err := validateSame(b.bindingDir, "binding.json", b.bindingFile, false); err != nil {
		return err
	}
	if b.initialized {
		if err := b.verifyContent(); err != nil {
			return err
		}
	}
	if err := unlinkSame(b.bindingDir, "binding.json", b.bindingFile, false); err != nil {
		return err
	}
	if err := b.bindingDir.Sync(); err != nil {
		return err
	}
	if err := unlinkSame(b.manifestDir, filepath.Base(b.data.Manifest), b.Manifest, true); err != nil {
		return err
	}
	return b.manifestDir.Sync()
}

func (b *CaptureBinding) Extend(extra []string, verified map[string]bool) (resultErr error) {
	next, err := bindingSpec(b.data.Store, b.data.Manifest, strings.TrimPrefix(b.data.Scope, "fixture:"), b.data.Database, extra)
	if err != nil {
		return err
	}
	if len(next.URLs) < len(b.data.URLs) || !slices.Equal(b.data.URLs, next.URLs[:len(b.data.URLs)]) {
		return errors.New("binding mismatch")
	}
	for _, url := range next.URLs[len(b.data.URLs):] {
		if !verified[url] {
			return errors.New("unproven extra URL")
		}
	}
	if len(next.URLs) == len(b.data.URLs) {
		return nil
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	name := ".binding-" + hex.EncodeToString(random[:])
	temp, err := openBindingFile(b.bindingDir, name, true)
	if err != nil {
		return err
	}
	installed := false
	defer func() {
		if !installed {
			cleanupErr := unlinkSame(b.bindingDir, name, temp, false)
			if cleanupErr == nil {
				cleanupErr = b.bindingDir.Sync()
			}
			resultErr = errors.Join(resultErr, cleanupErr, temp.Close())
		}
	}()
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	n, err := temp.Write(raw)
	if err != nil {
		return err
	}
	if n != len(raw) {
		return io.ErrShortWrite
	}
	if err = temp.Sync(); err != nil {
		return err
	}
	if dirErr := b.validateDirectories(); dirErr != nil {
		return dirErr
	}
	if err = validateSame(b.bindingDir, "binding.json", b.bindingFile, false); err != nil {
		return err
	}
	if err = b.verifyContent(); err != nil {
		return err
	}
	if err = unix.Renameat(int(b.bindingDir.Fd()), name, int(b.bindingDir.Fd()), "binding.json"); err != nil {
		return fmt.Errorf("replace binding: %w", err)
	}
	installed = true
	old := b.bindingFile
	b.bindingFile = temp
	b.data = next
	return errors.Join(b.bindingDir.Sync(), old.Close())
}

func (b *CaptureBinding) verifyContent() error {
	raw, err := io.ReadAll(io.NewSectionReader(b.bindingFile, 0, 131073))
	if err != nil || len(raw) > 131072 {
		return errors.New("invalid binding")
	}
	fields, err := uniqueFields(raw)
	if err != nil || len(fields) != 5 {
		return errors.New("invalid binding")
	}
	for _, key := range []string{"scope", "store", "manifest", "database", "urls"} {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			return errors.New("invalid binding")
		}
	}
	var current bindingData
	if err = json.Unmarshal(raw, &current); err != nil || current.Scope != b.data.Scope || current.Store != b.data.Store || current.Manifest != b.data.Manifest || current.Database != b.data.Database || !slices.Equal(current.URLs, b.data.URLs) {
		return errors.New("binding changed")
	}
	return nil
}

func (b *CaptureBinding) BoundExtras() []string {
	return slices.Clone(b.data.URLs[len(Candidates()):])
}

func (b *CaptureBinding) Reconcile(ctx context.Context, snapshot ledger.FixtureSnapshot, objects ObjectReader) (map[int]Progress, error) {
	if snapshot.Database != b.data.Database {
		return nil, ErrManifestIncomplete
	}
	if err := b.validateDirectories(); err != nil {
		return nil, errors.Join(ErrManifestIncomplete, err)
	}
	if err := validateSame(b.manifestDir, filepath.Base(b.data.Manifest), b.Manifest, false); err != nil {
		return nil, errors.Join(ErrManifestIncomplete, err)
	}
	if err := validateSame(b.bindingDir, "binding.json", b.bindingFile, false); err != nil {
		return nil, errors.Join(ErrManifestIncomplete, err)
	}
	if err := b.verifyContent(); err != nil {
		return nil, errors.Join(ErrManifestIncomplete, err)
	}
	return reconcileBoundCapture(ctx, b, strings.TrimPrefix(b.data.Scope, "fixture:"), b.BoundExtras(), snapshot, objects)
}

func (b *CaptureBinding) Close() error {
	var errs []error
	for _, f := range []*os.File{b.Manifest, b.bindingFile, b.bindingDir, b.manifestDir} {
		if f != nil {
			errs = append(errs, f.Close())
		}
	}
	return errors.Join(errs...)
}
