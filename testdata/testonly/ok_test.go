package testonly

import (
	"crypto/aes"
	"errors"
	"testing"
)

func TestKeySizeError(t *testing.T) {
	t.Parallel()

	if _, ok := errors.AsType[*aes.KeySizeError](nil); ok {
		t.Fatal("unexpected match")
	}
}
