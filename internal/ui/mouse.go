package ui

import (
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// DragThreshold is the Manhattan distance (in cells) a left press must move
// before it becomes a drag-select instead of a click.
const DragThreshold = 2

type dragMode int

const (
	dragNone dragMode = iota
	dragPending
	dragSelecting
	dragListThumb
	dragPreviewThumb
	dragClickOnly
)

// scrollbarDrag remembers the geometry captured when a scrollbar drag starts.
// Track/thumb geometry can change while dragging (list refresh, preview load),
// so motion re-reads the live bar from the current frame and only the target
// and pointer grab offset are authoritative here.
type scrollbarDrag struct {
	target   ScrollTarget
	trackTop int
	trackH   int
	thumbH   int
	maxTop   int
	grab     int // pointer offset from the thumb top at press time
}

// cancelPointerDrag aborts an in-flight press/drag without firing a click.
func (m *Model) cancelPointerDrag() {
	m.leftDown = false
	m.dragMode = dragNone
	m.dragBar = scrollbarDrag{}
	m.pressHitV = false
}

// scrollbarHitID builds the stable hit id for a scrollbar part.
func scrollbarHitID(target ScrollTarget, part string) string {
	if target == ScrollPreview {
		return "scroll:preview:" + part
	}
	return "scroll:list:" + part
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func clampCell(f *Frame, p cellPos) cellPos {
	w, h := f.W, f.H
	if p.X < 0 {
		p.X = 0
	}
	if p.X >= w {
		p.X = w - 1
	}
	if p.Y < 0 {
		p.Y = 0
	}
	if p.Y >= h {
		p.Y = h - 1
	}
	return p
}

// handleMouse implements the mouse-first interaction model:
//   - left click (press + release without movement): row select / tab / chip /
//     crumb / preview button / footer hint / confirm button / menu item;
//   - double click (same row within 400ms): default action (Enter);
//   - left press + motion ≥ DragThreshold: cell text selection, copy on release;
//   - right click: context menu for the region/item under the pointer;
//   - wheel: scroll context menu, preview body, or list depending on pointer;
//   - hover (motion with no button): highlight clickable targets only.
func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if !m.mouseEnabled {
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		f := m.frameData()
		return m, m.handleWheel(f, msg.X, msg.Y, msg.Button == tea.MouseButtonWheelUp)
	}
	switch msg.Action {
	case tea.MouseActionMotion:
		return m, m.handleMotion(msg)
	case tea.MouseActionPress:
		switch msg.Button {
		case tea.MouseButtonLeft:
			m.handleLeftPress(msg)
		case tea.MouseButtonRight:
			m.handleRightPress(msg)
		}
	case tea.MouseActionRelease:
		if m.leftDown && (msg.Button == tea.MouseButtonLeft || msg.Button == tea.MouseButtonNone) {
			return m.handleLeftRelease(msg)
		}
	}
	return m, nil
}

// Hover ----------------------------------------------------------------------

// updateHover recomputes the hover target under (x, y). It reports whether the
// target changed; only interactive, mousable targets are highlighted.
func (m *Model) updateHover(f *Frame, x, y int) bool {
	var kind HitKind
	id := ""
	if hit := f.HitAt(x, y); hit != nil {
		switch hit.Kind {
		case HitRow, HitTab, HitChip, HitCrumb, HitButton, HitHint:
			kind, id = hit.Kind, hit.ID
		case HitScrollbar:
			kind, id = hit.Kind, hit.ID
		}
	}
	if m.hoverKind == kind && m.hoverID == id {
		return false
	}
	m.hoverKind, m.hoverID = kind, id
	return true
}

func (m *Model) handleMotion(msg tea.MouseMsg) tea.Cmd {
	m.mouseX, m.mouseY, m.mouseIn = msg.X, msg.Y, true
	f := m.frameData()

	// Active left drags take precedence over hover.
	if m.leftDown {
		switch m.dragMode {
		case dragListThumb, dragPreviewThumb:
			bar, ok := m.liveDragBar(f)
			if !ok {
				// The bar disappeared (list shrunk/resized): stop the drag
				// instead of mapping against stale geometry.
				m.cancelPointerDrag()
				if m.updateHover(f, msg.X, msg.Y) {
					return nil
				}
				m.reuseView = true
				return nil
			}
			if !m.dragThumbToBar(bar, msg.Y) {
				m.reuseView = true
			}
			return nil
		case dragPending, dragSelecting:
			if m.dragMode == dragPending {
				if absInt(msg.X-m.pressX)+absInt(msg.Y-m.pressY) < DragThreshold {
					m.reuseView = true
					return nil
				}
				m.dragMode = dragSelecting
				m.clearSelection()
				m.selActive = true
				m.selAnchor = clampCell(f, cellPos{X: m.pressX, Y: m.pressY})
				m.selFocus = m.selAnchor
				m.lastClick = clickInfo{}
			}
			np := clampCell(f, cellPos{X: msg.X, Y: msg.Y})
			if np == m.selFocus {
				m.reuseView = true
				return nil
			}
			m.selFocus = np
			return nil
		default:
			// dragClickOnly / dragNone while held: nothing to update
			m.reuseView = true
			return nil
		}
	}

	// Context menu open: hover selects the enabled item under the pointer.
	if m.menu != nil {
		changed := false
		if f.MenuOpen && f.MenuRect.Contains(msg.X, msg.Y) {
			if hit := f.HitAt(msg.X, msg.Y); hit != nil && hit.Kind == HitMenuItem {
				if m.menu.selectable(hit.Index) && m.menu.selected != hit.Index {
					m.menu.selected = hit.Index
					changed = true
				}
			}
		}
		if !changed {
			m.reuseView = true
		}
		return nil
	}

	if m.updateHover(f, msg.X, msg.Y) {
		return nil
	}
	m.reuseView = true
	return nil
}

// Right click / context menus -------------------------------------------------

func (m *Model) handleRightPress(msg tea.MouseMsg) {
	m.mouseX, m.mouseY, m.mouseIn = msg.X, msg.Y, true
	// Confirm modal and help overlay own the screen; right-click is ignored.
	if m.confirm != nil || m.help {
		return
	}
	if m.menu != nil {
		// Right-click while a menu is open closes it.
		m.menu = nil
		return
	}
	f := m.frameData()
	m.clearSelection()
	m.clearHover()
	m.cancelPointerDrag()

	// Right-click on a row selects that row before opening its menu.
	if hit := f.HitAt(msg.X, msg.Y); hit != nil && hit.Kind == HitRow {
		m.cursor[m.view] = hit.Index
		m.clampCursor()
		m.refreshPreview()
	}
	hit := f.HitAt(msg.X, msg.Y)
	switch {
	case hit != nil && hit.Kind == HitRow:
		m.menu = m.itemContextMenu(msg.X, msg.Y)
	case m.confirm == nil && f.ShowPreview && f.Preview.Contains(msg.X, msg.Y):
		m.menu = m.itemContextMenu(msg.X, msg.Y)
	default:
		m.menu = m.globalContextMenu(msg.X, msg.Y)
	}
}

// Left press / release / drag ------------------------------------------------

func (m *Model) handleLeftPress(msg tea.MouseMsg) {
	m.mouseX, m.mouseY, m.mouseIn = msg.X, msg.Y, true
	f := m.frameData()
	m.leftDown = true
	m.pressX, m.pressY = msg.X, msg.Y
	m.pressHitV = false
	m.dragMode = dragNone
	m.dragBar = scrollbarDrag{}
	m.clearHover()

	if m.confirm != nil {
		// Confirm modal: only its buttons react (on release, click style).
		if hit := f.HitAt(msg.X, msg.Y); hit != nil && hit.Kind == HitButton {
			m.pressHit = *hit
			m.pressHitV = true
			m.hoverKind, m.hoverID = HitButton, hit.ID
		}
		m.dragMode = dragClickOnly
		return
	}
	if m.help {
		// Help overlay: potential click on tabs/hints, or drag-select its text.
		m.clearSelection()
		if hit := f.HitAt(msg.X, msg.Y); hit != nil {
			m.pressHit = *hit
			m.pressHitV = true
		}
		m.dragMode = dragPending
		return
	}
	if m.menu != nil {
		// Menu items execute on release; dragging can still select menu text.
		m.clearSelection()
		if hit := f.HitAt(msg.X, msg.Y); hit != nil {
			m.pressHit = *hit
			m.pressHitV = true
		}
		m.dragMode = dragPending
		return
	}

	// Normal views: any left press clears the previous selection.
	m.clearSelection()

	if hit := f.HitAt(msg.X, msg.Y); hit != nil && hit.Kind == HitScrollbar {
		m.pressHit = *hit
		m.pressHitV = true
		m.lastClick = clickInfo{}
		bar := f.ListBar
		mode := dragListThumb
		if strings.HasPrefix(hit.ID, "scroll:preview") {
			bar = f.PreviewBar
			mode = dragPreviewThumb
		}
		if !bar.Visible || bar.Track.Empty() {
			m.dragMode = dragClickOnly
			m.pressHitV = false
			return
		}
		grab := msg.Y - bar.Thumb.Y
		if !strings.HasSuffix(hit.ID, ":thumb") {
			// Pressing the track jumps immediately and then keeps acting as
			// a thumb drag, so pressing anywhere on the scrollbar and
			// dragging scrolls continuously instead of only jumping once.
			grab = bar.Thumb.H / 2
			m.clickScrollbarTrack(bar, msg.Y)
		}
		if grab < 0 {
			grab = 0
		}
		if grab >= bar.Thumb.H {
			grab = bar.Thumb.H - 1
		}
		m.dragBar = scrollbarDrag{
			target:   bar.Target,
			trackTop: bar.Track.Y,
			trackH:   bar.Track.H,
			thumbH:   bar.Thumb.H,
			maxTop:   bar.MaxTop,
			grab:     grab,
		}
		m.dragMode = mode
		m.pressHitV = false
		return
	}

	// Potential click or drag-select from anywhere in the text areas.
	if hit := f.HitAt(msg.X, msg.Y); hit != nil {
		m.pressHit = *hit
		m.pressHitV = true
	}
	m.dragMode = dragPending
}

func (m *Model) handleLeftRelease(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	m.leftDown = false
	prev := m.dragMode
	m.dragMode = dragNone
	f := m.frameData()
	switch prev {
	case dragListThumb, dragPreviewThumb:
		// Apply the final pointer position even if the release arrived
		// without a preceding motion event, then end the drag cleanly.
		target := m.dragBar.target
		bar, ok := m.liveDragBar(f)
		if ok {
			m.dragThumbToBar(bar, msg.Y)
		}
		m.dragBar = scrollbarDrag{}
		m.pressHitV = false
		if ok {
			m.hoverKind, m.hoverID = HitScrollbar, scrollbarHitID(target, "thumb")
		} else {
			m.hoverKind, m.hoverID = "", ""
			m.updateHover(f, msg.X, msg.Y)
		}
		return m, nil
	case dragClickOnly:
		var cmd tea.Cmd
		if m.pressHitV && m.pressHit.Kind == HitButton {
			if hit := f.HitAt(msg.X, msg.Y); hit != nil && hit.ID == m.pressHit.ID {
				cmd = m.runButton(m.pressHit.ID)
			}
			m.hoverKind, m.hoverID = HitButton, m.pressHit.ID
		} else if m.menu != nil && !f.MenuRect.Contains(msg.X, msg.Y) {
			m.menu = nil
		}
		m.pressHitV = false
		return m, cmd
	case dragSelecting:
		m.selFocus = clampCell(f, cellPos{X: msg.X, Y: msg.Y})
		f.Sel = makeSelRange(f.W, f.H, m.selAnchor, m.selFocus)
		m.pressHitV = false
		m.lastClick = clickInfo{}
		return m, m.copySelectionCmd(f)
	case dragPending:
		// Release with movement but without motion events (some terminals).
		if absInt(msg.X-m.pressX)+absInt(msg.Y-m.pressY) >= DragThreshold {
			m.clearSelection()
			m.selActive = true
			m.selAnchor = clampCell(f, cellPos{X: m.pressX, Y: m.pressY})
			m.selFocus = clampCell(f, cellPos{X: msg.X, Y: msg.Y})
			f.Sel = makeSelRange(f.W, f.H, m.selAnchor, m.selFocus)
			m.pressHitV = false
			m.lastClick = clickInfo{}
			return m, m.copySelectionCmd(f)
		}
		return m, m.finishClick(f, msg)
	}
	m.pressHitV = false
	return m, nil
}

// finishClick handles a left press+release without drag.
func (m *Model) finishClick(f *Frame, msg tea.MouseMsg) tea.Cmd {
	hit := m.pressHit
	hadHit := m.pressHitV
	m.pressHitV = false

	// Context menu owns the screen.
	if m.menu != nil {
		if !f.MenuOpen || !f.MenuRect.Contains(msg.X, msg.Y) {
			m.menu = nil
			return nil
		}
		if hadHit && hit.Kind == HitMenuItem {
			if rh := f.HitAt(msg.X, msg.Y); rh != nil && rh.Kind == HitMenuItem && rh.Index == hit.Index {
				act := hit.Action
				m.menu = nil
				return m.runMenuAction(act)
			}
		}
		return nil
	}
	if m.confirm != nil {
		return nil
	}
	if !hadHit {
		m.lastClick = clickInfo{}
		return nil
	}
	switch hit.Kind {
	case HitTab:
		m.lastClick = clickInfo{}
		m.clearHover()
		switch hit.ID {
		case "tab:apps":
			return m.setView(ViewApps)
		case "tab:places":
			return m.setView(ViewPlaces)
		case "tab:files":
			return m.setView(ViewFiles)
		case "tab:help":
			if m.help {
				m.closeHelp()
			} else {
				m.openHelp()
			}
			return nil
		}
	case HitChip:
		m.lastClick = clickInfo{}
		if m.view == ViewApps {
			return m.toggleAppFilterID(hit.ID)
		}
		if m.view == ViewPlaces {
			return m.togglePlaceFilterID(hit.ID)
		}
		return nil
	case HitCrumb:
		m.lastClick = clickInfo{}
		if hit.Item != "" && hit.Item != m.dir {
			cmd, _ := m.changeDir(hit.Item, "")
			return cmd
		}
		return nil
	case HitButton:
		m.lastClick = clickInfo{}
		return m.runButton(hit.ID)
	case HitHint:
		m.lastClick = clickInfo{}
		return m.runHint(hit.Action)
	case HitRow:
		now := m.now()
		if isDoubleClick(m.lastClick, m.view, hit.Item, now) {
			m.lastClick = clickInfo{}
			m.cursor[m.view] = hit.Index
			m.clampCursor()
			m.refreshPreview()
			return m.defaultAction()
		}
		m.lastClick = clickInfo{valid: true, view: m.view, item: hit.Item, y: msg.Y, at: now}
		m.cursor[m.view] = hit.Index
		m.clampCursor()
		m.refreshPreview()
		return nil
	}
	m.lastClick = clickInfo{}
	return nil
}

// Wheel ----------------------------------------------------------------------

func (m *Model) handleWheel(f *Frame, x, y int, up bool) tea.Cmd {
	if m.leftDown && (m.dragMode == dragListThumb || m.dragMode == dragPreviewThumb) {
		return nil
	}
	if m.menu != nil {
		if f.MenuOpen && f.MenuRect.Contains(x, y) {
			m.scrollMenu(f, up)
		}
		return nil
	}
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

// scrollMenu scrolls a long context menu by one entry, keeping the selection
// inside the visible window.
func (m *Model) scrollMenu(f *Frame, up bool) {
	ms := m.menu
	if ms == nil || len(ms.entries) == 0 {
		return
	}
	maxEntries := maxInt(1, f.H-2)
	total := len(ms.entries)
	if maxEntries >= total {
		return
	}
	delta := 1
	if up {
		delta = -1
	}
	ns := clampInt(ms.scroll+delta, 0, total-maxEntries)
	if ns == ms.scroll {
		return
	}
	ms.scroll = ns
	if ms.selected < ns || ms.selected >= ns+maxEntries {
		pick := -1
		for i := ns; i < ns+maxEntries && i < total; i++ {
			if ms.selectable(i) {
				pick = i
				break
			}
		}
		if pick < 0 {
			for i := ns + maxEntries - 1; i >= ns; i-- {
				if ms.selectable(i) {
					pick = i
					break
				}
			}
		}
		if pick >= 0 {
			ms.selected = pick
		}
	}
}

// Scrollbars -----------------------------------------------------------------

// scrollFraction maps a thumb top (or pointer) to [0, 1].
func scrollFraction(bar Scrollbar, y int) float64 {
	span := bar.Track.H - bar.Thumb.H
	if span <= 0 {
		return 0
	}
	rel := y - bar.Track.Y - bar.Thumb.H/2
	f := float64(rel) / float64(span)
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return f
}

func (m *Model) clickScrollbarTrack(bar Scrollbar, y int) {
	if !bar.Visible {
		return
	}
	m.applyScrollFraction(bar.Target, scrollFraction(bar, y), bar.MaxTop)
}

// liveDragBar returns the current frame's scrollbar for the active drag. Using
// the live geometry keeps the mapping correct when the list or preview grows
// or shrinks mid-drag.
func (m *Model) liveDragBar(f *Frame) (Scrollbar, bool) {
	if f == nil {
		return Scrollbar{}, false
	}
	var bar Scrollbar
	switch m.dragBar.target {
	case ScrollList:
		bar = f.ListBar
	case ScrollPreview:
		bar = f.PreviewBar
	default:
		return Scrollbar{}, false
	}
	if !bar.Visible || bar.Track.H <= 0 || bar.Track.Empty() {
		return Scrollbar{}, false
	}
	return bar, true
}

// dragThumbToBar moves the dragged thumb to pointer y using the live bar
// geometry and applies the proportional scroll. It reports whether the scroll
// position changed.
func (m *Model) dragThumbToBar(bar Scrollbar, y int) bool {
	span := bar.Track.H - bar.Thumb.H
	frac := 0.0
	if span > 0 {
		grab := clampInt(m.dragBar.grab, 0, maxInt(0, bar.Thumb.H-1))
		off := clampInt(y-grab-bar.Track.Y, 0, span)
		frac = float64(off) / float64(span)
	}
	return m.applyScrollFraction(bar.Target, frac, bar.MaxTop)
}

func (m *Model) applyScrollFraction(target ScrollTarget, frac float64, maxTop int) bool {
	if maxTop < 0 {
		maxTop = 0
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	want := int(math.Round(frac * float64(maxTop)))
	if target == ScrollPreview {
		want = clampInt(want, 0, maxTop)
		changed := m.previewScroll != want
		m.previewScroll = want
		return changed
	}
	return m.scrollListToTop(want, maxTop)
}

// scrollListToTop moves the list so line top is the first visible line and
// selects the first selectable item at or after it (dragging the list
// scrollbar thus moves the selection proportionally).
func (m *Model) scrollListToTop(top, maxTop int) bool {
	lines := m.buildListLines(m.view)
	top = clampInt(top, 0, maxTop)
	changed := m.scroll[m.view] != top
	pick := -1
	for i := top; i < len(lines); i++ {
		if lines[i].kind == lineItem {
			pick = lines[i].item
			break
		}
	}
	if pick < 0 {
		for i := top - 1; i >= 0; i-- {
			if lines[i].kind == lineItem {
				pick = lines[i].item
				break
			}
		}
	}
	if pick >= 0 && pick != m.cursor[m.view] {
		m.cursor[m.view] = pick
		changed = true
	}
	m.scroll[m.view] = top
	m.clampCursor()
	if changed {
		m.refreshPreview()
	}
	return changed
}
