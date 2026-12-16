package app

import (
	"fmt"
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"lilt/internal/qqmusic"
)

const (
	downloadsTabDone = iota
	downloadsTabActive
)

func (a *app) resetDownloadSelection() {
	a.downloadSelecting = false
	clear(a.downloadSelected)
}

func (a *app) toggleDownloadSelected(id string) {
	if a.downloadSelected == nil {
		a.downloadSelected = map[string]bool{}
	}
	if a.downloadSelected[id] {
		delete(a.downloadSelected, id)
	} else {
		a.downloadSelected[id] = true
	}
}

func (a *app) selectedDownloadIDs(items []*downloadItem) []string {
	var ids []string
	for _, it := range items {
		if a.downloadSelected[it.ID] {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

func (a *app) downloadsPage() {
	tab := a.route.tab
	if tab != downloadsTabActive {
		tab = downloadsTabDone
	}
	dm := a.ensureDownloads()
	var completed []*downloadItem
	var inProgress []*downloadItem
	var activeCount, failedCount int
	for _, it := range dm.items {
		if it.Status == downloadDone {
			completed = append(completed, it)
		} else {
			inProgress = append(inProgress, it)
			if it.isActive() {
				activeCount++
			} else {
				failedCount++
			}
		}
	}

	currentItems := completed
	if tab == downloadsTabActive {
		currentItems = inProgress
	}
	if a.downloadSelecting && len(currentItems) == 0 {
		a.resetDownloadSelection()
	}

	content := route{page: pageDownloads}
	a.listPageWithKey(content, &a.downloadScroll[tab], func() {
		a.downloadsHeader(tab, completed, inProgress, activeCount, failedCount)
		if tab == downloadsTabDone {
			if len(completed) == 0 {
				a.empty("暂无已下载歌曲")
				return
			}
			tracks := make([]qqmusic.Track, len(completed))
			for i, it := range completed {
				tracks[i] = it.Track
			}
			ui.Column().Style(s.Gap(2)).Children(func() {
				for i, it := range completed {
					a.downloadedRow(it, tracks, i)
				}
			})
			return
		}
		if len(inProgress) == 0 {
			a.empty("当前没有下载任务")
			return
		}
		ui.Column().Style(s.Gap(4)).Children(func() {
			for _, it := range inProgress {
				a.activeDownloadRow(it)
			}
		})
	})
}

func (a *app) downloadsHeader(tab int, completed, inProgress []*downloadItem, activeCount, failedCount int) {
	p := a.pal
	subtitle := a.downloadDir()
	a.heading("下载", subtitle)
	ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Margin(0, 0, 18, 0)).Children(func() {
		cur := tab
		doneLabel := fmt.Sprintf("已下载 (%d)", len(completed))
		activeLabel := fmt.Sprintf("下载中 (%d)", activeCount+failedCount)
		segmentedWithPosition(&cur, func() {
			a.resetDownloadSelection()
			r := a.route
			r.tab = cur
			a.show(r)
		}, a.collectionTabs, doneLabel, activeLabel)
		ui.Box().Style(s.Grow(1))

		currentItems := completed
		if tab == downloadsTabActive {
			currentItems = inProgress
		}

		if a.downloadSelecting {
			selectedIDs := a.selectedDownloadIDs(currentItems)
			allSelected := len(currentItems) > 0 && len(selectedIDs) == len(currentItems)
			selectAllLabel := "全选"
			if allSelected {
				selectAllLabel = "取消全选"
			}
			ui.Textf("已选 %d 项", len(selectedIDs)).Style(s.FontSize(12.5), s.TextColor(p.muted), s.FontFeatures("tnum"))
			pillButton(iconCheck, selectAllLabel, p.hover.Over(p.bg), p.text).OnClick(a.action(func() {
				if allSelected {
					clear(a.downloadSelected)
					return
				}
				if a.downloadSelected == nil {
					a.downloadSelected = map[string]bool{}
				}
				for _, it := range currentItems {
					a.downloadSelected[it.ID] = true
				}
			}))
			if tab == downloadsTabDone {
				pillButton(iconPlay, "播放", p.accent, p.onAccent).Disabled(len(selectedIDs) == 0).OnClick(a.action(func() {
					var tracks []qqmusic.Track
					for _, it := range completed {
						if a.downloadSelected[it.ID] {
							tracks = append(tracks, it.Track)
						}
					}
					if len(tracks) == 0 {
						return
					}
					if a.pl.Shuffle() {
						a.pl.ToggleShuffle()
					}
					a.pl.PlayQueue(tracks, firstPlayable(tracks))
					a.resetDownloadSelection()
				}))
				pillButton(iconTrash, "删除本地文件", radixRed(p.dark, 9), radixPaper).Disabled(len(selectedIDs) == 0).OnClick(a.action(func() {
					removed, failed := a.removeDownloads(selectedIDs, true)
					a.resetDownloadSelection()
					switch {
					case failed > 0 && removed > 0:
						a.toast = fmt.Sprintf("已删除 %d 个文件，%d 个删除失败", removed, failed)
					case failed > 0:
						a.toast = "无法删除选中的本地文件"
					case removed > 0:
						a.toast = fmt.Sprintf("已删除 %d 个本地文件", removed)
					}
				}))
			} else {
				canRetry := false
				for _, it := range inProgress {
					if a.downloadSelected[it.ID] && !it.isActive() {
						canRetry = true
						break
					}
				}
				pillButton(iconReload, "重试", p.accent, p.onAccent).Disabled(!canRetry).OnClick(a.action(func() {
					n := a.retryDownloads(selectedIDs)
					a.resetDownloadSelection()
					if n > 0 {
						a.toast = fmt.Sprintf("已重新加入 %d 个任务", n)
					}
				}))
				pillButton(iconTrash, "取消/移除", p.hover.Over(p.bg), p.text).Disabled(len(selectedIDs) == 0).OnClick(a.action(func() {
					canceled, removed := a.cancelOrRemoveDownloads(selectedIDs)
					a.resetDownloadSelection()
					switch {
					case canceled > 0 && removed > 0:
						a.toast = fmt.Sprintf("已取消 %d 个，移除 %d 个任务", canceled, removed)
					case canceled > 0:
						a.toast = fmt.Sprintf("已取消 %d 个下载任务", canceled)
					case removed > 0:
						a.toast = fmt.Sprintf("已移除 %d 个任务", removed)
					}
				}))
			}
			pillButton(iconX, "完成", p.hover.Over(p.bg), p.text).OnClick(a.action(a.resetDownloadSelection))
			return
		}

		if tab == downloadsTabDone {
			if len(completed) > 0 {
				tracks := make([]qqmusic.Track, len(completed))
				for i, it := range completed {
					tracks[i] = it.Track
				}
				pillButton(iconPlay, "播放全部", p.accent, p.onAccent).OnClick(func() {
					if a.pl.Shuffle() {
						a.pl.ToggleShuffle()
					}
					a.pl.PlayQueue(tracks, firstPlayable(tracks))
				})
				pillButton(iconCheck, "多选", p.hover.Over(p.bg), p.text).OnClick(a.action(func() {
					a.downloadSelecting = true
					clear(a.downloadSelected)
				}))
			}
		} else {
			if failedCount > 0 {
				pillButton(iconReload, "全部重试", p.accent, p.onAccent).OnClick(a.action(func() {
					a.retryAllFailedDownloads()
				}))
				pillButton(iconTrash, "清除失败", p.hover.Over(p.bg), p.text).OnClick(a.action(func() {
					a.clearInactiveDownloads()
				}))
			}
			if activeCount > 0 {
				pillButton(iconX, "全部取消", p.hover.Over(p.bg), p.text).OnClick(a.action(func() {
					a.cancelAllDownloads()
					a.toast = "已取消全部下载任务"
				}))
			}
			if len(inProgress) > 0 {
				pillButton(iconCheck, "多选", p.hover.Over(p.bg), p.text).OnClick(a.action(func() {
					a.downloadSelecting = true
					clear(a.downloadSelected)
				}))
			}
		}
		iconButton(iconFolder, 17, p.muted, "打开下载目录").OnClick(a.action(a.openDownloadFolder))
	})
}

func (a *app) downloadCheckbox(checked bool) {
	p := a.pal
	bg := s.Transparent
	border := p.muted.Alpha(0.55)
	if checked {
		bg = p.accent
		border = p.accent
	}
	ui.Box().Style(
		s.Width(18), s.Height(18), s.Radius(5),
		s.Background(bg), s.BorderWidth(1.5), s.BorderColor(border),
		s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		if checked {
			ui.Icon(iconCheck).Style(s.Width(12), s.Height(12), s.TextColor(p.onAccent))
		}
	})
}

func (a *app) downloadedRow(it *downloadItem, tracks []qqmusic.Track, index int) {
	p := a.pal
	tr := it.Track
	playing := a.pl.Current() != nil && a.pl.Current().ID == tr.ID
	selected := a.downloadSelecting && a.downloadSelected[it.ID]
	row := ui.ButtonBase().Key("dl-done-"+it.ID).
		Style(s.Height(trackRowHeight), s.Padding(0, 12, 0, 12), s.Gap(14), s.Radius(10), s.Align(s.Center)).
		FocusRing(false).Label(tr.Name)
	if selected {
		row.Style(s.Background(p.accent.Alpha(0.12)))
	} else {
		row.Style(s.Hover(s.Background(p.hover)))
	}
	if !a.downloadSelecting {
		row.ContextMenu(a.downloadedItemMenu(it))
	}
	row.Children(func() {
		ui.Box().Style(s.Width(26), s.Height(20), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if a.downloadSelecting {
				a.downloadCheckbox(selected)
				return
			}
			if playing {
				a.nowPlayingBars(p.accent)
				return
			}
			ui.Textf("%d", index+1).Style(s.FontSize(13), s.FontFeatures("tnum"), s.TextColor(p.faint))
		})
		a.cover(tr.Album.PicURL, 96, 38, 6)
		ui.Column().Style(s.Grow(3), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
			nameColor := p.text
			if playing {
				nameColor = p.accent
			}
			mediumMusicText(tr.Name).Style(s.FontSize(13.5), s.TextColor(nameColor), s.SingleLine(true))
			musicText(tr.ArtistNames()).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
		})
		if tr.Album.Name != "" {
			musicText(tr.Album.Name).Style(s.Grow(2), s.Basis(0), s.MinWidth(0), s.FontSize(12.5), s.TextColor(p.muted), s.SingleLine(true))
		}
		if badge := downloadQualityBadge(it.ActualLevel, it.Format); badge != "" {
			ui.Box().Style(s.Padding(2, 7), s.Radius(5), s.Background(p.hover)).Children(func() {
				ui.Text(badge).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(p.muted))
			})
		}
		ui.Text(formatBytes(it.FileSize)).Style(s.Width(68), s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(p.faint))
		if !a.downloadSelecting {
			iconButton(iconFolder, 16, p.muted, "在文件夹中显示").OnClick(a.action(func() {
				a.revealDownloadedItem(it)
			}))
			more := iconButton(iconMore, 16, p.muted, "更多")
			more.Menu(a.downloadedItemMenu(it))
		}
	})
	row.OnClick(func() {
		if a.downloadSelecting {
			a.toggleDownloadSelected(it.ID)
			a.refreshView()
			return
		}
		a.pl.PlayQueue(tracks, index)
	})
}

func (a *app) downloadedItemMenu(it *downloadItem) func(m *ui.Menu) {
	tr := it.Track
	return func(m *ui.Menu) {
		m.Item("下一首播放").Disabled(!tr.Playable()).OnClick(a.action(func() {
			a.pl.PlayNext(tr)
			a.toast = "已设为下一首播放"
		}))
		m.Item("在文件夹中显示").OnClick(a.action(func() {
			a.revealDownloadedItem(it)
		}))
		curLevel := it.ActualLevel
		if curLevel == "" {
			curLevel = it.Quality
		}
		if tr.Playable() {
			opts := trackQualityOptions(tr)
			m.Submenu("切换音质", func(sub *ui.Menu) {
				for _, opt := range opts {
					opt := opt
					isCurrent := opt.level == curLevel
					sub.Item(opt.menuLabel(isCurrent)).Disabled(isCurrent).OnClick(a.action(func() {
						if a.redownloadItemWithQuality(it.ID, opt.level) {
							a.toast = fmt.Sprintf("已加入队列（%s .%s），完成后将替换原文件", opt.label, opt.ext)
						}
					}))
				}
			})
		}
		m.Separator()
		m.Item("删除本地文件").OnClick(a.action(func() {
			a.removeDownload(it.ID, true)
		}))
	}
}

func (a *app) revealDownloadedItem(it *downloadItem) {
	if it.FilePath == "" {
		a.openDownloadFolder()
		return
	}
	if _, err := os.Stat(it.FilePath); err != nil {
		a.toast = "本地文件不存在，可能已被移动或删除"
		return
	}
	revealDownloadFile(it.FilePath)
}

func (a *app) activeDownloadRow(it *downloadItem) {
	p := a.pal
	tr := it.Track
	selected := a.downloadSelecting && a.downloadSelected[it.ID]
	statusText := "等待下载…"
	statusColor := p.muted
	switch it.Status {
	case downloadRunning:
		if it.Total > 0 {
			pct := int(it.progress() * 100)
			statusText = fmt.Sprintf("%d%% · %s / %s", pct, formatBytes(it.Received), formatBytes(it.Total))
		} else if it.Received > 0 {
			statusText = fmt.Sprintf("下载中 · %s", formatBytes(it.Received))
		} else {
			statusText = "正在解析音源…"
		}
	case downloadTagging:
		statusText = "正在写入元数据与封面…"
	case downloadFailed:
		statusText = it.Err
		if statusText == "" {
			statusText = "下载失败"
		}
		statusColor = radixRed(p.dark, 11)
	case downloadCanceled:
		statusText = "已取消"
	}

	bg := p.hover.Alpha(0.45)
	if selected {
		bg = p.accent.Alpha(0.12)
	}

	content := func() {
		if a.downloadSelecting {
			ui.Box().Style(s.Width(24), s.Height(20), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				a.downloadCheckbox(selected)
			})
		}
		a.cover(tr.Album.PicURL, 96, 40, 6)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				mediumMusicText(tr.Name).Style(s.FontSize(13.5), s.TextColor(p.text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				if artist := tr.ArtistNames(); artist != "" {
					musicText("· " + artist).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				}
			})
			ui.Text(statusText).Style(s.FontSize(12), s.TextColor(statusColor), s.SingleLine(true))
			if it.isActive() {
				pct := float32(it.progress())
				ui.Box().Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(p.hover)).Children(func() {
					if pct > 0 {
						ui.Box().Style(s.Width(s.Percent(pct*100)), s.Height(4), s.Radius(2), s.Background(p.accent))
					}
				})
			}
		})
		if !a.downloadSelecting {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if it.isActive() {
					iconButton(iconX, 16, p.muted, "取消下载").OnClick(a.action(func() {
						a.cancelDownload(it.ID)
					}))
				} else {
					iconButton(iconReload, 16, p.muted, "重试下载").OnClick(a.action(func() {
						a.retryDownload(it.ID)
					}))
					iconButton(iconTrash, 16, p.muted, "移除任务").OnClick(a.action(func() {
						a.removeDownload(it.ID, false)
					}))
				}
			})
		}
	}

	if a.downloadSelecting {
		row := ui.ButtonBase().Key("dl-active-"+it.ID).
			Style(s.MinHeight(62), s.Padding(10, 12), s.Gap(14), s.Radius(10), s.Align(s.Center), s.Background(bg)).
			FocusRing(false).Label(tr.Name)
		row.Children(content)
		row.OnClick(a.action(func() {
			a.toggleDownloadSelected(it.ID)
		}))
		return
	}

	ui.Row().Key("dl-active-"+it.ID).
		Style(s.MinHeight(62), s.Padding(10, 12), s.Gap(14), s.Radius(10), s.Align(s.Center), s.Background(bg)).
		Children(content)
}
