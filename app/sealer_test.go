package main

import (
	"bytes"
	"testing"
)

func TestSealer(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenSealer(dir)
	if err != nil {
		t.Fatalf("OpenSealer() error = %v", err)
	}
	sealed := s.Seal(7, "JBSWY3DPEHPK3PXP")
	if bytes.Contains(sealed, []byte("JBSWY3DPEHPK3PXP")) {
		t.Fatal("Seal() left the secret readable")
	}
	if bytes.Equal(sealed, s.Seal(7, "JBSWY3DPEHPK3PXP")) {
		t.Error("Seal() gave the same bytes twice")
	}

	again, err := OpenSealer(dir) // reads the key the first call made
	if err != nil {
		t.Fatalf("OpenSealer() the second time: error = %v", err)
	}
	if got, err := again.Open(7, sealed); err != nil || got != "JBSWY3DPEHPK3PXP" {
		t.Errorf("Open() = %q, %v, want the secret back", got, err)
	}
	if _, err := again.Open(8, sealed); err == nil {
		t.Error("Open() decrypted one person's secret for another person")
	}
	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	if _, err := again.Open(7, tampered); err == nil {
		t.Error("Open() accepted changed data")
	}
	other, err := OpenSealer(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(7, sealed); err == nil {
		t.Error("Open() decrypted with a different key")
	}
	if _, err := again.Open(7, nil); err == nil {
		t.Error("Open() accepted empty data")
	}
}
