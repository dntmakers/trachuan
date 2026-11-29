package ocr

import (
	"errors"
	"math"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func (l *ledger) checkDebitBudget(kind string, cap registry.OCRCap, now time.Time, maxUSD int64, identity pageIdentity, attempts map[string]ledgerAttempt) error {
	if l.registry == nil {
		return errors.New("missing OCR cap registry")
	}
	registered, err := l.registry.OCRCapFor(cap.Code, cap.Version, cap.SourceSHA256)
	if err != nil {
		return err
	}
	approved, err := time.Parse("2006-01-02", registered.ApprovedOn)
	if err != nil || now.UTC().Before(approved) || cap.ApprovedOn != registered.ApprovedOn {
		return errors.New("OCR cap is not approved")
	}
	registeredUSD, err := registered.ClaudeMicroUSD()
	if err != nil {
		return err
	}
	requestedUSD, err := cap.ClaudeMicroUSD()
	if err != nil || maxUSD < 0 || cap.VisionRequests <= 0 || cap.VisionRequests > registered.VisionRequests || requestedUSD > registeredUSD {
		return errors.New("invalid OCR cap")
	}
	if maxUSD > requestedUSD {
		maxUSD = requestedUSD
	}
	pages := 0
	spent := int64(0)
	for _, attempt := range attempts {
		if attempt.record.Code != cap.Code || attempt.record.Version != cap.Version || attempt.record.PDF != cap.SourceSHA256 {
			continue
		}
		if attempt.record.Kind == "vision" {
			if !attempt.cancelled {
				pages += attempt.record.Units
			}
		} else {
			if attempt.cost > math.MaxInt64-spent {
				return errors.New("OCR cost overflow")
			}
			spent += attempt.cost
		}
	}
	visionCap := cap.VisionRequests
	if identity.MaxVision > 0 && identity.MaxVision < visionCap {
		visionCap = identity.MaxVision
	}
	if visionCap <= 0 || pages > visionCap || spent > maxUSD {
		return errors.New("OCR cumulative cap exceeded")
	}
	switch kind {
	case "vision":
		if visionCap <= 0 || pages >= visionCap {
			return errors.New("vision request cap reached")
		}
	case "claude", "openai":
		reserved := claudeReservation
		if kind == "openai" {
			reserved = identity.Reserved
			if reserved <= 0 {
				return errors.New("invalid checker reservation")
			}
		}
		if spent > maxUSD || reserved > maxUSD-spent {
			return errors.New("checker reservation exceeds cap")
		}
	default:
		return errors.New("invalid OCR attempt kind")
	}
	return nil
}
