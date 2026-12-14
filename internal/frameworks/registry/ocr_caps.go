package registry

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"
)

type OCRCap struct {
	Code           string `yaml:"code"`
	Version        string `yaml:"version"`
	SourceSHA256   string `yaml:"source_sha256"`
	ApprovedOn     string `yaml:"approved_on"`
	VisionRequests int    `yaml:"vision_requests"`
	ClaudeUSD      string `yaml:"claude_usd,omitempty"`
	CheckerUSD     string `yaml:"checker_usd,omitempty"`
}

var usdPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.[0-9]{2}$`)

func (c OCRCap) ClaudeMicroUSD() (int64, error) {
	if (c.ClaudeUSD == "") == (c.CheckerUSD == "") {
		return 0, errors.New("invalid OCR dollar cap")
	}
	amount := c.ClaudeUSD
	if c.CheckerUSD != "" {
		amount = c.CheckerUSD
	}
	if !usdPattern.MatchString(amount) {
		return 0, errors.New("invalid OCR dollar cap")
	}
	parts := strings.Split(amount, ".")
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, errors.New("invalid OCR dollar cap")
	}
	cents, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return 0, errors.New("invalid OCR dollar cap")
	}
	return whole*1_000_000 + cents*10_000, nil
}

func (r *Registry) OCRCapFor(code, version, sourceSHA256 string, table parse.Table) (OCRCap, error) {
	if err := table.ValidateCISRegistryBinding("", code, version, []string{sourceSHA256}); err != nil {
		return OCRCap{}, err
	}
	if err := r.validateOCRCaps(); err != nil {
		return OCRCap{}, err
	}
	for _, cap := range r.OCRCaps {
		if cap.Code == code && cap.Version == version && cap.SourceSHA256 == sourceSHA256 {
			for _, framework := range r.Frameworks {
				if framework.Code == code && framework.Version == version {
					if err := framework.validateCISBinding(table); err != nil {
						return OCRCap{}, err
					}
				}
			}
			return cap, nil
		}
	}
	return OCRCap{}, errors.New("missing approved OCR cap")
}

func (r *Registry) validateOCRCaps() error {
	seen := map[string]bool{}
	for _, c := range r.OCRCaps {
		if !codePattern.MatchString(c.Code) || !versionPattern.MatchString(c.Version) || !hashPattern.MatchString(c.SourceSHA256) || c.VisionRequests <= 0 {
			return errors.New("invalid OCR cap")
		}
		if _, err := time.Parse("2006-01-02", c.ApprovedOn); err != nil {
			return errors.New("invalid OCR cap approval date")
		}
		if _, err := c.ClaudeMicroUSD(); err != nil {
			return err
		}
		key := c.Code + "\x00" + c.Version + "\x00" + c.SourceSHA256
		if seen[key] {
			return errors.New("duplicate OCR cap")
		}
		seen[key] = true
		found := false
		for _, framework := range r.Frameworks {
			if framework.Code == c.Code && framework.Version == c.Version {
				for _, file := range framework.Files {
					if file.SHA256 == c.SourceSHA256 && file.Format == "pdf" {
						found = true
					}
				}
			}
		}
		if !found {
			return fmt.Errorf("OCR cap source is not registered")
		}
	}
	return nil
}
