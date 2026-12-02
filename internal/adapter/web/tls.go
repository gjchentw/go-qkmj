package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"slices"
	"strings"
	"time"
)

// ErrInvalidConfig indicates an invalid Web gateway option, TLS setting, or terminal dimension.
var ErrInvalidConfig = errors.New("invalid web gateway configuration")

// TLSResult carries the configured TLS parameters together with observability metadata.
type TLSResult struct {
	Config      *tls.Config
	Fingerprint string
	SelfSigned  bool
}

// LoadOrGenerateTLSConfig loads an explicit X.509 certificate/key pair when provided, or generates
// an in-memory self-signed ECDSA P-256 certificate valid for localhost, 127.0.0.1, ::1, and any
// extraHosts (DNS names or IP addresses). The resulting tls.Config always enforces TLS 1.2+ and
// pins ALPN to HTTP/1.1 so RFC 6455 WebSocket upgrades succeed cleanly directly and behind L7 LBs.
func LoadOrGenerateTLSConfig(certPath, keyPath string, extraHosts []string) (TLSResult, error) {
	cleanCert := strings.TrimSpace(certPath)
	cleanKey := strings.TrimSpace(keyPath)

	if (cleanCert == "") != (cleanKey == "") {
		return TLSResult{}, fmt.Errorf("both tls cert and key paths must be provided together: %w", ErrInvalidConfig)
	}

	var (
		tlsCert    tls.Certificate
		selfSigned bool
		err        error
	)

	if cleanCert != "" {
		tlsCert, err = tls.LoadX509KeyPair(cleanCert, cleanKey)
		if err != nil {
			return TLSResult{}, fmt.Errorf("load tls certificate pair: %w: %w", ErrInvalidConfig, err)
		}
	} else {
		tlsCert, err = generateSelfSignedCert(extraHosts)
		if err != nil {
			return TLSResult{}, err
		}
		selfSigned = true
	}

	if len(tlsCert.Certificate) == 0 {
		return TLSResult{}, fmt.Errorf("tls certificate chain is empty: %w", ErrInvalidConfig)
	}
	sum := sha256.Sum256(tlsCert.Certificate[0])

	return TLSResult{
		Config: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			NextProtos:   []string{"http/1.1"},
			Certificates: []tls.Certificate{tlsCert},
		},
		Fingerprint: fmt.Sprintf("SHA256:%X", sum),
		SelfSigned:  selfSigned,
	}, nil
}

func generateSelfSignedCert(extraHosts []string) (tls.Certificate, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generate ecdsa p256 key: %w", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generate tls serial number: %w", err)
	}

	dnsNames := []string{"localhost"}
	ipAddrs := []net.IP{
		net.ParseIP("127.0.0.1"),
		net.ParseIP("::1"),
	}
	for _, rawHost := range extraHosts {
		host := strings.TrimSpace(rawHost)
		if host == "" {
			continue
		}
		if ip := net.ParseIP(host); ip != nil {
			if !slices.ContainsFunc(ipAddrs, func(existing net.IP) bool { return existing.Equal(ip) }) {
				ipAddrs = append(ipAddrs, ip)
			}
			continue
		}
		if !slices.Contains(dnsNames, host) {
			dnsNames = append(dnsNames, host)
		}
	}

	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "go-qkmj self-signed",
			Organization: []string{"go-qkmj"},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ipAddrs,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("create self-signed tls certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(derBytes)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("parse self-signed tls certificate: %w", err)
	}

	return tls.Certificate{
		Certificate: [][]byte{derBytes},
		PrivateKey:  priv,
		Leaf:        leaf,
	}, nil
}
