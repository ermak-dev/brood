//go:build linux

package swarmclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
	"golang.org/x/sys/unix"
)

// FEATURE: Отправка гостевого файла через send.
// IMPLEMENTATION: Проверяем multipart на границе HTTP-транспорта, не открывая сетевой порт.
// SPEC: CLI и MCP передают только один файл оператору, без повтора при неизвестном исходе.
// RESULT: IMPLEMENTED — путь обрабатывается в госте до обращения к брокеру.
// STATUS: DONE
func TestAttachmentCatalog(t *testing.T) {
	for _, kind := range []string{"file", "photo"} {
		cli, err := command.ParseCLI([]string{"send", "operator", "caption", "--" + kind, "a.png"})
		if err != nil {
			t.Fatal(err)
		}
		tool, err := command.ParseTool("send", json.RawMessage(`{"to":"operator","message":"caption","`+kind+`":"a.png"}`))
		if err != nil || !bytes.Equal(cli.Arguments, tool.Arguments) {
			t.Fatalf("%s != %s: %v", cli.Arguments, tool.Arguments, err)
		}
	}
}

func TestAttachmentRefusals(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data")
	if err := os.WriteFile(path, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, dir+"/link"); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(path+".fifo", 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".empty", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".large", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path+".large", (10<<20)+1); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"peer", "text", "--file", path}, {"operator", " ", "--file", path}, {"operator", "text", "--file", path, "--photo", path},
		{"operator", "text", "--file", path, "--wait-seconds", "1"}, {"operator", "text", "--file", path, "--artifact-version-id", "v"},
		{"operator", "text", "--photo", path}, {"operator", "text", "--file", path + ".link"}, {"operator", "text", "--file", dir + "/link/data"},
		{"operator", "text", "--file", path + ".fifo"}, {"operator", "text", "--file", path + ".empty"}, {"operator", "text", "--file", path + ".large"},
		{"operator", "text", "--file", "/dev/null"}, {"operator", "text", "--file", dir},
	} {
		inv, err := command.ParseCLI(append([]string{"send"}, args...))
		if err != nil {
			t.Fatal(err)
		}
		result, err := (Client{}).Execute(t.Context(), inv)
		if err == nil || !strings.Contains(err.Error(), "not sent") || result.Outcome != "" {
			t.Errorf("%q: %+v %v", args, result, err)
		}
	}
}

type attachmentTransport func(*http.Request) (*http.Response, error)

func (f attachmentTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAttachmentUpload(t *testing.T) {
	if os.Getuid() != 1000 || os.Geteuid() != 1000 {
		t.Skip("requires guest UID 1000")
	}
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	for kind, content := range map[string][]byte{"file": bytes.Repeat([]byte("x"), maxFrameBytes+1), "photo": photo.Bytes()} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report.bin")
			if err := os.WriteFile(path, content, 0600); err != nil {
				t.Fatal(err)
			}
			inv, err := command.ParseCLI([]string{"send", "operator", "caption", "--" + kind, path})
			if err != nil {
				t.Fatal(err)
			}
			for _, code := range []int{204, 403, 502, 307, 0} {
				calls := 0
				c := Client{transport: attachmentTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					if calls > 1 {
						t.Fatal("retried")
					}
					if req.Method != "POST" || req.URL.String() != "http://127.0.0.1:8317/_brood/attachments" || req.Header.Get("Authorization") != "" {
						t.Fatal(req)
					}
					file, h, err := req.FormFile(kind)
					if err != nil {
						t.Fatal(err)
					}
					defer file.Close()
					got, err := io.ReadAll(file)
					if err != nil || !bytes.Equal(got, content) || h.Filename != "report.bin" || req.FormValue("message") != "caption" {
						t.Fatal("wrong multipart payload")
					}
					if code == 0 {
						return nil, errors.New("connection lost")
					}
					return &http.Response{StatusCode: code, Header: http.Header{"Location": {"http://example.org"}}, Body: io.NopCloser(strings.NewReader(`{"detail":"permission denied"}`))}, nil
				})}
				result, err := c.Execute(t.Context(), inv)
				if calls != 1 || (code == 204) != (err == nil) || (code == 403 && !strings.Contains(err.Error(), "permission denied")) || (code != 204 && code != 403 && result.Outcome != "unconfirmed") {
					t.Errorf("%d: %d calls, %+v %v", code, calls, result, err)
				}
			}
		})
	}
}
