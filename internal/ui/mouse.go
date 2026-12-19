package ui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// handleMouse implements the mouse contract from design.md v0.1.1:
//   - left single click on a row selects + refreshes the preview;
//   - a second click on the same row within 400ms performs the default action;
//   - tabs, filter chips, breadcrumbs and preview buttons are clickable;
//   - the wheel scrolls the preview when the pointer is over it, else the list;
//   - right click and all other buttons have no action.
func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if !m.mouseEnabled {
		return m, nil
	}
	// Wheel events scroll whichever pane the pointer is over.
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		f := m.frameData()
		return m, m.handleWheel(f, msg.X, msg.Y, msg.Button == tea.MouseButtonWheelUp)
	}
	// Only left-press clicks act. Releases/motion/right/middle are ignored.
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	f := m.frameData()
	hit := f.HitAt(msg.X, msg.Y)
	if hit == nil {
		m.lastClick = clickInfo{}
		return m, nil
	}
	now := m.now()
	switch hit.Kind {
	case HitTab:
		m.lastClick = clickInfo{}
		switch hit.ID {
		case "tab:apps":
			return m, m.setView(ViewApps)
		case "tab:places":
			return m, m.setView(ViewPlaces)
		case "tab:files":
			return m, m.setView(ViewFiles)
		case "tab:help":
			if m.help {
				m.closeHelp()
			} else {
				m.openHelp()
			}
			return m, nil
		}
	case HitChip:
		m.lastClick = clickInfo{}
		if m.view == ViewApps {
			return m, m.toggleAppFilterID(hit.ID)
		}
		if m.view == ViewPlaces {
			return m, m.togglePlaceFilterID(hit.ID)
		}
		return m, nil
	case HitCrumb:
		m.lastClick = clickInfo{}
		if hit.Item != "" && hit.Item != m.dir {
			cmd, _ := m.changeDir(hit.Item, "")
			return m, cmd
		}
		return m, nil
	case HitButton:
		m.lastClick = clickInfo{}
		return m, m.runButton(hit.ID)
	case HitRow:
		if m.help || m.confirm != nil {
			return m, nil
		}
		if isDoubleClick(m.lastClick, m.view, hit.Item, now) {
			m.lastClick = clickInfo{}
			m.cursor[m.view] = hit.Index
			m.clampCursor()
			m.refreshPreview()
			return m, m.defaultAction()
		}
		m.lastClick = clickInfo{valid: true, view: m.view, item: hit.Item, y: msg.Y, at: now}
		m.cursor[m.view] = hit.Index
		m.clampCursor()
		m.refreshPreview()
		return m, nil
	}
	return m, nil
}

// handleWheel scrolls the preview body when the pointer is over the preview
// pane, otherwise it moves the list selection by three rows.
func (m *Model) handleWheel(f *Frame, x, y int, up bool) tea.Cmd {
	if m.help || m.confirm != nil {
		return nil
	}
	if f.WheelTarget(x, y) == WheelPreview {
		delta := 3
		if up {
			delta = -3
		}
		m.previewScroll = clampInt(f.PreviewAt+delta, 0, f.PreviewMax)
		return nil
	}
	delta := 3
	if up {
		delta = -3
	}
	m.moveCursor(delta)
	return nil
}
