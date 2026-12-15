package command

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxAttachmentBytes     = 10 << 20
	MaxAttachmentFormBytes = MaxAttachmentBytes + 16*1024
	AttachmentPath         = "/_brood/attachments"
	AttachmentPrefix       = "/api/proxmox/attachments/"
	TransferHeader         = "X-Brood-Transfer"
	AttachmentOperation    = "telegram_file"
)

// Attachment identifies a single download without carrying its bytes or credentials.
type Attachment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

var transferID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var attachmentDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidTransferID(id string) bool { return transferID.MatchString(id) }

func ValidAttachmentName(name string) bool {
	return len(name) > 0 && len(name) <= 180 && name != "." && name != ".." && utf8.ValidString(name) && !strings.ContainsAny(name, `/\`) && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (a Attachment) Valid() bool {
	return ValidTransferID(a.ID) && ValidAttachmentName(a.Name) && a.Size > 0 && a.Size <= MaxAttachmentBytes && attachmentDigest.MatchString(a.SHA256)
}

func (a Attachment) Path() string { return "/tmp/brood-" + a.ID + "/" + a.Name }
