package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	certCacheMu   sync.Mutex
	cachedCert    *tls.Certificate
	cachedCertMod time.Time
	cachedKeyMod  time.Time
)

func generateClockSafeRouterCert(crtPath, keyPath, lanIP string, now time.Time) error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		serial = big.NewInt(now.UnixNano())
	}

	notBefore := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if now.Before(notBefore) {
		notBefore = now.Add(-24 * time.Hour)
	}
	notAfter := time.Date(2049, 12, 31, 23, 59, 59, 0, time.UTC)
	if now.After(notAfter.AddDate(-1, 0, 0)) {
		notAfter = now.AddDate(25, 0, 0)
	}

	ipSANs := []net.IP{}
	if parsed := net.ParseIP(strings.TrimSpace(lanIP)); parsed != nil {
		ipSANs = append(ipSANs, parsed)
	}
	tpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Country:      []string{"IN"},
			Locality:     []string{"OpenWrt"},
			Organization: []string{"OpenWrt"},
			CommonName:   "home-router.lan",
		},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"home-router.lan", "home-router.local", "openwrt.lan", "openwrt.local"},
		IPAddresses:           ipSANs,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tpl, &tpl, &key.PublicKey, key)
	if err != nil {
		return err
	}

	crtTmp := crtPath + ".tmp"
	keyTmp := keyPath + ".tmp"
	crtPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyTmp, keyPEM, 0o600); err != nil {
		_ = os.Remove(keyTmp)
		return err
	}
	if err := os.WriteFile(crtTmp, crtPEM, 0o644); err != nil {
		_ = os.Remove(keyTmp)
		_ = os.Remove(crtTmp)
		return err
	}
	_ = os.Chmod(keyTmp, 0o600)
	_ = os.Chmod(crtTmp, 0o644)
	if err := os.Rename(keyTmp, keyPath); err != nil {
		_ = os.Remove(keyTmp)
		_ = os.Remove(crtTmp)
		return err
	}
	if err := os.Rename(crtTmp, crtPath); err != nil {
		_ = os.Remove(crtTmp)
		return err
	}
	_ = os.Remove("/www/openwrt-root-ca.crt")
	_ = os.Symlink(crtPath, "/www/openwrt-root-ca.crt")
	_ = os.Remove("/www/maxnet-root-ca.crt")
	return nil
}

func certNeedsRefresh(cert *tls.Certificate, wantIP string, now time.Time) bool {
	if cert == nil || len(cert.Certificate) == 0 {
		return true
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return true
	}
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return true
	}
	want := net.ParseIP(strings.TrimSpace(wantIP))
	if want == nil {
		return false
	}
	for _, ip := range leaf.IPAddresses {
		if ip.Equal(want) {
			return false
		}
	}
	return true
}

// getDynamicCertificate reloads /etc/uhttpd.crt and /etc/uhttpd.key, healing clock-jump or IP-SAN drift cleanly.
func getDynamicCertificate(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	const crtPath = "/etc/uhttpd.crt"
	const keyPath = "/etc/uhttpd.key"

	certCacheMu.Lock()
	defer certCacheMu.Unlock()

	now := time.Now()
	wantIP := detectRouterLANIPv4()
	crtInfo, errC := os.Stat(crtPath)
	keyInfo, errK := os.Stat(keyPath)
	if errC == nil && errK == nil {
		if cachedCert != nil && crtInfo.ModTime().Equal(cachedCertMod) && keyInfo.ModTime().Equal(cachedKeyMod) && !certNeedsRefresh(cachedCert, wantIP, now) {
			return cachedCert, nil
		}
		if cert, err := tls.LoadX509KeyPair(crtPath, keyPath); err == nil && !certNeedsRefresh(&cert, wantIP, now) {
			cachedCert = &cert
			cachedCertMod = crtInfo.ModTime()
			cachedKeyMod = keyInfo.ModTime()
			return cachedCert, nil
		}
	}

	if err := generateClockSafeRouterCert(crtPath, keyPath, wantIP, now); err != nil && cachedCert != nil {
		return cachedCert, nil
	}
	cert, err := tls.LoadX509KeyPair(crtPath, keyPath)
	if err != nil {
		return nil, err
	}
	if ci, e1 := os.Stat(crtPath); e1 == nil {
		cachedCertMod = ci.ModTime()
	}
	if ki, e2 := os.Stat(keyPath); e2 == nil {
		cachedKeyMod = ki.ModTime()
	}
	cachedCert = &cert
	return cachedCert, nil
}

func newDynamicTLSConfig() *tls.Config {
	return &tls.Config{
		GetCertificate: getDynamicCertificate,
	}
}
