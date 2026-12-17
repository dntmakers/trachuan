//go:build frameworksproof

package proofdb

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"golang.org/x/sys/unix"
)

func (j *journal) writeAtomic(name string, data []byte, replace bool) (result error) {
	if !replace {
		var st unix.Stat_t
		err := unix.Fstatat(int(j.dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if err == nil {
			return fmt.Errorf("journal entry already exists")
		}
		if !errors.Is(err, unix.ENOENT) {
			return fmt.Errorf("inspect journal entry: %w", err)
		}
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("create journal nonce: %w", err)
	}
	temp := ".tmp-" + hex.EncodeToString(nonce)
	fd, err := unix.Openat(int(j.dir.Fd()), temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return fmt.Errorf("create journal file: %w", err)
	}
	f := os.NewFile(uintptr(fd), "journal temporary file")
	defer func() { _ = unix.Unlinkat(int(j.dir.Fd()), temp, 0) }()
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write journal file: %w", err)
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync journal file: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("close journal file: %w", err)
	}
	if err = unix.Renameat(int(j.dir.Fd()), temp, int(j.dir.Fd()), name); err != nil {
		return fmt.Errorf("publish journal file: %w", err)
	}
	if err = j.dir.Sync(); err != nil {
		return fmt.Errorf("sync journal directory: %w", err)
	}
	return nil
}

func (j *journal) list() ([]string, error) {
	fd, err := unix.Openat(int(j.dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open journal directory: %w", err)
	}
	f := os.NewFile(uintptr(fd), "journal listing")
	defer func() { _ = f.Close() }()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, fmt.Errorf("list journal: %w", err)
	}
	return names, nil
}

func (j *journal) removeTemps() error {
	names, err := j.list()
	if err != nil {
		return err
	}
	removed := false
	for _, name := range names {
		if !strings.HasPrefix(name, ".tmp-") {
			continue
		}
		if !validID(strings.TrimPrefix(name, ".tmp-")) {
			return fmt.Errorf("invalid journal temporary file")
		}
		if _, err = j.read(name); err != nil {
			return err
		}
		if err = unix.Unlinkat(int(j.dir.Fd()), name, 0); err != nil {
			return fmt.Errorf("remove journal temporary file: %w", err)
		}
		removed = true
	}
	if removed {
		return j.dir.Sync()
	}
	return nil
}

func (j *journal) record(entry journalEntry) error {
	expected, err := entryWithNonce(j.work, j.proof, entry.Release, entry.Attempt, entry.Slot, entry.Nonce)
	expected.Cluster = entry.Cluster
	if err != nil || !validCluster(entry.Cluster) || entry != expected {
		return fmt.Errorf("invalid journal entry")
	}
	next, err := j.readNext()
	if err != nil {
		return err
	}
	if entry.Slot >= next {
		return fmt.Errorf("unreserved journal slot")
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode journal entry: %w", err)
	}
	return j.writeAtomic(strconv.FormatUint(uint64(entry.Slot), 10)+".json", append(data, '\n'), false)
}

func (j *journal) entries() ([]journalEntry, error) {
	names, err := j.list()
	if err != nil {
		return nil, err
	}
	next, err := j.readNext()
	if err != nil {
		return nil, err
	}
	var entries []journalEntry
	for _, name := range names {
		if name == "next" {
			continue
		}
		if !strings.HasSuffix(name, ".json") {
			return nil, fmt.Errorf("invalid journal entry name")
		}
		text := strings.TrimSuffix(name, ".json")
		slot, parseErr := strconv.ParseUint(text, 10, 32)
		if parseErr != nil || strconv.FormatUint(slot, 10) != text || slot >= uint64(next) {
			return nil, fmt.Errorf("invalid journal slot")
		}
		data, readErr := j.read(name)
		if readErr != nil {
			return nil, readErr
		}
		canonical, parseErr := exactjson.CanonicalJSON(data)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid journal entry")
		}
		var entry journalEntry
		if parseErr = json.Unmarshal(canonical, &entry); parseErr != nil {
			return nil, fmt.Errorf("invalid journal entry")
		}
		expected, identityErr := entryWithNonce(j.work, j.proof, entry.Release, entry.Attempt, uint32(slot), entry.Nonce)
		expected.Cluster = entry.Cluster
		encoded, marshalErr := json.Marshal(entry)
		if identityErr != nil || marshalErr != nil || !validCluster(entry.Cluster) || entry != expected || string(encoded)+"\n" != string(data) {
			return nil, fmt.Errorf("invalid journal binding")
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (j *journal) remove(entry journalEntry) error {
	name := strconv.FormatUint(uint64(entry.Slot), 10) + ".json"
	if err := unix.Unlinkat(int(j.dir.Fd()), name, 0); err != nil {
		return fmt.Errorf("remove journal entry: %w", err)
	}
	if err := j.dir.Sync(); err != nil {
		return fmt.Errorf("sync journal directory: %w", err)
	}
	return nil
}
