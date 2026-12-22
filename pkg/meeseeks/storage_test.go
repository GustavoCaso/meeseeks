package meeseeks_test

import (
	"testing"

	"github.com/GustavoCaso/meeseeks/internal/storagetest"
	"github.com/GustavoCaso/meeseeks/pkg/meeseeks"
)

func TestMemoryStorage(t *testing.T) {
	t.Parallel()
	storagetest.Run(t, func(_ *testing.T, limits meeseeks.Limits) meeseeks.Storage {
		return meeseeks.NewMemoryStorage(limits)
	})
}
