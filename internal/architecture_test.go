package internal_test

import (
	"go/build"
	"path/filepath"
	"strings"
	"testing"
)

// Inspect direct production imports to keep internal layers cleanly separated.
func TestModuleImports(t *testing.T) {
	const ui = "github.com/egoist/mygo"
	appLayer := []string{
		ui,
		"finch/internal/account",
		"finch/internal/attachment",
		"finch/internal/desktop",
		"finch/internal/localapi",
		"finch/internal/preview",
		"finch/internal/query",
		"finch/internal/screenshot",
		"finch/internal/space",
	}
	for dir, forbidden := range map[string][]string{
		"localapi":    {ui, "finch/internal/im", "finch/internal/account", "finch/internal/desktop", "finch/internal/space", "finch/internal/trigger", "database/sql"},
		"trigger":     {ui, "finch/internal/im", "finch/internal/account", "finch/internal/desktop", "finch/internal/space", "database/sql"},
		"query":       {ui, "finch/internal/desktop", "finch/internal/account", "finch/internal/space", "finch/internal/im/protocol", "net"},
		"account":     {ui, "finch/internal/desktop", "finch/internal/im/storage", "finch/internal/space"},
		"space":       {ui, "finch/internal/desktop", "finch/internal/im", "finch/internal/localapi", "database/sql"},
		"attachment":  {ui, "finch/internal/desktop", "finch/internal/im", "database/sql", "net/http", "os"},
		"desktop":     {"finch/internal/im/protocol/pb", "google.golang.org/protobuf"},
		"preview":     {ui, "finch/internal/desktop", "finch/internal/im/storage", "database/sql", "os", "net/http"},
		"screenshot":  {ui, "finch/internal/desktop", "finch/internal/account", "finch/internal/im", "database/sql", "net/http"},
		"im":          append(append([]string{}, appLayer...), "finch/internal/im/protocol", "finch/internal/im/storage"),
		"im/storage":  append(append([]string{}, appLayer...), "finch/internal/im/protocol"),
		"im/protocol": append(append([]string{}, appLayer...), "finch/internal/im/storage"),
	} {
		pkg, err := build.ImportDir(filepath.FromSlash(dir), 0)
		if err != nil {
			t.Fatal(dir, err)
		}
		for _, imp := range pkg.Imports {
			for _, prefix := range forbidden {
				if imp == prefix || strings.HasPrefix(imp, prefix+"/") {
					t.Errorf("%s must not import %s directly (%v)", dir, imp, pkg.ImportPos[imp])
				}
			}
		}
	}
}
