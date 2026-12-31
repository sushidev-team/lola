//go:build darwin

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"

	"github.com/sushidev-team/lola/internal/notify"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// The daemon runs this mode of the bundle executable without starting Wails or
// opening a window. Notification Center consequently delivers clicks to Lola.
func postDesktopNotification(input io.Reader) error {
	var note notify.Note
	if err := json.NewDecoder(input).Decode(&note); err != nil {
		return err
	}
	service := notifications.New()
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		return err
	}
	granted, err := service.RequestNotificationAuthorization()
	if err != nil {
		return err
	}
	if !granted {
		return errors.New("Lola notifications are disabled")
	}
	return service.SendNotification(notifications.NotificationOptions{
		ID: rand.Text(), Title: note.Title, Subtitle: note.Subtitle, Body: note.Body,
		Data: map[string]any{"sessionId": note.SessionID},
	})
}

// Install the delegate before app.Run so Notification Center can hand us the
// click that launched the app, even before the webview has subscribed.
func listenForNotificationClicks(clicked func(string)) error {
	service := notifications.New()
	service.OnNotificationResponse(func(result notifications.NotificationResult) {
		if result.Error == nil && result.Response.ActionIdentifier == notifications.DefaultActionIdentifier {
			id, _ := result.Response.UserInfo["sessionId"].(string)
			clicked(id)
		}
	})
	return service.ServiceStartup(context.Background(), application.ServiceOptions{})
}
