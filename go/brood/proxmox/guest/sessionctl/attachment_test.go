//go:build linux

package sessionctl

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
)

// FEATURE: Получение вложения от имени агента.
// SPEC: Только проверенные байты в новом приватном каталоге, без перезаписи.
// IMPLEMENTATION: После сверки размера и SHA-256 каталог переименовывается без замены.
// RESULT: IMPLEMENTED — повреждённые данные удаляются, существующие пути сохраняются.
// STATUS: DONE
func TestAttachmentReceipt(t *testing.T) {
	e, _ := fixture(t)
	if got := call(e, "telegram_file", `{"url":"http://example.org"}`); got.Outcome != "failed" {
		t.Fatal(got)
	}
	a := command.Attachment{ID: strings.Repeat("a", 32), Name: "тест 1.png", SHA256: digest([]byte("data")), Size: 4}
	if a.Path() != "/tmp/brood-"+a.ID+"/"+a.Name {
		t.Fatal(a.Path())
	}
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "a\n", "\x00", strings.Repeat("я", 91), "\xff"} {
		if command.ValidAttachmentName(name) {
			t.Errorf("accepted %q", name)
		}
	}
	if !command.ValidAttachmentName(strings.Repeat("я", 90)) {
		t.Fatal("180 bytes refused")
	}
	for _, bad := range []command.Attachment{
		{ID: strings.Repeat("A", 32), Name: a.Name, Size: 4, SHA256: a.SHA256},
		{ID: a.ID, Name: a.Name, SHA256: a.SHA256},
		{ID: a.ID, Name: a.Name, Size: 10<<20 + 1, SHA256: a.SHA256},
		{ID: a.ID, Name: a.Name, Size: 4, SHA256: strings.Repeat("z", 64)},
	} {
		if bad.Valid() {
			t.Fatal(bad)
		}
	}
	raw, _ := json.Marshal(a)
	root := t.TempDir()
	dir := filepath.Join(root, "brood-"+a.ID)
	receive := func(body string) bool {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/_brood/attachments" || r.Header.Get("X-Brood-Transfer") != a.ID {
				t.Error("unexpected request")
			}
			if body == "redirect" {
				http.Redirect(w, r, "/other", 302)
				return
			}
			io.WriteString(w, body)
		}))
		defer server.Close()
		got := receiveAttachment(t.Context(), raw, root, server.URL)
		if got.OK && got.Text != "true" {
			t.Fatal(got)
		}
		return got.OK
	}
	for _, bad := range []string{"dat", "data!", "dAta", "redirect"} {
		if receive(bad) {
			t.Fatal(bad)
		}
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
			t.Fatal(entries, err)
		}
	}
	if err := os.Symlink(t.TempDir(), dir); err != nil {
		t.Fatal(err)
	}
	if receive("data") {
		t.Fatal("followed symlink")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if !receive("data") || receive("data") {
		t.Fatal("expected exclusive receipt")
	}
	path := filepath.Join(dir, a.Name)
	for p, mode := range map[string]os.FileMode{dir: 0700, path: 0600} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != mode {
			t.Fatal(p, st, err)
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "data" {
		t.Fatal(string(b), err)
	}
}
