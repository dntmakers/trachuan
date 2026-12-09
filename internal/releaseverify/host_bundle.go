package releaseverify

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

const (
	hostBundleLimit    = 16 * 1024 * 1024
	hostBundleEntries  = 8192
	hostBundleExpanded = 64 * 1024 * 1024
	hostBundleRoot     = "deploy/host/"
	hostBundleStream   = hostBundleExpanded + hostBundleEntries*(512+512) + 2*512
)

var errHostBundleStream = errors.New("host bundle decompressed stream limit")

type hostBundleContents struct {
	descriptor []byte
	present    bool
}

func readHostBundle(data []byte, sha256Hex string, size json.Number) (hostBundleContents, error) {
	want, err := strconv.ParseInt(string(size), 10, 64)
	sum := sha256.Sum256(data)
	if err != nil || want != int64(len(data)) || hex.EncodeToString(sum[:]) != sha256Hex {
		return hostBundleContents{}, errors.New("host bundle size or hash mismatch")
	}
	return hostBundleArchive(data)
}

func hostBundleArchive(data []byte) (hostBundleContents, error) {
	return readHostArchive(data, hostBundleStream)
}

func readHostArchive(data []byte, limit int64) (hostBundleContents, error) {
	invalid := func(err error) (hostBundleContents, error) {
		if errors.Is(err, errHostBundleStream) {
			return hostBundleContents{}, errHostBundleStream
		}
		return hostBundleContents{}, errors.New("invalid host bundle archive")
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return invalid(err)
	}
	r := tar.NewReader(&cappedReader{r: z, remaining: limit})
	var out hostBundleContents
	seen := map[string]bool{}
	var total int64
	for count := 1; ; count++ {
		h, err := r.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return invalid(err)
		}
		if count > hostBundleEntries {
			return hostBundleContents{}, errors.New("too many host bundle entries")
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name, file, err := hostBundleMember(h)
		if err != nil {
			return hostBundleContents{}, err
		}
		if seen[name] {
			return hostBundleContents{}, errors.New("duplicate host bundle entry")
		}
		seen[name] = true
		if !file {
			continue
		}
		if h.Size < 0 || h.Size > hostBundleExpanded-total {
			return hostBundleContents{}, errors.New("host bundle expanded size limit")
		}
		total += h.Size
		relative := strings.TrimPrefix(name, hostBundleRoot)
		if limit, bounded := hostBundleMemberLimit(relative); bounded && h.Size > limit {
			return hostBundleContents{}, errors.New("host bundle member too large")
		}
		if relative != workshopContractsFile {
			continue
		}
		out.descriptor = make([]byte, h.Size)
		if _, err = io.ReadFull(r, out.descriptor); err != nil {
			return invalid(err)
		}
		out.present = true
	}
}

func hostBundleMemberLimit(name string) (int64, bool) {
	switch name {
	case "deploy-policy.json":
		return 1024 * 1024, true
	case "release-contracts.json":
		return 16 * 1024, true
	case workshopContractsFile:
		return workshopContractsLimit, true
	}
	return 0, false
}

func hostBundleMember(h *tar.Header) (string, bool, error) {
	var file bool
	switch h.Typeflag {
	case tar.TypeReg:
		file = true
	case tar.TypeDir:
	default:
		return "", false, errors.New("unsafe host bundle member type")
	}
	name := h.Name
	if !file {
		name = strings.TrimSuffix(name, "/")
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", false, errors.New("unsafe host bundle path")
		}
	}
	if !file && (name == "deploy" || name == "deploy/host") {
		return name, false, nil
	}
	if len(parts) < 3 || !strings.HasPrefix(name, hostBundleRoot) {
		return "", false, errors.New("host bundle entry outside deploy/host")
	}
	return name, file, nil
}

type cappedReader struct {
	r         io.Reader
	remaining int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if c.remaining <= 0 {
		return 0, errHostBundleStream
	}
	if int64(len(p)) > c.remaining {
		p = p[:c.remaining]
	}
	n, err := c.r.Read(p)
	c.remaining -= int64(n)
	return n, err
}
