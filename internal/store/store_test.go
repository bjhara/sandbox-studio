package store

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestNewSigningKeyIsRSA3072(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private, _, err := s.SigningKey()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ssh.ParseRawPrivateKey([]byte(private))
	if err != nil {
		t.Fatal(err)
	}
	if key, ok := raw.(*rsa.PrivateKey); !ok || key.N.BitLen() != 3072 {
		t.Errorf("got a %T", raw)
	}
	if again, _, _ := s.SigningKey(); again != private {
		t.Error("the key must stay the same")
	}
}

func TestExistingSigningKeyIsKept(t *testing.T) {
	dir := t.TempDir()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "old")
	if err != nil {
		t.Fatal(err)
	}
	old, path := pem.EncodeToMemory(block), filepath.Join(dir, "signing_key")
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	private, public, err := s.SigningKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := ssh.NewSignerFromKey(key)
	if private != string(old) || public+"\n" != string(ssh.MarshalAuthorizedKey(signer.PublicKey())) {
		t.Error("the existing key was not used")
	}
	if now, _ := os.ReadFile(path); string(now) != string(old) {
		t.Error("the key file was changed")
	}
}
