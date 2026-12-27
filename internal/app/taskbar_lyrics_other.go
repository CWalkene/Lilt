//go:build !windows

package app

import "github.com/egoist/mygo"

func guardTaskbarLyricsCoverInput(d *taskbarLyrics) error { return nil }

func styleTaskbarControls(w *mygo.Window) {}

func placeTaskbarLyricsCover(w *mygo.Window, p taskbarLyricsPlacement) error { return nil }

func startTaskbarLyricsMonitor(deliver func(taskbarLyricsPositions)) func()   { return func() {} }
func placeTaskbarLyricsWindow(w *mygo.Window, p taskbarLyricsPlacement) error { return nil }
func detachTaskbarLyricsWindow(w *mygo.Window)                                {}
func taskbarUsesDarkTheme() bool                                              { return true }
