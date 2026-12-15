//go:build linux

package guest

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"brood.dev/go/brood/command"
)

func attachmentHandler(route serverRoute) http.HandlerFunc {
	target := *route.origin
	target.Path = route.path(command.AttachmentPrefix)
	client := http.Client{Transport: route.transport(30 * time.Second), Timeout: 45 * time.Second, CheckRedirect: noSessionRedirect}
	slots := make(chan struct{}, 2)
	return func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Origin")) != 0 || r.URL.IsAbs() || r.Header.Get("Content-Encoding") != "" {
			w.WriteHeader(403)
			return
		}
		var body io.Reader
		var key, value string
		switch r.Method {
		case http.MethodGet:
			key = command.TransferHeader
			value = r.Header.Get(key)
			if r.ContentLength != 0 || len(r.Header.Values(key)) != 1 || !command.ValidTransferID(value) {
				w.WriteHeader(400)
				return
			}
		case http.MethodPost:
			key = "Content-Type"
			value = r.Header.Get(key)
			typ, params, err := mime.ParseMediaType(value)
			if err != nil || typ != "multipart/form-data" || params["boundary"] == "" || len(r.Header.Values(key)) != 1 {
				w.WriteHeader(400)
				return
			}
			if r.ContentLength > command.MaxAttachmentFormBytes {
				w.WriteHeader(413)
				return
			}
			body = http.MaxBytesReader(w, r.Body, command.MaxAttachmentFormBytes)
		default:
			w.WriteHeader(405)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(429)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), body)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		req.ContentLength = r.ContentLength
		req.Header.Set(key, value)
		req.Header.Set("Authorization", "Bearer "+route.token)
		resp, err := client.Do(req)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode < 400 || resp.StatusCode >= 500 {
			w.WriteHeader(502)
			return
		}
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(resp.StatusCode)
			_, _ = io.Copy(w, io.LimitReader(resp.Body, 4096))
			return
		}
		if resp.StatusCode != 200 || resp.ContentLength > command.MaxAttachmentBytes {
			w.WriteHeader(502)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		if resp.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
			_, _ = io.CopyN(w, resp.Body, resp.ContentLength)
			return
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, command.MaxAttachmentBytes+1))
		if err != nil || len(data) > command.MaxAttachmentBytes {
			w.WriteHeader(502)
			return
		}
		_, _ = w.Write(data)
	}
}
