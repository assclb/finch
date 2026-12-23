package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"finch/internal/account"
	"finch/internal/desktop"
)

func TestPerAccountLiveDirMigrationAndReadPrefsIsolation(t *testing.T) {
	root := t.TempDir()
	s := &shell{region: account.Feishu, root: root}

	// Simulate legacy shared Live/ database + legacy global preferences with AutoReadWhitelist.
	legacyLive := filepath.Join(root, "Live")
	if err := os.MkdirAll(filepath.Join(legacyLive, "Media"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyLive, "chat.sqlite"), []byte("legacy-db"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyLive, "Media", "item-1"), []byte("att"), 0600); err != nil {
		t.Fatal(err)
	}
	s.savePrefs(desktop.Preferences{
		Alerts:            true,
		Dark:              true,
		AutoRead:          false,
		AutoReadWhitelist: []string{"chat-a1"},
	})

	// Account A upgrades first: inherits legacy Live/ and whitelist seamlessly.
	credsA := &account.Credentials{UserID: "user_a"}
	dirA, migratedA, err := s.prepareLiveDir(credsA)
	if err != nil || !migratedA {
		t.Fatalf("expected account A to migrate legacy dir: dir=%q migrated=%v err=%v", dirA, migratedA, err)
	}
	if data, err := os.ReadFile(filepath.Join(dirA, "chat.sqlite")); err != nil || string(data) != "legacy-db" {
		t.Fatalf("legacy db not migrated to account A: %q %v", string(data), err)
	}
	prefsA := s.loadPrefsFor(credsA, migratedA)
	if !reflect.DeepEqual(prefsA.AutoReadWhitelist, []string{"chat-a1"}) || !prefsA.Dark {
		t.Fatalf("account A should preserve legacy whitelist and theme: %+v", prefsA)
	}
	s.savePrefsFor(credsA, prefsA)

	// Account B signs in later: gets a completely isolated Live/ directory and clean read settings.
	credsB := &account.Credentials{UserID: "user_b"}
	dirB, migratedB, err := s.prepareLiveDir(credsB)
	if err != nil || migratedB || dirB == dirA {
		t.Fatalf("expected isolated fresh dir for account B: dirB=%q migrated=%v err=%v", dirB, migratedB, err)
	}
	if _, err := os.Stat(filepath.Join(dirB, "chat.sqlite")); !os.IsNotExist(err) {
		t.Fatal("account B must not inherit account A's database")
	}
	prefsB := s.loadPrefsFor(credsB, migratedB)
	if len(prefsB.AutoReadWhitelist) != 0 || prefsB.AutoRead {
		t.Fatalf("account B must not inherit account A's auto-read settings: %+v", prefsB)
	}
	if !prefsB.Dark {
		t.Fatal("global appearance preference should still apply across accounts")
	}
}
