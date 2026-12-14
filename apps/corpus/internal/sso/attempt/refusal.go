package attempt

import (
	"crypto/tls"
	"crypto/x509"
	"errors"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func IsSafetyRefusal(err error) bool {
	if errors.Is(err, transport.ErrProtocol) || errors.Is(err, transport.ErrAddress) || errors.Is(err, transport.ErrPeer) || errors.Is(err, transport.ErrURL) || errors.Is(err, admission.ErrWriteDeadline) || errors.Is(err, admission.ErrPermissionRevoked) {
		return true
	}
	var verify *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var roots x509.SystemRootsError
	return errors.As(err, &verify) || errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &invalid) || errors.As(err, &roots)
}
