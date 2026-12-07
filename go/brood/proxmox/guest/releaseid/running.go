// Package releaseid identifies the verified guest artifact set used by a running process.
package releaseid

import (
	"os"
	"strings"
)

// Running returns the release ID of this executable or an empty string when unknown.
func Running() string {
	// /opt/brood/bin уже может указывать на другой набор; os.Executable на Linux
	// удаляет метку " (deleted)", а удалённый исполняемый файл не доказывает версию.
	path, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return ""
	}
	return fromExecutable(path)
}

func fromExecutable(path string) string {
	rest, ok := strings.CutPrefix(path, "/opt/brood/releases/")
	if !ok {
		return ""
	}
	id, ok := strings.CutSuffix(rest, "/brood-guest")
	if !ok || len(id) != 64 {
		return ""
	}
	for _, b := range []byte(id) {
		if !(b >= '0' && b <= '9' || b >= 'a' && b <= 'f') {
			return ""
		}
	}
	return id
}
