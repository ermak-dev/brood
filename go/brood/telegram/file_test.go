package telegram

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// FEATURE: Вложения Telegram.
// SPEC: Бот скачивает только со своего сервера, не раскрывает токен и ограничивает размер файла.
// IMPLEMENTATION: Проверка потока отдельно от метаданных getFile.
// RESULT: IMPLEMENTED — превышение размера и перенаправление прерывают загрузку.
// STATUS: DONE
func TestMessageAttachment(t *testing.T) {
	c, _ := fakeBot(t, func(w http.ResponseWriter, r request) {
		io.WriteString(w, `{"ok":true,"result":[
 {"update_id":1,"message":{"document":{"file_id":"a","file_name":"Мой файл","file_size":12},"caption":"read"}},
 {"update_id":2,"message":{"photo":[{"file_id":"b","width":100,"height":100},{"file_id":"c","width":20,"height":20,"file_size":25}]}},
 {"update_id":3,"message":{"photo":42}}]}`)
	})
	u, err := c.GetUpdates(context.Background(), Poll{})
	if err != nil || len(u) != 3 || !u[2].Malformed || NextOffset(0, u) != 4 {
		t.Fatalf("updates: %+v %v", u, err)
	}
	if f, ok := u[0].Message.Attachment(); !ok || f != (File{FileID: "a", FileName: "Мой файл", FileSize: 12}) || u[0].Message.Caption != "read" {
		t.Fatalf("document: %+v", f)
	}
	if f, ok := u[1].Message.Attachment(); !ok || f.FileID != "b" || f.FileName != "photo.jpg" {
		t.Fatalf("photo: %+v", f)
	}
	for _, m := range []*Message{nil, {}, {Document: &File{}}, {Photo: []File{{}}}} {
		if _, ok := m.Attachment(); ok {
			t.Error("empty attachment")
		}
	}
}

func TestSendPhotoAndDocumentNames(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		field, name := "photo", "Мой снимок.jpg"
		switch r.URL.Path {
		case "/bot" + botToken + "/sendPhoto":
		case "/bot" + botToken + "/sendDocument":
			field, name = "document", "a b.txt"
		default:
			t.Error("wrong method")
		}
		f, h, err := r.FormFile(field)
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil || string(b) != "data" || h.Filename != name || r.FormValue("chat_id") != "123" || r.FormValue("caption") != "test" || r.FormValue("reply_markup") == "" {
			t.Error("invalid multipart upload")
		}
		result(w, message(7, ""))
	}))
	defer s.Close()
	c := newClient(t, Config{BaseURL: s.URL})
	doc := Document{Name: "Мой снимок.jpg", Content: []byte("data"), Caption: "test"}
	if m, err := c.SendPhoto(context.Background(), 123, doc, &ForceReply{}); err != nil || m.MessageID != 7 {
		t.Fatal(m, err)
	}
	doc.Name = "a b.txt"
	if _, err := c.SendDocument(context.Background(), 123, doc, &ForceReply{}); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadGuards(t *testing.T) {
	c, hits := fakeBot(t, func(w http.ResponseWriter, r request) { t.Error("unexpected request") })
	if MaxDocumentBytes != 10<<20 {
		t.Fatal(MaxDocumentBytes)
	}
	if _, err := c.Download(context.Background(), File{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.Download(context.Background(), File{FileID: "id", FileSize: MaxDocumentBytes + 1}); !errors.Is(err, ErrFileTooLarge) || hits.Load() != 0 {
		t.Fatal(err)
	}
	for _, path := range []string{"", "/file", "../x", "a/../x", "https://example.org", "a/%2e%2e/x", "a?b", "a#b", `a\b`} {
		c, hits := fakeBot(t, func(w http.ResponseWriter, r request) { result(w, map[string]string{"file_path": path}) })
		if _, err := c.Download(context.Background(), File{FileID: "id"}); !errors.Is(err, ErrUncertain) || hits.Load() != 1 {
			t.Errorf("path %q: %v", path, err)
		}
	}
}

func TestDownloadFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
		want error
	}{
		{"ok", 3, nil}, {"metadata", MaxDocumentBytes + 1, ErrFileTooLarge}, {"stream", 0, ErrFileTooLarge}, {"redirect", 0, ErrUncertain}, {"refused", 0, ErrUnauthorized}, {"short", 4, ErrUncertain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "POST /bot" + botToken + "/getFile":
					b, _ := io.ReadAll(r.Body)
					sameJSON(t, b, `{"file_id":"id"}`)
					result(w, map[string]any{"file_path": "photos/file_1.jpg", "file_size": tc.size})
				case "GET /file/bot" + botToken + "/photos/file_1.jpg":
					switch tc.name {
					case "metadata":
						t.Error("oversize file requested")
					case "redirect":
						http.Redirect(w, r, "/elsewhere", 302)
					case "refused":
						w.WriteHeader(401)
						io.WriteString(w, `{"ok":false,"error_code":401,"description":"`+botToken+`"}`)
					case "stream":
						w.(http.Flusher).Flush()
						w.Write(make([]byte, MaxDocumentBytes+1))
					default:
						io.WriteString(w, "abc")
					}
				default:
					t.Error("unexpected request")
				}
			}))
			defer s.Close()
			c := newClient(t, Config{BaseURL: s.URL})
			b, err := c.Download(context.Background(), File{FileID: "id"})
			if !errors.Is(err, tc.want) || (err == nil && string(b) != "abc") || (err != nil && (b != nil || strings.Contains(err.Error(), tokenSecret))) {
				t.Fatalf("download: %d bytes, %v", len(b), err)
			}
		})
	}
}
