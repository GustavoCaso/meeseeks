package memory

import (
	"testing"

	"github.com/GustavoCaso/meeseeks/pkg/storage"
)

func TestStorage(t *testing.T) {
	storage.AssertStorageLogic(t, func(_ *testing.T, limits storage.Limits) storage.Storage {
		return New(limits)
	})
}
