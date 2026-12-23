package secret

import (
	"bytes"
	"errors"
	"testing"
)

func TestBox(t *testing.T) {
	box, err := NewBox(bytes.Repeat([]byte{1}, KeySize))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal([]byte("value"), "user 1")
	if err != nil || bytes.Contains(sealed, []byte("value")) {
		t.Fatalf("not encrypted: %q, %v", sealed, err)
	}
	if v, err := box.Open(sealed, "user 1"); err != nil || string(v) != "value" {
		t.Errorf("got %q, %v", v, err)
	}
	if _, err := box.Open(sealed, "user 2"); err == nil {
		t.Error("opened for another record")
	}
	if _, err := box.Open(nil, "user 1"); err == nil {
		t.Error("opened nothing")
	}
	other, _ := NewBox(bytes.Repeat([]byte{2}, KeySize))
	if _, err := other.Open(sealed, "user 1"); err == nil {
		t.Error("opened with another key")
	}
	if _, err := NewBox([]byte("short")); err == nil {
		t.Error("short key accepted")
	}
	none, _ := NewBox(nil)
	if _, err := none.Seal(nil, ""); !errors.Is(err, ErrNoKey) {
		t.Errorf("without a key: %v", err)
	}
}
