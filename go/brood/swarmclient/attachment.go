package swarmclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"brood.dev/go/brood/command"
)

var attachmentHTTP = &http.Transport{DisableKeepAlives: true}

// SendAttachment handles guest send calls with a local path. Other calls stay on the broker.
func (c Client) SendAttachment(ctx context.Context, inv command.Invocation) (result command.Result, handled bool, err error) {
	if inv.Name != "send" {
		return result, false, nil
	}
	request, err := NewRequest(inv)
	if err != nil {
		return result, true, err
	}
	var args struct {
		To, Message string
		File, Photo *string
		Artifact    *string `json:"artifact_version_id"`
		Wait        int     `json:"wait_seconds"`
	}
	if err := json.Unmarshal(request.Arguments, &args); err != nil {
		return result, true, err
	}
	if args.File == nil && args.Photo == nil {
		return result, false, nil
	}
	if args.To != "operator" || strings.TrimSpace(args.Message) == "" || args.Wait != 0 || args.Artifact != nil || (args.Photo != nil && args.File != nil) {
		return result, true, errors.New("attachment not sent; send one file or photo to operator with a caption, without wait_seconds or artifact_version_id")
	}
	kind, path := "file", args.File
	if args.Photo != nil {
		kind, path = "photo", args.Photo
	}
	name := filepath.Base(*path)
	if !command.ValidAttachmentName(name) {
		return result, true, errors.New("attachment not sent; choose a valid filename")
	}
	data, err := readAttachment(*path)
	if err != nil {
		return result, true, err
	}
	if kind == "photo" {
		switch http.DetectContentType(data) {
		case "image/jpeg", "image/png":
		default:
			return result, true, errors.New("photo not sent; choose a JPEG or PNG or send as a file")
		}
	}
	result, err = c.upload(ctx, kind, name, args.Message, data)
	return result, true, err
}

func (c Client) upload(ctx context.Context, kind, name, message string, data []byte) (command.Result, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("message", message); err != nil {
		return command.Result{}, err
	}
	part, err := form.CreateFormFile(kind, name)
	if err != nil {
		return command.Result{}, err
	}
	if _, err = part.Write(data); err != nil {
		return command.Result{}, err
	}
	if err = form.Close(); err != nil {
		return command.Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8317"+command.AttachmentPath, &body)
	if err != nil {
		return command.Result{}, err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	transport := c.transport
	if transport == nil {
		transport = attachmentHTTP
	}
	client := http.Client{Transport: transport, Timeout: command.CallTimeout(0), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return command.Result{Text: "Attachment sent to operator.", Outcome: "confirmed"}, nil
		}
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			var failure struct {
				Detail string `json:"detail"`
			}
			if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure) == nil && strings.TrimSpace(failure.Detail) != "" {
				return command.Result{}, errors.New(failure.Detail)
			}
			return command.Result{}, errors.New("attachment not sent; check the file and permission to send to operator")
		}
	}
	return command.Result{Outcome: "unconfirmed"}, errors.New("attachment delivery unconfirmed; check Telegram before retrying")
}
