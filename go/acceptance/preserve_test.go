package acceptance

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestartPreservesAccountsWithLegacyResetSettings(t *testing.T) {
	f := newInstallation(t, buildBinaries(t))
	f.stop()
	fixture := filepath.Join(t.TempDir(), "fixture.json")
	if err := os.WriteFile(fixture, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	f.env = append(f.env, "BROOD_DB_RESET=deadbeef", "BROOD_FIXTURE_FILE="+fixture)
	f.start()
	f.browser().login("admin", f.passwords[0])
}
