//go:build !darwin

package main

import (
	"errors"
	"io"
)

func postDesktopNotification(io.Reader) error {
	return errors.New("desktop notifications require macOS")
}
func listenForNotificationClicks(func(string)) error { return nil }
