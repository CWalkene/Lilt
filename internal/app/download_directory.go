package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Tests replace the native picker without opening a system dialog.
var (
	pickDownloadDirectory = mygo.Dialog.Open
	openDownloadPath      = mygo.Shell.OpenPath
)

func (a *app) downloadDirectoryRow() {
	c := ui.Current()
	p := paletteFor(c.Theme())
	path := func() string {
		a.viewRevision()
		if dir := a.downloadDir(); dir != "" {
			return dir
		}
		return "默认目录"
	}
	ui.Column().Key("download-directory-row").Label("下载目录行").Style(style.Padding(12, 0), style.MinHeight(48)).Children(func() {
		ui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text("下载目录").Style(style.FontSize(13.5), style.FontWeight(500))
				ui.Text(path).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).Tooltip(path)
				ui.Show(func() bool { a.viewRevision(); return a.downloadDirError != "" }, func() {
					ui.Text(func() string { a.viewRevision(); return a.downloadDirError }).Style(style.FontSize(12), style.TextColor(radixRed(p.dark, 11)), style.LineHeight(1.4))
				})
			})
			ui.Row().Style(style.Gap(8)).Children(func() {
				settingButton("打开").Key("open-download-dir").Label("打开下载目录").OnClick(a.action(a.openDownloadFolder))
				ui.Show(func() bool { a.viewRevision(); return a.settings.DownloadDir != "" }, func() {
					settingButton("恢复默认").Key("default-download-dir").Label("恢复默认下载目录").OnClick(a.action(func() {
						a.changeDownloadDirectory("")
					}))
				})
				settingButton("更改").Key("download-dir").Label("更改下载目录").OnClick(a.action(a.chooseDownloadDirectory))
			})
		})
	})
}

func (a *app) openDownloadFolder() {
	dir := a.downloadDir()
	if dir == "" {
		a.toast = "未设置有效的下载目录"
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.toast = "无法创建下载目录"
		return
	}
	if err := openDownloadPath(dir); err != nil {
		a.toast = "无法打开下载目录"
	}
}

func (a *app) chooseDownloadDirectory() {
	dir := a.downloadDir()
	parent := a.win
	if a.settingsWin != nil {
		parent = a.settingsWin
	}
	paths, err := pickDownloadDirectory(mygo.OpenDialogOptions{
		Parent:            parent,
		Title:             "选择下载目录",
		ButtonLabel:       "选择",
		DefaultPath:       dir,
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil {
		a.downloadDirError = "无法打开文件夹选择器"
		return
	}
	if len(paths) == 0 {
		return
	}
	a.changeDownloadDirectory(paths[0])
}

func (a *app) changeDownloadDirectory(dir string) {
	if err := a.setDownloadDirectory(dir); err != nil {
		a.downloadDirError = err.Error()
	}
}

func (a *app) setDownloadDirectory(dir string) error {
	if dir != "" {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("请选择完整的文件夹路径")
		}
		dir = filepath.Clean(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("无法使用此目录：%w", err)
		}
		probe, err := os.CreateTemp(dir, ".write-check-*")
		if err != nil {
			return fmt.Errorf("该目录不可写：%w", err)
		}
		probeName := probe.Name()
		_ = probe.Close()
		_ = os.Remove(probeName)
	}
	if old := a.downloadDir(); filepath.IsAbs(old) && old != dir && !slices.Contains(a.settings.PreviousDownloadDirs, old) {
		a.settings.PreviousDownloadDirs = append(a.settings.PreviousDownloadDirs, old)
	}
	a.settings.DownloadDir = dir
	a.downloadDirError = ""
	if a.downloads != nil {
		if dir != "" {
			a.downloads.SetAudioDir(dir)
		} else {
			a.downloads.SetAudioDir(defaultDownloadDir())
		}
	}
	_ = a.settings.save()
	return nil
}
