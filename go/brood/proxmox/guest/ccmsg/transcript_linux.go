//go:build linux

package ccmsg

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

var sessionUUID = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)

// transcriptLine ограничивает одну запись transcript'а. Строки Claude Code
// с записями инструментов бывают длинными, но конечными; превышение — не
// доставка, а не повод читать файл целиком в память.
const transcriptLine = 4 << 20

// TranscriptHasPeerMessage confirms only the exact peer message accepted by
// the selected session, when its separate callback did not arrive.
func TranscriptHasPeerMessage(sessionID, messageID string) bool {
	if os.Geteuid() != 1000 {
		return false
	}
	return transcriptHasPeerMessage("/workspace/home/.claude/projects/-workspace-project/"+sessionID+".jsonl", sessionID, messageID, os.Getpid())
}

// transcriptHasPeerMessage reports whether the session transcript holds the
// exact peer message, in either form Claude Code 2.1.310 records an accepted
// message: a user record when the session takes the message as its next turn,
// or a queued_command attachment when the running turn absorbs it (#341). In
// the latter case Claude Code never sends the delivered receipt, so the
// transcript is the only confirmation. The file is read line by line to its
// end: a long turn grows the transcript past any fixed tail while the message
// waits. Only a regular file of the calling user is read.
func transcriptHasPeerMessage(path, sessionID, messageID string, senderPID int) bool {
	if !sessionUUID.MatchString(sessionID) || !sessionUUID.MatchString(messageID) || senderPID <= 0 {
		return false
	}
	f, _ := openClaudeRecord(path)
	if f == nil {
		return false
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64<<10), transcriptLine)
	id := []byte(messageID)
	for s.Scan() {
		if !bytes.Contains(s.Bytes(), id) {
			continue
		}
		var record struct {
			Type       string `json:"type"`
			SessionID  string `json:"sessionId"`
			Origin     peerOrigin
			Attachment struct {
				Type   string     `json:"type"`
				Origin peerOrigin `json:"origin"`
			} `json:"attachment"`
		}
		if json.Unmarshal(s.Bytes(), &record) != nil || record.SessionID != sessionID {
			continue
		}
		origin := record.Origin
		if record.Type == "attachment" {
			if record.Attachment.Type != "queued_command" {
				continue
			}
			origin = record.Attachment.Origin
		} else if record.Type != "user" {
			continue
		}
		if origin.Kind == "peer" && origin.MessageID == messageID && origin.SenderPID == senderPID {
			return true
		}
	}
	return false
}

// peerOrigin — поля origin записи о сообщении другой сессии.
type peerOrigin struct {
	Kind      string `json:"kind"`
	MessageID string `json:"msg_id"`
	SenderPID int    `json:"verifiedPeerPid"`
}

// ReadSessionActivity reads the structured state of the running child only.
func ReadSessionActivity(pid int) (string, string, time.Time) {
	if os.Geteuid() != 1000 || pid <= 0 {
		return "", "", time.Time{}
	}
	f, info := openClaudeRecord("/workspace/home/.claude/sessions/" + strconv.Itoa(pid) + ".json")
	if f == nil {
		return "", "", time.Time{}
	}
	defer f.Close()
	const limit = 128 << 10
	if info.Size() > limit {
		return "", "", time.Time{}
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	var s struct {
		PID       int     `json:"pid"`
		ID        string  `json:"sessionId"`
		CWD       string  `json:"cwd"`
		Status    string  `json:"status"`
		UpdatedAt float64 `json:"statusUpdatedAt"`
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &s) != nil || s.PID != pid || !sessionUUID.MatchString(s.ID) || s.CWD != "/workspace/project" || s.UpdatedAt <= 0 {
		return "", "", time.Time{}
	}
	return s.ID, s.Status, time.UnixMilli(int64(s.UpdatedAt))
}

func openClaudeRecord(path string) (*os.File, os.FileInfo) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil
	}
	f := os.NewFile(uintptr(fd), path)
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) {
		f.Close()
		return nil, nil
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil
	}
	return f, info
}
