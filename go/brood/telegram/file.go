package telegram

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// File describes an incoming document or one resolution of a photo.
// FileName is untrusted metadata, not a local path.
type File struct {
	FileID   string `json:"file_id"`
	FileName string `json:"file_name,omitempty"`
	FileSize int64  `json:"file_size,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

// Attachment returns the document or highest-resolution photo, if any.
func (m *Message) Attachment() (File, bool) {
	if m == nil {
		return File{}, false
	}
	if m.Document != nil && m.Document.FileID != "" {
		return *m.Document, true
	}
	var best File
	var pixels int64
	for _, f := range m.Photo {
		if f.FileID == "" || f.Width < 0 || f.Height < 0 {
			continue
		}
		n := int64(f.Width) * int64(f.Height)
		if best.FileID == "" || n > pixels || (n == pixels && f.FileSize > best.FileSize) {
			best, pixels = f, n
			best.FileName = "photo.jpg"
		}
	}
	return best, best.FileID != ""
}

// ErrFileTooLarge means an attachment exceeds MaxDocumentBytes.
var ErrFileTooLarge = errors.New("telegram file exceeds the size limit")

var filePath = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*)*$`)

// Download resolves a Telegram file ID and fetches at most MaxDocumentBytes
// from the configured Bot API origin. It never returns a partial file.
func (c *Client) Download(ctx context.Context, file File) ([]byte, error) {
	if strings.TrimSpace(file.FileID) == "" || file.FileSize < 0 {
		return nil, invalid("missing file ID or negative file size")
	}
	if file.FileSize > MaxDocumentBytes {
		return nil, ErrFileTooLarge
	}
	var meta struct {
		Path string `json:"file_path"`
		Size int64  `json:"file_size"`
	}
	if err := c.callJSON(ctx, "getFile", map[string]string{"file_id": file.FileID}, 0, &meta); err != nil {
		return nil, err
	}
	if meta.Size > MaxDocumentBytes {
		return nil, ErrFileTooLarge
	}
	if meta.Size < 0 || !filePath.MatchString(meta.Path) {
		return nil, invalidResult("getFile")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/file/bot"+string(*c.token)+"/"+meta.Path, nil)
	if err != nil {
		return nil, invalidResult("getFile")
	}
	resp, err := c.do(req, "download")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil, invalidResult("download")
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		return nil, c.outcome("download", resp.StatusCode, raw, err, nil)
	}
	if resp.ContentLength > MaxDocumentBytes {
		return nil, ErrFileTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxDocumentBytes+1))
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return nil, c.failure(ErrUncertain, "download", err)
	}
	if len(data) > MaxDocumentBytes {
		return nil, ErrFileTooLarge
	}
	n := int64(len(data))
	if n == 0 || (meta.Size != 0 && meta.Size != n) || (file.FileSize != 0 && file.FileSize != n) {
		return nil, invalidResult("download")
	}
	return data, nil
}
