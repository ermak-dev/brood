//go:build linux

package sessionctl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"golang.org/x/sys/unix"
)

func receiveAttachment(ctx context.Context, raw []byte, root, origin string) relay.SessionResponse {
	var a command.Attachment
	if decodeArgs(raw, &a) != nil || !a.Valid() {
		return failure("invalid attachment metadata; no file saved")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+command.AttachmentPath, nil)
	if err != nil {
		return failure("invalid attachment gateway; no file saved")
	}
	req.Header.Set(command.TransferHeader, a.ID)
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return failure("attachment gateway unavailable; no file saved")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength >= 0 && resp.ContentLength != int64(a.Size) {
		return failure("attachment unavailable or incomplete; no file saved")
	}
	return saveAttachment(root, a, resp.Body)
}

func saveAttachment(root string, a command.Attachment, body io.Reader) relay.SessionResponse {
	// До проверки хеша файл недоступен по пути из сообщения. Публикация не заменяет даже пустой каталог.
	dir, err := os.MkdirTemp(root, ".brood-incoming-")
	if err != nil {
		return failure("cannot create attachment directory; check temporary storage")
	}
	path := filepath.Join(dir, a.Name)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = os.Remove(dir)
		return failure("cannot create attachment; check temporary storage")
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, int64(a.Size)+1))
	closeErr := file.Close()
	if copyErr == nil && closeErr == nil && n == int64(a.Size) && hex.EncodeToString(hash.Sum(nil)) == a.SHA256 {
		target := filepath.Join(root, filepath.Base(filepath.Dir(a.Path())))
		if unix.Renameat2(unix.AT_FDCWD, dir, unix.AT_FDCWD, target, unix.RENAME_NOREPLACE) == nil {
			return success(true)
		}
	}
	_ = os.Remove(path)
	_ = os.Remove(dir)
	return failure("attachment verification or save failed; check the destination and request a new transfer")
}
