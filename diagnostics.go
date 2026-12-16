package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/url"
	"syscall"
	"time"
)

// Only these codes cross the worker boundary. Raw errors can contain URLs,
// credentials and peer-controlled text.
type failure uint8

const (
	unknownFailure failure = 10 + iota
	timeoutFailure
	dnsFailure
	tcpFailure
	refusedFailure
	proxyTLSFailure
	proxyFailure
	destinationTLSFailure
	certificateFailure
	httpFailure
	statusFailure
	workerFailure
	interruptedFailure
)

var failureLabels = [...]string{
	unknownFailure:        "Check failed",
	timeoutFailure:        "Connection timed out",
	dnsFailure:            "DNS lookup failed",
	tcpFailure:            "TCP connection failed",
	refusedFailure:        "TCP connection refused",
	proxyTLSFailure:       "Proxy TLS handshake failed",
	proxyFailure:          "Proxy handshake or tunnel failed",
	destinationTLSFailure: "Endpoint TLS handshake failed",
	certificateFailure:    "TLS certificate verification failed",
	httpFailure:           "Invalid or incomplete HTTP response",
	statusFailure:         "Expected HTTP 204 with no body",
	workerFailure:         "Xray worker failed",
	interruptedFailure:    "Connection interrupted",
}

func (f failure) Error() string { return failureLabels[f] }

func classify(err error, stage failure) failure {
	var f failure
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.As(err, &f):
		return f
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout():
		return timeoutFailure
	case errors.As(err, &dns):
		return dnsFailure
	case errors.As(err, &cert):
		return certificateFailure
	case errors.Is(err, syscall.ECONNREFUSED):
		return refusedFailure
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		if stage == proxyFailure {
			return proxyFailure
		}
		return interruptedFailure
	}
	return stage
}

func (f failure) temporary() bool {
	switch f {
	case timeoutFailure, dnsFailure, tcpFailure, interruptedFailure, refusedFailure:
		return true
	}
	return false
}

// A diagnostic is safe to export. ID is the position after deduplication.
type diagnostic struct {
	ID                         int
	Status, Transport, Detail  string
	Probes, Successes, Retries int
	MS                         int64
}

func (r result) diagnostic() diagnostic {
	d := diagnostic{ID: r.id, Transport: transportName(r.proxy), Status: "Failed", Probes: r.probes, Successes: r.successes, Retries: r.retries}
	if r.passed {
		d.Status = "Passed"
		d.MS = r.elapsed.Milliseconds()
	}
	if r.failure != 0 {
		d.Detail = r.failure.Error()
	}
	return d
}

// Retry only transient errors. All attempts share the original deadline.
// Each scheduled probe contributes at most one success to reliability.
func (o checkOptions) probe(ctx context.Context, r *result, verify func(context.Context, *url.URL) error) {
	deadline, _ := ctx.Deadline()
	for i := 0; i <= o.Retries; i++ {
		if ctx.Err() != nil {
			r.failure = timeoutFailure
			return
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				r.failure = timeoutFailure
				return
			case <-time.After(time.Duration(i) * 100 * time.Millisecond):
			}
			r.retries++
		}
		attempt, cancel := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(o.Retries+1-i))
		start := time.Now()
		err := verify(attempt, r.proxy)
		elapsed := time.Since(start)
		end, _ := attempt.Deadline()
		if attempt.Err() != nil || !time.Now().Before(end) {
			err = context.DeadlineExceeded
		}
		cancel()
		if err == nil {
			r.successes++
			r.elapsed += elapsed
			return
		}
		reason := classify(err, unknownFailure)
		if !reason.temporary() || i == o.Retries {
			r.failure = reason
			return
		}
	}
}
