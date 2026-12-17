package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const protocol = "noclip/1"
const pairingProtocol = "noclip/pair/1"
const pauseSupport = "+pause"
const folderSupport = pauseSupport + "+folder"

func matchesProtocol(got, base string) bool {
	return got == base || got == base+pauseSupport || got == base+folderSupport
}

type identity struct {
	id   string
	cert tls.Certificate
}

func fingerprint(pk ed25519.PublicKey) string {
	sum := sha256.Sum256(pk)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func validID(id string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(id)
	return err == nil && len(b) == sha256.Size && len(id) == 43
}

func keyPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" && os.Getenv("LOCALAPPDATA") != "" {
		dir = os.Getenv("LOCALAPPDATA")
	}
	return filepath.Join(dir, "noclip", "identity.key"), nil
}

// Do not silently replace a malformed or unreadable identity.
func loadIdentity(path string, create bool) (identity, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) && create {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return identity{}, err
		}
		seed := make([]byte, ed25519.SeedSize)
		if _, err = rand.Read(seed); err != nil {
			return identity{}, err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return identity{}, err
		}
		_, writeErr := f.Write(seed)
		if err = errors.Join(writeErr, f.Close()); err != nil {
			return identity{}, err
		}
	}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return identity{}, errors.New("NoClip 기기 키를 찾을 수 없습니다")
	}
	if err != nil {
		return identity{}, err
	}
	if !st.Mode().IsRegular() || st.Size() != ed25519.SeedSize {
		return identity{}, errors.New("invalid identity file")
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0 {
		return identity{}, errors.New("identity.key must be private (chmod 600)")
	}
	seed, err := os.ReadFile(path)
	if err != nil || len(seed) != ed25519.SeedSize {
		return identity{}, errors.New("cannot read identity")
	}
	return makeIdentity(ed25519.NewKeyFromSeed(seed))
}

func makeIdentity(key ed25519.PrivateKey) (identity, error) {
	pub := key.Public().(ed25519.PublicKey)
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(now.UnixNano()), NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		return identity{}, err
	}
	return identity{fingerprint(pub), tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}}, nil
}

// Both endpoints authenticate the TLS signing key against the saved pin.
// Unpaired connections negotiate a separate protocol and require approval.
func (me identity) config(peer string, listener bool) *tls.Config {
	alpn := protocol
	if peer == "" {
		alpn = pairingProtocol
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{me.cert}, MinVersion: tls.VersionTLS13,
		NextProtos: []string{alpn + folderSupport, alpn + pauseSupport, alpn}, SessionTicketsDisabled: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if !matchesProtocol(s.NegotiatedProtocol, alpn) || len(s.PeerCertificates) != 1 {
				return errors.New("unexpected TLS peer or protocol")
			}
			key, ok := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
			if !ok || fingerprint(key) == me.id || (peer != "" && fingerprint(key) != peer) {
				return errors.New("peer fingerprint mismatch")
			}
			return nil
		},
	}
	if listener {
		cfg.ClientAuth = tls.RequireAnyClientCert // VerifyConnection enforces the peer pin.
	} else {
		cfg.InsecureSkipVerify = true // Replace DNS/CA checks with the Ed25519 check above.
	}
	return cfg
}
