package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"time"

	"homelab-agent/internal/sysx"
)

// loadCert returns the self-signed certificate for ip and makes a new one when needed.
func loadCert(path, ip string) (tls.Certificate, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if pair, err := tls.X509KeyPair(raw, raw); err == nil {
			leaf, err := x509.ParseCertificate(pair.Certificate[0])
			if err == nil && time.Until(leaf.NotAfter) > 30*24*time.Hour && leaf.VerifyHostname(ip) == nil {
				return pair, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	// Apple devices refuse certificates that last longer than 825 days.
	def := x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "HomeLab Lite " + ip},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(2, 0, 0),
		IPAddresses: []net.IP{net.ParseIP(ip)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, &def, &def, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	raw := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})...)
	if err := sysx.Replace(path, raw, 0o600, true); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(raw, raw)
}
