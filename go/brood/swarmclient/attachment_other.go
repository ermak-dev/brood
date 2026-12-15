//go:build !linux

package swarmclient

import "errors"

func readAttachment(string) ([]byte, error) {
	return nil, errors.New("attachment not sent; run send inside the Linux guest")
}
