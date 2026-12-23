package database_test

import (
	"context"
	"testing"

	"github.com/devsnurul/simple_panel/internal/database"
	"github.com/devsnurul/simple_panel/internal/database/dbtest"
)

func TestMigrateIsRepeatableAndConcurrent(t *testing.T) {
	pool := dbtest.New(t)
	errs := make(chan error, 3)
	for range 3 {
		go func() { errs <- database.Migrate(context.Background(), pool) }()
	}
	for range 3 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
