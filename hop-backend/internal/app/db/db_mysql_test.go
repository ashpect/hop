package db

import (
	"database/sql"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

// TestConcurrentInitDBSerializesSchemaMigrations reproduces the startup race
// that the mandatory MySQL CI suite found: separate Go test packages (or two
// rolling-deploy server processes) can initialize one fresh schema at the same
// time. Every caller must complete, and the final schema must be usable.
func TestConcurrentInitDBSerializesSchemaMigrations(t *testing.T) {
	baseDSN := os.Getenv("TEST_DSN")
	if baseDSN == "" {
		t.Skip("TEST_DSN not set — skipping the MySQL-backed concurrent-init proof")
	}

	config, err := mysql.ParseDSN(baseDSN)
	if err != nil {
		t.Fatalf("parse TEST_DSN: %v", err)
	}
	adminConfig := config.Clone()
	adminConfig.DBName = ""
	admin, err := sql.Open("mysql", adminConfig.FormatDSN())
	if err != nil {
		t.Fatalf("open MySQL admin connection: %v", err)
	}

	// Generated entirely in-process and restricted to identifier-safe bytes.
	databaseName := fmt.Sprintf("hop_init_race_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE `" + databaseName + "`"); err != nil {
		t.Fatalf("create isolated test database: %v", err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec("DROP DATABASE IF EXISTS `" + databaseName + "`"); err != nil {
			t.Errorf("drop isolated test database: %v", err)
		}
	})

	testConfig := config.Clone()
	testConfig.DBName = databaseName
	testDSN := testConfig.FormatDSN()

	const callers = 8
	start := make(chan struct{})
	errors := make(chan error, callers)
	var workers sync.WaitGroup
	workers.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer workers.Done()
			<-start
			database, err := InitDB(testDSN)
			if err == nil {
				err = database.Close()
			}
			errors <- err
		}()
	}
	close(start)
	workers.Wait()
	close(errors)

	for err := range errors {
		if err != nil {
			t.Errorf("concurrent InitDB: %v", err)
		}
	}
	if t.Failed() {
		return
	}

	// A final independent initialization proves the lock was released and the
	// schema is complete rather than merely free of duplicate-column errors.
	database, err := InitDB(testDSN)
	if err != nil {
		t.Fatalf("initialize completed schema: %v", err)
	}
	defer database.Close()
	var tables int
	if err := database.Conn().QueryRow(
		`SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?`,
		databaseName,
	).Scan(&tables); err != nil {
		t.Fatalf("count initialized tables: %v", err)
	}
	if tables == 0 {
		t.Fatal("concurrent initialization created no tables")
	}
}
