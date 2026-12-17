package download

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

// ErrorKind classifies a download failure so callers can decide whether to
// retry, switch sources, or show a specific message.
type ErrorKind string

const (
	KindCanceled  ErrorKind = "canceled"
	KindDNS       ErrorKind = "dns"
	KindTLS       ErrorKind = "tls"
	KindTimeout   ErrorKind = "timeout"
	KindHTTP4xx   ErrorKind = "http_4xx"
	KindHTTP403   ErrorKind = "http_403"
	KindHTTP404   ErrorKind = "http_404"
	KindHTTP429   ErrorKind = "http_429"
	KindHTTP5xx   ErrorKind = "http_5xx"
	KindTruncated ErrorKind = "truncated"
	KindChecksum  ErrorKind = "checksum"
	KindIO        ErrorKind = "io"
)

// DownloadError is a structured failure for one file attempt.
type DownloadError struct {
	Kind       ErrorKind
	URL        string
	Path       string
	StatusCode int
	Attempt    int
	Err        error
}

func (e *DownloadError) Error() string {
	if e == nil {
		return "<nil>"
	}
	parts := []string{string(e.Kind)}
	if e.StatusCode != 0 {
		parts = append(parts, fmt.Sprintf("HTTP %d", e.StatusCode))
	}
	if e.Attempt > 0 {
		parts = append(parts, fmt.Sprintf("attempt %d", e.Attempt))
	}
	msg := strings.Join(parts, ", ")
	if e.URL != "" {
		msg += " " + e.URL
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *DownloadError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Retryable reports whether another attempt could succeed.
func (e *DownloadError) Retryable() bool {
	if e == nil {
		return false
	}
	switch e.Kind {
	case KindCanceled, KindTLS, KindHTTP403, KindHTTP404, KindHTTP4xx:
		return false
	default:
		return true
	}
}

func kindForStatus(code int) ErrorKind {
	switch {
	case code == http.StatusForbidden:
		return KindHTTP403
	case code == http.StatusNotFound:
		return KindHTTP404
	case code == http.StatusTooManyRequests:
		return KindHTTP429
	case code >= 400 && code < 500:
		return KindHTTP4xx
	case code >= 500:
		return KindHTTP5xx
	default:
		return KindIO
	}
}

func classifyTransportError(err error, file File, attempt int) *DownloadError {
	if err == nil {
		return nil
	}
	var existing *DownloadError
	if errors.As(err, &existing) {
		existing.Attempt = attempt
		return existing
	}
	de := &DownloadError{URL: file.URL, Path: file.Path, Attempt: attempt, Err: err}
	switch {
	case errors.Is(err, context.Canceled):
		de.Kind = KindCanceled
	case errors.Is(err, context.DeadlineExceeded):
		de.Kind = KindTimeout
	case isTLSError(err):
		de.Kind = KindTLS
	case isDNSError(err):
		de.Kind = KindDNS
	default:
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			de.Kind = KindTimeout
		} else {
			de.Kind = KindIO
		}
	}
	return de
}

func isTLSError(err error) bool {
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return true
	}
	var unknownAuth x509.UnknownAuthorityError
	if errors.As(err, &unknownAuth) {
		return true
	}
	var hostname x509.HostnameError
	if errors.As(err, &hostname) {
		return true
	}
	var record tls.RecordHeaderError
	if errors.As(err, &record) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "certificate") || strings.Contains(text, "tls:")
}

func isDNSError(err error) bool {
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr)
}

func asDownloadError(err error, file File, attempt int) *DownloadError {
	if err == nil {
		return nil
	}
	var de *DownloadError
	if errors.As(err, &de) {
		de.Attempt = attempt
		return de
	}
	return classifyTransportError(err, file, attempt)
}
