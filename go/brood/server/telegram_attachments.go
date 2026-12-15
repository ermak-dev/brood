package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/telegram"
)

type telegramInput struct {
	ownerReply bool
	text       string
	file       telegram.File
	client     *telegram.Client
}

type telegramTransfer struct {
	uid        string
	generation int64
	data       []byte
	authorize  func(context.Context) error
}

type telegramUpload struct {
	doc   telegram.Document
	photo bool
}

var errAttachmentUnconfirmed = errors.New("attachment delivery unconfirmed; check Telegram before retrying")

// Слот занимает вся передача, включая загрузку из Telegram до регистрации файла.
func (c *telegramChannel) acquireTransfer() bool {
	select {
	case c.slots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (c *telegramChannel) stageAttachment(ctx context.Context, target telegramRecipient, input telegramInput, authorize func(context.Context) error) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	hub, ok := c.server.provider.hub.(sessionRelay)
	if !ok || authorize(ctx) != nil {
		return "", errors.New("The agent is unavailable. Nothing was sent; check /use.")
	}
	if !c.acquireTransfer() {
		return "", errors.New("Too many transfers. Nothing was sent; try again later.")
	}
	defer func() { <-c.slots }()
	data, err := input.client.Download(ctx, input.file)
	if errors.Is(err, telegram.ErrFileTooLarge) {
		return "", errors.New("Nothing was sent. Choose a file up to 10 MiB.")
	}
	if err != nil || len(data) == 0 {
		return "", errors.New("Could not download the attachment. Nothing was sent; check the file and try again.")
	}
	if authorize(ctx) != nil {
		return "", errors.New("The chat or agent changed. Nothing was sent; check /use.")
	}
	name := input.file.FileName
	if !command.ValidAttachmentName(name) {
		name = "attachment"
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	file := command.Attachment{ID: hex.EncodeToString(nonce[:]), Name: name, Size: len(data), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	args, _ := json.Marshal(file)
	c.mu.Lock()
	c.transfers[file.ID] = telegramTransfer{target.UID, target.Incarnation, data, authorize}
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.transfers, file.ID); c.mu.Unlock() }()
	resp, err := hub.CallSession(ctx, target.UID, target.Incarnation, relay.SessionRequest{Caller: "telegram", Operation: command.AttachmentOperation, Arguments: args})
	if err != nil || !resp.OK {
		return "", errors.New("The agent did not confirm saving the attachment. The session was not notified; check the agent and its version.")
	}
	return file.Path(), nil
}

func (c *telegramChannel) serveAttachment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), command.CallTimeout(0))
	defer cancel()
	control := http.NewResponseController(w)
	if r.Method != http.MethodPost {
		g, _, ok := c.server.openGuestRuntime(ctx, w, r, command.AttachmentPrefix, "attachment unavailable", noGuestRuntimeRest)
		if !ok {
			return
		}
		id := r.Header.Get(command.TransferHeader)
		c.mu.Lock()
		x, ok := c.transfers[id]
		ok = ok && len(r.Header.Values(command.TransferHeader)) == 1 && x.uid == g.uid && x.generation == g.generation
		if ok {
			delete(c.transfers, id)
		}
		c.mu.Unlock()
		if !ok || x.authorize(ctx) != nil || !c.server.guestRuntimeCurrent(ctx, g) {
			writeDetail(w, 404, "attachment unavailable")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(x.data)))
		_ = control.SetWriteDeadline(time.Now().Add(15 * time.Second))
		defer control.SetWriteDeadline(time.Time{})
		_, _ = w.Write(x.data)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s := c.server
	g, _, ok := s.authorizeGuestRuntime(ctx, w, r, command.AttachmentPrefix, noGuestRuntimeRest)
	if !ok {
		return
	}
	if err := s.provider.authorizeGuestPermission(ctx, g.actor, "send:operator"); err != nil {
		writeDetail(w, 403, err.Error())
		return
	}
	_, chat, ok := s.liveTelegramLink(ctx, g.swarm.OwnerID)
	if !ok {
		writeDetail(w, 409, "attachment not sent; the swarm owner needs to link Telegram")
		return
	}
	if !c.acquireTransfer() {
		writeDetail(w, 429, "too many transfers; nothing sent, try again later")
		return
	}
	defer func() { <-c.slots }()
	_ = control.SetReadDeadline(time.Now().Add(15 * time.Second))
	defer control.SetReadDeadline(time.Time{})
	r.Body = http.MaxBytesReader(w, r.Body, command.MaxAttachmentFormBytes)
	upload, ok := readTelegramUpload(r)
	if !ok {
		writeDetail(w, 400, "nothing sent; provide a caption and one nonempty file or JPEG/PNG photo up to 10 MiB")
		return
	}
	a, _, err := s.provider.authorizeCommandActor(ctx, g.actor)
	if err != nil || !s.guestRuntimeCurrent(ctx, g) || s.provider.authorizeGuestPermission(ctx, a, "send:operator") != nil {
		writeDetail(w, 403, "agent access changed; nothing sent, check the role")
		return
	}
	ctx = context.WithValue(ctx, telegramOutboundBindingKey{}, chat)
	if err := c.sendToOwner(ctx, a, upload.doc.Caption, "", &upload, ""); err != nil {
		status := 400
		if errors.Is(err, errAttachmentUnconfirmed) {
			status = 502
		}
		writeDetail(w, status, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readTelegramUpload(r *http.Request) (telegramUpload, bool) {
	var u telegramUpload
	form, err := r.MultipartReader()
	if err != nil {
		return u, false
	}
	for {
		part, err := form.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return u, false
		}
		switch part.FormName() {
		case "message":
			if u.doc.Caption != "" || part.FileName() != "" {
				return u, false
			}
			b, err := io.ReadAll(io.LimitReader(part, 4*telegram.CaptionLimit+1))
			if err != nil || !utf8.Valid(b) || strings.TrimSpace(string(b)) == "" || telegram.TextLength(string(b)) > telegram.CaptionLimit {
				return u, false
			}
			u.doc.Caption = string(b)
		case "file", "photo":
			if u.doc.Name != "" || !command.ValidAttachmentName(part.FileName()) {
				return u, false
			}
			u.doc.Name = part.FileName()
			u.photo = part.FormName() == "photo"
			u.doc.Content, err = io.ReadAll(io.LimitReader(part, command.MaxAttachmentBytes+1))
			if err != nil || len(u.doc.Content) == 0 || len(u.doc.Content) > command.MaxAttachmentBytes {
				return u, false
			}
			if u.photo {
				switch http.DetectContentType(u.doc.Content) {
				case "image/jpeg", "image/png":
				default:
					return u, false
				}
			}
		default:
			return u, false
		}
	}
	return u, u.doc.Caption != "" && u.doc.Name != ""
}
