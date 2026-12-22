package storagetest

import (
	"testing"

	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
)

func TestMemoryStorage(t *testing.T) {
	Run(t, func(_ *testing.T, limits meeseeks.Limits) meeseeks.Storage {
		return meeseeks.NewMemoryStorage(limits)
	})
}
