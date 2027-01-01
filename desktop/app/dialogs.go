package main

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func pickLocalPath(start string, folder bool) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("no application window to attach a dialog to")
	}
	title, button := "Choose a file", "Use this file"
	if folder {
		title, button = "Choose a folder", "Use this folder"
	}
	d := app.Dialog.OpenFile().
		CanChooseDirectories(folder).
		CanChooseFiles(!folder).
		CanCreateDirectories(folder).
		ShowHiddenFiles(!folder).
		ResolvesAliases(true).
		SetTitle(title).
		SetButtonText(button)
	if directory := start; directory != "" {
		d.SetDirectory(directory)
	}
	if win := app.Window.Current(); win != nil {
		d.AttachToWindow(win)
	}
	return d.PromptForSingleSelection()
}

func openBrowser(url string) error {
	app := application.Get()
	if app == nil || app.Browser == nil {
		return errors.New("cannot open a browser from here")
	}
	return app.Browser.OpenURL(url)
}
