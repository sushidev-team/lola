// Package webaccess manages the local owner's browser credentials and TLS identity.
package webaccess

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sushidev-team/lola/internal/config"
	"golang.org/x/crypto/argon2"
)

const loginFile = "web-login.json"
const tlsFile = "web-tls.pem"

type credential struct {
	User string `json:"username"`
	Salt []byte `json:"salt"`
	Hash []byte `json:"argon2id_v1"`
}

func derive(password, salt []byte) []byte {
	return argon2.IDKey(password, salt, 3, 64*1024, 1, 32)
}

func (id *Identity) Verify(user, password string) bool {
	c := id.login
	key := derive([]byte(password), c.Salt)
	return subtle.ConstantTimeCompare(c.Hash, key) == 1 && user == c.User
}

// Keep the self-signed identity stable across password changes and daemon restarts.
// Only the local setup command can create or replace keys or credentials.
func Setup(home string, cfg config.WebConfig, user string, password []byte) error {
	addr, err := cfg.Address()
	if err != nil {
		return err
	}
	if user == "" || len(user) > 128 || !utf8.ValidString(user) || strings.IndexFunc(user, unicode.IsControl) >= 0 || user != strings.TrimSpace(user) {
		return errors.New("invalid web username")
	}
	if !utf8.Valid(password) || utf8.RuneCount(password) < 15 || len(password) > 1024 || strings.TrimSpace(string(password)) == "" {
		return errors.New("use a password of at least 15 characters (up to 1024 bytes)")
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	if cfg.Cert == "" {
		path := filepath.Join(home, tlsFile)
		if _, err := certificate(home, cfg, addr); err != nil {
			if err := generateCertificate(path, addr.Addr()); err != nil {
				return err
			}
		}
	}
	if _, err := certificate(home, cfg, addr); err != nil {
		return err
	}
	c := credential{User: user, Salt: make([]byte, 16)}
	rand.Read(c.Salt)
	c.Hash = derive(password, c.Salt)
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return writePrivate(filepath.Join(home, loginFile), raw)
}

func writePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".web-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func readPrivate(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return nil, fmt.Errorf("%s must be a private regular file (mode 0600)", filepath.Base(path))
	}
	return os.ReadFile(path)
}

func generateCertificate(path string, ip netip.Addr) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	now := time.Now()
	cert := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "Lola"},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(365 * 24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{ip.AsSlice()},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	data = append(data, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})...)
	return writePrivate(path, data)
}

func certificate(home string, cfg config.WebConfig, addr netip.AddrPort) (tls.Certificate, error) {
	var pair tls.Certificate
	var err error
	if cfg.Cert != "" {
		pair, err = tls.LoadX509KeyPair(cfg.Cert, cfg.Key)
	} else {
		b, e := readPrivate(filepath.Join(home, tlsFile))
		if e != nil {
			return pair, e
		}
		pair, err = tls.X509KeyPair(b, b)
	}
	if err != nil {
		return pair, errors.New("cannot load web TLS certificate and key")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) || leaf.VerifyHostname(addr.Addr().String()) != nil {
		return pair, errors.New("web TLS certificate is expired, not yet valid or missing the bind IP")
	}
	return pair, nil
}

type Identity struct {
	Addr  netip.AddrPort
	login credential
	Cert  tls.Certificate
}

func Load(home string, cfg config.WebConfig) (Identity, error) {
	var id Identity
	addr, err := cfg.Address()
	if err != nil {
		return id, err
	}
	id.Addr = addr
	raw, err := readPrivate(filepath.Join(home, loginFile))
	if err != nil {
		return id, err
	}
	if json.Unmarshal(raw, &id.login) != nil || id.login.User == "" || len(id.login.Salt) != 16 || len(id.login.Hash) != 32 {
		return id, errors.New("invalid web credentials, run lola web enable to reset")
	}
	id.Cert, err = certificate(home, cfg, addr)
	return id, err
}

func (id *Identity) Host() string {
	if id.Addr.Port() == 443 {
		return strings.TrimSuffix(id.Addr.String(), ":443")
	}
	return id.Addr.String()
}

func (id *Identity) User() string { return id.login.User }
func (id *Identity) Fingerprint() string {
	return fmt.Sprintf("%X", sha256.Sum256(id.Cert.Certificate[0]))
}

func (id *Identity) Equal(other *Identity) bool {
	return id.Addr == other.Addr && id.login.User == other.login.User &&
		bytes.Equal(id.login.Hash, other.login.Hash) && bytes.Equal(id.login.Salt, other.login.Salt) &&
		bytes.Equal(id.Cert.Certificate[0], other.Cert.Certificate[0])
}
