package swarmclient

import (
	"errors"
	"io"
	"os"
	"strconv"

	"brood.dev/go/brood/command"
	"golang.org/x/sys/unix"
)

func readAttachment(path string) ([]byte, error) {
	if os.Getuid() != 1000 || os.Geteuid() != 1000 {
		return nil, errors.New("attachment not sent; run send as the guest agent")
	}
	invalid := errors.New("attachment not sent; choose a readable regular file without symbolic links")
	// O_PATH не открывает устройство или канал. Через /proc читаем тот же inode после проверки типа.
	fd, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return nil, invalid
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, invalid
	}
	sizeErr := errors.New("attachment not sent; choose a nonempty file up to 10 MiB")
	if stat.Size <= 0 || stat.Size > command.MaxAttachmentBytes {
		return nil, sizeErr
	}
	file, err := os.Open("/proc/self/fd/" + strconv.Itoa(fd))
	if err != nil {
		return nil, invalid
	}
	defer file.Close()
	data := make([]byte, stat.Size+1)
	n, err := io.ReadFull(file, data)
	if err != io.ErrUnexpectedEOF || int64(n) != stat.Size {
		return nil, errors.New("attachment not sent; check that the file is readable and has not changed")
	}
	return data[:n], nil
}
